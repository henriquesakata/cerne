package project

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitaddr"
)

// Linked bases (F-0763): the backends of other projects a project reads.
const (
	// BasesSetting is the key that lists them.
	BasesSetting = "knowledge.bases"
	defaultBase  = "main"
)

// baseName is a name an id can carry before the colon (plat:N-0136).
var baseName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// LinkedBase is one entry of knowledge.bases, the list's order its priority.
type LinkedBase struct {
	Name    string
	Backend string
	// Branch is main when the entry names none.
	Branch     string
	Components []string
}

// LinkedBases is the bases the project at (or above) projDir links, in order
// of priority. A list the registry refuses is ErrInvalidSettingValue naming
// the problem, never a silent empty one.
func LinkedBases(projDir string) ([]LinkedBase, error) {
	for _, s := range ResolveSettings(projDir).Settings {
		if s.ID != BasesSetting {
			continue
		}
		for _, p := range s.Invalid {
			if p.Scope == ScopeProject {
				why := strings.TrimPrefix(p.Error, BasesSetting+": "+ErrInvalidSettingValue.Error()+": ")
				return nil, fmt.Errorf("%s in %s: %w: %s", BasesSetting, p.File, ErrInvalidSettingValue, why)
			}
		}
		rows, _ := s.Value.([]map[string]string)
		var bases []LinkedBase
		for _, r := range rows {
			b := LinkedBase{Name: r["name"], Backend: r["backend"], Branch: branchOrMain(r["branch"])}
			for c := range strings.SplitSeq(r["components"], ",") {
				if c = strings.TrimSpace(c); c != "" {
					b.Components = append(b.Components, c)
				}
			}
			bases = append(bases, b)
		}
		return bases, nil
	}
	return nil, nil
}

func branchOrMain(b string) string {
	if b == "" {
		return defaultBase
	}
	return b
}

// RecordRefusal is why a record was refused, for a screen that says it in its
// own words (F-0768): a code and the field to correct. It reads as the error it
// wraps.
type RecordRefusal struct {
	Code, Field string
	err         error
}

func (r *RecordRefusal) Error() string { return r.err.Error() }

func (r *RecordRefusal) Unwrap() error { return r.err }

func refused(code, field string, err error) error { return &RecordRefusal{code, field, err} }

// checkBase is the CheckRecord of knowledge.bases. It never echoes the
// address: it may carry a secret.
func checkBase(r map[string]string) error {
	switch name := r["name"]; {
	// An address written as the name may carry a password: not repeated.
	case strings.Contains(name, "@") || strings.Contains(name, "://"):
		return refused("name_invalid", "name", errors.New("name: it looks like an address, which is not repeated here; want lower-case letters, digits and hyphens, starting with a letter"))
	case !baseName.MatchString(name):
		return refused("name_invalid", "name", fmt.Errorf("name %q: want lower-case letters, digits and hyphens, starting with a letter", name))
	case domain.ReservedBaseName(name):
		return refused("name_reserved", "name", fmt.Errorf("name %q is reserved: cerne already uses it before a colon", name))
	case strings.TrimSpace(r["backend"]) == "":
		return refused("backend_required", "backend", fmt.Errorf("base %s: backend is required", name))
	case gitaddr.CarriesSecret(r["backend"]):
		return refused("backend_secret", "backend", fmt.Errorf("base %s: the address carries a password or token, and .cernerc is committed: give the address without it (git's own credentials are used)", name))
	}
	if _, _, ok := gitaddr.HostPath(r["backend"]); !ok {
		return refused("backend_invalid", "backend", fmt.Errorf("base %s: the address is not a valid URL; it is not repeated here because it may carry a password", r["name"]))
	}
	if b := r["branch"]; b != "" && plumbing.NewBranchReferenceName(b).Validate() != nil {
		return refused("branch_invalid", "branch", fmt.Errorf("base %s: branch %q: want a git branch name", r["name"], b))
	}
	return nil
}

// CheckNewBaseName refuses, when a base is linked, a name that a list already
// written keeps being read with: "origin" says whose ids a promoted note cites
// (F-0791). checkBase runs on reading too, so it is not there.
func CheckNewBaseName(name string) error {
	if name != domain.OriginName {
		return nil
	}
	return refused("name_reserved", "name", fmt.Errorf("name %q is reserved: in a promoted note, origin:N-0006 is an id of the project the note came from", name))
}

// checkBaseList holds what needs the whole list or the project's own backend:
// no base is the project itself, none is linked twice. projectFile is the
// .cernerc the list lives in.
func checkBaseList(projectFile string, rows []map[string]string) error {
	file, err := readTOMLFile(projectFile)
	if err != nil {
		return err
	}
	own, _ := file["backend"].(string)
	git, _ := file["git"].(map[string]any)
	ownBranch, _ := git["backend_branch"].(string)
	dir := filepath.Dir(projectFile)
	seen := map[string]string{}
	for _, r := range rows {
		branch := branchOrMain(r["branch"])
		if own != "" && branch == branchOrMain(ownBranch) && gitaddr.Same(r["backend"], own, dir) {
			return refused("own_backend", "backend", fmt.Errorf("base %s: that is this project's own backend; a project does not link itself", r["name"]))
		}
		id := gitaddr.Normalize(r["backend"], dir) + "\n" + branch
		if other, ok := seen[id]; ok {
			return refused("already_linked", "backend", fmt.Errorf("base %s: that backend and branch are already linked as %s", r["name"], other))
		}
		seen[id] = r["name"]
	}
	return nil
}

// wireKnowledge is [knowledge] as SaveConfig writes it: the list stays one
// inline array, which the line editor can rewrite.
type wireKnowledge struct {
	Bases inlineRecords `toml:"bases"`
}

// MarshalTOML writes the records as their inline literal.
func (r inlineRecords) MarshalTOML() ([]byte, error) { return []byte(r.literal()), nil }

// linkedRows is the decoded [knowledge] bases list as SaveConfig writes it
// back. One the registry refuses is an error: rewriting it would drop what the
// person wrote.
func linkedRows(knowledge any) ([]map[string]string, error) {
	if knowledge == nil {
		return nil, nil
	}
	table, ok := knowledge.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: knowledge is not a table", ErrInvalidSettingValue)
	}
	v, ok := table["bases"]
	if !ok {
		return nil, nil
	}
	return checkRecords(declared(BasesSetting), v)
}
