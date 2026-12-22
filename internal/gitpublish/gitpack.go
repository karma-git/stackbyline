package gitpublish

import (
	"bytes"
	"context"
	"io"
	"sort"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/storage/memory"
)

// Use go-git's Smart HTTP codecs with the same scoped HTTP client as the
// project lookup. No global transports, local checkout, credentials or hooks.
const (
	upload  = "git-upload-pack"
	receive = "git-receive-pack"
)

func (m *Mirror) refs(ctx context.Context, repo, service string) (plumbing.Hash, *packp.AdvRefs, error) {
	raw, err := m.request(ctx, repo+"/info/refs?service="+service, service, nil)
	if err != nil {
		return plumbing.ZeroHash, nil, err
	}
	adv := packp.NewAdvRefs()
	if err = adv.Decode(bytes.NewReader(raw)); err == packp.ErrEmptyAdvRefs {
		return plumbing.ZeroHash, nil, ErrBranch
	}
	if err != nil {
		return plumbing.ZeroHash, nil, ErrRepository
	}
	tip := adv.References[plumbing.NewBranchReferenceName(m.cfg.Branch).String()]
	if tip.IsZero() {
		return tip, nil, ErrBranch
	}
	return tip, adv, nil
}

type snapshot struct {
	*memory.Storage
	root    plumbing.Hash
	changed []plumbing.Hash
	size    int64
}

func (s *snapshot) SetEncodedObject(o plumbing.EncodedObject) (plumbing.Hash, error) {
	s.size += o.Size()
	if s.size > 64<<20 || len(s.Objects) >= 100000 {
		return plumbing.ZeroHash, ErrRepository
	}
	return s.Storage.SetEncodedObject(o)
}

// Depth one is enough. On servers supporting partial clone, fetching only
// trees lets us compare blob IDs without downloading anyone else's Markdown.
func (m *Mirror) fetch(ctx context.Context, repo string, head plumbing.Hash, adv *packp.AdvRefs) (*snapshot, error) {
	if !adv.Capabilities.Supports(capability.Shallow) {
		return nil, ErrRepository
	}
	req := packp.NewUploadPackRequest()
	req.Wants = []plumbing.Hash{head}
	req.Depth = packp.DepthCommits(1)
	req.Capabilities.Set(capability.Shallow)
	if adv.Capabilities.Supports(capability.Filter) {
		req.Capabilities.Set(capability.Filter)
		req.Filter = packp.FilterBlobNone()
	}
	var body bytes.Buffer
	if req.UploadRequest.Encode(&body) != nil || pktline.NewEncoder(&body).EncodeString("done\n") != nil {
		return nil, ErrRepository
	}
	raw, err := m.request(ctx, repo+"/"+upload, upload, body.Bytes())
	if err != nil {
		return nil, err
	}
	resp := packp.NewUploadPackResponse(req)
	if resp.Decode(io.NopCloser(bytes.NewReader(raw))) != nil {
		return nil, ErrTemporary
	}
	defer resp.Close()
	s := &snapshot{Storage: memory.NewStorage()}
	if err = packfile.UpdateObjectStorage(s, resp); err != nil {
		if err == ErrRepository {
			return nil, err
		}
		return nil, ErrTemporary
	}
	commit, err := object.GetCommit(s, head)
	if err != nil {
		return nil, ErrRepository
	}
	s.root = commit.TreeHash
	return s, nil
}

func (s *snapshot) store(o plumbing.EncodedObject) (plumbing.Hash, error) {
	hash, err := s.SetEncodedObject(o)
	if err != nil {
		return plumbing.ZeroHash, ErrRepository
	}
	s.changed = append(s.changed, hash)
	return hash, nil
}

func (s *snapshot) add(o interface {
	Encode(plumbing.EncodedObject) error
}) (plumbing.Hash, error) {
	data := s.NewEncodedObject()
	if o.Encode(data) != nil {
		return plumbing.ZeroHash, ErrRepository
	}
	return s.store(data)
}

// Rebuild only the path to the root. Preserve every sibling by object ID,
// refuse type changes and prune directories made empty by an archive.
func (s *snapshot) edit(hash plumbing.Hash, parts []string, data []byte, del, owned bool) (plumbing.Hash, error) {
	tree := &object.Tree{}
	if !hash.IsZero() {
		var err error
		tree, err = object.GetTree(s, hash)
		if err != nil {
			return hash, ErrRepository
		}
	}
	index := -1
	var old object.TreeEntry
	for i, e := range tree.Entries {
		if e.Name == parts[0] {
			if index >= 0 {
				return hash, ErrPath
			}
			index, old = i, e
		}
	}
	if index < 0 && del {
		return hash, nil
	}
	next := object.TreeEntry{Name: parts[0], Mode: filemode.Dir}
	if len(parts) > 1 {
		if index >= 0 && old.Mode != filemode.Dir {
			return hash, ErrPath
		}
		var err error
		next.Hash, err = s.edit(old.Hash, parts[1:], data, del, owned)
		if err != nil {
			return hash, err
		}
	} else {
		if index >= 0 {
			if old.Mode != filemode.Regular && old.Mode != filemode.Executable {
				return hash, ErrPath
			}
			if !owned {
				return hash, ErrOccupied
			}
		}
		if !del {
			next.Mode = filemode.Regular
			blob := new(plumbing.MemoryObject)
			blob.SetType(plumbing.BlobObject)
			_, _ = blob.Write(data)
			if old.Hash == blob.Hash() {
				return hash, nil
			}
			var err error
			next.Hash, err = s.store(blob)
			if err != nil {
				return hash, err
			}
		}
	}
	if old.Hash == next.Hash {
		return hash, nil
	}
	if index < 0 {
		tree.Entries = append(tree.Entries, next)
		sort.Sort(object.TreeEntrySorter(tree.Entries))
	} else if next.Hash.IsZero() {
		tree.Entries = append(tree.Entries[:index], tree.Entries[index+1:]...)
		if len(tree.Entries) == 0 && hash != s.root {
			return plumbing.ZeroHash, nil
		}
	} else {
		tree.Entries[index] = next
	}
	return s.add(tree)
}

func (m *Mirror) push(ctx context.Context, repo string, s *snapshot, head, sha plumbing.Hash, reserve func(string) error) (Receipt, error) {
	tip, adv, err := m.refs(ctx, repo, receive)
	if err != nil {
		return Receipt{}, err
	}
	if tip != head {
		return Receipt{}, ErrAdvanced
	}
	if !adv.Capabilities.Supports(capability.ReportStatus) {
		return Receipt{}, ErrRepository
	}
	var pack, body bytes.Buffer
	if _, err = packfile.NewEncoder(&pack, s, true).Encode(s.changed, 0); err != nil {
		return Receipt{}, ErrRepository
	}
	branch := plumbing.NewBranchReferenceName(m.cfg.Branch)
	req := packp.NewReferenceUpdateRequestFromCapabilities(adv.Capabilities)
	req.Commands = []*packp.Command{{Name: branch, Old: head, New: sha}}
	req.Packfile = io.NopCloser(&pack)
	if req.Encode(&body) != nil {
		return Receipt{}, ErrRepository
	}
	// Include time spent persisting the intent. A stalled worker cannot wake
	// up after the deletion fence and start a fresh HTTP request.
	push, cancel := context.WithTimeout(ctx, PushTimeout)
	defer cancel()
	if err = reserve(sha.String()); err != nil {
		return Receipt{}, err
	}
	raw, err := m.request(push, repo+"/"+receive, receive, body.Bytes())
	if err != nil {
		return Receipt{}, err
	}
	report := packp.NewReportStatus()
	if report.Decode(bytes.NewReader(raw)) != nil || len(report.CommandStatuses) != 1 || report.CommandStatuses[0].ReferenceName != branch {
		return Receipt{}, ErrTemporary
	}
	if report.Error() != nil {
		// Distinguish a compare-and-swap race from branch protection without
		// treating localized hook output as trusted diagnostics.
		current, _, e := m.refs(ctx, repo, upload)
		if e != nil {
			return Receipt{}, e
		}
		if current != head {
			return Receipt{}, ErrAdvanced
		}
		return Receipt{}, ErrRejected
	}
	return Receipt{sha.String(), true}, nil
}
