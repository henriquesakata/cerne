package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// F-0717 crit. 9: cerne context logs each listed note's context, marked as the
// package's; a note of the search or glossary rings has none; the output is
// the same as before.
func TestContextLogsEachNotesContext(t *testing.T) {
	noSession(t)
	projDir := contextProject(t)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	mustCerne(t, "note", "new", "agência", "--component", "glossary", "--dir", projDir)
	first := mustCerne(t, "context", "F-0001", "--dir", projDir)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range outLines(string(raw)) {
		var d struct {
			Note, Context string
			Pack          bool
		}
		if json.Unmarshal([]byte(l), &d) != nil || !d.Pack {
			t.Fatalf("a package line without its mark: %s", l)
		}
		got[d.Note] = d.Context
	}
	want := map[string]string{"N-0001": "link", "N-0002": "component:gitea", "N-0003": ""}
	for n, c := range want {
		if have, ok := got[n]; !ok || have != c {
			t.Fatalf("%s: context %q (logged %v), want %q:\n%s", n, have, ok, c, raw)
		}
	}
	if again := mustCerne(t, "context", "F-0001", "--dir", projDir); again != first {
		t.Fatalf("the output changed:\n%s\n---\n%s", first, again)
	}
}

// F-0717 crit. 9: the package's lines are no measure of use: the next binding
// point orders and says `used U of E here` as without them.
func TestPackageLinesAreNoUseMeasure(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	seedInformingNotes(t, repoDir, id, 4)
	cache := filepath.Dir(repoDir)
	at := time.Now().Add(-time.Hour)
	for _, s := range []string{"s1", "s2", "s3"} {
		app.RecordContextDeliveries(cache, at, app.DeliveryContext, id, s, []string{"N-0004"}, map[string]string{"N-0004": "link"})
		app.RecordNoteUse(cache, "N-0004", s, at.Add(time.Minute))
	}
	index := func() string {
		var b strings.Builder
		printTaskIndex(&b, projDir, repoDir, id, "", false)
		return b.String()
	}
	before := index()
	t.Setenv("CERNE_SESSION", "sess-pack")
	mustCerne(t, "context", id, "--dir", projDir)
	t.Setenv("CERNE_SESSION", "")
	after := index() // the binding points' own lines add unread deliveries to the pairs they list
	if !strings.Contains(before, "used 3 of 3 here") || !strings.Contains(after, "used 3 of 4 here") {
		t.Fatalf("before:\n%s\nafter:\n%s", before, after)
	}
}

// F-0717 crit. 9: a glossary note the binding point lists by a shared component
// is claimed by the glossary ring in the package; its line still says the
// context the binding point gives.
func TestContextLogsTheBindingContextOfAGlossaryNote(t *testing.T) {
	noSession(t)
	projDir := contextProject(t)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	mustCerne(t, "note", "new", "agência", "--component", "glossary,gitea", "--dir", projDir)
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, "F-0001", "", false)
	if !strings.Contains(b.String(), "[c] N-0003") {
		t.Fatalf("the binding point does not list it by component:\n%s", b.String())
	}
	if out := mustCerne(t, "context", "F-0001", "--dir", projDir); !strings.Contains(out, "[e] N-0003") {
		t.Fatalf("the package does not claim it for the glossary ring:\n%s", out)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range outLines(string(raw)) {
		if strings.Contains(l, `"note":"N-0003"`) && strings.Contains(l, `"pack":true`) {
			if !strings.Contains(l, `"context":"component:`) {
				t.Fatalf("no context: %s", l)
			}
			return
		}
	}
	t.Fatalf("no package line:\n%s", raw)
}
