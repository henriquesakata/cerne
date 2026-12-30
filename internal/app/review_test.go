package app

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0578 crit. 1: keep stamps the date, the actor and person/agent on a note, a
// runbook and a decision, and a second keep on a note renews the stamp.
func TestKeepStampsReviewOnTheThreeKinds(t *testing.T) {
	for _, actor := range []struct {
		env   string
		agent bool
	}{{"human", false}, {"agent", true}} {
		t.Run(actor.env, func(t *testing.T) {
			t.Setenv("CERNE_ACTOR", actor.env)
			repoDir, projDir, _ := newFeatureBackend(t)
			n, err := CreateNote(repoDir, projDir, "Nota", "corpo", nil, nil, nil, nil, "", nil, false, false)
			if err != nil {
				t.Fatal(err)
			}
			rb, err := CreateRunbook(repoDir, projDir, "Runbook", "corpo", nil, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			d := mkTaggedDecision(t, repoDir, projDir, nil, nil)

			kn, err := KeepNote(repoDir, projDir, n.ID)
			if err != nil {
				t.Fatalf("KeepNote: %v", err)
			}
			kr, err := KeepRunbook(repoDir, projDir, rb.ID)
			if err != nil {
				t.Fatalf("KeepRunbook: %v", err)
			}
			kd, err := KeepDecision(repoDir, projDir, d.ID)
			if err != nil {
				t.Fatalf("KeepDecision: %v", err)
			}
			for id, rv := range map[string]*store.Review{n.ID: kn.Review, rb.ID: kr.Review, d.ID: kd.Review} {
				if rv == nil || rv.Agent != actor.agent || rv.By != EventActor() || rv.ContentHash == "" || rv.At.IsZero() {
					t.Fatalf("%s review = %+v, want agent=%v by %s", id, rv, actor.agent, EventActor())
				}
			}
			if kd.ReviewedAt == nil || !kd.ReviewedAt.Equal(kd.Review.At) {
				t.Fatalf("decision ReviewedAt = %v, want the review date %v", kd.ReviewedAt, kd.Review.At)
			}
			if ev := lastEvent(t, repoDir, rb.ID); ev.Type != "runbook.kept" || ev.Actor != EventActor() {
				t.Fatalf("event = %+v, want runbook.kept", ev)
			}
			// a second keep renews the date instead of being a no-op
			again, err := KeepNote(repoDir, projDir, n.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !again.Review.At.After(kn.Review.At) {
				t.Fatalf("second keep did not renew: %v then %v", kn.Review.At, again.Review.At)
			}
		})
	}
}

// F-0578 crit. 7: a keep changes no state; only an active runbook can be kept.
func TestKeepRunbookNeverChangesState(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	rb, err := CreateRunbook(repoDir, projDir, "Runbook", "corpo", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := KeepRunbook(repoDir, projDir, rb.ID)
	if err != nil || got.State != domain.RunbookActive {
		t.Fatalf("KeepRunbook = %+v, %v; want still active", got, err)
	}
	if _, err := KeepRunbook(repoDir, projDir, "RB-9999"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing runbook err = %v, want not found", err)
	}
}

// F-0578 crit. 8: keep still makes a note durable, and the review hash tracks
// the body: an edit after the keep gives another hash.
func TestKeepNoteStaysDurableAndHashesTheBody(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	n, err := CreateNote(repoDir, projDir, "Nota", "corpo", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := KeepNote(repoDir, projDir, n.ID)
	if err != nil || !kept.Durable {
		t.Fatalf("kept = %+v, %v; want durable", kept, err)
	}
	if err := SaveEntityContentBy(repoDir, projDir, "note", n.ID, "---\ncerne_id: "+n.ID+"\n---\nnovo corpo\n", "", DocAuthor{}); err != nil {
		t.Fatal(err)
	}
	now, err := store.ReviewContentHash(repoDir, "note", n.ID)
	if err != nil || now == kept.Review.ContentHash {
		t.Fatalf("hash after edit = %q (err %v), want it to differ from %q", now, err, kept.Review.ContentHash)
	}
}
