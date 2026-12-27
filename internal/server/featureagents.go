package server

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// handleFeatureAgents serves the sessions of this machine that worked on card
// id, with where each one is (F-0486). Local only: it carries session ids,
// folders and the resume command.
func handleFeatureAgents(w http.ResponseWriter, repoDir, projectID, id string) {
	sessions, err := cardSessions(repoDir, projectID, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("feature not found: "+id))
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
	}
}

func cardSessions(repoDir, projectID, id string) ([]app.EntitySession, error) {
	if !domain.IsFeatureID(id) {
		return nil, fmt.Errorf("%w: not a feature id: %s", store.ErrNotFound, id)
	}
	if _, err := store.LoadFeature(repoDir, id); err != nil {
		return nil, err
	}
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return nil, err
	}
	// Claude Code's transcripts and Cursor's agent-transcripts (F-0513).
	return app.EntitySessions(cacheDir, repoDir, id, app.CostRoots(), cost.CursorRoots())
}
