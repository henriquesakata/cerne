package app

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// rejectable are the states F-0711 opened to the reject, besides candidate.
var rejectable = []domain.FeatureState{domain.StateApproved, domain.StateInDevelopment, domain.StateImplemented}

// F-0711 crit. 3, 4, 5: an agent ends a card from any state before done, with
// no human gate: documents and delivery links stay, and what the card paid or
// carried reopens in the same commit.
func TestRejectFromEveryStateBeforeDone(t *testing.T) {
	asActor(t, "agent")
	for _, state := range rejectable {
		t.Run(string(state), func(t *testing.T) {
			repoDir, projDir, _ := newFeatureBackend(t)
			origin := pendingOrigin(t, repoDir, projDir, "Origem", nil, nil)
			seedRevertable(t, repoDir, "F-0010", domain.StateApproved)
			debt := seedPaid(t, repoDir, projDir, "Débito", origin.ID, "F-0010")
			idea, err := CreateIdea(repoDir, projDir, "Ideia ligada", "", nil, nil, "", false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := LinkIdea(repoDir, projDir, idea.ID, "F-0010"); err != nil {
				t.Fatal(err)
			}
			if state != domain.StateApproved { // links only reach a live card, so the state moves after them
				f := reload(t, repoDir, "F-0010")
				f.State = state
				if err := store.SaveFeature(repoDir, f); err != nil {
					t.Fatal(err)
				}
				if _, err := gitback.CommitAndPush(repoDir, "seed "+string(state)); err != nil {
					t.Fatal(err)
				}
			}
			docs := map[string]string{}
			for _, d := range []string{"spec.md", "plan.md", "result.md"} {
				docs[d] = docBytes(t, repoDir, "F-0010", d)
			}

			out, err := TransitionFeature(repoDir, projDir, "F-0010", domain.ActionReject, "", "ninguém vai fazer", nil)
			if err != nil {
				t.Fatalf("reject: %v", err)
			}
			if out.From != state || out.To != domain.StateRejected {
				t.Fatalf("outcome = %s → %s, want %s → rejected", out.From, out.To, state)
			}
			got := reload(t, repoDir, "F-0010")
			if got.State != domain.StateRejected || got.Reason != "ninguém vai fazer" || got.DeliveryMRURL != prURL("7") || got.DeliveryCommitURL == "" {
				t.Fatalf("entity = %+v, want rejected with the reason and the delivery links", got)
			}
			if ev := lastEventOf(t, repoDir, "F-0010"); ev.Type != "feature.rejected" || ev.Payload["reason"] != "ninguém vai fazer" {
				t.Fatalf("event = %+v, want feature.rejected with the reason", ev)
			}
			for d, want := range docs {
				if docBytes(t, repoDir, "F-0010", d) != want {
					t.Fatalf("%s changed by the reject", d)
				}
			}
			if p := pendingState(t, repoDir, debt.ID); p.State != domain.PendingOpen || p.PromotedTo != "" {
				t.Fatalf("pending = %+v, want open and unlinked", p)
			}
			if i, err := store.LoadIdea(repoDir, idea.ID); err != nil || i.State != domain.IdeaActive {
				t.Fatalf("idea = %+v (%v), want active again", i, err)
			}
			files := lastCommitFiles(t, repoDir)
			for _, want := range []string{"entities/pendings/" + debt.ID + ".json", "entities/ideas/" + idea.ID + ".json"} {
				if !slices.Contains(files, want) {
					t.Fatalf("reject commit %v, want %s in it", files, want)
				}
			}
		})
	}
}

// F-0711 crit. 5: the works the card opened end as abandoned with it: the
// planning of an approved card, by hand or auto-opened by the push of its plan
// (F-0208), and the auto work of a started one.
func TestRejectAbandonsTheCardsWorks(t *testing.T) {
	cases := []struct {
		name  string
		state domain.FeatureState
		auto  bool
	}{
		{"approved, planning by hand", domain.StateApproved, false},
		{"approved, plan pushed", domain.StateApproved, true},
		{"in development", domain.StateInDevelopment, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repoDir, projDir, _ := newFeatureBackend(t)
			seedFeatureInState(t, repoDir, "F-0001", c.state, "spec.md", "plan.md")
			seedActiveWork(t, repoDir, "W-0001", autoWorkActor(), "F-0001", c.auto)
			if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionReject, "", "sem dono", nil); err != nil {
				t.Fatalf("reject: %v", err)
			}
			w, err := store.LoadWork(repoDir, "W-0001")
			if err != nil {
				t.Fatal(err)
			}
			if w.State != domain.WorkAbandoned {
				t.Fatalf("work = %s, want abandoned", w.State)
			}
			if files := lastCommitFiles(t, repoDir); !slices.Contains(files, "entities/works/W-0001.json") {
				t.Fatalf("reject commit %v, want the work in it", files)
			}
		})
	}
}

// F-0711 crit. 6: rejecting from the CLI a card another session holds is
// refused and writes nothing; --force passes and the event records it.
func TestRejectRefusesCardHeldByOtherSession(t *testing.T) {
	for _, state := range rejectable {
		t.Run(string(state), func(t *testing.T) {
			repoDir, projDir, cacheDir := newHolderBackend(t)
			seedFeatureInState(t, repoDir, "F-0003", state, "spec.md", "plan.md", "result.md")
			seedActiveWork(t, repoDir, "W-0001", autoWorkActor(), "F-0003", false)
			bindOtherSession(t, cacheDir, "fedd3bd2-0000", "W-0001", 48*time.Hour)

			_, err := TransitionFeature(repoDir, projDir, "F-0003", domain.ActionReject, "", "acabou", nil)
			if !errors.Is(err, ErrActiveWorkElsewhere) {
				t.Fatalf("reject error = %v, want ErrActiveWorkElsewhere", err)
			}
			for _, want := range []string{"W-0001", "fedd3bd2", "before rejecting", "--force to reject"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("refusal must name %q: %v", want, err)
				}
			}
			if f := reload(t, repoDir, "F-0003"); f.State != state {
				t.Fatalf("state = %s, a refused reject writes nothing", f.State)
			}

			if _, err := TransitionFeatureForce(repoDir, projDir, "F-0003", domain.ActionReject, "", "acabou", nil, true); err != nil {
				t.Fatalf("forced reject: %v", err)
			}
			if ev := lastEventOf(t, repoDir, "F-0003"); ev.Type != "feature.rejected" || ev.Payload["guard"] != "forced" {
				t.Fatalf("event = %+v, want feature.rejected with guard=forced", ev)
			}
		})
	}
}

// F-0711 crit. 6: the person at the cerne ui form is not stopped by the guard,
// and a candidate is rejected as before, held or not.
func TestRejectGuardSparesTheUIAndCandidates(t *testing.T) {
	repoDir, projDir, cacheDir := newHolderBackend(t)
	seedFeatureInState(t, repoDir, "F-0003", domain.StateInDevelopment, "spec.md", "plan.md")
	seedFeatureInState(t, repoDir, "F-0002", domain.StateCandidate, "spec.md")
	for w, f := range map[string]string{"W-0001": "F-0003", "W-0002": "F-0002"} {
		seedActiveWork(t, repoDir, w, autoWorkActor(), f, false)
		bindOtherSession(t, cacheDir, "fedd3bd2-0000", w, time.Hour)
	}
	if _, err := TransitionFeatureFromUI(telemetry.StartOp("test"), repoDir, projDir, "F-0003", domain.ActionReject, "", "acabou", nil); err != nil {
		t.Fatalf("reject from the UI: %v", err)
	}
	if _, err := TransitionFeature(repoDir, projDir, "F-0002", domain.ActionReject, "", "acabou", nil); err != nil {
		t.Fatalf("reject of a held candidate: %v", err)
	}
}
