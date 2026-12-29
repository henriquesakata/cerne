package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// Ideas API (F-0312): thin handlers over app.*Idea — the same functions the
// CLI calls (D-0007), so both surfaces share one contract.

type ideaResponse struct {
	Idea store.Idea `json:"idea"`
}

// handleIdeas lists the ideas of ?state=&component=&search= (F-0419): no state
// is the active ones, all every one — the same selection, in the same order,
// as `cerne idea list --json` with those filters.
func handleIdeas(w http.ResponseWriter, r *http.Request, repoDir string) {
	q := r.URL.Query()
	ideas, err := app.ListIdeas(repoDir, app.IdeaFilter{State: q.Get("state"), Component: q.Get("component"), Search: q.Get("search")})
	if errors.Is(err, app.ErrIdeaStateInvalid) {
		writeJSON(w, http.StatusBadRequest, errorBody(err.Error()))
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	// F-0389: each idea carries the external sources that informed it, and
	// (F-0718) the research that tested it, read once for the whole list.
	research, err := store.LoadReadableResearch(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	type ideaWithSources struct {
		store.Idea
		InformedBy []store.Reference `json:"informed_by"`
		Research   []store.Research  `json:"research"`
	}
	out := make([]ideaWithSources, 0, len(ideas))
	for _, i := range ideas {
		refs, err := informedByRefs(repoDir, i.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
			return
		}
		qs := app.NewestInforming(research, i.ID)
		if qs == nil {
			qs = []store.Research{}
		}
		out = append(out, ideaWithSources{i, refs, qs})
	}
	writeJSON(w, http.StatusOK, struct {
		Ideas []ideaWithSources `json:"ideas"`
	}{out})
}

func handleCreateIdea(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	if !sameOriginJSON(r) { // C5: a write route, same guard as the chat (F-0323 C2)
		writeJSON(w, http.StatusForbidden, errorBody("cross-origin or non-JSON request refused"))
		return
	}
	var req struct {
		Title      string   `json:"title"`
		Body       string   `json:"body"`
		Facets     []string `json:"facets"`
		Components []string `json:"components"`
		Token      string   `json:"token"` // C2: per submission, reused by "Tentar de novo"
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	i, err := app.CreateIdea(repoDir, projDir, req.Title, req.Body, req.Facets, req.Components, req.Token, false)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error())) // blank text, unknown facet
		return
	}
	writeJSON(w, http.StatusCreated, ideaResponse{i})
}

func handleDropIdea(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	if !sameOriginJSON(r) { // C5: a write route, same guard as the chat (F-0323 C2)
		writeJSON(w, http.StatusForbidden, errorBody("cross-origin or non-JSON request refused"))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	i, err := app.DropIdea(repoDir, projDir, id, req.Reason)
	if err != nil {
		writeIdeaError(w, err, repoDir, id)
		return
	}
	writeJSON(w, http.StatusOK, ideaResponse{i})
}

func handlePromoteIdea(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	if !sameOriginJSON(r) { // C5: a write route, same guard as the chat (F-0323 C2)
		writeJSON(w, http.StatusForbidden, errorBody("cross-origin or non-JSON request refused"))
		return
	}
	var req struct {
		Module string `json:"module"`
		Force  bool   `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	i, f, err := app.PromoteIdea(repoDir, projDir, id, app.PromoteOptions{Module: req.Module, Force: req.Force})
	if err != nil {
		writeIdeaError(w, err, repoDir, id)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Idea    store.Idea    `json:"idea"`
		Feature store.Feature `json:"feature"`
	}{i, f})
}

// handleIdeaToNote turns an active idea into an active note (F-0571), the act
// `note new --from-idea` runs: everything is inherited from the idea.
func handleIdeaToNote(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	if !sameOriginJSON(r) {
		writeJSON(w, http.StatusForbidden, errorBody("cross-origin or non-JSON request refused"))
		return
	}
	i, n, err := app.NoteFromIdea(repoDir, projDir, id, app.NoteFromIdeaOptions{})
	if err != nil {
		writeIdeaError(w, err, repoDir, id)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Idea store.Idea `json:"idea"`
		Note store.Note `json:"note"`
	}{i, n})
}

// handleUnpromoteIdea undoes a promotion (B-0076): the idea active again, its
// candidate rejected; the refusals come as 422 with the CLI's message.
func handleUnpromoteIdea(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	if !sameOriginJSON(r) {
		writeJSON(w, http.StatusForbidden, errorBody("cross-origin or non-JSON request refused"))
		return
	}
	i, f, err := app.UnpromoteIdea(repoDir, projDir, id)
	if err != nil {
		writeIdeaError(w, err, repoDir, id)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Idea    store.Idea    `json:"idea"`
		Feature store.Feature `json:"feature"`
	}{i, f})
}

// writeIdeaError maps a drop/promote/unpromote failure: unknown id 404, the created
// feature's duplicate guard 409 (F-0147 shape), anything else — a closed idea,
// a missing module — 422 with the message the CLI prints.
func writeIdeaError(w http.ResponseWriter, err error, repoDir, id string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody(err.Error()))
	case errors.Is(err, app.ErrIdeaStale):
		body := map[string]any{"error": err.Error()}
		if i, lerr := store.LoadIdea(repoDir, id); lerr == nil {
			body["idea"] = i // the newer version, so the screen can offer to reload it
		}
		writeJSON(w, http.StatusConflict, body)
	case errors.Is(app.Refusals(err)[0], app.ErrSimilarExists):
		writeJSON(w, http.StatusConflict, dupConflictBody(err))
	default:
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
	}
}

// handleEditIdea (F-0620): updated_at is the version the screen read; a newer
// one is a 409 carrying the current idea.
func handleEditIdea(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	if !sameOriginJSON(r) {
		writeJSON(w, http.StatusForbidden, errorBody("cross-origin or non-JSON request refused"))
		return
	}
	var req struct {
		Title     *string    `json:"title"`
		Body      *string    `json:"body"`
		UpdatedAt *time.Time `json:"updated_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	i, err := app.EditIdea(repoDir, projDir, id, req.Title, req.Body, req.UpdatedAt)
	if err != nil {
		writeIdeaError(w, err, repoDir, id)
		return
	}
	writeJSON(w, http.StatusOK, ideaResponse{i})
}

func handleRestoreIdea(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	if !sameOriginJSON(r) {
		writeJSON(w, http.StatusForbidden, errorBody("cross-origin or non-JSON request refused"))
		return
	}
	i, err := app.RestoreIdea(repoDir, projDir, id)
	if err != nil {
		writeIdeaError(w, err, repoDir, id)
		return
	}
	writeJSON(w, http.StatusOK, ideaResponse{i})
}
