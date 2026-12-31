package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
)

// F-0821 crit. 4, 8: an announcement recorded while the server is up is in its
// next board state and card page, with the start time, and an answer takes it
// off.
func TestRunningChecksInPayloads(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t) // seeds F-0001, a candidate
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "Algo real quebra."))
	if _, err := gitback.CommitAndPush(repoDir, "docs"); err != nil {
		t.Fatal(err)
	}
	h := New(repoDir, projDir, "")
	read := func() (board map[string][]app.RunningCheck, page []app.RunningCheck) {
		t.Helper()
		var state struct {
			Running map[string][]app.RunningCheck `json:"running_checks"`
		}
		var detail struct {
			Running []app.RunningCheck `json:"running_checks"`
		}
		doJSON(t, h, http.MethodGet, "/api/state", "", &state)
		doJSON(t, h, http.MethodGet, "/api/features/F-0001", "", &detail)
		return state.Running, detail.Running
	}
	if board, page := read(); len(board) != 0 || len(page) != 0 {
		t.Fatalf("before: %v %v", board, page)
	}
	if err := app.StartSpecReview(repoDir, projDir, "F-0001"); err != nil {
		t.Fatal(err)
	}
	board, page := read()
	for what, got := range map[string][]app.RunningCheck{"board": board["F-0001"], "page": page} {
		if len(got) != 1 || got[0].Kind != app.KindSpecReview || time.Since(got[0].At) > time.Hour {
			t.Errorf("%s = %+v", what, got)
		}
	}
	if _, err := app.RecordSpecReview(repoDir, projDir, "F-0001", app.SpecReviewRound{Verdict: app.ReviewRequestChanges, Findings: "no"}); err != nil {
		t.Fatal(err)
	}
	if board, page := read(); len(board) != 0 || len(page) != 0 {
		t.Errorf("answered: %v %v", board, page)
	}
}
