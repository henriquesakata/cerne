package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0766 crit. 3: the successor the message names is the end of the chain,
// when that end is in force.
func TestBaseRefSuccessorChain(t *testing.T) {
	old := func(by string) baseDoc { return baseDoc{title: "first", state: "superseded", supersededBy: by} }
	const nothing = `cites plat:N-0001 ("first"), which is superseded in base plat — nothing in force replaces it`
	for name, c := range map[string]struct {
		docs map[string]baseDoc
		want string
	}{
		"two hops to one in force": {
			map[string]baseDoc{"N-0001": old("N-0002"), "N-0002": old("N-0003"), "N-0003": {title: "third", state: "active", inForce: true}},
			`cites plat:N-0001 ("first"), which is superseded in base plat — use plat:N-0003 ("third")`,
		},
		"a loop":                 {map[string]baseDoc{"N-0001": old("N-0002"), "N-0002": old("N-0001")}, nothing},
		"a loop past the start":  {map[string]baseDoc{"N-0001": old("N-0002"), "N-0002": old("N-0003"), "N-0003": old("N-0002")}, nothing},
		"a successor not copied": {map[string]baseDoc{"N-0001": old("N-0002"), "N-0002": old("N-0009")}, nothing},
		"an end retired alone":   {map[string]baseDoc{"N-0001": old("N-0002"), "N-0002": {title: "gone", state: "retired"}}, nothing},
	} {
		t.Run(name, func(t *testing.T) {
			repo, now := t.TempDir(), time.Now().UTC()
			if err := store.SaveFeature(repo, store.Feature{ID: "F-0001", Title: "Card", State: domain.StateCandidate, CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			spec := filepath.Join(repo, "content", "features", "F-0001", "spec.md")
			if err := os.MkdirAll(filepath.Dir(spec), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(spec, []byte("follow plat:N-0001\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			r := baseReader{opened: true, bases: []Base{{LinkedBase: project.LinkedBase{Name: "plat"}, RepoDir: "copy"}}, docs: map[string]map[string]baseDoc{"plat": c.docs}, failed: map[string]string{}}
			findings, err := lint.RunBases(repo, 0, 0, 0, r.look, nil)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range findings {
				if f.Rule == lint.RuleBaseRefNotInForce {
					got = append(got, f.Detail)
				}
			}
			if len(got) != 1 || got[0] != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
