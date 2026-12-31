package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0810 crit. 1, 5: the board and the card page get the hold state, so the
// screens compute no rule, and a person holds and releases there with no quote.
func TestHoldStateAndRoute(t *testing.T) {
	repoDir, projDir, origin := newGitBackend(t) // seeds F-0001, a candidate that says nothing
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "**Nível:** padrão\n\n## Objetivo e critérios de aceitação\n\n1. QUANDO x O SISTEMA DEVE y."))
	if _, err := gitback.CommitAndPush(repoDir, "docs"); err != nil {
		t.Fatalf("CommitAndPush: %v", err)
	}
	// No key: gates.approve = review.
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte("project_id = \"p\"\nbackend = \""+filepath.ToSlash(origin)+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := New(repoDir, projDir, "")
	onHold := func() (board, page string) {
		t.Helper()
		var state struct {
			OnHold map[string]string `json:"on_hold"`
		}
		var detail struct {
			OnHold string `json:"on_hold"`
		}
		doJSON(t, h, http.MethodGet, "/api/state", "", &state)
		doJSON(t, h, http.MethodGet, "/api/features/F-0001", "", &detail)
		return state.OnHold["F-0001"], detail.OnHold
	}
	if board, page := onHold(); board != "unsaid" || page != "unsaid" {
		t.Fatalf("a candidate that says nothing: state %q, detail %q; want unsaid", board, page)
	}
	put := func(id, body string, want int) string {
		t.Helper()
		rec := doJSON(t, h, http.MethodPut, "/api/features/"+id+"/hold", body, &map[string]any{})
		if rec.Code != want {
			t.Fatalf("PUT %s %s: status %d, want %d: %s", id, body, rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
	put("F-0001", `{"on":true}`, http.StatusOK)
	if board, page := onHold(); board != "marked" || page != "marked" {
		t.Fatalf("held: state %q, detail %q; want marked", board, page)
	}
	// The screen words what is missing by its code.
	if out := put("F-0001", `{"on":false}`, http.StatusOK); !strings.Contains(out, `"code": "spec-unreviewed"`) {
		t.Fatalf("the release names no code: %s", out)
	}
	if board, page := onHold(); board != "" || page != "" {
		t.Fatalf("released: state %q, detail %q; want nothing", board, page)
	}
	if f, _ := store.LoadFeature(repoDir, "F-0001"); f.Hold == nil || f.Hold.On {
		t.Fatalf("hold = %+v, want released", f.Hold)
	}
	put("F-0001", `{}`, http.StatusBadRequest)
	put("F-0099", `{"on":true}`, http.StatusNotFound)
	put("F-0099", `{"on":false}`, http.StatusNotFound)
	if rec := doJSONWith(t, h, http.MethodPut, "/api/features/F-0001/hold", `{"on":true}`, crossOrigin, &map[string]any{}); rec.Code != http.StatusForbidden {
		t.Fatalf("another origin: status %d", rec.Code)
	}
	f, _ := store.LoadFeature(repoDir, "F-0001")
	f.State = domain.StateImplemented
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "implemented"); err != nil {
		t.Fatalf("CommitAndPush: %v", err)
	}
	put("F-0001", `{"on":true}`, http.StatusConflict)
}
