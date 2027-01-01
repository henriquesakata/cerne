package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// answerFrom has a delivered card, outside any epic, answer at a time about the
// notes it got by the component x.
func answerFrom(t *testing.T, repoDir, card string, at time.Time, helped, noise string) {
	t.Helper()
	if err := store.SaveFeature(repoDir, store.Feature{ID: card, Title: "Elsewhere " + card, State: domain.StateDone, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	contexts := map[string][]string{}
	for _, id := range strings.Split(helped+","+noise, ",") {
		contexts[id] = []string{"component:x"}
	}
	raw, _ := json.Marshal(contexts)
	ev := domain.NewEvent(card, "feature.note_feedback", map[string]string{"helped": helped, "noise": noise, "contexts": string(raw)}, "agent")
	ev.At = at
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
}

// momentProject is a card on component x with three notes on it: N-0001 of a
// file, N-0002 of a command, N-0003 with no condition when plain is set.
func momentProject(t *testing.T, plain bool) (projDir, repoDir, id string) {
	t.Helper()
	noSession(t)
	projDir, _, repoDir = setupProject(t)
	id = newFeature(t, projDir, "Feature A", 1)
	n := 2
	if plain {
		n = 3
	}
	sharedComponent(t, repoDir, id, n)
	for nid, when := range map[string][]string{"N-0001": {"edit:ui/**"}, "N-0002": {"bash:git tag"}} {
		note, err := store.LoadNote(repoDir, nid)
		if err != nil {
			t.Fatal(err)
		}
		note.When = when
		if err := store.SaveNote(repoDir, note); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	return projDir, repoDir, id
}

// F-0799 crit. 5 and 6: the JSON counts the notes that wait under each command,
// and --all lists them.
func TestContextJSONCountsTheMomentNotes(t *testing.T) {
	projDir, _, id := momentProject(t, false)
	read := func(args ...string) (out struct {
		Items    []struct{ ID, Ring string }
		OnDemand []struct {
			What, Command string
			Count         int
		} `json:"on_demand"`
		LeftOut []struct{ ID string } `json:"left_out"`
	}) {
		t.Helper()
		raw := mustCerne(t, append([]string{"context", id, "--json", "--dir", projDir}, args...)...)
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("%v\n%s", err, raw)
		}
		return out
	}
	p := read()
	counts := map[string]int{}
	for _, o := range p.OnDemand {
		counts[o.Command] = o.Count
	}
	if len(p.Items) != 0 || len(p.LeftOut) != 0 || counts["cerne note list --when edit --component x"] != 1 || counts["cerne note list --when bash --component x"] != 1 {
		t.Errorf("package: %+v", p)
	}
	if p = read("--all"); len(p.Items) != 2 || p.Items[0].Ring != "c" {
		t.Errorf("--all: %+v", p)
	}
}

// sharedComponent saves n active notes on component x, puts card id on it and
// has the delivered card F-0091, outside any epic, answer noise for them there
// (F-0717).
func sharedComponent(t *testing.T, repoDir, id string, n int, noise ...string) {
	t.Helper()
	now := time.Now().UTC()
	for i := 1; i <= n; i++ {
		nid := fmt.Sprintf("N-%04d", i)
		if err := store.SaveNote(repoDir, store.Note{ID: nid, Title: fmt.Sprintf("Rule %d", i), State: domain.NoteActive,
			Components: []string{"x"}, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	f.Components = []string{"x"}
	for _, x := range []store.Feature{f, {ID: "F-0091", Title: "Elsewhere", State: domain.StateDone, CreatedAt: now, UpdatedAt: now}} {
		if err := store.SaveFeature(repoDir, x); err != nil {
			t.Fatal(err)
		}
	}
	contexts := map[string][]string{}
	for _, nid := range noise {
		contexts[nid] = []string{"component:x"}
	}
	raw, _ := json.Marshal(contexts)
	ev := domain.NewEvent("F-0091", "feature.note_feedback", map[string]string{"noise": strings.Join(noise, ","), "contexts": string(raw)}, "agent")
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
}

// F-0819 crit. 9: a note the card's text brought is not logged under the
// component the start list knows it by.
func TestNoteTheTextBroughtIsNotLoggedUnderTheComponent(t *testing.T) {
	projDir, repoDir, id := momentProject(t, false)
	mustCerne(t, "note", "new", "Feature", "--component", "x", "--when", "bash:git push", "--dir", projDir)
	if out := mustCerne(t, "context", id, "--dir", projDir); !strings.Contains(out, "[d] N-0003") {
		t.Fatalf("the text does not bring it:\n%s", out)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	logged := 0
	for _, l := range outLines(string(raw)) {
		if strings.Contains(l, `"note":"N-0003"`) {
			logged++
			if strings.Contains(l, "component:") {
				t.Errorf("logged under the component: %s", l)
			}
		}
	}
	if logged == 0 {
		t.Errorf("not logged:\n%s", raw)
	}
}
