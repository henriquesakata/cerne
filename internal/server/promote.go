package server

import (
	"encoding/json"
	"errors"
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
		promoteRefused(w, err, req.To)
		return
	}
	writeJSON(w, http.StatusOK, table)
}

// handlePromote is POST /api/notes/promote, body {"table"}: the one the person
// saw, sent back with a row's force where they chose it; a row that changed is
// refused.
func handlePromote(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	if !localWrite(w, r) {
		return
	}
	var req struct {
		Table app.PromoteTable `json:"table"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	results, err := app.Promote(repoDir, projDir, req.Table)
	if err != nil {
		promoteRefused(w, err, req.Table.Base)
		return
	}
	type failure struct {
		app.PromoteFailure
		Text string `json:"text"` // the command's words, for a code the screen does not know
	}
	type result struct {
		app.PromoteResult
		Failure *failure `json:"failure,omitempty"`
	}
	out := make([]result, len(results))
	for i, res := range results {
		out[i] = result{PromoteResult: res}
		if res.Err == nil {
			continue
		}
		f := &failure{Text: res.Err.Error()}
		var why *app.PromoteError
		if errors.As(res.Err, &why) {
			f.PromoteFailure = why.PromoteFailure
		}
		out[i].Failure = f
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": out})
}

// promoteRefused answers an error that stops the whole table.
func promoteRefused(w http.ResponseWriter, err error, to string) {
	code, values := app.PromoteCode(err, to)
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": err.Error(), "code": code, "values": values})
}
