package project

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/telemetry"
)

// ElsewhereBudget bounds the whole look at the other worktrees (F-0728):
// past it nothing is said. A var so tests do not depend on the clock.
var ElsewhereBudget = 300 * time.Millisecond

// Elsewhere is one other worktree of the repository whose .cernerc stores a
// value of a key different from the one in effect here.
type Elsewhere struct {
	Value  any    `json:"value"`
	Dir    string `json:"dir"`
	Branch string `json:"branch,omitempty"` // "" = detached HEAD
}

// readElsewhere reads one worktree's .cernerc.
var readElsewhere = readTOMLFile

// SettingsElsewhere lists, for each of ids, the other worktrees whose own
// .cernerc stores a value different from the one in effect at projDir, the
// most recently changed file first, and reports whether the repository has
// more than one worktree. The values are information only: ResolveSettings
// never reads them (F-0728). A worktree that cannot be read is skipped; past
// ElsewhereBudget, or without git, it says nothing: never a partial list.
func SettingsElsewhere(projDir string, ids ...string) (map[string][]Elsewhere, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), ElsewhereBudget)
	defer cancel()
	type answer struct {
		diffs  map[string][]Elsewhere
		others bool
	}
	done := make(chan answer, 1) // buffered: a late scan never blocks
	go func() {
		d, o := scanWorktrees(ctx, projDir, ids)
		done <- answer{d, o}
	}()
	select {
	case a := <-done:
		if ctx.Err() == nil {
			return a.diffs, a.others
		}
	case <-ctx.Done():
	}
	return nil, false
}

// scanWorktrees is SettingsElsewhere without the deadline.
func scanWorktrees(ctx context.Context, projDir string, ids []string) (map[string][]Elsewhere, bool) {
	view := ResolveSettings(projDir)
	cfg := view.Files[ScopeProject]
	if cfg == "" {
		return nil, false
	}
	// The project may live in a subfolder: the same path in every worktree.
	proj, err := filepath.EvalSymlinks(filepath.Dir(cfg))
	if err != nil {
		return nil, false
	}
	top, err := filepath.EvalSymlinks(gitRevParse(proj, "--show-toplevel"))
	if err != nil {
		return nil, false
	}
	rel, err := filepath.Rel(top, proj)
	if err != nil {
		return nil, false
	}
	list, err := worktreeList(ctx, proj)
	if err != nil {
		return nil, false
	}
	self, err := os.Stat(cfg)
	if err != nil {
		return nil, false
	}

	own, err := readTOMLFile(cfg)
	if err != nil {
		return nil, false
	}

	type found struct {
		Elsewhere
		id string
		at time.Time
	}
	var all []found
	worktrees := 0
	for _, block := range strings.Split(string(list), "\n\n") {
		var dir, branch string
		skip := false
		for _, line := range strings.Split(block, "\n") {
			key, val, _ := strings.Cut(line, " ")
			switch key {
			case "worktree":
				dir = val
			case "branch":
				branch = strings.TrimPrefix(val, "refs/heads/")
			case "bare", "prunable": // no files to read
				skip = true
			}
		}
		if dir == "" || skip {
			continue
		}
		worktrees++
		dir = filepath.Join(dir, rel)
		path := filepath.Join(dir, configFilename)
		st, err := os.Stat(path)
		if err != nil || os.SameFile(st, self) || !st.Mode().IsRegular() {
			continue
		}
		file, err := readElsewhere(path)
		if err != nil || !reflect.DeepEqual(file["project_id"], own["project_id"]) { // another project
			continue
		}
		for _, s := range view.Settings {
			if !slices.Contains(ids, s.ID) {
				continue
			}
			v, ok := projectValue(s.Setting, file)
			if ok && !sameSettingValue(v, s.Value) {
				all = append(all, found{Elsewhere{Value: withoutSecrets(v), Dir: dir, Branch: branch}, s.ID, st.ModTime()})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b found) int { return b.at.Compare(a.at) })
	diffs := map[string][]Elsewhere{}
	for _, f := range all {
		diffs[f.id] = append(diffs[f.id], f.Elsewhere)
	}
	return diffs, worktrees > 1
}

// projectValue is the value of s a project file stores, under the same checks
// ResolveSettings applies; false when the key is absent or its value unusable.
func projectValue(s Setting, file map[string]any) (any, bool) {
	if checkDeclared(s.ID, ScopeProject) != nil {
		return nil, false
	}
	table, key := splitSettingID(s.ID)
	tbl, _ := file[table].(map[string]any)
	if table == "" {
		tbl = file
	}
	v, ok := tbl[key]
	if !ok && s.TopLevel != "" {
		v, ok = file[s.TopLevel]
	}
	switch {
	case !ok:
		return nil, false
	case s.Type == "records":
		rows, err := checkRecords(s, v)
		return rows, err == nil
	case s.Type == "list":
		items, err := checkList(s, v)
		return items, err == nil
	}
	return v, hasSettingType(s, v)
}

// withoutSecrets drops the user, the query and the fragment of a URL value: a
// key kept there in another folder's file is not repeated here.
func withoutSecrets(v any) any {
	s, _ := v.(string)
	u, err := url.Parse(s)
	switch {
	case err != nil && strings.Contains(s, "://"):
		return "(unreadable URL)"
	case err != nil || u.Host == "":
		return v
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
}

// sameSettingValue compares as JSON: a TOML int64 equals an int default, and
// an empty list equals a nil one.
func sameSettingValue(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	empty := func(j []byte) []byte {
		if bytes.Equal(j, []byte("null")) {
			return []byte("[]")
		}
		return j
	}
	return bytes.Equal(empty(x), empty(y))
}

// DescribeElsewhere says the first 3 of diffs and counts the rest.
func DescribeElsewhere(diffs []Elsewhere) string {
	var parts []string
	for i, d := range diffs {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("and %d more", len(diffs)-i))
			break
		}
		branch := "detached HEAD"
		if d.Branch != "" {
			branch = "branch " + inert(d.Branch)
		}
		parts = append(parts, fmt.Sprintf("%s in %s (%s)", shownValue(d.Value), inert(d.Dir), branch))
	}
	return strings.Join(parts, ", ")
}

// WithElsewhere adds to err, the refusal of a command because bool key id is
// off here, the worktrees that have it on. It wraps err, and returns it as is
// when there is none.
func WithElsewhere(err error, projDir, id string) error {
	diffs, _ := SettingsElsewhere(projDir, id)
	on := slices.DeleteFunc(diffs[id], func(d Elsewhere) bool { return d.Value != true })
	if len(on) == 0 {
		return err
	}
	where := "another worktree"
	if len(on) > 1 {
		where = fmt.Sprintf("%d other worktrees", len(on))
	}
	return fmt.Errorf("%w\nnote: %s is on in %s: %s; that value does not apply here", err, id, where, DescribeElsewhere(on))
}

// inert keeps text read from another folder on its own line and unable to drive
// the terminal: quoted when it holds anything unprintable.
func inert(s string) string {
	if utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) < 0 {
		return s
	}
	return strconv.Quote(s)
}

// maxShownValue bounds, in characters, a value printed from another folder.
const maxShownValue = 80

// shownValue prints a stored value: a string always quoted, so it cannot pass
// for cerne's own words, anything else as JSON.
func shownValue(v any) string {
	out, ok := v.(string)
	if ok {
		out = strconv.Quote(out)
	} else {
		b, _ := json.Marshal(v)
		out = inert(string(b))
	}
	if r := []rune(out); len(r) > maxShownValue {
		out = string(r[:maxShownValue]) + "…"
	}
	return out
}

// worktreeList is `git worktree list --porcelain` of proj's repository.
func worktreeList(ctx context.Context, proj string) ([]byte, error) {
	defer telemetry.Git()()
	return gitCommand(ctx, proj, "worktree", "list", "--porcelain").Output()
}
