package app

import (
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0816 crit. 8: the dream's condition proposal keeps the about: the note has,
// gives none of its own, and never swaps the conditions for always or subject.
func TestDreamTriggerKeepsAbout(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	for _, id := range []string{"N-0001", "N-0003"} {
		n, err := store.LoadNote(repo, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := MutateAndSnapshot(repo, proj, func() (string, error) {
			n.When = append(n.When, "about:jira")
			return "cerne: about", store.SaveNote(repo, n)
		}); err != nil {
			t.Fatal(err)
		}
	}
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// N-0003 was never noise: only about:, it has no condition, so it takes one.
	for target, lists := range map[string]string{
		"N-0001": `"when":["edit:internal/cli/**","edit:internal/app/**","about:trello"],`,
		"N-0003": `"when":["edit:internal/cli/a.go"],`,
	} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, triggerRaw(target, lists))
		if len(kept) != 1 {
			t.Fatalf("%s: dropped %v", target, dropped)
		}
		if got := *kept[0].NewWhen; got[len(got)-1] != "about:jira" || slices.Contains(got, "about:trello") {
			t.Errorf("%s: %v", target, got)
		}
	}
	for _, cond := range []string{"always", "subject"} {
		triggerDrop(t, repo, proj, cache, "N-0001", `"when":["`+cond+`"],`, DreamDropAbout)
	}
	// Only its own about: again changes nothing.
	triggerDrop(t, repo, proj, cache, "N-0001", `"when":["edit:internal/cli/**","about:trello"],`, DreamDropNothing)
}

// F-0816 crit. 8: about: alone fires nowhere and warns nobody.
func TestAboutIsNoTrigger(t *testing.T) {
	if f := firedIn([]string{"about:jira"}, []string{"F-0001"}, nil); f != nil {
		t.Errorf("fired: %+v", f)
	}
	sent, keeps := promotion{repoDir: t.TempDir(), projDir: t.TempDir()}.warns(store.Note{ID: "N-0001", When: []string{"about:jira"}}, nil)
	if len(sent)+len(keeps) != 0 {
		t.Errorf("sent %v, keeps %v", sent, keeps)
	}
}
