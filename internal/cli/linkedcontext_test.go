package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// linkedCards is the reader linking plat, with a rule of auth there, and the
// cards F-0001 (in development) and F-0002 of that component.
func linkedCards(t *testing.T) (reader, plat linkedProj) {
	t.Helper()
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	t.Setenv("CERNE_ACTOR", "")
	reader, plat = linkedFixture(t)
	now := time.Now().UTC()
	plat.save(t, func() error {
		return store.SaveNote(plat.repo, store.Note{ID: "N-9001", Title: "Mask the taxpayer number", State: domain.NoteActive, Components: []string{"auth"}, CreatedAt: now})
	}, writeIn(plat.repo, "content/notes/N-9001.md", "# Mask the taxpayer number\n\nAlways.\n"))
	reader.ok(t, "backend", "link", "plat", plat.origin) // a person's act
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	t.Setenv("CLAUDECODE", "1")
	var writes []func() error
	for id, st := range map[string]domain.FeatureState{"F-0001": domain.StateInDevelopment, "F-0002": domain.StateApproved} {
		writes = append(writes, func() error {
			return store.SaveFeature(reader.repo, store.Feature{ID: id, Title: "Card " + id, State: st, Components: []string{"auth"}, CreatedAt: now, UpdatedAt: now})
		}, writeIn(reader.repo, "content/features/"+id+"/spec.md", realDoc(id, "Mask the taxpayer number.")),
			writeIn(reader.repo, "content/features/"+id+"/result.md", realDoc(id, "Result.")))
	}
	reader.save(t, writes...)
	cache := filepath.Dir(reader.repo)
	if err := cost.AppendBind(cache, cost.Bind{Session: "s1", Entity: "F-0001", Harness: cost.HarnessClaudeCode, TS: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	app.RecordNoteUse(cache, "N-0001", "s0", now.Add(-time.Hour)) // the use measure starts
	return reader, plat
}

// F-0765 crit. 1, 6, 7, 8: cerne context delivers a base's line under its own
// id; the end of the card asks about it, the answer is taken and stays in this
// project's backend, the line leaves the component's next package, and reading
// it brings it back. Nothing is written to the base.
func TestContextLinkedFeedbackLoop(t *testing.T) {
	reader, plat := linkedCards(t)
	baseHead := plat.head(t)

	out := reader.ok(t, "context", "F-0001")
	if !strings.Contains(out, "\nplat:N-9001  Mask the taxpayer number  · component auth, text: mask, taxpayer, number\n") {
		t.Fatalf("context:\n%s", out)
	}
	if log := deliveryLog(t, reader.repo); !strings.Contains(log, `"note":"plat:N-9001","channel":"context","target":"F-0001","session":"s1","context":"component:auth","pack":true`) {
		t.Fatalf("delivery:\n%s", log)
	}
	out = reader.ok(t, "feature", "complete", "F-0001")
	if !strings.Contains(out, "  plat:N-9001  Mask the taxpayer number  (shown 1 time, not read)\n") {
		t.Fatalf("the question lacks the base's note:\n%s", out)
	}
	for _, args := range [][]string{
		{"note", "feedback", "plat:F-0001", "--noise", "N-0001"}, // the card is no note list
		{"note", "show", "plat:N-9001"},
	} {
		if _, _, err := reader.run(t, args...); err == nil {
			t.Errorf("%v was not refused", args)
		}
	}
	if out = reader.ok(t, "note", "feedback", "F-0001", "--noise", "plat:n-9001", "--wait"); !strings.Contains(out, "0 helped, 1 noise") {
		t.Fatalf("feedback:\n%s", out)
	}
	events, err := store.ReadEvents(reader.repo)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		found = found || ev.Payload["noise"] == "plat:N-9001"
	}
	if !found {
		t.Errorf("the answer is not in the reader's events")
	}
	if plat.head(t) != baseHead {
		t.Errorf("the base was written to")
	}

	out = reader.ok(t, "context", "F-0002")
	if !strings.Contains(out, "\nLeft out by earlier answers and reads: plat:N-9001. All of them: cerne context F-0002 --all\n") || strings.Contains(out, "plat:N-9001  Mask") {
		t.Fatalf("still delivered:\n%s", out)
	}
	if out = reader.ok(t, "context", "F-0002", "--all"); !strings.Contains(out, "\nplat:N-9001  Mask") {
		t.Errorf("--all lacks it:\n%s", out)
	}
	reader.ok(t, "show", "plat:N-9001")
	if out = reader.ok(t, "context", "F-0002"); !strings.Contains(out, "\nplat:N-9001  Mask") {
		t.Errorf("read since the answer, still left out:\n%s", out)
	}
	// F-0765 crit. 8: the project's own note of the same number is another one.
	if out = reader.ok(t, "note", "show", "N-0001"); strings.Contains(out, "feedback on ") {
		t.Errorf("the answer reached the project's note:\n%s", out)
	}
}

// F-0765 crit. 10: --json carries the same lines, the base named, and leaves
// the project's items as they are.
func TestContextLinkedJSON(t *testing.T) {
	reader, _ := linkedCards(t)
	var p struct {
		Items  []map[string]any `json:"items"`
		Linked []app.LinkedItem `json:"linked"`
	}
	if err := json.Unmarshal([]byte(reader.ok(t, "context", "F-0002", "--json")), &p); err != nil {
		t.Fatal(err)
	}
	want := app.LinkedItem{ID: "plat:N-9001", Base: "plat", Kind: "note", Title: "Mask the taxpayer number", State: "active", Why: "component auth, text: mask, taxpayer, number"}
	if len(p.Linked) != 1 || p.Linked[0] != want {
		t.Errorf("linked = %+v", p.Linked)
	}
	for _, it := range p.Items {
		if _, has := it["base"]; has {
			t.Errorf("a project item gained a field: %v", it)
		}
	}
}

// F-0765 crit. 6: the question titles a base's note from its copy, drops one
// the copy no longer holds in force, and keeps the id of a base it cannot
// read; the project's own come first.
func TestCompleteNotesOfLinkedBases(t *testing.T) {
	reader, plat := linkedCards(t)
	now := time.Now().UTC()
	plat.save(t, func() error {
		return store.SaveNote(plat.repo, store.Note{ID: "N-9002", Title: "Old rule", State: domain.NoteSuperseded, CreatedAt: now})
	}, writeIn(plat.repo, "content/notes/N-9002.md", "# Old rule\n"))
	if err := app.RefreshBase(reader.dir, openedBase(t, reader.dir).LinkedBase); err != nil {
		t.Fatal(err)
	}
	// A base listed with no copy, written by hand: link refuses what it cannot read.
	cernerc := strings.Replace(reader.cernerc(t), "bases = [", `bases = [{name = "nocopy", backend = "`+filepath.ToSlash(plat.origin)+`.nothing"}, `, 1)
	if err := os.WriteFile(filepath.Join(reader.dir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	shown := []app.ShownNote{{ID: "nocopy:N-9001", Shown: 1}, {ID: "plat:N-9001", Shown: 1}, {ID: "plat:N-9002", Shown: 1}, {ID: "gone:N-9001", Shown: 1}, {ID: "N-0001", Shown: 1, Active: true}, {ID: "N-0002", Shown: 1}}
	local, linked := splitShown(reader.dir, shown)
	if len(local) != 1 || local[0].ID != "N-0001" {
		t.Errorf("local = %+v", local)
	}
	const unread = "(its base cannot be read on this machine)"
	if len(linked) != 3 || linked[0].ID != "nocopy:N-9001" || linked[0].Title != unread || linked[1].Title != "Mask the taxpayer number" || linked[2].ID != "gone:N-9001" || linked[2].Title != unread {
		t.Errorf("linked = %+v", linked)
	}
}

func openedBase(t *testing.T, dir string) app.Base {
	t.Helper()
	bases, _ := app.OpenBases(dir)
	if len(bases) != 1 {
		t.Fatalf("bases = %+v", bases)
	}
	return bases[0]
}

// F-0765 crit. 10: the context tool gives the same lines, and says in its
// description that they come apart.
func TestMCP_ContextLinked(t *testing.T) {
	reader, _ := linkedCards(t)
	cs, _, stop := startMCP(t, reader.dir)
	defer func() { _ = stop() }()
	text := callTool(t, cs, "context", map[string]any{"id": "F-0002"})
	for _, want := range []string{`"linked": [`, `"id": "plat:N-9001"`, `"base": "plat"`, `"why": "component auth, text: mask, taxpayer, number"`} {
		if !strings.Contains(text, want) {
			t.Errorf("context tool lacks %s:\n%s", want, text)
		}
	}
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "context" && !strings.Contains(tool.Description, "linked") {
			t.Errorf("description = %q", tool.Description)
		}
	}
}

// F-0765 crit. 5: a base whose index does not answer is said not to be
// consulted, and the command has the index rebuilt.
func TestContextLinkedBrokenIndex(t *testing.T) {
	reader, _ := linkedCards(t)
	b := openedBase(t, reader.dir)
	if err := os.WriteFile(b.IndexPath, []byte("not a database, at all, and long enough to be read as one"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := reader.ok(t, "context", "F-0002")
	if !strings.Contains(out, "base plat was not consulted: its copy could not be searched: ") || !strings.Contains(out, "; 'cerne pull' rebuilds it\n") || !openedBase(t, reader.dir).IndexFailed() {
		t.Errorf("context:\n%s", out)
	}
}

// F-0765 crit. 9: the list says, of a base with no components, that all its
// notes compete for the lines; of one with them, nothing.
func TestBackendListSaysAllNotesCompete(t *testing.T) {
	reader, _ := linkedCards(t)
	const line = "  all its 2 active note(s) compete for its line in 'cerne context': 'components' in knowledge.bases narrows it\n"
	if out := reader.ok(t, "backend", "list"); !strings.Contains(out, line) {
		t.Errorf("list:\n%s", out)
	}
	cernerc := strings.Replace(reader.cernerc(t), `name = "plat", `, `name = "plat", components = "auth", `, 1)
	if err := os.WriteFile(filepath.Join(reader.dir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := reader.ok(t, "backend", "list"); strings.Contains(out, "compete") || !strings.Contains(out, "components: auth") {
		t.Errorf("with a list:\n%s", out)
	}
}
