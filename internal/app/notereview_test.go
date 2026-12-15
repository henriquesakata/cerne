package app

import (
	"os"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0622 crit. 1: a note is unreviewed when an agent wrote it and no person
// kept the content as it stands.
func TestNoteUnreviewedRule(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	mk := func(actor string) store.Note {
		t.Setenv("CERNE_ACTOR", actor)
		n, err := CreateNote(repoDir, projDir, "Nota "+actor, "corpo", nil, nil, nil, nil, "", nil, false, false)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	keep := func(actor, id string) store.Note {
		t.Setenv("CERNE_ACTOR", actor)
		n, err := KeepNote(repoDir, projDir, id)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	agent, person := mk("agent"), mk("human")
	if !agent.ByAgent || person.ByAgent {
		t.Fatalf("ByAgent = %v / %v, want true / false", agent.ByAgent, person.ByAgent)
	}
	if !NoteUnreviewed(repoDir, agent) {
		t.Fatal("agent note without keep must be unreviewed")
	}
	if NoteUnreviewed(repoDir, person) {
		t.Fatal("a person's note is never unreviewed")
	}
	if NoteUnreviewed(repoDir, store.Note{ID: "N-0001"}) {
		t.Fatal("a note from before the rule (no ByAgent) is outside it")
	}
	if kept := keep("agent", agent.ID); !NoteUnreviewed(repoDir, kept) {
		t.Fatal("an agent's keep does not clear the mark")
	}
	// F-0622 crit. 6: a person's keep clears it ...
	kept := keep("human", agent.ID)
	if NoteUnreviewed(repoDir, kept) {
		t.Fatal("a person's keep must clear the mark")
	}
	// ... until the content changes afterwards.
	f, err := os.OpenFile(NoteDocPath(repoDir, agent.ID), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("\nmais\n")
	f.Close()
	if !NoteUnreviewed(repoDir, kept) {
		t.Fatal("a changed body voids the person's keep")
	}
}
