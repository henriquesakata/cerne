package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// experiencesDefaultLimit is how many experiences the list reads in full.
const experiencesDefaultLimit = 50

// handleExperiences serves the Experiências screen (F-0697): ?q= searches the
// experiences only, ?component= filters by component, ?limit= caps the items
// (the total stays whole). Read-only; the index is the derived store.
func handleExperiences(w http.ResponseWriter, r *http.Request, repoDir, projectID string) {
	v := r.URL.Query()
	limit := experiencesDefaultLimit
	if n, err := strconv.Atoi(v.Get("limit")); err == nil && n > 0 {
		limit = n
	}
	dbPath, err := ensureIndex(repoDir, projectID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	rep, err := app.Experiences(repoDir, dbPath, strings.TrimSpace(v.Get("q")), v.Get("component"), limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// handleExperience serves one card's experience whole; 404 when it has none.
func handleExperience(w http.ResponseWriter, repoDir, id string) {
	if !domain.IsFeatureID(id) {
		writeJSON(w, http.StatusNotFound, errorBody("not a feature id: "+id))
		return
	}
	d, err := app.ExperienceOf(repoDir, id)
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, app.ErrNoExperience):
		writeJSON(w, http.StatusNotFound, errorBody("no experience for "+id))
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusOK, d)
	}
}
