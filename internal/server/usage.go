package server

import (
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// recentQueries is how many queries GET /api/usage/recent lists (F-0590).
const recentQueries = 20

// handleUsage is GET /api/usage?days=N (F-0590): N from 1 to 365, 7 when
// absent. The query and delivery logs are the cache's, beside the clone.
func handleUsage(w http.ResponseWriter, r *http.Request, repoDir string) {
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 365 {
			writeJSON(w, http.StatusBadRequest, errorBody("days must be a whole number from 1 to 365"))
			return
		}
		days = n
	}
	rep, err := app.Usage(repoDir, filepath.Dir(repoDir), time.Now(), days)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	rep.Skills.Demote = skillDemoteAvailable()
	writeJSON(w, http.StatusOK, rep)
}

// skillDemoteAvailable tells whether this build has `cerne skill demote`
// (F-0667), read from the command tree cli injects, never from a version.
func skillDemoteAvailable() bool {
	if CommandTree == nil {
		return false
	}
	cmd, _, err := CommandTree().Find([]string{"skill", "demote"})
	return err == nil && cmd.Name() == "demote"
}

// handleRecentQueries is GET /api/usage/recent: the newest queries, newest first.
func handleRecentQueries(w http.ResponseWriter, repoDir string) {
	writeJSON(w, http.StatusOK, app.RecentQueries(filepath.Dir(repoDir), recentQueries))
}
