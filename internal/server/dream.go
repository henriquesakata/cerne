package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/harness"
)

// The dream routes (F-0618) are local-ui only: they read this machine's
// personal queue, and accepting an instruction proposal edits the working tree.
// The screen is a person's act, so no agent gate applies here.

// handleDreamList is GET /api/dream/proposals: {"proposals","accepted",
// "rejected"}, the open ones as a person decides them, the stale last, and how
// many were decided (app.DreamQueue).
func handleDreamList(w http.ResponseWriter, repoDir, projDir string) {
	instr, _ := harness.ProjectInstructionFiles(projDir)
	q, err := app.DreamQueueOf(repoDir, projDir, filepath.Dir(repoDir), instr)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	if q.Proposals == nil {
		q.Proposals = []app.DreamView{}
	}
	writeJSON(w, http.StatusOK, q)
}

// handleDreamDecided is GET /api/dream/decided: {"proposals"}, the accepted
// and the rejected ones, the newest decision first (F-0738). It is apart from
// the open ones because every screen reads those.
func handleDreamDecided(w http.ResponseWriter, repoDir string) {
	views, err := app.DreamDecidedViews(repoDir, filepath.Dir(repoDir))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	if views == nil {
		views = []app.DreamView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposals": views})
}

// dreamDecisionStatus maps a refusal to its HTTP status.
func dreamDecisionStatus(err error) int {
	switch {
	case errors.Is(err, app.ErrDreamUnknown):
		return http.StatusNotFound
	case errors.Is(err, app.ErrDreamDecided), errors.Is(err, app.ErrDreamStale), errors.Is(app.Refusals(err)[0], app.ErrSimilarExists):
		return http.StatusConflict
	}
	return http.StatusUnprocessableEntity
}

// handleDreamAccept is POST /api/dream/proposals/{n}/accept: 200
// {"proposal","id","diff","memory_dir","edit","also","record"}. The body is {"keep","module",
// "capability"}: module and capability are the ones of the card a check opens
// (B-0169, B-0170), and keep is the side
// that holds of a contradiction (F-0735), or "both" (F-0740), whose second new
// note is "also".
func handleDreamAccept(w http.ResponseWriter, r *http.Request, repoDir, projDir, num string) {
	if _, _, err := app.ParseDreamRef(num); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody(err.Error()))
		return
	}
	instr, err := harness.ProjectInstructionFiles(projDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	var req struct {
		Keep       string `json:"keep"`
		Module     string `json:"module"`
		Capability string `json:"capability"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req) // most kinds take no answer
	got, err := app.AcceptDream(repoDir, projDir, filepath.Dir(repoDir), instr, num, req.Keep, req.Module, req.Capability)
	if err != nil {
		writeJSON(w, dreamDecisionStatus(err), errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposal": got.Proposal, "id": got.ID, "diff": got.Diff, "memory_dir": got.MemoryDir, "edit": got.Edit, "also": got.Also, "record": got.Record})
}

// handleDreamReject is POST /api/dream/proposals/{n}/reject, body {"reason"}.
func handleDreamReject(w http.ResponseWriter, r *http.Request, repoDir, projDir, num string) {
	if _, _, err := app.ParseDreamRef(num); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody(err.Error()))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req) // the reason is optional
	p, err := app.RejectDream(repoDir, projDir, filepath.Dir(repoDir), num, req.Reason)
	if err != nil {
		writeJSON(w, dreamDecisionStatus(err), errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposal": p})
}
