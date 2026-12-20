package document

import (
	"errors"
	"io/fs"
	"regexp"
	"strings"
	"unicode"
)

// CodeRef is author-provided metadata, independent of the Git publishing
// connection. Its fields are opaque lookup keys, never URLs or files to open.
type CodeRef struct {
	Repository string `json:"repository" yaml:"repository"`
	Path       string `json:"path" yaml:"path"`
	Symbol     string `json:"symbol,omitempty" yaml:"symbol,omitempty"`
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*(/[A-Za-z0-9_][A-Za-z0-9._-]*)+$`)
var symbolName = regexp.MustCompile(`^[\pL\pN_$][\pL\pN_$.:-]*$`)

func (ref CodeRef) Validate() error {
	if len(ref.Repository) > 200 || !repoName.MatchString(ref.Repository) {
		return errors.New("Use a repository name such as team/project")
	}
	if len(ref.Path) > 512 || ref.Path == "." || !fs.ValidPath(ref.Path) ||
		strings.TrimSpace(ref.Path) != ref.Path || strings.ContainsAny(ref.Path, "\\:") ||
		strings.IndexFunc(ref.Path, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return errors.New("Use a repository-relative file path with forward slashes")
	}
	if ref.Symbol != "" && (len(ref.Symbol) > 128 || !symbolName.MatchString(ref.Symbol)) {
		return errors.New("Use a single symbol such as consolidateAfter")
	}
	return nil
}
