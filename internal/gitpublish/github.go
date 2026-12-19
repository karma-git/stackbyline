package gitpublish

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/go-github/v88/github"
)

type hub struct {
	Config
	client      *github.Client
	owner, repo string
}

func newHub(c Config, h *http.Client) (Provider, error) {
	client, err := github.NewClient(github.WithHTTPClient(h), github.WithAuthToken(c.Token))
	if err != nil {
		return nil, err
	}
	owner, repo, _ := strings.Cut(c.Repository, "/")
	return &hub{c, client, owner, repo}, nil
}

func (h *hub) Event(header http.Header, b []byte) (int64, error) {
	sig := header.Get("X-Hub-Signature-256")
	if !strings.HasPrefix(sig, "sha256=") || github.ValidateSignature(sig, b, []byte(h.Secret)) != nil {
		return 0, ErrEvent
	}
	if header.Get("X-GitHub-Event") != "pull_request" {
		return 0, nil
	}
	var e github.PullRequestEvent
	if json.Unmarshal(b, &e) != nil {
		return 0, ErrEvent
	}
	pr := e.GetPullRequest()
	if e.GetAction() != "closed" || !pr.GetMerged() || e.GetRepo().GetID() != h.Project || pr.GetBase().GetRef() != h.Branch {
		return 0, nil
	}
	return int64(e.GetNumber()), nil
}

func (h *hub) Merged(ctx context.Context, n int64) (Merge, error) {
	pr, _, err := h.client.PullRequests.Get(ctx, h.owner, h.repo, int(n))
	if err != nil || pr.GetNumber() != int(n) || !pr.GetMerged() || pr.GetBase().GetRef() != h.Branch || pr.GetBase().GetRepo().GetID() != h.Project || pr.GetChangedFiles() > 3000 {
		return Merge{}, ErrMerge
	}
	var files []File
	for page := 1; page <= 30; page++ {
		batch, resp, err := h.client.PullRequests.ListFiles(ctx, h.owner, h.repo, int(n), &github.ListOptions{Page: page, PerPage: 100})
		if err != nil {
			return Merge{}, ErrMerge
		}
		for _, f := range batch {
			change := File{Path: f.GetFilename()}
			switch f.GetStatus() {
			case "removed":
				change.Removed = true
			case "renamed":
				change.Previous = f.GetPreviousFilename()
				if change.Previous == "" {
					return Merge{}, ErrMerge
				}
			case "added", "modified", "changed", "copied":
			default:
				return Merge{}, ErrMerge
			}
			files = append(files, change)
		}
		if resp.NextPage == 0 {
			return checked(pr.GetMergeCommitSHA(), files, pr.GetChangedFiles())
		}
	}
	return Merge{}, ErrMerge
}

func (h *hub) Base(ctx context.Context, a, b string) (string, error) {
	cmp, _, err := h.client.Repositories.CompareCommits(ctx, h.owner, h.repo, a, b, &github.ListOptions{PerPage: 1})
	if err != nil || cmp.GetMergeBaseCommit().GetSHA() == "" {
		return "", ErrMerge
	}
	return cmp.GetMergeBaseCommit().GetSHA(), nil
}

// Walk tree entries because the Contents endpoint can dereference symlinks.
func (h *hub) Read(ctx context.Context, sha, path string) ([]byte, error) {
	if !validSHA.MatchString(sha) || !h.Includes(path) {
		return nil, ErrFile
	}
	commit, _, err := h.client.Git.GetCommit(ctx, h.owner, h.repo, sha)
	if err != nil || commit.GetSHA() != sha {
		return nil, ErrFile
	}
	tree := commit.GetTree().GetSHA()
	parts := strings.Split(path, "/")
	for i, name := range parts {
		if !validSHA.MatchString(tree) {
			return nil, ErrFile
		}
		t, _, err := h.client.Git.GetTree(ctx, h.owner, h.repo, tree, false)
		if err != nil || t.GetTruncated() {
			return nil, ErrFile
		}
		tree = ""
		for _, entry := range t.GetEntries() {
			if entry.GetPath() != name {
				continue
			}
			if i < len(parts)-1 {
				if entry.GetType() == "tree" {
					tree = entry.GetSHA()
				}
				break
			}
			if entry.GetType() != "blob" || (entry.GetMode() != "100644" && entry.GetMode() != "100755") || entry.GetSize() > maxFile || !validSHA.MatchString(entry.GetSHA()) {
				return nil, ErrFile
			}
			data, _, err := h.client.Git.GetBlobRaw(ctx, h.owner, h.repo, entry.GetSHA())
			if err != nil || len(data) != entry.GetSize() {
				return nil, ErrFile
			}
			return data, nil
		}
	}
	return nil, ErrFile
}
