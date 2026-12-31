package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// rejectIn makes two delivered cards call the notes noise.
func rejectIn(t *testing.T, repo, notes string) {
	t.Helper()
	for i, card := range []string{"F-0801", "F-0802"} {
		if err := store.SaveFeature(repo, store.Feature{ID: card, Title: "Zzz " + card, State: domain.StateDone, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			t.Fatal(err)
		}
		answer(t, repo, card, i+1, "", notes)
	}
}

// By file, component and the card's text, before each cap;
// only the ones a file or a component would bring are named.
// F-0815 crit. 4
// F-0815 crit. 6
func TestRejectedNotesLeaveThePackage(t *testing.T) {
	c := newSimilarFixture(t)
	f, err := store.LoadFeature(c.repo, "F-0100")
	if err != nil {
		t.Fatal(err)
	}
	f.Components = []string{"comp"}
	if err := store.SaveFeature(c.repo, f); err != nil {
		t.Fatal(err)
	}
	c.card("F-0001", domain.StateDone, "Boleto atrasado", lateSlip, "# r\n\n## Resultado\n\nN-0011 N-0012\n")
	c.notes("N-0011", "N-0012")
	for id, n := range map[string]store.Note{
		"N-0001": {Title: "By file", When: []string{"edit:src/a.go"}},
		"N-0002": {Title: "By component", Components: []string{"comp"}},
		"N-0003": {Title: "Waits for its moment", Components: []string{"comp"}, When: []string{"bash:make"}},
		"N-0051": {Title: "Boleto com desconto um"}, "N-0052": {Title: "Boleto com desconto dois"},
		"N-0053": {Title: "Boleto com desconto tres"}, "N-0054": {Title: "Boleto com desconto quatro"},
		"N-0055": {Title: "Boleto com desconto cinco"}, "N-0056": {Title: "Boleto com desconto seis"},
	} {
		n.ID, n.State, n.CreatedAt, n.UpdatedAt = id, domain.NoteActive, ccT0, ccT0
		if err := store.SaveNote(c.repo, n); err != nil {
			t.Fatal(err)
		}
	}
	writeSlot(t, c.repo, "F-0100", "spec", lateSlip+" Veja `src/a.go`.")
	cache := filepath.Dir(c.repo)
	_, before := c.ringD(PackNoteCut(cache, c.repo, "F-0100", nil, ccAt(100)))
	var text []string // what the search brings before any answer
	for _, it := range before.Items {
		if it.Ring == "d" && it.Why == "" {
			text = append(text, it.ID)
		}
	}
	if len(text) != 3 {
		t.Fatalf("the search fills 3 of the 5: %q", text)
	}
	rejectIn(t, c.repo, "N-0001,N-0002,N-0003,N-0011,"+text[0])
	got, pack := c.ringD(PackNoteCut(cache, c.repo, "F-0100", nil, ccAt(100)))
	if len(got) != contentRing || !strings.HasPrefix(got[0], "N-0012 served") || slices.Contains(got, text[0]) {
		t.Errorf("ring d = %q: the next note takes each place", got)
	}
	ids := packIDs(pack.Items)
	for _, n := range []string{"N-0001", "N-0002", "N-0003", "N-0011", text[0]} {
		if slices.Contains(ids, n) {
			t.Errorf("%s came: %q", n, ids)
		}
	}
	out := pack.Text()
	line := "Left out (two cards called it noise and none was helped): N-0001, N-0002. All of them: cerne context F-0100 --all\n"
	if !strings.Contains(out, line) || strings.Count(out, "Left out") != 1 {
		t.Errorf("want only %q:\n%s", line, out)
	}
	for _, n := range []string{"N-0003", "N-0011", text[0]} {
		if strings.Contains(out, n) {
			t.Errorf("%s is named:\n%s", n, out)
		}
	}
	if len(pack.LeftOut) != 2 || pack.LeftOut[0].Why != RejectedWhy {
		t.Errorf("left out = %+v", pack.LeftOut)
	}
	// --all leaves nothing out.
	// F-0815 crit. 5
	_, all := c.ringD(PackCut{All: true})
	for _, n := range []string{"N-0001", "N-0002", "N-0011", text[0]} {
		if !slices.Contains(packIDs(all.Items), n) {
			t.Errorf("--all misses %s: %q", n, packIDs(all.Items))
		}
	}
}

// A note today's groups reject keeps its line; one that is
// also rejected is named once, in the rejected line.
// F-0815 crit. 6
// F-0815 crit. 8
func TestRejectedNotesHaveTheirOwnLine(t *testing.T) {
	_, repo := ctxCutFixture(t)
	for _, id := range []string{"N-0001", "N-0002"} {
		saveComponentNote(t, repo, id)
	}
	f, err := store.LoadFeature(repo, "F-0004")
	if err != nil {
		t.Fatal(err)
	}
	f.Components = []string{"comp"}
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	pack, err := TaskContextCut(repo, "F-0004", DefaultContextBudget, PackCut{
		Cut:      map[string]NoteRejection{"N-0001": {Context: true, Noise: true}, "N-0002": {Context: true, Noise: true}},
		Rejected: map[string][]string{"N-0002": {"F-0101", "F-0102"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := pack.Text()
	for _, line := range []string{
		"Left out (they did not serve the delivered cards that got them in the same context): N-0001. All of them: cerne context F-0004 --all\n",
		"Left out (two cards called it noise and none was helped): N-0002. All of them: cerne context F-0004 --all\n",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("no %q:\n%s", line, out)
		}
	}
}

func saveComponentNote(t *testing.T, repo, id string) {
	t.Helper()
	if err := store.SaveNote(repo, store.Note{ID: id, Title: id, State: domain.NoteActive, Components: []string{"comp"}, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
}

func packIDs(items []ContextItem) (ids []string) {
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	return ids
}
