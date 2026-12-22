package server

import (
	"net/http"
	"strconv"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// handleDashboard is GET /api/dashboard?days=N (F-0708): 7, 28 or 90, 28 when
// absent.
func handleDashboard(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	days := 28
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || (n != 7 && n != 28 && n != 90) {
			writeJSON(w, http.StatusBadRequest, errorBody("days must be 7, 28 or 90"))
			return
		}
		days = n
	}
	rep, err := app.Dashboard(repoDir, projDir, time.Now(), days)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, rep)
}
