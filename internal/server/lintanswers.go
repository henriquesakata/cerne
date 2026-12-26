package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The person's answers to a lint finding (F-0726). The question's wording is
// the screen's; the server only says which answers exist and what they act on.

// ruleAnswers are the answers of each of the person's rules. Every one can
// also be deferred.
var ruleAnswers = map[string][]string{
	lint.RuleStaleNote:                {"keep", "retire"},
	lint.RuleStaleDecision:            {"keep", "retire"},
	lint.RuleReviewDue:                {"keep", "retire"},
	lint.RuleDirectionBehind:          {"keep"},
	lint.RuleDuplicateLive:            {"retire"},
	lint.RuleStalePending:             {"resolve", "drop"},
	lint.RuleInstructionInContent:     {"ack", "retire"},
	lint.RuleStaleReady:               {"accept", "send-back"},
	lint.RuleOpenClarification:        {"answer"},
	lint.RuleSpecChangedAfterApproval: {"reapprove", "backlog"},
}

// offerAnswers fills what the screen needs to ask about f.
func offerAnswers(repoDir string, f lint.Finding, out *lintFinding) {
	out.Answers = ruleAnswers[f.Rule]
	if f.Rule == lint.RuleDirectionBehind && f.Fix == "" { // two directions: keeping one settles nothing
		out.Answers = nil
	}
	ids := []string{f.Entity}
	switch {
	case f.Rule == lint.RuleStalePending: // Entity is the pending's origin
		ids = []string{strings.TrimSuffix(path.Base(f.File), ".json")}
	case f.Related != "":
		ids = strings.Fields(f.Related)
	}
	for _, id := range ids {
		out.Targets = append(out.Targets, lintTarget{ID: id, Title: entityTitle(repoDir, id)})
	}
	// Retiring a runbook has no answer here.
	if f.Rule == lint.RuleReviewDue && strings.HasPrefix(f.Entity, "RB-") {
		out.Answers = []string{"keep"}
	}
}

// entityTitle is the title of id, "" when it cannot be read: the screen then
// shows the id.
func entityTitle(repoDir, id string) string {
	switch prefix, _, _ := strings.Cut(id, "-"); prefix {
	case "N":
		n, _ := store.LoadNote(repoDir, id)
		return n.Title
	case "D":
		d, _ := store.LoadDecision(repoDir, id)
		return d.Title
	case "R":
		r, _ := store.LoadReference(repoDir, id)
		return r.Title
	case "RB":
		rb, _ := store.LoadRunbook(repoDir, id)
		return rb.Title
	case "P":
		p, _ := store.LoadPending(repoDir, id)
		return p.Title
	}
	if domain.IsFeatureID(id) {
		f, _ := store.LoadFeature(repoDir, id)
		return f.Title
	}
	return ""
}

// handleRetire runs a write that needs the reason the person typed: none, no
// write.
func handleRetire(w http.ResponseWriter, r *http.Request, run func(reason string) (any, error)) {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, errorBody("reason must not be empty"))
		return
	}
	out, err := run(strings.TrimSpace(req.Reason))
	writeAnswer(w, out, err)
}

// writeAnswer answers with what was written, or the refusal the CLI prints.
func writeAnswer(w http.ResponseWriter, out any, err error) {
	switch {
	case errors.Is(err, app.ErrHumanGate):
		writeJSON(w, http.StatusForbidden, errorBody(err.Error()))
	case err != nil:
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

func handleLintAck(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	var req struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	// app.AckInstruction holds both refusals: the agent and the empty reason.
	err := app.AckInstruction(repoDir, projDir, req.ID, req.Reason)
	writeAnswer(w, map[string]string{"id": req.ID}, err)
}

// deferFor is how long a deferred finding stays off the top of the Lint screen.
const deferFor = 30 * 24 * time.Hour

// deferral is one "Later" answer, kept in the project's cache: it hides the
// finding on this computer only and never from 'cerne lint'.
type deferral struct {
	Rule   string    `json:"rule"`
	Entity string    `json:"entity"`
	File   string    `json:"file,omitempty"`
	Detail string    `json:"detail,omitempty"`
	At     time.Time `json:"at"`
}

type deferrals []deferral

var deferMu sync.Mutex

func deferralsPath(repoDir string) string {
	return filepath.Join(filepath.Dir(repoDir), "lint-deferred.json")
}

// deferralOf keys a finding. Detail only tells apart the questions of one
// document: elsewhere it may carry an age that changes every day.
func deferralOf(rule, entity, file, detail string) deferral {
	if rule != lint.RuleOpenClarification {
		detail = ""
	}
	return deferral{Rule: rule, Entity: entity, File: file, Detail: detail}
}

func (d deferral) same(o deferral) bool {
	return d.Rule == o.Rule && d.Entity == o.Entity && d.File == o.File && d.Detail == o.Detail
}

// readDeferrals returns the deferrals still running; an unreadable file is an
// empty one.
func readDeferrals(repoDir string) deferrals {
	data, err := os.ReadFile(deferralsPath(repoDir))
	if err != nil {
		return nil
	}
	var all deferrals
	if json.Unmarshal(data, &all) != nil {
		return nil
	}
	return slices.DeleteFunc(all, func(d deferral) bool { return lintNow().Sub(d.At) >= deferFor })
}

func (ds deferrals) hides(f lint.Finding) bool {
	key := deferralOf(f.Rule, f.Entity, f.File, f.Detail)
	return slices.ContainsFunc(ds, key.same)
}

func handleLintDefer(w http.ResponseWriter, r *http.Request, repoDir string) {
	var req deferral
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || lint.Owner(req.Rule) != lint.OwnerPerson {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	d := deferralOf(req.Rule, req.Entity, req.File, req.Detail)
	d.At = lintNow()
	deferMu.Lock()
	defer deferMu.Unlock()
	all := append(slices.DeleteFunc(readDeferrals(repoDir), d.same), d)
	data, err := json.Marshal(all)
	if err == nil {
		err = project.WriteFileAtomic(filepath.Dir(repoDir), filepath.Base(deferralsPath(repoDir)), data)
	}
	writeAnswer(w, d, err)
}
