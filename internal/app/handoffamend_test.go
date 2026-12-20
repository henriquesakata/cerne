package app

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0678 crit. 7: amend changes only the given fields on the same HO-, in one
// commit, with handoff.amended naming them; no field is refused.
func TestAmendHandoffChangesOnlyGivenFields(t *testing.T) {
	repoDir, projDir, w, ho := hoFixture(t)
	if _, err := HandoffWork(repoDir, projDir, w, "x", "y", nil, nil); err != nil { // HO-0002 supersedes; amend the fresh one
		t.Fatal(err)
	}
	ho = "HO-0002"
	before, _ := gitback.HeadSHA(repoDir)
	next := "novo próximo passo"
	fields, err := AmendHandoff(repoDir, projDir, ho, &next, nil, nil)
	if err != nil || !slices.Equal(fields, []string{"next"}) {
		t.Fatalf("AmendHandoff = %v, %v", fields, err)
	}
	assertOneCommit(t, repoDir, before, "entities/handoffs/"+ho+".json", "content/handoffs/"+ho+".md")
	h, _ := store.LoadHandoff(repoDir, ho)
	body, _ := store.LoadHandoffContent(repoDir, ho)
	if h.Next != next || !strings.Contains(body, "Próximo passo: "+next) || !strings.HasPrefix(body, "x\n") || strings.Contains(body, ": y") {
		t.Fatalf("handoff = %+v\nbody:\n%s", h, body)
	}
	if countEvents(t, repoDir, ho, "handoff.amended") != 1 || eventPayload(t, repoDir, ho, "handoff.amended", "fields") != "next" {
		t.Fatal("want one handoff.amended event with fields=next")
	}

	brief := "resumo novo"
	ifs := []string{"falhou → reverter"}
	if _, err := AmendHandoff(repoDir, projDir, ho, nil, &brief, ifs); err != nil {
		t.Fatal(err)
	}
	if got := eventPayload(t, repoDir, ho, "handoff.amended", "fields"); got != "brief,if" {
		t.Fatalf("fields = %q, want brief,if", got)
	}
	h, _ = store.LoadHandoff(repoDir, ho)
	body, _ = store.LoadHandoffContent(repoDir, ho)
	if h.Next != next || !slices.Equal(h.Contingencies, ifs) || !strings.HasPrefix(body, brief+"\n") ||
		!strings.Contains(body, "falhou → reverter") || !strings.Contains(body, "Próximo passo: "+next) || strings.Contains(body, "\nx\n") {
		t.Fatalf("handoff = %+v\nbody:\n%s", h, body)
	}

	before, _ = gitback.HeadSHA(repoDir)
	if _, err := AmendHandoff(repoDir, projDir, ho, nil, nil, nil); err == nil {
		t.Fatal("amend without a field must be refused")
	}
	if after, _ := gitback.HeadSHA(repoDir); after != before {
		t.Fatal("a refusal must not commit")
	}
}

// F-0678 crit. 5: amend of a handoff that is not pending (cancelled, taken or
// superseded) is refused, nothing written.
func TestAmendHandoffRefusesNotPending(t *testing.T) {
	for _, state := range []string{"cancelled", "taken", "superseded"} {
		t.Run(state, func(t *testing.T) {
			repoDir, projDir, w, ho := hoFixture(t)
			switch state {
			case "cancelled":
				if err := CancelHandoff(repoDir, projDir, ho, "x"); err != nil {
					t.Fatal(err)
				}
			case "taken":
				if _, err := TakeHandoff(repoDir, projDir, filepath.Dir(repoDir), "s", ho, "", ""); err != nil {
					t.Fatal(err)
				}
			case "superseded":
				if _, err := HandoffWork(repoDir, projDir, w, "b2", "n2", nil, nil); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := gitback.HeadSHA(repoDir)
			next := "z"
			if _, err := AmendHandoff(repoDir, projDir, ho, &next, nil, nil); !errors.Is(err, ErrHandoffNotPending) {
				t.Fatalf("err = %v, want ErrHandoffNotPending", err)
			}
			assertCloneUntouched(t, repoDir, before)
		})
	}
}

// F-0678 crit. 8: take after an amend and a link opens the new work with the
// current refs and brief.
func TestTakeHandoffAfterAmendAndLink(t *testing.T) {
	repoDir, projDir, _, ho := hoFixture(t)
	next, brief := "outro passo", "resumo corrigido"
	if _, err := AmendHandoff(repoDir, projDir, ho, &next, &brief, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := LinkHandoff(repoDir, projDir, ho, []string{"F-0002"}, nil); err != nil {
		t.Fatal(err)
	}
	r, err := TakeHandoff(repoDir, projDir, filepath.Dir(repoDir), "sess", ho, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Refs, []string{"F-0001", "F-0002"}) || !strings.Contains(r.Brief, "resumo corrigido") || !strings.Contains(r.Brief, "Próximo passo: outro passo") {
		t.Fatalf("take = refs %v brief:\n%s", r.Refs, r.Brief)
	}
}

// F-0678 crit. 7: amending the brief and the contingencies keeps the evidence
// and the work log of a handoff that has both.
func TestAmendHandoffKeepsEvidenceAndLog(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	repoDir, projDir, _ := newFeatureBackend(t)
	w := startW(t, repoDir, projDir, "Operação longa", nil)
	if _, err := AppendWorkLog(repoDir, projDir, w.ID, "owner", "decisão tomada", 0, logNow); err != nil {
		t.Fatal(err)
	}
	ho, err := HandoffWork(repoDir, projDir, w.ID, "velho", "passo", []string{"docs/x.md"}, []string{"a → b"})
	if err != nil {
		t.Fatal(err)
	}
	brief := "novo"
	if _, err := AmendHandoff(repoDir, projDir, ho, nil, &brief, []string{"c → d"}); err != nil {
		t.Fatal(err)
	}
	body, _ := store.LoadHandoffContent(repoDir, ho)
	for _, want := range []string{"novo\n\nEvidência:\n- docs/x.md\n\n", "c → d\n\nPróximo passo: passo\n\nDiário de decisões:", "decisão tomada"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "velho") || strings.Contains(body, "a → b") {
		t.Fatalf("old text left:\n%s", body)
	}
}

// F-0678 crit. 9: a handoff naming a live card outside its refs reports it; a
// done card, a card already in the refs and a missing one are not reported.
func TestUncoveredCardsNamesLiveCardsOutsideRefs(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment, "spec.md", "plan.md")
	seedFeatureInState(t, repoDir, "F-0002", domain.StateApproved, "spec.md", "plan.md")
	seedFeatureInState(t, repoDir, "F-0003", domain.StateDone, "spec.md", "plan.md")
	seedFeatureInState(t, repoDir, "B-0004", domain.StateCandidate, "spec.md")
	w := startW(t, repoDir, projDir, "Operação", []string{"F-0001"})
	ho, err := HandoffWork(repoDir, projDir, w.ID, "veja F-0001, F-0002 e F-0003", "corrigir B-0004 e F-0999", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := UncoveredCards(repoDir, ho)
	if err != nil || !slices.Equal(got, []string{"F-0002", "B-0004"}) {
		t.Fatalf("UncoveredCards = %v, %v; want [F-0002 B-0004]", got, err)
	}
	if _, err := LinkHandoff(repoDir, projDir, ho, got, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := UncoveredCards(repoDir, ho); len(got) != 0 {
		t.Fatalf("after link UncoveredCards = %v, want none", got)
	}
}

// F-0678 crit. 7: --if given but blank is refused, writing nothing.
func TestAmendHandoffRefusesBlankIf(t *testing.T) {
	repoDir, projDir, _, ho := hoFixture(t)
	before, _ := gitback.HeadSHA(repoDir)
	if _, err := AmendHandoff(repoDir, projDir, ho, nil, nil, []string{"", "  "}); err == nil || !strings.Contains(err.Error(), "--if is empty") {
		t.Fatalf("err = %v, want \"--if is empty\"", err)
	}
	assertCloneUntouched(t, repoDir, before)
}

// F-0678 crit. 7: a giver's brief that itself holds the evidence label line
// does not leak into the new brief: the split is at the last label.
func TestAmendHandoffBriefWithEvidenceLabelInside(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w := startW(t, repoDir, projDir, "Operação longa", nil)
	ho, err := HandoffWork(repoDir, projDir, w.ID, "intro\n\nEvidência:\n- falso\n\nresto", "passo", []string{"docs/x.md"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	brief := "novo"
	if _, err := AmendHandoff(repoDir, projDir, ho, nil, &brief, nil); err != nil {
		t.Fatal(err)
	}
	body, _ := store.LoadHandoffContent(repoDir, ho)
	if !strings.HasPrefix(body, "novo\n\nEvidência:\n- docs/x.md\n\n") || strings.Contains(body, "falso") || strings.Contains(body, "resto") {
		t.Fatalf("body:\n%s", body)
	}
}

// F-0679 crit. 3: each amend archives the handoff's content as it was, in the
// same commit, and handoff.amended carries the revision number.
func TestAmendHandoffArchivesPreviousContent(t *testing.T) {
	repoDir, projDir, _, ho := hoFixture(t)
	first, err := store.LoadHandoffContent(repoDir, ho)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := gitback.HeadSHA(repoDir)
	next := "segundo passo"
	if _, err := AmendHandoff(repoDir, projDir, ho, &next, nil, nil); err != nil {
		t.Fatal(err)
	}
	assertOneCommit(t, repoDir, before, "content/revisions/"+ho+"/r1.md", "content/handoffs/"+ho+".md")
	if got := eventPayload(t, repoDir, ho, "handoff.amended", "rev"); got != "1" {
		t.Fatalf("rev = %q, want 1", got)
	}
	second, _ := store.LoadHandoffContent(repoDir, ho)
	brief := "resumo reescrito"
	if _, err := AmendHandoff(repoDir, projDir, ho, nil, &brief, nil); err != nil {
		t.Fatal(err)
	}
	if got := eventPayload(t, repoDir, ho, "handoff.amended", "rev"); got != "2" {
		t.Fatalf("rev = %q, want 2", got)
	}
	current, _ := store.LoadHandoffContent(repoDir, ho)
	for n, want := range map[int]string{1: first, 2: second, 3: current} {
		if got, err := store.LoadDocRevision(repoDir, ho, "", n); err != nil || got != want {
			t.Fatalf("revision %d = %q, %v; want %q", n, got, err, want)
		}
	}
}
