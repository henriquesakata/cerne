package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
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
		{app.ContextItem{Ring: "b", Why: "edit:internal/hooks/**"}, "cites internal/hooks/**", "path:internal/hooks/**"},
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
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, id, "", false)
	lines := indexNoteLines(b.String())
	if !strings.Contains(lines[0], "N-0004") || !strings.Contains(lines[0], "used 3 of 3 here") ||
		!strings.Contains(lines[1], "N-0005") || !strings.Contains(lines[1], "used 1 of 3 here") ||
		!strings.Contains(lines[2], "N-0001") || strings.Contains(lines[2], "used") {
		t.Fatalf("order:\n%s", b.String())
	}
}
