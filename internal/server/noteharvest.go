package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/app"
)

// The harvest routes (F-0576) read the agent's local memory, so they are
// local-ui only (remote=false). The folder is always the project's own: the
// body never names a path, only an item the listing shows.

// handleHarvestList is GET /api/notes/harvest: {"dir", "items"}.
func handleHarvestList(w http.ResponseWriter, repoDir, projDir string) {
	mem, err := app.HarvestMemoryDir(projDir, "")
	if err != nil {
		writeJSON(w, http.StatusNotFound, errorBody(err.Error()))
		return
	}
	items, err := app.ListHarvest(repoDir, filepath.Dir(repoDir), mem)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	if items == nil {
		items = []app.HarvestItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"dir": mem, "items": items})
}

type harvestRequest struct {
	File       string   `json:"file"`
	Title      string   `json:"title"`
	Facets     []string `json:"facets"`
	Components []string `json:"components"`
	Gist       string   `json:"gist"`
	When       []string `json:"when"`
	Force      bool     `json:"force"`
}

// handleHarvestTake is POST /api/notes/harvest: 201 {"note"}, 409 for the
// duplicate guard, 422 for every other refusal.
func handleHarvestTake(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	var req harvestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	mem, err := app.HarvestMemoryDir(projDir, "")
	if err != nil {
		writeJSON(w, http.StatusNotFound, errorBody(err.Error()))
		return
	}
	n, err := app.TakeHarvest(repoDir, projDir, filepath.Dir(repoDir), mem, req.File, app.HarvestTake{
		Title: req.Title, Facets: req.Facets, Components: req.Components, When: req.When, Gist: req.Gist, Force: req.Force})
	switch {
	case errors.Is(err, app.ErrHarvestNotRemembered): // the note exists: not a failure
		writeJSON(w, http.StatusCreated, map[string]any{"note": n, "warning": err.Error()})
	case errors.Is(err, app.ErrSimilarExists):
		writeJSON(w, http.StatusConflict, dupConflictBody(err))
	case err != nil:
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusCreated, map[string]any{"note": n})
	}
}

// handleHarvestLeave is POST /api/notes/harvest/leave, body {"file"}.
func handleHarvestLeave(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	var req harvestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	mem, err := app.HarvestMemoryDir(projDir, "")
	if err != nil {
		writeJSON(w, http.StatusNotFound, errorBody(err.Error()))
		return
	}
	if err := app.LeaveHarvest(repoDir, filepath.Dir(repoDir), mem, req.File); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
