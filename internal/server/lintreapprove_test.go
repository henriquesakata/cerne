package server

import (
	"net/http"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0726 crit. 6: re-approving carries the version of the spec that was on
// screen; a spec that moved since is refused and stays unapproved.
func TestReapproveRefusesASpecThatMoved(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	h := New(repoDir, projDir, "")
	write := func(body string) {
		writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", body))
		commitBackend(t, repoDir)
	}
	approve := func(body string) int {
		return doJSON(t, h, http.MethodPost, "/api/features/F-0001/transition", body, &map[string]any{}).Code
	}
	seen := func() string {
		var d struct {
			Delta struct {
				Digest string `json:"digest"`
			} `json:"approval_delta"`
		}
		if rec := doJSON(t, h, http.MethodGet, "/api/features/F-0001", "", &d); rec.Code != http.StatusOK {
			t.Fatalf("detail = %d", rec.Code)
		}
		return d.Delta.Digest
	}
	write("versão aprovada")
	if code := approve(`{"action":"approve"}`); code != http.StatusOK {
		t.Fatalf("approve = %d", code)
	}
	write("o que a pessoa leu")
	read := seen()
	if read == "" {
		t.Fatal("the delta carries no digest")
	}
	write("mudou de novo depois de lida")
	if code := approve(`{"action":"approve","from":"approved","seen_spec":"` + read + `"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("approve of an unseen spec = %d, want 422", code)
	}
	if seen() == "" {
		t.Fatal("the unseen spec was approved")
	}
	if code := approve(`{"action":"approve","from":"approved","seen_spec":"` + seen() + `"}`); code != http.StatusOK {
		t.Errorf("approve of the spec on screen = %d, want 200", code)
	}
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil || f.State != domain.StateApproved || seen() != "" {
		t.Errorf("after: %v %v, delta %q", f.State, err, seen())
	}
}
