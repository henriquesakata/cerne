package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

// TestClarifyAnswerEndpointReportsApproval (F-0556 crit. 7): the answer
// endpoint returns where the answer left an approved spec's approval — kept
// for a listed option, stale for free text — and nothing for a candidate.
func TestClarifyAnswerEndpointReportsApproval(t *testing.T) { // F-0556 crit. 7
	answer := func(t *testing.T, approve bool, text string) string {
		t.Helper()
		repoDir, projDir, _ := newGitBackend(t)
		doc, raw, offset := seedOpenClarification(t, repoDir, projDir)
		if approve {
			if _, err := app.TransitionFeature(repoDir, projDir, "F-0001", domain.ActionApprove, "", "", nil); err != nil {
				t.Fatalf("approve: %v", err)
			}
		}
		var got struct {
			Approval *string `json:"approval"`
		}
		body := fmt.Sprintf(`{"doc":%q,"offset":%d,"raw":%q,"answer":%q}`, doc, offset, raw, text)
		rec := doJSON(t, New(repoDir, projDir, ""), http.MethodPost, "/api/clarify/F-0001/answer", body, &got)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s, want 200", rec.Code, rec.Body.String())
		}
		if got.Approval == nil {
			if strings.Contains(rec.Body.String(), "approval") {
				t.Fatalf("body = %s", rec.Body.String())
			}
			return ""
		}
		return *got.Approval
	}
	for _, tc := range []struct {
		name    string
		approve bool
		answer  string
		want    string
	}{
		{"listed option", true, "assincrona", "kept"},
		{"free text", true, "assincrona, com fila", "stale"},
		{"candidate", false, "assincrona", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := answer(t, tc.approve, tc.answer); got != tc.want {
				t.Fatalf("approval = %q, want %q", got, tc.want)
			}
		})
	}
}
