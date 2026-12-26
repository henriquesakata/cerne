package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

type researchItemT struct {
	store.Research
	Sources    int                  `json:"sources"`
	FollowedBy []store.ResearchLink `json:"followed_by"`
}

// seedResearch stages two research (Q-0002 contradicts Q-0001) and one source.
func seedResearch(t *testing.T, repoDir string) {
	t.Helper()
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if err := store.SaveResearch(repoDir, store.Research{ID: "Q-0001", Title: "first question", CreatedAt: t0, CreatedBy: "agent"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveResearch(repoDir, store.Research{ID: "Q-0002", Title: "second question", CreatedAt: t0.Add(time.Hour),
		Follows: []store.ResearchLink{{ID: "Q-0001", Relation: "contradicts"}}}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveReference(repoDir, store.Reference{ID: "R-0001", Title: "A source", State: domain.ReferenceCurrent, External: true,
		Informs: []string{"Q-0001"}, CreatedAt: t0, UpdatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	writeContentDoc(t, repoDir, "research", "Q-0001", realDoc("Q-0001", "Findings."))
}

// compactBody drops the indentation writeJSON adds, so a test can pin the
// literal shape of an empty array.
func compactBody(s string) string {
	return strings.Join(strings.Fields(s), "")
}

// F-0549 crit. 8
func TestResearchListEmptyIsArray(t *testing.T) {
	repoDir, projDir := newBackend(t)
	rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/research", "", &struct{}{})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
	}
	if got := compactBody(rec.Body.String()); got != `{"research":[]}` {
		t.Fatalf("body = %s, want {\"research\":[]}", got)
	}
}

// F-0549 crit. 8
func TestResearchListOrderSourcesAndFollowedBy(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedResearch(t, repoDir)
	var got struct {
		Research []researchItemT `json:"research"`
	}
	rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/research", "", &got)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if len(got.Research) != 2 || got.Research[0].ID != "Q-0002" || got.Research[1].ID != "Q-0001" {
		t.Fatalf("order = %+v, want Q-0002 then Q-0001", got.Research)
	}
	if got.Research[1].Sources != 1 || got.Research[0].Sources != 0 {
		t.Fatalf("sources = %d/%d, want 0/1", got.Research[0].Sources, got.Research[1].Sources)
	}
	if fb := got.Research[1].FollowedBy; len(fb) != 1 || fb[0].ID != "Q-0002" || fb[0].Relation != "contradicts" {
		t.Fatalf("followed_by = %+v", fb)
	}
	if !strings.Contains(compactBody(rec.Body.String()), `"followed_by":[]`) {
		t.Fatalf("empty followed_by must be [], body: %s", rec.Body.String())
	}
	if strings.Contains(compactBody(rec.Body.String()), `"doc"`) {
		t.Fatalf("list must not carry the body")
	}
}

// F-0549 crit. 8
func TestResearchDetail(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedResearch(t, repoDir)
	var got struct {
		Research   store.Research       `json:"research"`
		Doc        string               `json:"doc"`
		Sources    []store.Reference    `json:"sources"`
		FollowedBy []store.ResearchLink `json:"followed_by"`
	}
	rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/research/Q-0001", "", &got)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if got.Research.ID != "Q-0001" || got.Doc == "" || len(got.Sources) != 1 || got.Sources[0].ID != "R-0001" ||
		len(got.FollowedBy) != 1 || got.FollowedBy[0].ID != "Q-0002" {
		t.Fatalf("detail = %+v", got)
	}
	// F-0751 crit. 6: the detail carries the errata.
	if err := store.AppendErrata(repoDir, "Q-0001", "A leitura foi parcial.", "local", time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var corrected struct{ Errata string }
	doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/research/Q-0001", "", &corrected)
	if !strings.Contains(corrected.Errata, "A leitura foi parcial.") {
		t.Fatalf("errata = %q", corrected.Errata)
	}
	rec = doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/research/Q-0002", "", &got)
	if !strings.Contains(compactBody(rec.Body.String()), `"sources":[]`) || !strings.Contains(compactBody(rec.Body.String()), `"followed_by":[]`) {
		t.Fatalf("empty sources/followed_by must be [], body: %s", rec.Body.String())
	}
}

// F-0549 crit. 8
func TestResearchDetailNotFound(t *testing.T) {
	repoDir, projDir := newBackend(t)
	var got map[string]string
	rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/research/Q-9999", "", &got)
	if rec.Code != http.StatusNotFound || got["error"] != "research not found" {
		t.Fatalf("status = %d, error = %q", rec.Code, got["error"])
	}
}

// F-0670 crit. 6: the detail carries writes — the author stamp of the
// research.created event with its effort — and [] (never null) for a research
// made before the stamp.
func TestResearchDetailWrites(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedResearch(t, repoDir)
	if err := store.AppendEvent(repoDir, domain.NewEvent("Q-0001", "research.created", map[string]string{
		"provider": "anthropic", "model": "claude-opus-5-5", "effort": "high", "source": "transcript", "session": "s1"}, "agent:m")); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Writes []struct{ Provider, Model, Effort, Source, Session string }
	}
	rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/research/Q-0001", "", &got)
	if rec.Code != http.StatusOK || len(got.Writes) != 1 || got.Writes[0].Effort != "high" || got.Writes[0].Model != "claude-opus-5-5" || got.Writes[0].Session != "s1" {
		t.Fatalf("writes = %+v; body: %s", got.Writes, rec.Body.String())
	}
	rec = doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/research/Q-0002", "", &got)
	if !strings.Contains(compactBody(rec.Body.String()), `"writes":[]`) {
		t.Fatalf("a research with no stamp must carry writes [], body: %s", rec.Body.String())
	}
}
