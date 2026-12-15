package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0620 crit. 6, 7, 8: edit saves with the same rules, a stale version is a
// 409 carrying the current idea, and restore reopens a dropped idea.
func TestIdeaEditAndRestoreAPI(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	h := New(repoDir, projDir, "")
	var res struct {
		Idea  store.Idea `json:"idea"`
		Error string     `json:"error"`
	}
	doJSON(t, h, http.MethodPost, "/api/ideas", `{"title":"old","body":"b"}`, &res)
	read := res.Idea.UpdatedAt.Format("2006-01-02T15:04:05.999999999Z07:00")

	if rec := doJSON(t, h, http.MethodPost, "/api/ideas/I-0001/edit", `{"title":" ","updated_at":"`+read+`"}`, &res); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("blank title = %d, want 422", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/ideas/I-0001/edit", `{"title":"new","body":"nb","updated_at":"`+read+`"}`, &res); rec.Code != http.StatusOK || res.Idea.Title != "new" || res.Idea.Body != "nb" {
		t.Fatalf("edit = %d %+v", rec.Code, res.Idea)
	}
	// same version again: the idea moved on, so it is stale, with the current one back
	rec := doJSON(t, h, http.MethodPost, "/api/ideas/I-0001/edit", `{"title":"mine","updated_at":"`+read+`"}`, &res)
	if rec.Code != http.StatusConflict || res.Idea.Title != "new" || res.Error == "" {
		t.Fatalf("stale = %d %+v", rec.Code, res)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/ideas/I-0099/edit", `{"title":"x"}`, &res); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown = %d, want 404", rec.Code)
	}

	if rec := doJSON(t, h, http.MethodPost, "/api/ideas/I-0001/restore", `{}`, &res); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("restore active = %d, want 422", rec.Code)
	}
	doJSON(t, h, http.MethodPost, "/api/ideas/I-0001/drop", `{"reason":"x"}`, &res)
	if rec := doJSON(t, h, http.MethodPost, "/api/ideas/I-0001/restore", `{}`, &res); rec.Code != http.StatusOK || res.Idea.State != "active" || res.Idea.Reason != "" {
		t.Fatalf("restore = %d %+v", rec.Code, res.Idea)
	}
}

// F-0620 crit. 6: the HTTP layer holds the same rules as crits. 1 to 4 and
// pins the status each refusal gets today (all 422, nothing written).
func TestIdeaEditAPIRefusals(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	h := New(repoDir, projDir, "")
	var res struct {
		Idea  store.Idea `json:"idea"`
		Error string     `json:"error"`
	}
	for _, text := range []string{"active", "to promote", "to drop"} {
		doJSON(t, h, http.MethodPost, "/api/ideas", `{"title":"`+text+`","body":"b"}`, &res)
	}
	doJSON(t, h, http.MethodPost, "/api/ideas/I-0002/promote", `{}`, &res)
	doJSON(t, h, http.MethodPost, "/api/ideas/I-0003/drop", `{}`, &res)
	for _, c := range []struct {
		name, id, body, want string
	}{
		{"multiline title", "I-0001", `{"title":"a\nb"}`, "single line"},
		{"promoted", "I-0002", `{"title":"x"}`, "spec of"},
		{"dropped", "I-0003", `{"title":"x"}`, "dropped"},
		{"unchanged", "I-0001", `{"title":"active","body":"b"}`, "nothing changed"},
	} {
		rec := doJSON(t, h, http.MethodPost, "/api/ideas/"+c.id+"/edit", c.body, &res)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s = %d %s, want 422 with %q", c.name, rec.Code, rec.Body.String(), c.want)
		}
	}
}
