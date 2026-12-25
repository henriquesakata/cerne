package app

import (
	"errors"
	"slices"
	"testing"
)

// F-0748 crit. 5: an agent gives no note always, by any path that writes one;
// a note that has it keeps it when an agent rewrites it.
func TestOnlyAPersonGivesAlways(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "human")
	repoDir, projDir, origin := newFeatureBackend(t)
	plain := mustNote(t, repoDir, projDir, "Gate remoto exige procuração")
	kept, err := CreateNote(repoDir, projDir, "Cache de índice reconstruído", "c", nil, nil, nil, []string{"always"}, "", nil, false, false)
	if err != nil {
		t.Fatalf("a person: %v", err)
	}
	idea, err := CreateIdea(repoDir, projDir, "Fila de entrega da interface", "corpo", nil, nil, "", false)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("CERNE_ACTOR", "agent")
	before := commitCount(t, origin)
	_, errNew := CreateNote(repoDir, projDir, "Mapa de rotas do servidor", "c", nil, nil, nil, []string{" always "}, "", nil, false, false)
	_, errSet := SetNoteWhen(repoDir, projDir, plain.ID, []string{"always"})
	_, _, errIdea := NoteFromIdea(repoDir, projDir, idea.ID, NoteFromIdeaOptions{When: []string{"always"}})
	for what, err := range map[string]error{"new": errNew, "when": errSet, "from idea": errIdea} {
		if !errors.Is(err, ErrHumanGate) {
			t.Errorf("%s: %v, want ErrHumanGate", what, err)
		}
	}
	if got := commitCount(t, origin); got != before {
		t.Fatalf("a refusal committed")
	}

	got, err := SetNoteWhen(repoDir, projDir, kept.ID, []string{"always", "bash:git tag"})
	if err != nil || !slices.Contains(got.When, "always") {
		t.Fatalf("keeping it: %q, %v", got.When, err)
	}
	_, succ, err := SupersedeNoteWithContent(repoDir, projDir, kept.ID, "", "novo corpo", "", "r")
	if err != nil || !slices.Contains(succ.When, "always") {
		t.Fatalf("supersede: %q, %v", succ.When, err)
	}
}
