package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitaddr"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The Linked bases page of Settings (F-0768): what it shows of each base, the
// writes the commands do not have, and the code of each refusal.

// BaseView is a linked base as the page shows it. Address carries no user.
type BaseView struct {
	Name       string          `json:"name"`
	Address    string          `json:"address"`
	Branch     string          `json:"branch"`
	Components []string        `json:"components,omitempty"`
	SyncedAt   *time.Time      `json:"synced_at,omitempty"`
	Counts     map[string]int  `json:"counts,omitempty"`
	State      string          `json:"state,omitempty"`
	Reason     string          `json:"reason,omitempty"`
	FailedAt   *time.Time      `json:"failed_at,omitempty"`
	Available  []BaseComponent `json:"available,omitempty"`
}

// BaseComponent is a component the notes in force of a base carry.
type BaseComponent struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// errBasesChanged: the list to reorder is not the one stored.
var errBasesChanged = errors.New("the linked bases changed since they were shown; load them again")

// accessError is a base that could not be copied; listError a stored list the
// registry refuses. Both read as what they wrap.
type accessError struct{ error }

func (e *accessError) Unwrap() error { return e.error }

type listError struct{ error }

func (e *listError) Unwrap() error { return e.error }

// reworded is an error in other words: it still is what it wraps.
type reworded struct {
	err  error
	text string
}

func (e *reworded) Error() string { return e.text }

func (e *reworded) Unwrap() error { return e.err }

// ViewBases is the bases the project at projDir links, in order of priority. A
// list the registry refuses is an error.
func ViewBases(projDir string) ([]BaseView, error) {
	root := projectRoot(projDir)
	// A file that does not parse leaves the list empty, which is not what it holds.
	for _, p := range project.ResolveSettings(root).Errors {
		if p.Scope == project.ScopeProject {
			return nil, fmt.Errorf("%s: %w", p.File, &reworded{project.ErrConfigParse, p.Error})
		}
	}
	list, err := project.LinkedBases(root)
	if err != nil {
		return nil, err
	}
	views := []BaseView{}
	for _, lb := range list {
		views = append(views, viewBase(openBase(root, lb)))
	}
	return views, nil
}

func viewBase(b Base) BaseView {
	v := BaseView{Name: b.Name, Address: shownAddress(b.Backend), Branch: b.Branch, Components: b.Components,
		State: b.State, Reason: HideAddressUser(b.Reason, b.Backend)}
	if !b.FailedAt.IsZero() {
		v.FailedAt = &b.FailedAt
	}
	if b.RepoDir != "" {
		v.SyncedAt, v.Counts, v.Available = &b.SyncedAt, BaseCounts(b.RepoDir), baseComponents(b.RepoDir)
	}
	return v
}

// shownAddress is u without its password and without its user.
func shownAddress(u string) string { return HideAddressUser(gitaddr.Redact(u), u) }

// HideAddressUser takes the user of the address u out of a text that may repeat it.
func HideAddressUser(text, u string) string {
	authority := u
	if _, rest, ok := strings.Cut(u, "://"); ok {
		authority, _, _ = strings.Cut(rest, "/")
	}
	at := strings.LastIndex(authority, "@")
	if at <= 0 || (authority == u && strings.Contains(u[:at], "/")) {
		return text
	}
	return strings.ReplaceAll(text, authority[:at+1], "")
}

func baseComponents(repoDir string) []BaseComponent {
	count := map[string]int{}
	notes, _ := store.LoadAllNotes(repoDir)
	for _, n := range notes {
		if n.State == domain.NoteActive {
			for _, c := range n.Components {
				count[c]++
			}
		}
	}
	var out []BaseComponent
	for name, n := range count {
		out = append(out, BaseComponent{name, n})
	}
	slices.SortFunc(out, func(a, b BaseComponent) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// BaseCounts is what a copy holds in force, per kind that opens.
func BaseCounts(repoDir string) map[string]int {
	counts := map[string]int{}
	notes, _ := store.LoadAllNotes(repoDir)
	for _, n := range notes {
		if n.State == domain.NoteActive {
			counts["note"]++
		}
	}
	decisions, _ := store.LoadAllDecisions(repoDir)
	for _, d := range decisions {
		if d.State == domain.DecisionActive {
			counts["decision"]++
		}
	}
	runbooks, _ := store.LoadAllRunbooks(repoDir)
	for _, r := range runbooks {
		if r.State == domain.RunbookActive {
			counts["runbook"]++
		}
	}
	refs, _ := store.LoadAllReferences(repoDir)
	for _, r := range refs {
		if r.State == domain.ReferenceCurrent {
			counts["reference"]++
		}
	}
	research, _ := store.LoadReadableResearch(repoDir)
	counts["research"] = len(research)
	return counts
}

// CitingDocs lists the project's documents that name an id of the base, by
// their path in the backend.
func CitingDocs(repoDir, name string) ([]string, error) {
	var citing []string
	err := filepath.WalkDir(filepath.Join(repoDir, "content"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		data, err := os.ReadFile(p)
		if err == nil && domain.CitesBase(name, string(data)) {
			var rel string
			if rel, err = filepath.Rel(repoDir, p); err == nil {
				citing = append(citing, filepath.ToSlash(rel))
			}
		}
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return citing, err
}

// OrderBases stores the bases in the order of names, which must be the stored
// ones: another window may have changed them. A person's act.
func OrderBases(projDir string, names []string) error {
	root := projectRoot(projDir)
	rows, err := baseRows(root)
	if err != nil {
		return err
	}
	ordered := []map[string]string{}
	left := slices.Clone(rows)
	for _, name := range names {
		if i := slices.IndexFunc(left, func(r map[string]string) bool { return r["name"] == name }); i >= 0 {
			ordered = append(ordered, left[i])
			left = slices.Delete(left, i, i+1)
		}
	}
	if len(left) > 0 || len(ordered) != len(names) {
		return errBasesChanged
	}
	return project.SetSettingValue(root, project.BasesSetting, project.ScopeProject, ordered)
}

// SetBaseComponents stores which components of a base are read; none is all of
// them. A person's act.
func SetBaseComponents(projDir, name string, components []string) error {
	root := projectRoot(projDir)
	rows, err := baseRows(root)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(rows, func(r map[string]string) bool { return r["name"] == name })
	if i < 0 {
		return ErrNoSuchBase
	}
	rows[i]["components"] = strings.Join(components, ", ")
	return project.SetSettingValue(root, project.BasesSetting, project.ScopeProject, rows)
}

// RefreshNamedBase is RefreshBase of the linked base of that name.
func RefreshNamedBase(projDir, name string) error {
	list, err := project.LinkedBases(projectRoot(projDir))
	if err != nil {
		return &listError{err}
	}
	for _, lb := range list {
		if lb.Name == name {
			if err := RefreshBase(projDir, lb); err != nil {
				return &accessError{&reworded{err, HideAddressUser(err.Error(), lb.Backend)}}
			}
			return nil
		}
	}
	return ErrNoSuchBase
}

// BaseRefusal is the code of an error of the writes of a base and the field to
// correct; "" for one the screen has no sentence for.
func BaseRefusal(err error) (code, field string) {
	var record *project.RecordRefusal
	var access *accessError
	var list *listError
	switch {
	case errors.As(err, &record):
		return record.Code, record.Field
	case errors.Is(err, ErrNoSuchBase):
		return "no_such_base", ""
	case errors.Is(err, errBasesChanged):
		return "changed", ""
	case errors.As(err, &list):
		return "list_refused", ""
	case errors.Is(err, errBaseBusy):
		return "busy", ""
	case errors.Is(err, errNotABackend):
		return "not_a_backend", "backend"
	case errors.As(err, &access):
		return "access", "backend"
	}
	return "", ""
}
