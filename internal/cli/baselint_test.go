package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// citedBase publishes rules in plat (one holds, one superseded, one retired)
// and an active note of reader that cites them.
func citedBase(t *testing.T, spec string) (reader, plat linkedProj) {
	t.Helper()
	reader, plat = linkedFixture(t)
	note := func(id, title string, state domain.NoteState, by string) func() error {
		return func() error {
			return store.SaveNote(plat.repo, store.Note{ID: id, Title: title, State: state, SupersededBy: by, CreatedAt: time.Now()})
		}
	}
	plat.save(t, note("N-9001", "holds", domain.NoteActive, ""),
		note("N-9002", "first try", domain.NoteSuperseded, "N-9001"),
		func() error {
			return store.SaveDecision(plat.repo, store.Decision{ID: "D-9003", Title: "gone", State: domain.DecisionRetired, CreatedAt: time.Now(), UpdatedAt: time.Now()})
		})
	reader.save(t, func() error {
		return store.SaveNote(reader.repo, store.Note{ID: "N-0001", Title: "reader rule", State: domain.NoteActive, Facets: []string{"code"}, CreatedAt: time.Now()})
	}, writeIn(reader.repo, "content/notes/N-0001.md", spec))
	return reader, plat
}

// F-0766 crit. 3, 4: lint says what stopped holding and what it cannot find,
// and passes.
func TestLintWarnsOnCitedBaseRules(t *testing.T) {
	reader, plat := citedBase(t, "plat:N-9001, plat:N-9002, plat:D-9003, plat:N-9999, other:N-9001\n")
	reader.ok(t, "backend", "link", "plat", plat.origin)
	out := reader.ok(t, "lint")
	for _, want := range []string{
		`cites plat:N-9002 ("first try"), which is superseded in base plat — use plat:N-9001 ("holds")`,
		`cites plat:D-9003 ("gone"), which is retired in base plat — nothing in force replaces it`,
		"cites plat:N-9999: the id does not exist in base plat (copy from ",
		"cites other:N-9001: base other is not linked to this project",
		"BASE-REF-NOT-IN-FORCE (2) (warning)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lint misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "cites plat:N-9001") {
		t.Errorf("a rule in force is flagged:\n%s", out)
	}
	reader.ok(t, "pull")
	reader.ok(t, "lint", "--staged")
}

// F-0766 crit. 5: without a copy nothing is said of the base's ids.
func TestLintBaseWithoutCopy(t *testing.T) {
	reader, _ := citedBase(t, "far:N-9001, far:N-9999\n")
	// Written without a copy: 'backend link' would make one.
	rows := []map[string]string{{"name": "far", "backend": filepath.ToSlash(t.TempDir()) + "/none.git", "branch": "main"}}
	if err := project.SetSettingValue(reader.dir, project.BasesSetting, project.ScopeProject, rows); err != nil {
		t.Fatal(err)
	}
	out := reader.ok(t, "lint")
	if !strings.Contains(out, "base far was not checked: ") || strings.Contains(out, "far:N-9") {
		t.Errorf("lint:\n%s", out)
	}
	if n := strings.Count(out, "base far was not checked"); n != 1 {
		t.Errorf("%d lines for the base:\n%s", n, out)
	}
}

// F-0766 crit. 6
func TestUnlinkListsTheCitingDocuments(t *testing.T) {
	reader, plat := citedBase(t, "plat:N-9001\n")
	reader.ok(t, "backend", "link", "plat", plat.origin)
	reader.save(t, writeIn(reader.repo, "content/notes/N-0002.md", "see [[plat:N-9002]]\n"),
		writeIn(reader.repo, "content/notes/N-0003.md", "see N-9001\n"))
	out := reader.ok(t, "backend", "unlink", "plat")
	want := "  content/notes/N-0001.md\n  content/notes/N-0002.md\n"
	if !strings.Contains(out, "2 document(s)") || !strings.Contains(out, want) || strings.Contains(out, "N-0003.md") {
		t.Errorf("unlink:\n%s", out)
	}
}
