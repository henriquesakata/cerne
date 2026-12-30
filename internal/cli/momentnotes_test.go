package cli

import (
	"encoding/json"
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

func taskIndexText(projDir, repoDir, id string) string {
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, id, "", false)
	return b.String()
}

// F-0799 crit. 7: a binding point lists no note that waits for its moment, and
// says that no note informs the card only when none is left after the rule.
func TestBindingIndexHoldsTheMomentNotes(t *testing.T) {
	projDir, repoDir, id := momentProject(t, true)
	if out := taskIndexText(projDir, repoDir, id); !strings.Contains(out, "[c] N-0003") || strings.Contains(out, "N-0001") || strings.Contains(out, "N-0002") || strings.Contains(out, "Left out") || strings.Contains(out, "No note informs") {
		t.Errorf("out:\n%s", out)
	}
}

func TestBindingIndexWithOnlyMomentNotes(t *testing.T) { // F-0799 crit. 7
	projDir, repoDir, id := momentProject(t, false)
	out := taskIndexText(projDir, repoDir, id)
	if !strings.HasPrefix(out, "No note informs "+id+" by a link, a cited path or a shared component.\n") || strings.Contains(out, "N-000") {
		t.Errorf("out:\n%s", out)
	}
	if deliveryLines(t, repoDir) != 0 {
		t.Error("a note that waits was logged")
	}
}

// F-0799 crit. 2 and 7: a note that helped a delivered card in that component
// comes by it, in the package and at a binding point; once two later cards call
// it noise there, both leave it out by name, as any other.
func TestTheMomentNoteThatHelpedStillComes(t *testing.T) {
	projDir, repoDir, id := momentProject(t, false)
	now := time.Now().UTC()
	pack := func() string {
		out := mustCerne(t, "context", id, "--dir", projDir)
		return out[strings.Index(out, "## neighbourhood"):]
	}
	answerFrom(t, repoDir, "F-0092", now.Add(-3*time.Hour), "N-0001", "")
	commitBackend(t, repoDir)
	for way, out := range map[string]string{"index": taskIndexText(projDir, repoDir, id), "package": pack()} {
		if !strings.Contains(out, "[c] N-0001") || strings.Contains(out, "N-0002") {
			t.Errorf("%s:\n%s", way, out)
		}
	}
	answerFrom(t, repoDir, "F-0093", now.Add(-2*time.Hour), "", "N-0001")
	answerFrom(t, repoDir, "F-0094", now.Add(-time.Hour), "", "N-0001")
	commitBackend(t, repoDir)
	for way, out := range map[string]string{"index": taskIndexText(projDir, repoDir, id), "package": pack()} {
		if strings.Contains(out, "[c] N-0001") || !strings.Contains(out, "Left out (they did not serve the delivered cards that got them in the same context): N-0001.") {
			t.Errorf("%s, after the noise:\n%s", way, out)
		}
	}
}

// F-0799 crit. 2: a note that waits and comes another way is not logged under
// the component that did not bring it, or its `helped` would pass for a proof
// that the component serves; with --all the component does bring it.
func TestMomentNoteIsNotLoggedUnderTheComponent(t *testing.T) {
	projDir, repoDir, id := momentProject(t, false)
	mustCerne(t, "note", "new", "Feature", "--component", "glossary,x", "--when", "bash:git push", "--dir", projDir)
	logged := func(args ...string) string {
		t.Helper()
		log := filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson")
		_ = os.Remove(log)
		if out := mustCerne(t, append([]string{"context", id, "--dir", projDir}, args...)...); !strings.Contains(out, "[e] N-0003") {
			t.Fatalf("the glossary does not bring it:\n%s", out)
		}
		raw, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range outLines(string(raw)) {
			if strings.Contains(l, `"note":"N-0003"`) {
				return l
			}
		}
		t.Fatalf("not logged:\n%s", raw)
		return ""
	}
	if l := logged(); strings.Contains(l, "component:") {
		t.Errorf("logged under the component: %s", l)
	}
	if l := logged("--all"); !strings.Contains(l, `"context":"component:x"`) {
		t.Errorf("--all: %s", l)
	}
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
