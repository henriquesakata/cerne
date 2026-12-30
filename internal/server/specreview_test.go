package server

import (
	"net/http"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

type reviewDetail struct {
	SpecReview *app.SpecReview `json:"spec_review"`
	Rounds     []app.Round     `json:"roast_rounds"`
	Artifacts  []artifact      `json:"artifacts"`
}

func reviewPayload(t *testing.T, repoDir, projDir string) reviewDetail {
	t.Helper()
	var d reviewDetail
	rec := doJSON(t, New(repoDir, projDir, "proj-diagram"), http.MethodGet, "/api/features/F-0001", "", &d)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status = %d: %s", rec.Code, rec.Body.String())
	}
	return d
}

// F-0785 crit. 4, 8
func TestFeatureDetailSpecReview(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t) // seeds F-0001, candidate
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "**Nível:** padrão\n\n## Objetivo e critérios de aceitação\n\n1. QUANDO x O SISTEMA DEVE y."))
	if _, err := gitback.CommitAndPush(repoDir, "docs"); err != nil {
		t.Fatalf("CommitAndPush: %v", err)
	}
	if d := reviewPayload(t, repoDir, projDir); d.SpecReview == nil || d.SpecReview.State != app.ReviewNone {
		t.Fatalf("no round: spec_review = %+v", d.SpecReview)
	}

	var prompt string
	srv := fakeDiagramProvider(t, &prompt, "- [alta] x")
	configureByoKey(t, projDir, srv.URL)
	if rec := doJSON(t, New(repoDir, projDir, "proj-diagram"), http.MethodPost, "/api/features/F-0001/roast", `{}`, &roastResponse{}); rec.Code != http.StatusOK {
		t.Fatalf("roast status = %d: %s", rec.Code, rec.Body.String())
	}
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if e.Type == "feature.spec_reviewed" {
			t.Errorf("a screen round recorded an event: %+v", e)
		}
	}
	if _, err := app.RecordSpecReview(repoDir, projDir, "F-0001", app.SpecReviewRound{Verdict: app.ReviewRequestChanges, Findings: "- x", Earlier: true}); err != nil {
		t.Fatalf("record: %v", err)
	}

	d := reviewPayload(t, repoDir, projDir)
	if len(d.Rounds) != 2 {
		t.Fatalf("rounds = %+v, want the screen's and the agent's", d.Rounds)
	}
	var agent app.Round
	for _, r := range d.Rounds {
		if r.Verdict != "" {
			agent = r
		}
	}
	if agent.At == nil || agent.Verdict != app.ReviewRequestChanges || !agent.SpecChanged {
		t.Errorf("agent round = %+v", agent)
	}
	if d.SpecReview == nil || d.SpecReview.At == nil {
		t.Errorf("spec_review = %+v", d.SpecReview)
	}
	if len(d.Artifacts) != 0 {
		t.Errorf("round files listed as artifacts: %+v", d.Artifacts)
	}

	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	f.State = "in_development"
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	if d := reviewPayload(t, repoDir, projDir); d.SpecReview != nil {
		t.Errorf("past approval: spec_review = %+v, want none", d.SpecReview)
	}
}
