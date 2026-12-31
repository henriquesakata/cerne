package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// The write queue on the home page (F-0806): the set aside requests, with
// retry and discard.

// openQueue starts the queue's process; the command that hosts the panel hands
// it in (UIHost.OpenQueue).
var openQueue = func(projDir, repoDir string) {}

// setAsideWrites is the requests the backend refused; nil with none or with a
// queue that cannot be read.
func setAsideWrites(repoDir string) []app.QueuedRequest {
	all, _ := app.QueuedRequests(repoDir)
	return slices.DeleteFunc(all, func(r app.QueuedRequest) bool { return r.Aside == "" })
}

// handleQueued resolves one request with resolve, then opens the queue's
// process when something is left waiting.
func handleQueued(w http.ResponseWriter, projDir, repoDir string, resolve func() error) {
	err := resolve()
	if app.QueueDue(repoDir, time.Now()) {
		openQueue(projDir, repoDir)
	}
	out := map[string]bool{"ok": true}
	if errors.Is(err, app.ErrAlreadyWritten) {
		out["already_written"], err = true, nil
	}
	writeAnswer(w, out, err)
}

// queueRoutes resolve a set aside request; local only.
func queueRoutes() []dataRoute {
	return []dataRoute{
		{"POST", "/queue/{code}/retry", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleQueued(w, projDir, repoDir, func() error { return app.RetryQueued(repoDir, r.PathValue("code")) })
		}},
		{"POST", "/queue/{code}/drop", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleQueued(w, projDir, repoDir, func() error { return app.DropQueued(repoDir, r.PathValue("code")) })
		}},
	}
}

// hubFor is the hub of the panel that host runs, with what only it can do.
func hubFor(ctx context.Context, host UIHost) *multiHub {
	if host.OpenQueue != nil {
		openQueue = host.OpenQueue
	}
	return newMultiHub(ctx.Done())
}
