package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// roastResponse mirrors generateDiagramResponse: delegation mode signals
// needs_provider instead of failing, so the UI can explain what to configure.
type roastResponse struct {
	Generated     bool   `json:"generated"`
	NeedsProvider bool   `json:"needs_provider"`
	Partial       bool   `json:"partial"`
	Report        string `json:"report,omitempty"`
}

// roastRequest carries the target document (F-0275). An absent or empty doc
// means "spec", the only one left: "plan" is refused (F-0803) and anything else
// is a client error, so a typo never quietly judges the wrong document.
type roastRequest struct {
	Doc string `json:"doc"`
}

// handleRoast (F-0271/F-0277): explicit trigger only — runs three fresh-context
// critic personas over the feature's spec, persists the round as its own
// artifact next to the candidate, and returns it. The roast never approves or
// rejects; the human gate consumes the findings.
func handleRoast(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	var req roastRequest
	// An empty body is the spec roast, same as {} — the F-0271 contract.
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, errorBody(err.Error()))
		return
	}
	switch req.Doc {
	case "", "spec":
	case "plan":
		writeJSON(w, http.StatusGone, errorBody("the plan roast was removed: only the spec is roasted"))
		return
	default:
		writeJSON(w, http.StatusBadRequest, errorBody("roast: unknown doc target "+req.Doc+" (spec)"))
		return
	}

	f, err := store.LoadFeature(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("feature not found"))
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	switch f.State {
	case domain.StateDone, domain.StateRejected, domain.StateSuperseded:
		writeJSON(w, http.StatusConflict, errorBody("feature is terminal — nothing to roast"))
		return
	}

	specBytes, err := os.ReadFile(app.FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusConflict, errorBody("feature has no spec to roast"))
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}

	cfg, _, err := project.LoadConfig(projDir)
	// No project config at all is genuinely "no provider configured"; a
	// .cernerc that exists and fails to parse is a config error. Reporting
	// both as needs_provider sends the user to the wrong place.
	if err != nil && !errors.Is(err, project.ErrNoProject) {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	if llm.ResolveMode(cfg.LLM.Mode) == llm.ModeDelegation {
		writeJSON(w, http.StatusOK, roastResponse{Generated: false, NeedsProvider: true})
		return
	}
	prov, err := llm.NewProvider(cfg.LLM)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}

	rep := app.RunRoast(r.Context(), prov, store.DocsLanguage(repoDir), id, f.Title, string(specBytes), cfg.Agent.ChatTimeoutOrDefault())
	// A round where no critic finished is a cancelled request or a dead
	// provider, not a judgment — persisting it would overwrite a good report
	// with committed garbage.
	if rep.AllFailed() {
		writeJSON(w, http.StatusBadGateway, errorBody("roast: no critic finished ("+rep.FirstErr()+")"))
		return
	}
	md := app.FormatRoastReport(rep)
	// One artifact per round (F-0277): the nanosecond stamp keeps names unique
	// and lexically sortable; earlier rounds survive as history.
	name := "roast-" + rep.At.Format("20060102T150405.000000000Z") + ".md"
	if err := app.SaveArtifact(repoDir, projDir, id, name, []byte(md)); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, roastResponse{Generated: true, Partial: rep.Partial, Report: md})
}
