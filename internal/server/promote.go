package server

import (
	"encoding/json"
	"net/http"

	"github.com/henriquesakata/cerne/internal/app"
)

// Promoting notes to a linked base from the Notes screen (F-0767): local-ui
// only (remote=false). It is a person's act, and the person at the form is the
// owner; the table and the write are the ones of 'cerne note promote'.

// handlePromoteTable is POST /api/notes/promote/table, body
// {"to","notes":[{"id","as"}]}: what promoting them would do.
func handlePromoteTable(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	if !localWrite(w, r) {
		return
	}
	var req struct {
		To    string            `json:"to"`
		Notes []app.PromoteNote `json:"notes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	table, err := app.PromoteRows(repoDir, projDir, req.Notes, req.To)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, table)
}

// handlePromote is POST /api/notes/promote, body {"table","force"}: table is
// the one the person saw, sent back; a row that changed is refused.
func handlePromote(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	if !localWrite(w, r) {
		return
	}
	var req struct {
		Table app.PromoteTable `json:"table"`
		Force bool             `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	results, err := app.Promote(repoDir, projDir, req.Table, req.Force)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
		return
	}
	type result struct {
		ID    string `json:"id"`
		Line  string `json:"line,omitempty"`
		Error string `json:"error,omitempty"`
	}
	out := make([]result, len(results))
	for i, res := range results {
		out[i] = result{ID: res.ID}
		if res.Err != nil {
			out[i].Error = res.Err.Error()
		} else {
			out[i].Line = res.Line(req.Table.Base)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": out})
}
