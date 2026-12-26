package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func getExperiences(t *testing.T, repoDir, projDir, target string) (int, app.ExperiencesReport) {
	t.Helper()
	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, target, nil))
	var r app.ExperiencesReport
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return rec.Code, r
}

// F-0697 crit. 4: GET /api/experiences lists the delivered cards newest first,
// filters by text and component, and GET /api/experiences/{id} opens one whole.
func TestExperiencesAPI(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	repoDir, projDir := t.TempDir(), t.TempDir()
	seedCosts(t, repoDir, []costSeed{
		{id: "F-0001", completed: costDay(9, 29), level: "leve", gauntlet: "Barra: x\nRodada 1 — derrota: \"o juiz preferiu o outro\"",
			report: &cost.Report{ID: "F-0001", Counters: cost.Counters{Input: 5}, Messages: 1, Sessions: 1}},
		{id: "F-0002", completed: costDay(10, 3), level: "padrão", gauntlet: "Barra: x\nRodada 1 — vitória: \"ok\"",
			report: &cost.Report{ID: "F-0002", Counters: cost.Counters{Input: 5}, Messages: 1, Sessions: 1}},
		{id: "F-0003", completed: costDay(10, 4)}, // nothing measured beyond its completion
	})
	for id, comp := range map[string]string{"F-0001": "cli", "F-0002": "app"} {
		f, _ := store.LoadFeature(repoDir, id)
		f.Components = []string{comp}
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
	}
	ev := domain.Event{ID: "e1", EntityID: "F-0002", Type: "gauntlet.critic_pass", At: costDay(10, 3),
		Payload: map[string]string{"pass": "1", "majors": "2", "fixed": `["atribuicaounica"]`, "refuted": "[]", "limits": "[]"}}
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}

	// F-0752 crit. 9: the lessons page of the component asked for, and only then.
	writeWiki(t, repoDir, "lessons/app", "---\ncerne_wiki: lessons/app\nsources: [F-0002]\nwritten_at: 2026-10-05T00:00:00Z\n---\n\n# Lessons of app\n")
	for comp, want := range map[string]bool{"app": true, "cli": false, "": false} {
		_, rep := getExperiences(t, repoDir, projDir, "/api/experiences?component="+comp)
		if (rep.Lessons != nil) != want || want && (rep.Lessons.Component != "app" || rep.Lessons.WrittenAt.Day() != 5 || rep.Lessons.Cards != 1) {
			t.Errorf("component %q: lessons = %+v", comp, rep.Lessons)
		}
	}

	code, all := getExperiences(t, repoDir, projDir, "/api/experiences")
	if code != 200 || all.Total != 2 || all.Items[0].ID != "F-0002" || all.Items[1].ID != "F-0001" {
		t.Fatalf("list = %d %+v", code, all)
	}
	if it := all.Items[1]; it.RoundsLost == nil || *it.RoundsLost != 1 || it.LastLoss != "o juiz preferiu o outro" || it.Level != "leve" {
		t.Errorf("item = %+v", it)
	}
	if _, r := getExperiences(t, repoDir, projDir, "/api/experiences?q="+url.QueryEscape("atribuicaounica")); len(r.Items) != 1 || r.Items[0].ID != "F-0002" {
		t.Errorf("q = %+v", r)
	}
	if _, r := getExperiences(t, repoDir, projDir, "/api/experiences?component=cli"); len(r.Items) != 1 || r.Items[0].ID != "F-0001" {
		t.Errorf("component = %+v", r)
	}
	if _, r := getExperiences(t, repoDir, projDir, "/api/experiences?limit=1"); len(r.Items) != 1 || r.Total != 2 {
		t.Errorf("limit = %+v", r)
	}
	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/experiences/F-0002", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "atribuicaounica") {
		t.Errorf("detail = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/experiences/F-0404", nil))
	if rec.Code != 404 {
		t.Errorf("unknown = %d", rec.Code)
	}
}

// F-0697 crit. 4: an id that is not a feature id is a 404, never a read of a path.
func TestExperienceInvalidID(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	repoDir := t.TempDir()
	for _, id := range []string{"../x", "N-0001", "x", "F-0001/../../x", "F-0001/.."} {
		rec := httptest.NewRecorder()
		handleExperience(rec, repoDir, id) // the handler itself: the mux may clean a path first
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404: %s", id, rec.Code, rec.Body.String())
		}
	}
}
