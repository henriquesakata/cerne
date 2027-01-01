package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// rework changes notes of the sample and rebuilds the index the hooks read.
func (s tableSample) rework(t *testing.T, change func(*store.Note), ids ...string) {
	t.Helper()
	for _, id := range ids {
		n, err := store.LoadNote(s.repoDir, id)
		if err != nil {
			t.Fatal(err)
		}
		change(&n)
		if err := store.SaveNote(s.repoDir, n); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, s.repoDir)
	if err := index.Rebuild(s.repoDir, filepath.Join(s.cache, "index.db"), time.Time{}); err != nil {
		t.Fatal(err)
	}
}

// wantAt asserts, for each point, the notes that arrive and the ones that stay.
func wantAt(t *testing.T, got map[string][]string, point string, arrive, stay []string) {
	t.Helper()
	for _, n := range arrive {
		if !slices.Contains(got[point], "N-00"+n) {
			t.Errorf("%s: N-00%s should arrive: %v", point, n, got[point])
		}
	}
	for _, n := range stay {
		if slices.Contains(got[point], "N-00"+n) {
			t.Errorf("%s: N-00%s should stay: %v", point, n, got[point])
		}
	}
}

// F-0819 crit. 1: each row of the table at each point it can match, with the
// case that matches and the one that escapes it by little. Row 1 is proved at
// the five points and the block by TestCoveredNoteIsNotPushed.
// F-0819 crit. 3, 4
func TestEveryPointDecidesByTheTable(t *testing.T) {
	got := newTableSample(t).points(t)
	for _, point := range []string{"package", "list"} {
		// rows 2, 3, 7 and 9; then 4, 5 and 8.
		wantAt(t, got, point, []string{"23", "22", "12", "10", "16"}, []string{"20", "21", "11", "13", "14", "19"})
	}
	wantAt(t, got, "package", []string{"24", "15", "25"}, nil) // a term; a moment note by its text
	wantAt(t, got, "list", nil, []string{"15"})                // by the component, before its moment
	// rows 4 and 6: a rule and a helped note are never held at their file or command.
	wantAt(t, got, "edit", []string{"31", "32", "33"}, []string{"30", "34"})
	wantAt(t, got, "command", []string{"41", "42"}, []string{"40", "43"})
	// rows 7 and 8 at the prompt.
	wantAt(t, got, "prompt0", []string{"50", "52"}, []string{"51"})
	wantAt(t, got, "session", []string{"22"}, []string{"23", "10"})
}

// F-0819 crit. 1: rows 2, 3 and 4 at the hooks and the prompt reminder.
func TestLinkedAlwaysAndAboutAtTheHooks(t *testing.T) {
	s := newTableSample(t)
	s.rework(t, func(n *store.Note) { n.Informs = []string{"F-0001"} }, "N-0030", "N-0040", "N-0051")
	got := s.points(t)
	wantAt(t, got, "edit", []string{"30", "31"}, []string{"34"})
	wantAt(t, got, "command", []string{"40", "41"}, []string{"43"})
	wantAt(t, got, "prompt0", []string{"51"}, nil)
	s.rework(t, func(n *store.Note) { n.Informs, n.When = nil, append(n.When, domain.TriggerAlways) }, "N-0030", "N-0040", "N-0051")
	got = s.points(t)
	wantAt(t, got, "edit", []string{"30"}, nil)
	wantAt(t, got, "command", []string{"40"}, nil)
	wantAt(t, got, "prompt0", []string{"51"}, nil)
	s.rework(t, func(n *store.Note) { n.When = []string{"about:xylophone"} }, "N-0050")
	wantAt(t, s.points(t), "prompt0", nil, []string{"50"})
}

// F-0819 crit. 1, F-0816 crit. 5: row 2 comes before row 4, so a note the card
// links arrives at the hooks and the prompt whatever its about: says.
func TestLinkedNoteOffItsSubjectAtTheHooks(t *testing.T) {
	s := newTableSample(t)
	ids := []string{"N-0031", "N-0041", "N-0050"}
	s.rework(t, func(n *store.Note) { n.When = append(n.When, "about:xylophone") }, ids...)
	got := s.points(t)
	wantAt(t, got, "edit", nil, []string{"31"})
	wantAt(t, got, "command", nil, []string{"41"})
	wantAt(t, got, "prompt0", nil, []string{"50"})
	s.rework(t, func(n *store.Note) { n.Informs = []string{"F-0001"} }, ids...)
	got = s.points(t)
	wantAt(t, got, "edit", []string{"31"}, nil)
	wantAt(t, got, "command", []string{"41"}, nil)
	wantAt(t, got, "prompt0", []string{"50"}, nil)
}

// F-0819 crit. 2: the local log of use changes nothing the table decides.
func TestTheLocalLogDecidesNothing(t *testing.T) {
	s := newTableSample(t)
	sets := func() map[string]string {
		out := map[string]string{}
		for point, ids := range s.points(t) {
			out[point] = strings.Join(slices.Sorted(slices.Values(ids)), " ")
		}
		return out
	}
	with := sets()
	if err := os.Remove(filepath.Join(s.cache, "notedelivery.ndjson")); err != nil {
		t.Fatal(err)
	}
	for point, ids := range sets() {
		if ids != with[point] {
			t.Errorf("%s: %s, and with no log %s", point, with[point], ids)
		}
	}
}

// packOf is what context --json says of the sample's card.
func (s tableSample) packOf(t *testing.T, args ...string) (out struct {
	Items   []struct{ ID, Ring string }
	LeftOut []struct{ ID, Title, Why string } `json:"left_out"`
}) {
	t.Helper()
	raw := mustCerne(t, append([]string{"context", "F-0001", "--json", "--dir", s.projDir}, args...)...)
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	return out
}

// F-0819 crit. 3: --all leaves out only what is for its subject and would come
// by a component.
func TestContextAllHoldsByNoScore(t *testing.T) {
	s := newTableSample(t)
	var ring []string
	for _, it := range s.packOf(t, "--all").Items {
		if it.Ring == "c" {
			ring = append(ring, it.ID)
		}
	}
	for _, n := range []string{"11", "13", "14", "15", "19", "20"} {
		if !slices.Contains(ring, "N-00"+n) {
			t.Errorf("N-00%s is not there: %v", n, ring)
		}
	}
	if slices.Contains(ring, "N-0021") {
		t.Errorf("a subject note by component: %v", ring)
	}
}

// F-0819 crit. 8: the package and the list name, once, with title and reason,
// what row 8 holds by a file or a component and no moment will bring: not what
// declares one, unless it is rejected too; and no command that reads it all.
func TestLeftOutNamesWhatNoMomentBrings(t *testing.T) {
	s := newTableSample(t)
	s.rework(t, func(n *store.Note) { n.Components = []string{"queue"} }, "N-0030", "N-0033")
	var ids []string
	for _, n := range s.packOf(t).LeftOut {
		ids = append(ids, n.ID)
		if n.Title == "" || n.Why != "scored 3.5 or lower for this card" {
			t.Errorf("left out = %+v", n)
		}
	}
	// N-0030 declares edit: and row 6 would hold it too; N-0033 and N-0015
	// declare a moment that will bring them.
	want := []string{"N-0011", "N-0013", "N-0014", "N-0019", "N-0030"}
	if got := slices.Sorted(slices.Values(ids)); !slices.Equal(got, want) {
		t.Errorf("left out = %v, want %v", got, want)
	}
	var list strings.Builder
	printTaskIndex(&list, s.projDir, s.repoDir, "F-0001", "", false)
	for way, out := range map[string]string{"package": mustCerne(t, "context", "F-0001", "--dir", s.projDir), "list": list.String()} {
		i := strings.Index(out, "Left out (scored 3.5 or lower for this card): ")
		if i < 0 {
			t.Fatalf("%s:\n%s", way, out)
		}
		line, _, _ := strings.Cut(out[i:], "\n")
		if !strings.Contains(line, "N-0011 Otter unrelated") || strings.Contains(line, "--all") || strings.Count(line, "N-0011") != 1 {
			t.Errorf("%s: %s", way, line)
		}
	}
}

// F-0819 crit. 6: with the answers unreadable rows 6 and 8 hold nothing, and
// every command ends as before.
func TestUnreadableAnswersHoldNothing(t *testing.T) {
	s := newTableSample(t)
	torn := filepath.Join(s.repoDir, "events", "9999-99.ndjson")
	if err := os.WriteFile(torn, []byte(`{"type":"feature.note_feedback",`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := s.points(t)
	wantAt(t, got, "package", []string{"11", "13", "14", "19"}, []string{"20"})
	wantAt(t, got, "edit", []string{"30"}, nil)
	wantAt(t, got, "command", []string{"40"}, nil)
	wantAt(t, got, "prompt0", []string{"51"}, nil)
}

// F-0819 crit. 6: a session on no card takes every note to share its subject:
// words three delivered cards have keep the note off a card, not off no card.
func TestNoCardEverySubjectIsShared(t *testing.T) {
	s := newTableSample(t)
	s.rework(t, func(n *store.Note) { n.Title = "Narwhal worker" }, "N-0054")
	const prompt = "the narwhal worker is broken since the release, what now?"
	if _, ids := promptNotesBlock(s.projDir, s.bound(t, "on-a-card"), prompt); slices.Contains(ids, "N-0054") {
		t.Errorf("on the card: %v", ids)
	}
	if _, ids := promptNotesBlock(s.projDir, "on-no-card", prompt); !slices.Contains(ids, "N-0054") {
		t.Errorf("on no card: %v", ids)
	}
}

// F-0819 crit. 7: with two cards in hand, the about: condition and the subject
// take the words of either.
func TestEitherCardInHandBringsTheSubject(t *testing.T) {
	s := newTableSample(t)
	now := time.Now().UTC()
	if err := store.SaveFeature(s.repoDir, store.Feature{ID: "F-0002", Title: "Xylophone", State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	s.rework(t, func(n *store.Note) { n.Title, n.Gist = "Narwhal worker", "about the xylophone" }, "N-0054")
	const prompt = "the narwhal worker is broken since the release, what now?"
	startBoundWork(t, s.projDir, s.repoDir, "two", "Both", "--ref", "F-0001", "--ref", "F-0002")
	if _, ids := projectNotesBlock(s.cache, s.repoDir, s.projDir, "two", "", "make deploy", "", false); !slices.Contains(ids, "N-0043") {
		t.Errorf("about: by the second card: %v", ids)
	}
	if _, ids := promptNotesBlock(s.projDir, "two", prompt); !slices.Contains(ids, "N-0054") {
		t.Errorf("a subject by the second card: %v", ids)
	}
}
