package gitpublish

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// Only these errors cross the provider boundary. Never return response bodies,
// Git hook output, URLs or credentials to a worker or its activity feed.
var (
	ErrTemporary  = errors.New("GitLab temporarily unavailable. Check network access or rate limits.")
	ErrAccess     = errors.New("GitLab denied access. Check the project token and branch permissions.")
	ErrProject    = errors.New("Check the GitLab project ID, HTTPS repository URL and project bot.")
	ErrBranch     = errors.New("The configured GitLab branch does not exist.")
	ErrOccupied   = errors.New("A file already exists at the reserved path. Move it before retrying.")
	ErrPath       = errors.New("Expected regular files and directories at the mirror path.")
	ErrRejected   = errors.New("GitLab rejected the push. Check the protected branch and push rules.")
	ErrAdvanced   = errors.New("The GitLab branch advanced. Retry from its new tip.")
	ErrRepository = errors.New("Unsupported or oversized Git repository. Check the branch and Git server.")
)

var loginPattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,63}$`)

func ValidLogin(login string) bool {
	return loginPattern.MatchString(login) && !strings.HasSuffix(login, ".")
}

func ValidName(name string) bool {
	return name != "" && len(name) <= 256 && strings.TrimSpace(name) == name && !strings.ContainsAny(name, "<>") && strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func ValidEmail(email string) bool {
	if len(email) > 254 || strings.ContainsAny(email, "<>") || strings.IndexFunc(email, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return false
	}
	a, err := mail.ParseAddress(email)
	return err == nil && a.Address == email && a.Name == ""
}

type Change struct {
	Path, Operation, Title, URL string
	Name, Email                 string
	Data                        []byte
	Owned                       bool
	// An earlier attempt may have completed even if the worker did not
	// observe success. A removal can inherit an interrupted first publish.
	Expected  string
	SameEvent bool
}

type Receipt struct {
	SHA   string
	Owned bool
}

type Mirror struct {
	cfg     Config
	client  *http.Client
	project string
}

// PushTimeout also sets the minimum fence for a superseding deletion.
const PushTimeout = 20 * time.Second

func NewMirror(c Config, transport http.RoundTripper) (*Mirror, error) {
	if err := c.validateMirror(); err != nil {
		return nil, err
	}
	client := &http.Client{Transport: transport, Timeout: PushTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Mirror{cfg: c, client: client, project: c.Installation() + "/api/v4/projects/" + strconv.FormatInt(c.Project, 10)}, nil
}

func (m *Mirror) request(ctx context.Context, address, service string, payload []byte) ([]byte, error) {
	method := http.MethodGet
	if payload != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(payload))
	if err != nil {
		return nil, ErrProject
	}
	limit := int64(4 << 20)
	if service == "" {
		req.Header.Set("PRIVATE-TOKEN", m.cfg.Token)
	} else {
		req.SetBasicAuth("oauth2", m.cfg.Token)
		if payload != nil {
			req.Header.Set("Content-Type", "application/x-"+service+"-request")
			req.Header.Set("Accept", "application/x-"+service+"-result")
			if service == upload {
				limit = 32 << 20
			}
		}
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, ErrTemporary
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return nil, ErrAccess
	case resp.StatusCode == 429 || resp.StatusCode == 408 || resp.StatusCode >= 500:
		return nil, ErrTemporary
	case resp.StatusCode == 409:
		return nil, ErrAdvanced
	case resp.StatusCode == 404 || resp.StatusCode == 400:
		return nil, errUnknownRef
	default:
		return nil, ErrProject
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, ErrTemporary
	}
	if int64(len(b)) > limit {
		return nil, ErrRepository
	}
	return b, nil
}

var errUnknownRef = errors.New("GitLab object missing")

func (m *Mirror) api(ctx context.Context, address string, value any) error {
	data, err := m.request(ctx, address, "", nil)
	if err != nil {
		return err
	}
	if json.Unmarshal(data, value) != nil {
		return ErrProject
	}
	return nil
}

func (m *Mirror) repository(ctx context.Context) (string, object.Signature, error) {
	var project struct {
		ID   int64
		HTTP string `json:"http_url_to_repo"`
		Path string `json:"path_with_namespace"`
	}
	var bot object.Signature
	if err := m.api(ctx, m.project, &project); err != nil {
		return "", bot, err
	}
	if project.ID != m.cfg.Project || !validHTTPSURL(project.HTTP) || !strings.HasSuffix(project.HTTP, ".git") {
		return "", bot, ErrProject
	}
	repo, _ := url.Parse(project.HTTP)
	base, _ := url.Parse(m.cfg.Installation())
	relative, ok := strings.CutPrefix(repo.Path, base.Path+"/")
	if gitAuthority(repo) != base.Host || !ok || !strings.Contains(relative, "/") ||
		(project.Path != "" && relative != project.Path+".git") {
		return "", bot, ErrProject
	}
	var user struct {
		ID                    int64
		Name, Email, Username string
		Bot                   *bool
		CommitEmail           string `json:"commit_email"`
	}
	if err := m.api(ctx, m.cfg.Installation()+"/api/v4/user", &user); err != nil {
		return "", bot, err
	}
	if user.CommitEmail != "" {
		user.Email = user.CommitEmail
	}
	// Some versions omit the bot flag on GET /user. Project tokens have a
	// GitLab-assigned account name scoped to the numeric project.
	projectBot := "project_" + strconv.FormatInt(m.cfg.Project, 10) + "_bot"
	matches := user.Username == projectBot || strings.HasPrefix(user.Username, projectBot+"_")
	if user.ID <= 0 || !matches || (user.Bot != nil && !*user.Bot) || !ValidName(user.Name) || !ValidEmail(user.Email) {
		return "", bot, ErrProject
	}
	bot = object.Signature{Name: user.Name, Email: user.Email, When: time.Now().UTC()}
	repo.Host = base.Host
	return repo.String(), bot, nil
}

func (m *Mirror) contains(ctx context.Context, head plumbing.Hash, sha string) (bool, error) {
	if sha == "" {
		return false, nil
	}
	if sha == head.String() {
		return true, nil
	}
	if !plumbing.IsHash(sha) {
		return false, ErrRepository
	}
	var base struct{ ID string }
	err := m.api(ctx, m.project+"/repository/merge_base?"+url.Values{"refs[]": {sha, head.String()}}.Encode(), &base)
	if err == errUnknownRef {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !plumbing.IsHash(base.ID) {
		return false, ErrRepository
	}
	return base.ID == sha, nil
}

// Deliver builds a child of the advertised tip in memory. reserve must durably
// fence that exact commit against the active event and lease before any push.
func (m *Mirror) Deliver(ctx context.Context, c Change, reserve func(string) error) (Receipt, error) {
	result, err := m.deliver(ctx, c, reserve)
	if err == errUnknownRef {
		err = ErrProject
	}
	return result, err
}

func (m *Mirror) deliver(ctx context.Context, c Change, reserve func(string) error) (Receipt, error) {
	del := c.Operation == "Archive" || c.Operation == "Unpublish"
	if !m.cfg.Includes(c.Path) || (!del && (c.Operation != "Publish" && c.Operation != "Update" || !ValidName(c.Name) || !ValidEmail(c.Email))) {
		return Receipt{}, ErrPath
	}
	repo, bot, err := m.repository(ctx)
	if err != nil {
		return Receipt{}, err
	}
	head, adv, err := m.refs(ctx, repo, upload)
	if err != nil {
		return Receipt{}, err
	}
	applied, err := m.contains(ctx, head, c.Expected)
	if err != nil {
		return Receipt{}, err
	}
	if applied && c.SameEvent {
		return Receipt{c.Expected, true}, nil
	}
	// Never delete a pre-existing, unclaimed file, including after a cancelled
	// first publication. Reachability of our pending commit proves ownership.
	owned := c.Owned || applied
	if del && !owned {
		return Receipt{SHA: head.String()}, nil
	}
	tree, err := m.fetch(ctx, repo, head, adv)
	if err != nil {
		return Receipt{}, err
	}
	root, err := tree.edit(tree.root, strings.Split(c.Path, "/"), c.Data, del, owned)
	if err != nil {
		return Receipt{}, err
	}
	if root == tree.root {
		return Receipt{head.String(), owned}, nil
	}
	author := bot
	if !del {
		author.Name, author.Email = c.Name, c.Email
	}
	title := strings.Join(strings.FieldsFunc(c.Title, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	commit := &object.Commit{Author: author, Committer: bot, TreeHash: root, ParentHashes: []plumbing.Hash{head}, Message: c.Operation + ": " + title + "\n\n" + c.URL + "\n"}
	sha, err := tree.add(commit)
	if err != nil {
		return Receipt{}, err
	}
	return m.push(ctx, repo, tree, head, sha, reserve)
}
