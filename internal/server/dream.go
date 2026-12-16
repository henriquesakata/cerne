package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/harness"
	"github.com/henriquesakata/cerne/internal/store"
)

// The dream routes (F-0618) are local-ui only: they read this machine's
// personal queue, and accepting an instruction proposal edits the working tree.
// The screen is a person's act, so no agent gate applies here.

// dreamProposalView is an open proposal with what it would change.
type dreamProposalView struct {
	store.DreamProposal
	Current string `json:"current"`
}

// handleDreamList is GET /api/dream/proposals: {"proposals"} with the open ones.
func handleDreamList(w http.ResponseWriter, repoDir, projDir string) {
	open, err := app.DreamPending(repoDir, filepath.Dir(repoDir))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	instr, _ := harness.ProjectInstructionFiles(projDir)
	views := make([]dreamProposalView, 0, len(open))
	for _, p := range open {
		views = append(views, dreamProposalView{p, app.DreamCurrent(repoDir, instr, p)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposals": views})
}

// dreamDecisionStatus maps a refusal to its HTTP status.
func dreamDecisionStatus(err error) int {
	switch {
	case errors.Is(err, app.ErrDreamUnknown):
		return http.StatusNotFound
	case errors.Is(err, app.ErrDreamDecided), errors.Is(err, app.ErrSimilarExists):
		return http.StatusConflict
	}
	return http.StatusUnprocessableEntity
}

// handleDreamAccept is POST /api/dream/proposals/{n}/accept: 200
// {"proposal","id","diff","memory_dir"}.
func handleDreamAccept(w http.ResponseWriter, repoDir, projDir, num string) {
	n, err := strconv.Atoi(num)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("not a proposal number"))
		return
	}
	instr, err := harness.ProjectInstructionFiles(projDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	got, err := app.AcceptDream(repoDir, projDir, filepath.Dir(repoDir), instr, n)
	if err != nil {
		writeJSON(w, dreamDecisionStatus(err), errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposal": got.Proposal, "id": got.ID, "diff": got.Diff, "memory_dir": got.MemoryDir})
}

// handleDreamReject is POST /api/dream/proposals/{n}/reject, body {"reason"}.
func handleDreamReject(w http.ResponseWriter, r *http.Request, repoDir, projDir, num string) {
	n, err := strconv.Atoi(num)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("not a proposal number"))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req) // the reason is optional
	p, err := app.RejectDream(repoDir, projDir, filepath.Dir(repoDir), n, req.Reason)
	if err != nil {
		writeJSON(w, dreamDecisionStatus(err), errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposal": p})
}
