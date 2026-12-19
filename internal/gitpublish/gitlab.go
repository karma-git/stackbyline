package gitpublish

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"path"
	"strconv"

	gitlab "gitlab.com/gitlab-org/api/client-go"
)

type lab struct {
	Config
	client *gitlab.Client
}

func newLab(c Config, h *http.Client) (Provider, error) {
	client, err := gitlab.NewClient(c.Token, gitlab.WithHTTPClient(h), gitlab.WithoutRetries())
	if err != nil {
		return nil, err
	}
	return &lab{c, client}, nil
}

func (l *lab) Event(header http.Header, b []byte) (int64, error) {
	if subtle.ConstantTimeCompare([]byte(header.Get("X-Gitlab-Token")), []byte(l.Secret)) != 1 {
		return 0, ErrEvent
	}
	if header.Get("X-Gitlab-Event") != "Merge Request Hook" {
		return 0, nil
	}
	var e struct {
		Kind    string `json:"object_kind"`
		Project struct{ ID int64 }
		MR      struct {
			IID           int64
			Action, State string
			Branch        string `json:"target_branch"`
			Project       int64  `json:"target_project_id"`
		} `json:"object_attributes"`
	}
	if json.Unmarshal(b, &e) != nil {
		return 0, ErrEvent
	}
	if e.Kind != "merge_request" || e.MR.Action != "merge" || e.MR.State != "merged" || e.Project.ID != l.Project || e.MR.Project != l.Project || e.MR.Branch != l.Branch {
		return 0, nil
	}
	return e.MR.IID, nil
}

func (l *lab) Merged(ctx context.Context, n int64) (Merge, error) {
	opt := gitlab.WithContext(ctx)
	mr, _, err := l.client.MergeRequests.GetMergeRequest(l.Project, n, nil, opt)
	if err != nil || mr.IID != n || mr.State != "merged" || mr.TargetProjectID != l.Project || mr.TargetBranch != l.Branch {
		return Merge{}, ErrMerge
	}
	count, err := strconv.Atoi(mr.ChangesCount)
	if err != nil || count <= 0 || count > 3000 {
		return Merge{}, ErrMerge
	}
	sha := mr.MergeCommitSHA
	if sha == "" {
		sha = mr.SquashCommitSHA
		if sha == "" && !mr.Squash {
			sha = mr.DiffRefs.HeadSha
		}
		if !validSHA.MatchString(sha) {
			return Merge{}, ErrMerge
		}
		// A fast-forward has no separate merge commit. Require proof the exact
		// revision is reachable from the configured target branch.
		base, err := l.Base(ctx, sha, l.Branch)
		if err != nil || base != sha {
			return Merge{}, ErrMerge
		}
	}
	var files []File
	for page := int64(1); page <= 30; page++ {
		opts := &gitlab.ListMergeRequestDiffsOptions{ListOptions: gitlab.ListOptions{Page: page, PerPage: 100}}
		batch, resp, err := l.client.MergeRequests.ListMergeRequestDiffs(l.Project, n, opts, opt)
		if err != nil {
			return Merge{}, ErrMerge
		}
		for _, f := range batch {
			change := File{Path: f.NewPath, Removed: f.DeletedFile}
			if f.RenamedFile {
				change.Previous = f.OldPath
				if change.Previous == "" {
					return Merge{}, ErrMerge
				}
			}
			files = append(files, change)
		}
		if resp.NextPage == 0 {
			return checked(sha, files, count)
		}
	}
	return Merge{}, ErrMerge
}

func (l *lab) Base(ctx context.Context, a, b string) (string, error) {
	refs := []string{a, b}
	c, _, err := l.client.Repositories.MergeBase(l.Project, &gitlab.MergeBaseOptions{Ref: &refs}, gitlab.WithContext(ctx))
	if err != nil || !validSHA.MatchString(c.ID) {
		return "", ErrMerge
	}
	return c.ID, nil
}

func (l *lab) Read(ctx context.Context, sha, file string) ([]byte, error) {
	if !validSHA.MatchString(sha) || !l.Includes(file) {
		return nil, ErrFile
	}
	opt := gitlab.WithContext(ctx)
	dir := path.Dir(file)
	for page := int64(1); page <= 100; page++ {
		opts := &gitlab.ListTreeOptions{Path: &dir, Ref: &sha, ListOptions: gitlab.ListOptions{Page: page, PerPage: 100}}
		entries, resp, err := l.client.Repositories.ListTree(l.Project, opts, opt)
		if err != nil {
			return nil, ErrFile
		}
		for _, entry := range entries {
			if entry.Path != file {
				continue
			}
			if entry.Type != "blob" || (entry.Mode != "100644" && entry.Mode != "100755") || !validSHA.MatchString(entry.ID) {
				return nil, ErrFile
			}
			data, _, err := l.client.Repositories.RawBlobContent(l.Project, entry.ID, opt)
			if err != nil || len(data) > maxFile {
				return nil, ErrFile
			}
			return data, nil
		}
		if resp.NextPage == 0 {
			break
		}
	}
	return nil, ErrFile
}
