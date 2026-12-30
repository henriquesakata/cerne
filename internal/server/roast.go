package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doccheck"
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
// means "spec" — the F-0271 callers keep working unchanged — but the default
// is explicit here rather than implied, and an unrecognized value is a client
// error: a typo must never quietly judge the wrong document.
type roastRequest struct {
	Doc string `json:"doc"`
}

// handleRoast (F-0271/F-0275/F-0277): explicit trigger only — runs three
// fresh-context critic personas over the feature's spec, or over spec+plan
// when the target is the plan, persists the round as its own artifact next to
// the candidate, and returns it. The roast never approves or rejects; the
// human gate consumes the findings.
func handleRoast(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	var req roastRequest
	// An empty body is the spec roast, same as {} — the F-0271 contract.
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, errorBody(err.Error()))
		return
	}
	if req.Doc == "" {
		req.Doc = "spec"
	}
	if req.Doc != "spec" && req.Doc != "plan" {
		writeJSON(w, http.StatusBadRequest, errorBody("roast: unknown doc target "+req.Doc+" (spec|plan)"))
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

	personas, intro, prefix := app.RoastPersonas, app.SpecRoastIntro, "roast"
	docs := []app.RoastDoc{{Label: "SPEC", Body: string(specBytes)}}
	format := app.FormatRoastReport
	planTarget := req.Doc == "plan"
	if planTarget {
		planBytes, err := os.ReadFile(app.FeatureDocPath(repoDir, id, "plan.md"))
		// A missing plan and an untouched scaffold are the same situation:
		// nothing to judge. Three model calls on boilerplate produce
		// boilerplate findings. Checked before the provider, so the answer
		// does not depend on which LLM mode the project runs.
		if err != nil || !doccheck.HasRealContent(planBytes) {
			writeJSON(w, http.StatusConflict, errorBody("feature has no real plan to roast"))
			return
		}
		personas, intro, prefix = app.PlanRoastPersonas, app.PlanRoastIntro, "plan-roast"
		docs = append(docs, app.RoastDoc{Label: "PLANO", Body: string(planBytes)})
		format = app.FormatPlanRoastReport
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
	perCritic := cfg.Agent.ChatTimeoutOrDefault()
	if planTarget {
		// Two documents double a critic's input (F-0275 criterion 3).
		perCritic = cfg.Agent.PlanRoastTimeoutOrDefault()
	}
	prov, err := llm.NewProvider(cfg.LLM)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}

	rep := app.RunRoastWith(r.Context(), prov, store.DocsLanguage(repoDir), personas, id, f.Title, intro, docs, perCritic)
	// A round where no critic finished is a cancelled request or a dead
	// provider, not a judgment — persisting it would overwrite a good report
	// with committed garbage.
	if rep.AllFailed() {
		writeJSON(w, http.StatusBadGateway, errorBody("roast: no critic finished ("+rep.FirstErr()+")"))
		return
	}
	md := format(rep)
	// One artifact per round (F-0277): the nanosecond stamp keeps names unique
	// and lexically sortable; earlier rounds survive as history. The plan
	// roast follows the same model under its own prefix (F-0275) — one
	// convention for both targets, not a single overwritten file for one.
	name := prefix + "-" + rep.At.Format("20060102T150405.000000000Z") + ".md"
	if err := app.SaveArtifact(repoDir, projDir, id, name, []byte(md)); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, roastResponse{Generated: true, Partial: rep.Partial, Report: md})
}
