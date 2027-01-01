package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// noSession keeps the developer's own session id out of a binding-point test.
func noSession(t *testing.T) {
	t.Helper()
	t.Setenv("CERNE_SESSION", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
}

func indexNoteLines(out string) []string {
	var got []string
	for _, l := range outLines(out) {
		if strings.HasPrefix(l, "  [") || strings.HasPrefix(l, "  and ") {
			got = append(got, l)
		}
	}
	return got
}

// F-0700 crit. 1, 2: the binding point lists at most notes.suggest_max notes
// (default 3), closes with the count of the rest, and each line says why.
func TestBindingPointCutsAtSuggestMaxAndSaysWhy(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	seedInformingNotes(t, repoDir, id, 5)
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, id, "", true)
	lines := indexNoteLines(b.String())
	if len(lines) != 4 || !strings.HasSuffix(lines[3], "and 2 more: cerne context "+id) {
		t.Fatalf("default cut:\n%s", b.String())
	}
	for _, l := range lines[:3] {
		if !strings.HasSuffix(l, " (linked to "+id+")") {
			t.Errorf("no reason in %q", l)
		}
	}
	if err := project.SetSetting(projDir, "notes.suggest_max", project.ScopeProject, "2"); err != nil {
		t.Fatal(err)
	}
	b.Reset()
	printTaskIndex(&b, projDir, repoDir, id, "", false)
	if lines := indexNoteLines(b.String()); len(lines) != 3 || !strings.Contains(lines[2], "and 3 more") {
		t.Fatalf("key at 2:\n%s", b.String())
	}
}

// F-0700 crit. 2: the reason of a ring (b) or (c) item names the file or the component.
func TestIndexReasonInWords(t *testing.T) {
	for _, c := range []struct {
		it          app.ContextItem
		reason, ctx string
	}{
		{app.ContextItem{Ring: "a"}, "linked to F-1", "link"},
		{app.ContextItem{Ring: "b", Why: "edit:internal/hooks/**"}, "fires on edits to internal/hooks/**", "path:internal/hooks/**"},
		{app.ContextItem{Ring: "b", Why: "internal/cli/contextcmd.go"}, "cites internal/cli/contextcmd.go", "path:internal/cli/contextcmd.go"},
		{app.ContextItem{Ring: "c", Why: "hooks"}, "shares component hooks", "component:hooks"},
	} {
		if r, ctx := indexReason(c.it, "F-1"); r != c.reason || ctx != c.ctx {
			t.Errorf("%+v: got %q, %q; want %q, %q", c.it, r, ctx, c.reason, c.ctx)
		}
	}
}

// F-0700 crit. 3: the delivery lines of the binding point carry the context.
func TestBindingPointRecordsContext(t *testing.T) {
	projDir := contextProject(t)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	t.Setenv("CERNE_SESSION", "sess-ctx")
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, "F-0001", "", true)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"context":"link"`) || !strings.Contains(string(raw), `"context":"component:gitea"`) {
		t.Fatalf("log:\n%s", raw)
	}
	if !strings.Contains(b.String(), "(shares component gitea)") {
		t.Fatalf("index:\n%s", b.String())
	}
}

// F-0700 crit. 4: the measured use of the note × context pair orders the list;
// the line says how many times it was used and delivered.
func TestBindingPointOrdersByMeasuredUse(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	seedInformingNotes(t, repoDir, id, 5)
	cache := filepath.Dir(repoDir)
	at := time.Now().Add(-time.Hour)
	for i, s := range []string{"s1", "s2", "s3"} {
		app.RecordContextDeliveries(cache, at, app.DeliveryContext, id, s, []string{"N-0004", "N-0005"}, map[string]string{"N-0004": "link", "N-0005": "link"})
		if i < 3 {
			app.RecordNoteUse(cache, "N-0004", s, at.Add(time.Minute))
		}
		if i == 0 {
			app.RecordNoteUse(cache, "N-0005", s, at.Add(time.Minute))
		}
	}
	// One delivery is no measure yet: the line says nothing of use below the floor.
	app.RecordContextDeliveries(cache, at, app.DeliveryContext, id, "s0", []string{"N-0001"}, map[string]string{"N-0001": "link"})
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, id, "", false)
	lines := indexNoteLines(b.String())
	if !strings.Contains(lines[0], "N-0004") || !strings.Contains(lines[0], "used 3 of 3 here") ||
		!strings.Contains(lines[1], "N-0005") || !strings.Contains(lines[1], "used 1 of 3 here") ||
		!strings.Contains(lines[2], "N-0001") || strings.Contains(lines[2], "used") {
		t.Fatalf("order:\n%s", b.String())
	}
}

func deliveryLines(t *testing.T, repoDir string) int {
	t.Helper()
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	return strings.Count(string(raw), "\n")
}

// F-0700 crit. 5: a command binding point repeated in the session for the same
// task names the notes already shown and records no delivery; another task
// has its own list; a subagent start always lists; a compaction brings the
// list back.
func TestBindingPointDoesNotRepeatInTheSession(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	seedInformingNotes(t, repoDir, id, 3)
	other := newFeature(t, projDir, "Feature B", 2)
	now := time.Now().UTC()
	if err := store.SaveNote(repoDir, store.Note{ID: "N-0099", Title: "Other rule", State: domain.NoteActive, Informs: []string{other}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	t.Setenv("CERNE_SESSION", "sess-rep")
	run := func(task string, command bool) string {
		var b strings.Builder
		printTaskIndex(&b, projDir, repoDir, task, "", command)
		return b.String()
	}
	first := run(id, true)
	if len(indexNoteLines(first)) != 3 {
		t.Fatalf("first:\n%s", first)
	}
	n := deliveryLines(t, repoDir)
	again := run(id, true)
	if len(indexNoteLines(again)) != 0 || !strings.Contains(again, "N-0001, N-0002, N-0003") || !strings.Contains(again, "cerne context "+id) || deliveryLines(t, repoDir) != n {
		t.Fatalf("repeat (%d lines before):\n%s", n, again)
	}
	if o := run(other, true); !strings.Contains(o, "N-0099") {
		t.Fatalf("another task:\n%s", o)
	}
	if sub := run(id, false); len(indexNoteLines(sub)) != 3 {
		t.Fatalf("subagent start:\n%s", sub)
	}
	// B-0199: by what each tool runs when it compacts, as installed.
	t.Run("after compaction", func(t *testing.T) {
		bin := builtCerne(t)
		blockSessionRefresh(t, projDir)
		for _, tool := range []string{"claude", "codex", "cursor", "copilot"} {
			installFor(t, projDir, tool)
			(&compactionEnv{bin: bin, projDir: projDir, tool: tool, sess: "sess-rep"}).compact(t, "")
			if after := run(id, true); len(indexNoteLines(after)) != 3 {
				t.Errorf("%s:\n%s", tool, after)
			}
		}
	})
}

// F-0721 crit. 5: the binding point logs the ids its limit cut, in order, and
// adds no delivery line for them.
func TestBindingPointLogsTheCutNotes(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	t.Setenv("CERNE_SESSION", "sess-cut")
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, id, "", true) // no note informs it yet
	seedInformingNotes(t, repoDir, id, 5)
	printTaskIndex(&b, projDir, repoDir, id, "", true)
	cache := filepath.Dir(repoDir)
	raw, err := os.ReadFile(filepath.Join(cache, "notecut.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"card":"`+id+`","session":"sess-cut","shown":3,"cut":["N-0004","N-0005"]`) {
		t.Fatalf("cut log: %s", raw)
	}
	if !strings.Contains(string(raw), `"card":"`+id+`","session":"sess-cut","shown":0,"cut":[]`) {
		t.Fatalf("a binding point with nothing to show left no line: %s", raw)
	}
	dl, err := os.ReadFile(filepath.Join(cache, "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(dl), "\n"); n != 3 {
		t.Fatalf("delivery lines = %d:\n%s", n, dl)
	}
}
