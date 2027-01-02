package app

import (
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const raceSpec = "**Nível:** padrão\n\n## Problema\n\nAlgo real quebra ao salvar.\n\n" +
	"## Objetivo e critérios de aceitação\n\n1. QUANDO salva, O SISTEMA DEVE gravar\n\n" +
	"## Decisões do design\n\nN/A\n\n## Desenho\n\nN/A\n\n" +
	"## Execução recomendada (agente)\n\nN/A\n\n## Fora de escopo\n\nN/A\n\n## Verificação\n\nTeste.\n\nBarra: dispensada por decisão humana (teste)\n"

// F-0810 crit. 3: a hold or a request for changes that another machine writes
// between the approval's fetch and its push keeps the card a candidate.
func TestReviewApprovalLosesToAnotherMachine(t *testing.T) {
	for name, theirs := range map[string]func(p promoting, id string) error{
		// The control: with nothing in between, the round approves.
		"nothing": func(promoting, string) error { return nil },
		"hold": func(p promoting, id string) error {
			_, err := SetFeatureHold(p.repo, p.dir, id, HoldAsk{On: true})
			return err
		},
		"request for changes": func(p promoting, id string) error {
			_, err := RecordSpecReview(p.repo, p.dir, id, SpecReviewRound{Verdict: ReviewRequestChanges, Findings: "- x"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			promoteSetup(t)
			base, own := newLinkedOwner(t, "platform rule"), newLinkedOwner(t, "timeouts everywhere")
			a := newPromoting(t, own, base)
			var id string
			a.on(t, func() {
				f, err := CreateLike(a.repo, a.dir, "F", "Save the file", "", "", "", []string{"code"}, []string{"store"}, nil, raceSpec, false, "", "", "please", HoldAsk{}, nil)
				if err != nil {
					t.Fatal(err)
				}
				id = f.ID
			})
			b := newPromoting(t, own, base)
			t.Setenv("CERNE_ACTOR", "agent")
			reconcileHookBeforePush = func(int) {
				reconcileHookBeforePush = nil
				b.on(t, func() {
					if err := theirs(b, id); err != nil {
						t.Error(err)
					}
				})
			}
			defer func() { reconcileHookBeforePush = nil }()
			var res SpecReviewResult
			var err error
			a.on(t, func() {
				res, err = RecordSpecReview(a.repo, a.dir, id, SpecReviewRound{Verdict: ReviewApprove, Findings: "- ok", Reversible: impactYes, Structural: impactNo})
			})
			want := domain.StateCandidate
			if name == "nothing" {
				want = domain.StateApproved
			}
			if err != nil || res.Approved != (want == domain.StateApproved) {
				t.Fatalf("result = %+v, %v; want %s", res, err, want)
			}
			if f, err := store.LoadFeature(a.repo, id); err != nil || f.State != want {
				t.Fatalf("card = %+v, %v", f, err)
			}
		})
	}
}

// F-0810 crit. 5: a card that says nothing waits only as a candidate feature or
// epic under review, so an old epic in development holds none of its children.
func TestHoldStateOfACardThatSaysNothing(t *testing.T) {
	for _, c := range []struct {
		gate, id string
		state    domain.FeatureState
		want     string
	}{
		{"review", "F-0001", domain.StateCandidate, HoldUnsaid},
		{"review", "E-0001", domain.StateCandidate, HoldUnsaid},
		{"review", "B-0001", domain.StateCandidate, ""},
		{"review", "T-0001", domain.StateCandidate, ""},
		{"review", "E-0001", domain.StateInDevelopment, ""},
		{"human", "F-0001", domain.StateCandidate, ""},
	} {
		if got := HoldState(c.gate, store.Feature{ID: c.id, State: c.state}); got != c.want {
			t.Errorf("%s %s %s = %q, want %q", c.gate, c.id, c.state, got, c.want)
		}
	}
}
