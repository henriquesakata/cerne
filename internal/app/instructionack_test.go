package app

import (
	"errors"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0623 crit. 6: a person acks a note; the reason, actor and content hash are
// stored; an agent is refused with ErrHumanGate and nothing is written; an
// empty reason and an id that is not a note or reference are refused.
func TestAckInstructionStoresTheDecision(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	n, err := CreateNote(repoDir, projDir, "Nota", "corpo", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("CERNE_ACTOR", "agent:test")
	if err := AckInstruction(repoDir, projDir, n.ID, "quoted example"); !errors.Is(err, ErrHumanGate) {
		t.Fatalf("agent ack: %v, want ErrHumanGate", err)
	}
	if got, _ := store.LoadNote(repoDir, n.ID); got.InstructionAck != nil {
		t.Fatalf("a refused ack wrote %+v", got.InstructionAck)
	}

	t.Setenv("CERNE_ACTOR", "human")
	if err := AckInstruction(repoDir, projDir, n.ID, "  "); !errors.Is(err, ErrAckReason) {
		t.Fatalf("empty reason: %v, want ErrAckReason", err)
	}
	if err := AckInstruction(repoDir, projDir, "F-0001", "x"); !errors.Is(err, ErrAckTarget) {
		t.Fatalf("feature id: %v, want ErrAckTarget", err)
	}
	if err := AckInstruction(repoDir, projDir, n.ID, "quoted example"); err != nil {
		t.Fatal(err)
	}
	got, _ := store.LoadNote(repoDir, n.ID)
	hash, _ := store.ReviewContentHash(repoDir, "note", n.ID)
	a := got.InstructionAck
	if a == nil || a.Reason != "quoted example" || a.By != "human" || a.ContentHash != hash || a.At.IsZero() {
		t.Fatalf("ack = %+v, want reason, actor, date and hash %s", a, hash)
	}
}
