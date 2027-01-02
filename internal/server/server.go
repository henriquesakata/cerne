// Package server exposes the cerne local UI: JSON API under /api plus the
// embedded front-end for every other path.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/ask"
	"github.com/henriquesakata/cerne/internal/compile"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/stats"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
	"github.com/henriquesakata/cerne/internal/version"
	"github.com/henriquesakata/cerne/ui"
)

// New returns the http.Handler serving /api/* JSON endpoints and the embedded
// UI (SPA fallback to index.html) for everything else. It is the static,
// single-project handler with no background goroutines — used by tests. Live
// `cerne ui` uses NewUIMulti (uimulti.go), which adds per-project live refresh.
func New(repoDir, projDir, projectID string) http.Handler {
	return newMux(repoDir, projDir, projectID)
}

// newMux builds the single-project route table: the /api/* data routes plus the
// embedded SPA. The live SSE stream (GET /api/stream) is served only by the
// multi-project handler (NewUIMulti); this static mux has none.
func newMux(repoDir, projDir, projectID string) http.Handler {
	mux := http.NewServeMux()
	// Single-project binder: every request resolves to the one fixed project.
	bind := func(h scopedHandler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { h(w, r, repoDir, projDir, projectID) }
	}
	mountDataRoutes(mux, "", bind, false)
	mountTelemetry(mux)
	mountPprof(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, errorBody("route not found"))
	})
	mux.Handle("/", spaHandler())
	return localOnly(mux)
}

// handleVersion returns the binary's build version (F-0129) — the same
// string `cerne --version` reports (F-0144, B-0014: a release tag in full), so the UI can show
// which build is serving it.
func handleVersion(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, map[string]string{"version": version.Short()})
}

// handleSavings returns the context-savings metric (F-0127): full corpus vs
// current projection, per kind and total, computed by materialize.ComputeStats.
func handleSavings(w http.ResponseWriter, repoDir string) {
	s, err := materialize.ComputeStats(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// handleFlowStats returns flow metrics (F-0205): lead/cycle time per
// completed feature plus median/p90 and monthly throughput, computed purely
// from the event log.
func handleFlowStats(w http.ResponseWriter, repoDir string) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	m, err := stats.Compute(events, time.Time{})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// handleProcessPerf returns the process panel (F-0321): cost per delivered
// feature, quality guard and change-marker verdicts (app.ProcessPerf).
func handleProcessPerf(w http.ResponseWriter, repoDir string) {
	r, err := app.ProcessPerf(repoDir, time.Now().UTC())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, r)
}

// handleGraph returns the deterministic entity relationship graph
// (nodes + edges) projected from the backend by app.BuildGraph.
func handleGraph(w http.ResponseWriter, repoDir string) {
	g, err := app.BuildGraph(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// stateResponse is the GET /api/state payload: the full backend state;
// filtering by feature state is the UI's job.
type stateResponse struct {
	Project    store.Project     `json:"project"`
	Features   []store.Feature   `json:"features"`
	Decisions  []store.Decision  `json:"decisions"`
	References []store.Reference `json:"references"`
	Runbooks   []store.Runbook   `json:"runbooks"`
	Notes      []store.Note      `json:"notes"`
	// NoteDeliveries is the delivery log by note id (F-0572): how many times
	// each note reached an agent and when it last did. Always present.
	NoteDeliveries map[string]app.DeliveryStat `json:"note_deliveries"`
	// UndeliveredNotes is what the note-undelivered lint warning names
	// (F-0573), for the Notes tab filter. Always present, never null.
	UndeliveredNotes []string `json:"undelivered_notes"`
	// UnreviewedNotes are the active notes an agent wrote that no person kept (F-0622).
	UnreviewedNotes []string `json:"unreviewed_notes"`
	// NoteCandidates (F-0767) is, by note id, the linked base an active note is
	// marked for; LinkedBases the names there are to promote to.
	NoteCandidates map[string]string  `json:"note_candidates,omitempty"`
	LinkedBases    []string           `json:"linked_bases,omitempty"`
	Capabilities   []store.Capability `json:"capabilities"` // F-0188: the functional taxonomy
	// OpenClarifications counts the open [ESCLARECER]/[CLARIFY] markers per live
	// entity (F-0195), so the board can flag a card waiting on the human without
	// opening it. Derived from the docs on every request — never persisted. Only
	// entities with at least one open marker; always present, never null.
	OpenClarifications map[string]int `json:"open_clarifications"`
	// ActiveWork lists the active W-items referencing each feature (F-0202), so
	// the board can flag agent collisions without a CLI round-trip. Derived on
	// every request — never persisted. Only entities with active work; always
	// present, never null.
	ActiveWork map[string][]activeWorkItem `json:"active_work"`
	// StaleApprovals lists the approved features whose spec differs from the
	// approved one (F-0318), so the board badges them. Derived on every
	// request through lint.SpecChangedAfterApproval; always present, never null.
	// OnHold (F-0810) is, by id, why a candidate waits: "marked" or "unsaid"
	// (it says nothing, under gates.approve = review). Always present.
	OnHold         map[string]string `json:"on_hold"`
	StaleApprovals []string          `json:"stale_approvals"`
	// HoldMarks (F-0811) is, by id, what each marked card's mark says, and
	// PendingHandoffs the handoff each card waits for. Both always present.
	HoldMarks       map[string]app.HoldMark `json:"hold_marks"`
	PendingHandoffs map[string]cardHandoff  `json:"pending_handoffs"`
	// RunningChecks (F-0821) is, by id, the bug check and the spec read that
	// are in progress, with when each was announced; the screen counts the age.
	RunningChecks map[string][]app.RunningCheck `json:"running_checks"`
	// PersonTurns (F-0831) is, by id, why a card waits for a person. Always
	// present.
	PersonTurns map[string]app.TurnScreen `json:"person_turns"`
	// Gauntlet is "off" when the project runs in light mode (F-0364), "on"
	// otherwise — the dashboard shows the choice.
	Gauntlet string `json:"gauntlet"`
	// FirstSteps is the first-use checklist (T-0011) derived from the event log
	// by app.FirstSteps: empty once a feature was accepted. Never persisted.
	FirstSteps []firstStep `json:"first_steps"`
	// SetAsideWrites (F-0806): the queued writes the backend refused, which the
	// home page offers to retry or discard.
	SetAsideWrites []app.QueuedRequest `json:"set_aside_writes,omitempty"`
	// Knowledge is the project.knowledge mark (F-0529): the UI then adds the
	// fixed `cerne ask` line under the steps, which the list cannot say once
	// it is empty.
	Knowledge bool `json:"knowledge"`
	// LocalBackend (F-0643) is the backend folder when it is a local repository
	// with no remote and the project did not say that is intended; empty
	// otherwise, so the Dashboard shows its notice only when it is set.
	LocalBackend string `json:"local_backend"`
}

type firstStep struct {
	Key  string `json:"key"`
	Done bool   `json:"done"`
}

// firstSteps is the checklist the log fills; with no log it is hidden.
func firstSteps(events []domain.Event, knowledge bool) []firstStep {
	steps := []firstStep{}
	if events == nil {
		return steps
	}
	for _, s := range app.FirstSteps(events, knowledge) {
		steps = append(steps, firstStep{Key: s.Key, Done: s.Done})
	}
	return steps
}

// activeWorkItem is one active W-item referencing a feature: enough to badge
// the card and name who is working it.
type activeWorkItem struct {
	ID    string `json:"id"`
	Actor string `json:"actor"`
	// Session is the first 8 characters of the session recorded on the work
	// and LastSignal (RFC3339) the newest binding of that session on this
	// machine, whatever it points to (F-0674); each omitted when unknown.
	Session    string `json:"session,omitempty"`
	LastSignal string `json:"last_signal,omitempty"`
	// Handoff is the work's pending HO- (B-0140): the card waits for someone
	// to take it, nobody holds it.
	Handoff *pendingHandoff `json:"handoff,omitempty"`
	// NoPlan says the card this item is listed under has no filled plan
	// (B-0159): the agent holds it in the queue, it did not plan it yet.
	NoPlan bool `json:"no_plan,omitempty"`
}

// pendingHandoff is what the board says of a handoff nobody took (B-0140):
// its id, when it was made (RFC3339) and the next step its giver wrote.
type pendingHandoff struct {
	ID   string `json:"id"`
	At   string `json:"at"`
	Next string `json:"next,omitempty"`
}

// activeWorkByRef groups every active work by each of its referenced entity
// ids. Best-effort by design, mirroring countOpenClarifications: a load
// failure degrades to an empty map instead of breaking the whole board.
func activeWorkByRef(repoDir string) map[string][]activeWorkItem {
	byRef := map[string][]activeWorkItem{}
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return byRef
	}
	hos, _ := app.PendingHandoffs(repoDir) // best effort, like the rest of the board
	lastSignal := map[string]time.Time{}   // newest binding file per session id
	for _, s := range app.SessionSignals(filepath.Dir(repoDir)) {
		if s.LastSignal.After(lastSignal[s.Session]) {
			lastSignal[s.Session] = s.LastSignal
		}
	}
	for _, w := range works {
		if w.State != domain.WorkActive {
			continue
		}
		item := activeWorkItem{ID: w.ID, Actor: w.Actor}
		if h, ok := hos[w.ID]; ok && !app.SessionContinues(repoDir, w, h, time.Now()) {
			item.Handoff = &pendingHandoff{ID: h.ID, At: h.CreatedAt.UTC().Format(time.RFC3339), Next: h.Next}
		}
		if w.Session != "" {
			item.Session = w.Session[:min(8, len(w.Session))]
			if at, ok := lastSignal[w.Session]; ok {
				item.LastSignal = at.UTC().Format(time.RFC3339)
			}
		}
		for _, ref := range w.Refs {
			it := item
			if domain.IsFeatureID(ref) {
				ds, err := app.FeatureDocSet(repoDir, "", ref) // only the plan's presence is read
				it.NoPlan = err == nil && !ds.HasPlan
			}
			byRef[ref] = append(byRef[ref], it)
		}
	}
	return byRef
}

// countOpenClarifications tallies the open markers per live entity. Best-effort
// by design: the count is a secondary signal, so a scan failure degrades to an
// empty map instead of taking the whole board down with it.
func countOpenClarifications(repoDir string) map[string]int {
	open := map[string]int{}
	items, err := app.ListClarifications(repoDir, "")
	if err != nil {
		return open
	}
	for _, c := range items {
		open[c.Entity]++
	}
	return open
}

// planNotRequired reports that the start of card id charges no plan (F-0779).
// A document set that cannot be read says false: the tab reads as before.
func planNotRequired(repoDir, projDir, id string) bool {
	docs, err := app.FeatureDocSet(repoDir, projDir, id)
	return err == nil && !domain.NeedsPlan(id, docs.PlanWaived)
}

func handleState(w http.ResponseWriter, repoDir, projDir string) {
	proj, err := store.LoadProject(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	decisions, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	references, err := store.LoadAllReferences(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	runbooks, err := store.LoadAllRunbooks(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	capabilities, err := store.LoadAllCapabilities(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	knowledge := project.KnowledgeMode(projDir)
	if proj.Modules == nil {
		proj.Modules = []string{} // contract: modules is always a list
	}
	steps, running, turns := fromLog(repoDir, projDir, features, knowledge)
	writeJSON(w, http.StatusOK, stateResponse{
		Project:            proj,
		Features:           features,
		Decisions:          decisions,
		References:         references,
		Runbooks:           runbooks,
		Notes:              notes,
		NoteDeliveries:     app.NoteDeliveries(filepath.Dir(repoDir)),
		UndeliveredNotes:   append([]string{}, app.UndeliveredNoteIDs(filepath.Dir(repoDir), notes)...),
		UnreviewedNotes:    unreviewedNoteIDs(repoDir, notes),
		NoteCandidates:     app.Candidates(projDir, notes),
		LinkedBases:        app.LinkedBaseNames(projDir),
		Capabilities:       capabilities,
		OpenClarifications: countOpenClarifications(repoDir),
		ActiveWork:         activeWorkByRef(repoDir),
		StaleApprovals:     staleApprovals(repoDir, features), OnHold: app.HoldStates(projDir, features), HoldMarks: app.HoldMarks(features), PendingHandoffs: cardHandoffs(repoDir, features),
		Gauntlet:   gauntletMode(projDir),
		FirstSteps: steps, RunningChecks: running, PersonTurns: turns,
		Knowledge: knowledge, SetAsideWrites: setAsideWrites(repoDir), LocalBackend: localBackend(projDir),
	})
}

// fromLog is what the board takes from the event log, read once (F-0821).
// Best effort: unreadable, the board goes without.
func fromLog(repoDir, projDir string, features []store.Feature, knowledge bool) ([]firstStep, map[string][]app.RunningCheck, map[string]app.TurnScreen) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		events = nil
	}
	turns := map[string]app.TurnScreen{}
	for id, t := range app.PersonTurns(repoDir, projDir, features, events) {
		turns[id] = t.Screen
	}
	return firstSteps(events, knowledge), app.RunningChecks(events, features, time.Now()), turns
}

// screenTurn is this card's turn as the page words it.
func screenTurn(repoDir, projDir, id string) *app.TurnScreen {
	if t := app.PersonTurn(repoDir, projDir, id); t != nil {
		return &t.Screen
	}
	return nil
}

// cardHandoff is a card's pending handoff as the screens draw it.
type cardHandoff struct {
	app.CardHandoff
	// Queue (F-0827): the card is approved and the handoff cites another open
	// card, so this one only waits its turn.
	Queue bool `json:"queue,omitempty"`
}

// cardHandoffs is the pending handoff of each open card, the ones that show what
// they wait for: candidate, approved and in development. features is every card
// of the project: a queue is counted on them. Best effort, like the board.
func cardHandoffs(repoDir string, features []store.Feature) map[string]cardHandoff {
	all, _ := app.ScreenHandoffs(repoDir, time.Now())
	open := map[string]domain.FeatureState{}
	for _, f := range features {
		if f.State == domain.StateCandidate || f.State == domain.StateApproved || f.State == domain.StateInDevelopment {
			open[f.ID] = f.State
		}
	}
	out := map[string]cardHandoff{}
	for id, state := range open {
		if h, ok := all[id]; ok {
			another := slices.ContainsFunc(h.Refs, func(ref string) bool { return ref != id && open[ref] != "" })
			out[id] = cardHandoff{h, state == domain.StateApproved && another}
		}
	}
	return out
}

// cardWait is what one card waits for (F-0811): its entries of /api/state's
// hold_marks and pending_handoffs.
type cardWait struct {
	HoldMark       *app.HoldMark `json:"hold_mark,omitempty"`
	PendingHandoff *cardHandoff  `json:"pending_handoff,omitempty"`
}

func waitOf(repoDir string, f store.Feature, all []store.Feature) (w cardWait) {
	if m, ok := app.HoldMarks([]store.Feature{f})[f.ID]; ok {
		w.HoldMark = &m
	}
	if h, ok := cardHandoffs(repoDir, all)[f.ID]; ok {
		w.PendingHandoff = &h
	}
	return w
}

// staleApprovals lists the features whose spec changed after the approval;
// never nil.
func staleApprovals(repoDir string, features []store.Feature) []string {
	stale := []string{}
	for _, f := range features {
		if changed, _, _ := lint.SpecChangedAfterApproval(repoDir, f); changed {
			stale = append(stale, f.ID)
		}
	}
	return stale
}

// localBackend is app.LocalBackendWithoutRemote for the project at projDir; ""
// when it does not apply or the .cernerc cannot be read (fail open).
func localBackend(projDir string) string {
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		return ""
	}
	p, _ := app.LocalBackendWithoutRemote(cfg, projDir)
	return p
}

// unreviewedNoteIDs lists the notes app.NoteUnreviewed flags; never nil.
func unreviewedNoteIDs(repoDir string, notes []store.Note) []string {
	ids := []string{}
	for _, n := range notes {
		if app.NoteUnreviewed(repoDir, n) {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// gauntletMode is the project's [gates] gauntlet as the UI reads it: "off" in
// light mode (F-0364), "on" otherwise — including an unreadable config.
func gauntletMode(projDir string) string {
	if cfg, _, err := project.LoadConfig(projDir); err == nil && !cfg.Gates.GauntletEnabled() {
		return "off"
	}
	return "on"
}

// workResponse is the GET /api/work payload (F-0130): every work regardless of
// state (active/done/abandoned) — the UI filters, same contract as GET /state.
type workResponse struct {
	Works []store.Work `json:"works"`
	// Activity says, by id, where each active work stands (F-0835). It is apart
	// from Works, the backend's own format, and null when it cannot be read: the
	// screen then shows the plain list.
	Activity map[string]app.WorkActivity `json:"activity"`
}

func handleWork(w http.ResponseWriter, repoDir string) {
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	activity, err := app.ActivityOf(repoDir, works, app.SessionSignals(filepath.Dir(repoDir)), time.Now())
	if err != nil {
		activity = nil
	}
	writeJSON(w, http.StatusOK, workResponse{Works: works, Activity: activity})
}

// featureDetailResponse is the GET /api/features/{id} payload.
type featureDetailResponse struct {
	Feature  store.Feature  `json:"feature"`
	Docs     featureDocs    `json:"docs"`
	DocsReal featureDocReal `json:"docs_real"` // per-doc: carries real content beyond the scaffold (vs stub)
	// Level is the spec's agent level (leve, padrão, avançado), as the Costs
	// API spells it (F-0812); omitted when the spec has none.
	Level string `json:"level,omitempty"`
	// PlanNotRequired says the start charges this card no plan (F-0779), so
	// the empty plan tab says that instead of asking for one.
	PlanNotRequired bool              `json:"plan_not_required,omitempty"`
	DocsUpdated     featureDocTimes   `json:"docs_updated"` // per-doc last-commit time; nil when uncommitted
	DocsHash        featureDocHashes  `json:"docs_hash"`    // per-doc app.ContentHash, the If-Match of a write (F-0464)
	Artifacts       []artifact        `json:"artifacts"`
	InformedBy      []store.Reference `json:"informed_by"` // external sources that motivated this feature
	Children        []store.Feature   `json:"children"`    // features that decompose this one (epic view)
	Errata          string            `json:"errata"`      // additive corrections (F-0163); "" when none
	// BaseRefs are the ids of linked bases the documents cite (F-0766).
	BaseRefs map[string]app.CitedBaseDoc `json:"base_refs,omitempty"`
	// ActiveWork is this card's active works, as /api/state lists them (F-0674).
	ActiveWork []activeWorkItem `json:"active_work"`
	// BugVote is where a second vote left a candidate bug (F-0802):
	// second_vote, reject or person; omitted otherwise.
	BugVote string `json:"bug_vote,omitempty"`
	// OnHold (F-0810) is this card's entry of /api/state's on_hold.
	OnHold string `json:"on_hold,omitempty"`
	cardWait
	// RunningChecks is this card's entry of /api/state's running_checks.
	RunningChecks []app.RunningCheck `json:"running_checks,omitempty"`
	// Turn is this card's entry of /api/state's person_turns.
	Turn *app.TurnScreen `json:"turn,omitempty"`
	// Dreamed is set when an accepted proposal of the dreaming opened the card
	// (B-0171). It is the backend's, so every computer reads it.
	Dreamed *app.DreamOrigin `json:"dreamed,omitempty"`
	// SpecChangedAfterApproval is true when an approved feature's spec differs
	// from the copy its last approve kept (F-0262, by content since F-0318) —
	// the page warns the approval is stale.
	SpecChangedAfterApproval bool `json:"spec_changed_after_approval"`
	// ApprovalDelta is what a stale approval compared (F-0318): the approved and
	// the live spec bodies, normalized by lint.SpecChangedAfterApproval, for the
	// page to diff; omitted when not stale.
	ApprovalDelta *approvalDelta `json:"approval_delta,omitempty"`
	// DeliveryDelta is the spec change a returned card brings with its new
	// delivery (F-0612): the previous delivery's spec and the current one, for
	// the page to diff; omitted when the card was not returned or the spec held.
	DeliveryDelta *deliveryDelta `json:"delivery_delta,omitempty"`
	// SentBack is why a card in development went back from Ready and the
	// revision of the spec it archived (F-0612); omitted once the result was
	// rewritten.
	SentBack *sentBackInfo `json:"sent_back,omitempty"`
	// ApprovalBaselineMissing flags an approved feature with no approved copy
	// (approved before F-0318): never stale, and its approve records the
	// baseline (crit. 14).
	ApprovalBaselineMissing bool `json:"approval_baseline_missing,omitempty"`
	// RoastRounds lists the persisted adversarial spec critiques (F-0271/
	// F-0277), newest first; empty when no roast ran yet. The report body is
	// fetched per round via GET /artifacts/{id}/{name}.
	RoastRounds []app.Round `json:"roast_rounds"`
	// ApproveReadiness lists what stops a candidate's approve, and Bar is the
	// bar line the approve would accept (F-0308) — candidates and stale
	// approvals (the re-approve, F-0318) only, so the page tells before the
	// click; both omitted when empty.
	ApproveReadiness []app.ApproveImpediment `json:"approve_readiness,omitempty"`
	// F-0785: whether a critic read this spec; only where ApproveReadiness is,
	// and omitted when the review line does not show.
	SpecReview *app.SpecReview `json:"spec_review,omitempty"`
	Bar        string          `json:"bar,omitempty"`
	// JudgeQuestion is the judge question the approve would accept beside the
	// bar (F-0381); omitted when empty (exempt bar, light mode, none yet).
	JudgeQuestion string `json:"judge_question,omitempty"`
	// ApproveAdvice is the approve check's advice (F-0390): the measured
	// Gauntlet cost and the level hints, shown beside the bar; never an
	// impediment. Same states as ApproveReadiness; omitted when empty.
	ApproveAdvice []app.ApproveAdvice `json:"approve_advice,omitempty"`
	// Writes are the recorded writes of the feature's documents, oldest first
	// (F-0375): the page footers name the first writer and the last edit.
	Writes []app.DocWrite `json:"writes"`
	// RiskDecision is the risk gate's last decision on the card and the
	// owner's answer to it (F-0518); omitted when the gate never decided it.
	RiskDecision *app.RiskDecision `json:"risk_decision,omitempty"`
}

type deliveryDelta struct {
	Delivered string `json:"delivered"`
	Current   string `json:"current"`
	Rev       int    `json:"rev"`
}

type sentBackInfo struct {
	Reason string `json:"reason"`
	Rev    int    `json:"rev,omitempty"`
}

type approvalDelta struct {
	Approved string `json:"approved"`
	Current  string `json:"current"`
	// Digest is lint.SpecDigest of Current: an approve sends it back (F-0726).
	Digest string `json:"digest"`
}

type featureDocs struct {
	Spec   string `json:"spec"`
	Plan   string `json:"plan"`
	Result string `json:"result"`
}

// featureDocReal mirrors featureDocs with a per-document flag: true when the
// document carries real content beyond the scaffold cerne writes (frontmatter,
// headings, HTML-comment guidance). The UI shows "Vazio" for a false flag so a
// freshly scaffolded stub does not render its raw template guidance as content.
type featureDocReal struct {
	Spec   bool `json:"spec"`
	Plan   bool `json:"plan"`
	Result bool `json:"result"`
}

// featureDocTimes is the last-modified time of each lifecycle document, taken
// from the most recent backend commit that touched it (git log). A nil pointer
// means the document has no git history yet — never committed, or the backend
// is not a git repo — and serializes as null.
type featureDocTimes struct {
	Spec   *time.Time `json:"spec"`
	Plan   *time.Time `json:"plan"`
	Result *time.Time `json:"result"`
}

// featureDocHashes is app.ContentHash of each lifecycle document, the hash of
// "" when absent: what the vault editor sends back as If-Match (F-0464).
type featureDocHashes struct {
	Spec   string `json:"spec"`
	Plan   string `json:"plan"`
	Result string `json:"result"`
}

type artifact struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func handleFeatureDetail(w http.ResponseWriter, repoDir, projDir, id string) {
	f, err := store.LoadFeature(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("feature not found"))
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	docs := featureDocs{}
	real := featureDocReal{}
	updated := featureDocTimes{}
	hashes := featureDocHashes{}
	docFields := []struct {
		name    string
		content *string
		real    *bool
		updated **time.Time
		hash    *string
	}{
		{"spec.md", &docs.Spec, &real.Spec, &updated.Spec, &hashes.Spec},
		{"plan.md", &docs.Plan, &real.Plan, &updated.Plan, &hashes.Plan},
		{"result.md", &docs.Result, &real.Result, &updated.Result, &hashes.Result},
	}
	var docPaths []string
	for _, d := range docFields {
		data, err := os.ReadFile(app.FeatureDocPath(repoDir, id, d.name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
			return
		}
		*d.content = string(data)
		*d.real = doccheck.HasRealContent(data)
		*d.hash = app.ContentHash(data)
		if len(data) > 0 {
			docPaths = append(docPaths, "content/features/"+id+"/"+d.name)
		}
	}
	// A single history walk resolves the last-updated time of every present
	// doc. Best-effort: a non-git backend (tests) or any git error simply omits
	// the timestamps — the document content is what the page needs.
	if len(docPaths) > 0 {
		if times, err := gitback.LastCommitTimes(repoDir, docPaths); err == nil {
			for _, d := range docFields {
				if t, ok := times["content/features/"+id+"/"+d.name]; ok {
					t := t
					*d.updated = &t
				}
			}
		}
	}
	artifacts, err := listArtifacts(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	informedBy, err := informedByRefs(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	children := store.ChildrenByParent(all)[id]
	if children == nil {
		children = []store.Feature{}
	}
	errata, err := store.LoadErrata(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	specChanged, approvedSpec, currentSpec := lint.SpecChangedAfterApproval(repoDir, f)
	var delta *approvalDelta
	if specChanged {
		delta = &approvalDelta{string(approvedSpec), string(currentSpec), lint.SpecDigest(currentSpec)}
	}
	var dd *deliveryDelta
	if delivered, current, rev, ok := app.DeliveryDelta(repoDir, f); ok {
		dd = &deliveryDelta{delivered, current, rev}
	}
	var sb *sentBackInfo
	if reason, rev, ok := app.SentBack(repoDir, f); ok {
		sb = &sentBackInfo{reason, rev}
	}
	rounds, err := app.SpecRounds(repoDir, id, docs.Spec)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	ap, err := readApproval(repoDir, projDir, id, f.State == domain.StateCandidate || specChanged)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writes, err := app.DocWrites(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	if writes == nil {
		writes = []app.DocWrite{}
	}
	// The risk section is extra (F-0518): unreadable, the page loads without it.
	riskDecision, err := readRiskDecision(repoDir, projDir, id)
	if err != nil {
		riskDecision = nil
	}
	// The origin is extra too (B-0171): unreadable, the page loads without it.
	dreamed, err := app.DreamOriginOf(repoDir, id)
	if err != nil {
		dreamed = nil
	}
	activeWork := append([]activeWorkItem{}, activeWorkByRef(repoDir)[f.ID]...)
	writeJSON(w, http.StatusOK, featureDetailResponse{cardWait: waitOf(repoDir, f, all), RunningChecks: app.RunningOn(repoDir, f), Turn: screenTurn(repoDir, projDir, f.ID), Level: specLevel(docs.Spec), BugVote: app.BugVote(repoDir, projDir, f), OnHold: app.HoldStates(projDir, []store.Feature{f})[f.ID], Dreamed: dreamed, ActiveWork: activeWork, RiskDecision: riskDecision, Feature: f, Docs: docs, DocsReal: real, PlanNotRequired: planNotRequired(repoDir, projDir, id), DocsUpdated: updated, DocsHash: hashes, Artifacts: artifacts, InformedBy: informedBy, Children: children, Errata: errata, BaseRefs: app.CitedBaseDocs(projDir, docs.Spec, docs.Plan, docs.Result, errata), SpecChangedAfterApproval: specChanged, ApprovalDelta: delta, DeliveryDelta: dd, SentBack: sb, ApprovalBaselineMissing: app.ApprovalBaselineMissing(repoDir, f), RoastRounds: rounds, ApproveReadiness: ap.readiness, SpecReview: ap.review, Bar: ap.bar, JudgeQuestion: ap.judgeQuestion, ApproveAdvice: ap.advice, Writes: writes})
}

// specLevel is the spec's agent level, "" when it has no readable one.
func specLevel(spec string) string {
	level, _ := doccheck.SpecLevel([]byte(spec))
	return level
}

// approvalFacts is what the page shows about approving a card.
type approvalFacts struct {
	readiness          []app.ApproveImpediment
	advice             []app.ApproveAdvice
	review             *app.SpecReview
	bar, judgeQuestion string
}

// readApproval reads them for a card with something to approve (a candidate or
// a stale approval, open), and nothing for any other.
func readApproval(repoDir, projDir, id string, open bool) (ap approvalFacts, err error) {
	if !open {
		return ap, nil
	}
	ap.advice = app.ApproveAdvices(repoDir, projDir, id)
	ap.review = app.SpecReviewOf(repoDir, projDir, id)
	if ap.readiness, err = app.ApproveReadiness(repoDir, projDir, id); err != nil {
		return ap, err
	}
	if ap.bar, err = app.AcceptedBar(repoDir, id); err != nil || ap.bar == "" {
		return ap, err
	}
	ap.judgeQuestion, _, err = app.AcceptedJudgeQuestion(repoDir, id)
	return ap, err
}

// informedByRefs returns the external references whose Informs backlink targets
// entityID, as a non-nil slice (so the JSON is [] not null).
func informedByRefs(repoDir, entityID string) ([]store.Reference, error) {
	refs, err := app.ReferencesInforming(repoDir, entityID)
	if err != nil {
		return nil, err
	}
	if refs == nil {
		refs = []store.Reference{}
	}
	return refs, nil
}

// listArtifacts lists content/artifacts/<id>/ files (dotfiles like .gitkeep
// excluded); a missing directory yields an empty list.
func listArtifacts(repoDir, id string) ([]artifact, error) {
	artifacts := []artifact{}
	dirEntries, err := os.ReadDir(filepath.Join(repoDir, "content", "artifacts", id))
	if errors.Is(err, os.ErrNotExist) {
		return artifacts, nil
	}
	if err != nil {
		return nil, err
	}
	for _, de := range dirEntries {
		if de.IsDir() || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		// Roast reports share the artifacts dir but are rounds, not diagrams
		// (F-0277) — the detail serves them via roast_rounds instead. Only
		// markdown is a report: a user diagram slugged "roast-…" (.excalidraw/
		// .mmd) stays listed.
		if app.IsRoundFile(de.Name()) {
			continue
		}
		artifacts = append(artifacts, artifact{
			Name: de.Name(),
			Path: "content/artifacts/" + id + "/" + de.Name(),
		})
	}
	return artifacts, nil
}

// decisionDetailResponse is the GET /api/decisions/{id} payload: the entity
// plus its content document (empty when the doc file is absent).
type decisionDetailResponse struct {
	Decision    store.Decision              `json:"decision"`
	Doc         string                      `json:"doc"`
	ContentHash string                      `json:"content_hash"`          // app.ContentHash of doc, the If-Match of a write (F-0464)
	InformedBy  []store.Reference           `json:"informed_by"`           // external sources that motivated this decision
	Errata      string                      `json:"errata"`                // additive corrections (F-0163); "" when none
	Writes      []app.DocWrite              `json:"writes"`                // who wrote it, oldest first; [] when none (F-0621)
	EnforcedBy  []app.Enforcement           `json:"enforced_by,omitempty"` // F-0754
	BaseRefs    map[string]app.CitedBaseDoc `json:"base_refs,omitempty"`   // F-0766
}

// enforcedBy is the checks in the code that confirm the rule of id (F-0754);
// code that cannot be read shows none.
func enforcedBy(repoDir, projDir, id string) []app.Enforcement {
	marks, _ := app.EnforceMarks(projDir)
	return app.Enforcements(repoDir, projDir, id, marks)
}

func handleDecisionDetail(w http.ResponseWriter, repoDir, projDir, id string) {
	d, err := store.LoadDecision(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("decision not found"))
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	doc, err := readContentDoc(repoDir, "decisions", id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	informedBy, err := informedByRefs(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	errata, err := store.LoadErrata(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writes, err := app.EntityWrites(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, decisionDetailResponse{BaseRefs: app.CitedBaseDocs(projDir, doc, errata), Decision: d, Doc: doc, ContentHash: app.ContentHash([]byte(doc)), InformedBy: informedBy, Errata: errata, Writes: writes, EnforcedBy: enforcedBy(repoDir, projDir, id)})
}

// referenceDetailResponse is the GET /api/references/{id} payload.
type referenceDetailResponse struct {
	Reference store.Reference             `json:"reference"`
	Doc       string                      `json:"doc"`
	BaseRefs  map[string]app.CitedBaseDoc `json:"base_refs,omitempty"` // F-0766
}

func handleReferenceDetail(w http.ResponseWriter, repoDir, projDir, id string) {
	ref, err := store.LoadReference(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("reference not found"))
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	doc, err := readContentDoc(repoDir, "references", id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, referenceDetailResponse{Reference: ref, Doc: doc, BaseRefs: app.CitedBaseDocs(projDir, doc)})
}

// runbookDetailResponse is the GET /api/runbooks/{id} payload.
type runbookDetailResponse struct {
	Runbook     store.Runbook               `json:"runbook"`
	Doc         string                      `json:"doc"`
	ContentHash string                      `json:"content_hash"`        // app.ContentHash of doc, the If-Match of a write (F-0464)
	Errata      string                      `json:"errata"`              // additive corrections (F-0163); "" when none
	Writes      []app.DocWrite              `json:"writes"`              // who wrote it, oldest first; [] when none (F-0621)
	BaseRefs    map[string]app.CitedBaseDoc `json:"base_refs,omitempty"` // F-0766
}

func handleRunbookDetail(w http.ResponseWriter, repoDir, projDir, id string) {
	rb, err := store.LoadRunbook(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("runbook not found"))
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	doc, err := readContentDoc(repoDir, "runbooks", id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	errata, err := store.LoadErrata(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writes, err := app.EntityWrites(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, runbookDetailResponse{BaseRefs: app.CitedBaseDocs(projDir, doc, errata), Runbook: rb, Doc: doc, ContentHash: app.ContentHash([]byte(doc)), Errata: errata, Writes: writes})
}

// noteDetailResponse is the GET /api/notes/{id} payload.
type noteDetailResponse struct {
	Note        store.Note                  `json:"note"`
	Doc         string                      `json:"doc"`
	ContentHash string                      `json:"content_hash"`                // app.ContentHash of doc, the If-Match of a write (F-0464)
	Errata      string                      `json:"errata"`                      // additive corrections (F-0163); "" when none
	ByChannel   map[string]int              `json:"by_channel,omitempty"`        // F-0577
	Recent      []app.RecentDelivery        `json:"recent_deliveries,omitempty"` // F-0577
	Writes      []app.DocWrite              `json:"writes"`                      // who wrote it, oldest first; [] when none (F-0621)
	Unreviewed  bool                        `json:"unreviewed"`                  // F-0622
	EnforcedBy  []app.Enforcement           `json:"enforced_by,omitempty"`       // F-0754
	BaseRefs    map[string]app.CitedBaseDoc `json:"base_refs,omitempty"`         // F-0766
	// PromotedBase is today's name of the base a promoted note points at (F-0767).
	PromotedBase string `json:"promoted_base,omitempty"`
}

func handleNoteDetail(w http.ResponseWriter, repoDir, projDir, id string) {
	n, err := store.LoadNote(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("note not found"))
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	cache := filepath.Dir(repoDir)
	doc, err := readContentDoc(repoDir, "notes", id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	errata, err := store.LoadErrata(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writes, err := app.EntityWrites(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	promotedBase := ""
	if n.PromotedTo != nil && projDir != "" {
		promotedBase = app.BaseName(projDir, *n.PromotedTo)
	}
	writeJSON(w, http.StatusOK, noteDetailResponse{PromotedBase: promotedBase, BaseRefs: app.CitedBaseDocs(projDir, doc, errata), Note: n, Doc: doc, ContentHash: app.ContentHash([]byte(doc)), Errata: errata, Writes: writes, Unreviewed: app.NoteUnreviewed(repoDir, n),
		ByChannel: app.NoteDeliveries(cache)[id].ByChannel, Recent: app.RecentNoteDeliveries(cache, id, n.When), EnforcedBy: enforcedBy(repoDir, projDir, id)})
}

// readContentDoc reads content/<kind>/<id>.md (decisions, references, runbooks,
// notes); "" when the file is absent, mirroring how the materializer and index
// treat a missing content document.
func readContentDoc(repoDir, kind, id string) (string, error) {
	data, err := os.ReadFile(filepath.Join(repoDir, "content", kind, id+".md"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// searchHit is one full-text search result in the API's snake_case contract,
// projected from index.Result (which carries no JSON tags).
type searchHit struct {
	EntityID     string   `json:"entity_id"`
	Kind         string   `json:"kind"`
	Doc          string   `json:"doc"`
	State        string   `json:"state"`
	Title        string   `json:"title"`
	Snippet      string   `json:"snippet"`
	SupersededBy string   `json:"superseded_by,omitempty"`
	Docs         []string `json:"docs"` // the entity's matching documents, [] when none (F-0367)
}

// searchResponse is the GET /api/search payload.
type searchResponse struct {
	Current   []searchHit `json:"current"` // the group of knowledge in force, never null (F-0720)
	Results   []searchHit `json:"results"`
	Broadened bool        `json:"broadened,omitempty"` // F-0343: no document had every term
	Swaps     []app.Swap  `json:"swaps,omitempty"`     // F-0603: the glossary swaps the search made
	// F-0742: current is empty, so what results lists is not knowledge in force.
	NothingInForce bool `json:"nothing_in_force,omitempty"`
	// F-0750: no entry of current covers most of the query, so results come first.
	WeakInForce bool `json:"weak_in_force,omitempty"`
	// F-0809: ideas on the subject, never among the results.
	Ideas *app.IdeaNotice `json:"ideas,omitempty"`
}

// relatedIdeas is the idea notice of a query, none on the remote serve: it has
// no ideas route.
func relatedIdeas(r *http.Request, projDir, repoDir, query string) *app.IdeaNotice {
	if servedRemotely(r) {
		return nil
	}
	return app.RelatedIdeas(projDir, repoDir, query)
}

// ensureIndex resolves the project's FTS index path and builds it on first
// use. Offline by design: it reads the cached clone, never the remote —
// 'cerne pull' is the sync point (mirrors searchcmd). Shared by search, ask
// and the chat turn priming (F-0253).
func ensureIndex(repoDir, projectID string) (string, error) {
	dbPath, err := project.IndexPath(projectID)
	if err != nil {
		return "", err
	}
	if err := app.EnsureIndex(repoDir, dbPath, nil); err != nil {
		return "", err
	}
	return dbPath, nil
}

func handleSearch(w http.ResponseWriter, r *http.Request, repoDir, projDir, projectID string) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeJSON(w, http.StatusBadRequest, errorBody("provide the search term (parameter q)"))
		return
	}
	limit := 10
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			limit = n
		}
	}
	dbPath, err := ensureIndex(repoDir, projectID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	answer, err := app.SearchWithGlossary(repoDir, dbPath, query, limit, false)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	results, broadened, swaps := answer.Results, answer.Broadened, answer.Swaps
	if !servedRemotely(r) { // as recordUIQuery, with the group in force apart (F-0720)
		app.RecordSearch(filepath.Dir(repoDir), time.Now(), "", "ui", "human", query,
			max(len(results), len(answer.Current)), entityIDs(results), entityIDs(answer.Current), false)
	}
	writeJSON(w, http.StatusOK, searchResponse{Current: searchHits(answer.Current), Results: searchHits(results), Broadened: broadened, Swaps: swaps, NothingInForce: len(answer.Current) == 0, WeakInForce: answer.Weak, Ideas: relatedIdeas(r, projDir, repoDir, query)})
}

func entityIDs(results []index.EntityResult) []string {
	ids := make([]string, len(results))
	for i, res := range results {
		ids[i] = res.EntityID
	}
	return ids
}

// searchHits projects index results to the API's shape, [] when none.
func searchHits(results []index.EntityResult) []searchHit {
	hits := make([]searchHit, len(results))
	for i, res := range results {
		hits[i] = searchHit{
			EntityID:     res.EntityID,
			Kind:         res.Kind,
			Doc:          res.Doc,
			State:        res.State,
			Title:        res.Title,
			Snippet:      res.Snippet,
			SupersededBy: res.SupersededBy,
			Docs:         res.Docs,
		}
	}
	return hits
}

// recordUIQuery appends a Search or Ask screen query to the local query log
// (F-0590), as the human at the browser. The remote cerne serve answers other
// people's queries on a shared host and records nothing.
func recordUIQuery(r *http.Request, repoDir, command, query string, ids []string) {
	if servedRemotely(r) {
		return
	}
	app.RecordQuery(filepath.Dir(repoDir), time.Now(), command, "ui", "human", query, len(ids), ids)
}

// askRequest is the POST /api/ask body: a natural-language question and
// whether to dive into superseded/rejected/obsolete history.
type askRequest struct {
	Query   string `json:"query"`
	History bool   `json:"history"`
}

// askSource is one retrieved context source in the API's snake_case contract,
// projected from ask.Snippet (the body text is dropped; the UI links by source).
type askSource struct {
	Source string `json:"source"`        // entity ID, or "wiki:<rel>" for a compiled page
	Kind   string `json:"kind"`          // feature | decision | reference | wiki
	State  string `json:"state"`         // lifecycle state; "current" for wiki pages
	URL    string `json:"url,omitempty"` // source URL for external references
}

// askResponse is the POST /api/ask payload. Answered is false in delegation
// mode (no provider to answer for the human): the sources are still returned,
// and never a fabricated answer.
type askResponse struct {
	Answered      bool        `json:"answered"`
	NeedsProvider bool        `json:"needs_provider,omitempty"`
	Answer        string      `json:"answer,omitempty"`
	Sources       []askSource `json:"sources"`
	// F-0809: ideas on the subject, never among the sources.
	Ideas *app.IdeaNotice `json:"ideas,omitempty"`
	// F-0828: which model answered and what it spent.
	Usage *askUsage `json:"usage,omitempty"`
}

// askUsage is the spend of one answer; Measured false means the provider
// reported no tokens, so the zeros are no measure.
type askUsage struct {
	Model        string `json:"model"`
	Measured     bool   `json:"measured"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
}

// handleAsk answers a natural-language question over the wiki for a human in
// the browser. Retrieval mirrors handleSearch (same offline index). The config
// is loaded per-request from projDir so editing .cernerc takes effect without
// restarting `cerne ui`; delegation (the agent's mode) can't answer here, so
// the endpoint returns the sources with needs_provider instead of inventing one.
func handleAsk(w http.ResponseWriter, r *http.Request, repoDir, projDir, projectID string) {
	var req askRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid body: "+err.Error()))
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		writeJSON(w, http.StatusBadRequest, errorBody("provide the question (field query)"))
		return
	}
	dbPath, err := ensureIndex(repoDir, projectID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	snips, err := ask.RetrieveWith(repoDir, dbPath, query, req.History, 10, app.AskRetrieveOptions(projDir, projectID, os.Stderr))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	sources := make([]askSource, len(snips))
	ids := make([]string, len(snips))
	for i, s := range snips {
		sources[i] = askSource{Source: s.Source, Kind: s.Kind, State: s.State}
		ids[i] = s.Source
	}
	recordUIQuery(r, repoDir, "ask", query, ids)
	ideas := relatedIdeas(r, projDir, repoDir, query)

	// Load the config per-request: delegation (or no .cernerc) means there is no
	// provider to answer for the human — return the sources, not a fabrication.
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil || llm.ResolveMode(cfg.LLM.Mode) == llm.ModeDelegation {
		writeJSON(w, http.StatusOK, askResponse{Answered: false, NeedsProvider: true, Sources: sources, Ideas: ideas})
		return
	}
	prompt := ask.OneShotRule + ask.BuildAskPrompt(store.DocsLanguage(repoDir), query, snips, true)
	answerAsk(w, r, repoDir, cfg.LLM, project.AskModel(projDir), prompt, askResponse{Answered: true, Sources: sources, Ideas: ideas})
}

// answerAsk calls the model for the Ask screen and answers resp with its reply
// and what it spent, recorded on this machine only (F-0828).
func answerAsk(w http.ResponseWriter, r *http.Request, repoDir string, cfg project.LLMConfig, model, prompt string, resp askResponse) {
	var answer string
	var u llm.Usage
	prov, err := llm.NewAskProvider(cfg, model)
	if err == nil {
		answer, u, err = llm.CompleteAsk(r.Context(), prov, prompt)
	}
	if err != nil {
		body := errorBody(err.Error())
		if model != "" { // the screen says so apart from the cut error text
			body["ask_model"] = model
		}
		writeJSON(w, http.StatusInternalServerError, body)
		return
	}
	if !servedRemotely(r) {
		app.RecordAnswer(filepath.Dir(repoDir), time.Now(), "ui", u)
	}
	resp.Answer = answer
	resp.Usage = &askUsage{u.Model, u.InputTokens+u.OutputTokens > 0, u.InputTokens, u.OutputTokens}
	writeJSON(w, http.StatusOK, resp)
}

// generateDiagramRequest is the POST /api/features/{id}/diagram body: an
// optional artifact name (default "sequence", normalized to <name>.mmd).
type generateDiagramRequest struct {
	Name string `json:"name"`
}

// generateDiagramResponse is the POST /api/features/{id}/diagram payload.
// Generated is false in delegation mode (no provider to synthesize for the
// human in the browser): the UI then hints to switch the AI mode, and the
// endpoint never fabricates a diagram.
type generateDiagramResponse struct {
	Generated     bool   `json:"generated"`
	NeedsProvider bool   `json:"needs_provider,omitempty"`
	Name          string `json:"name,omitempty"`
	Mermaid       string `json:"mermaid,omitempty"`
}

// handleGenerateDiagram AI-drafts a Mermaid sequence diagram for a feature on
// behalf of a human in the browser — the web counterpart of `cerne spec
// diagram`. It mirrors handleAsk: the config is loaded per-request from projDir
// (so changing the AI mode in the UI takes effect without restarting), and
// delegation — the agent's mode, with no provider to synthesize here —
// degrades to needs_provider instead of inventing a diagram. On success it
// saves <name>.mmd to the backend (commit + push) and returns the Mermaid text
// so the UI can render it without a round-trip.
func handleGenerateDiagram(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	var req generateDiagramRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	name := app.MermaidArtifactName(req.Name)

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
		writeJSON(w, http.StatusConflict, errorBody("feature is terminal — nothing to diagram"))
		return
	}

	// The current spec grounds the diagram; absent or scaffold-only means there
	// is no context to draw from — refuse instead of inventing (mirrors
	// handleRoast, and fires before the provider/mode question).
	specBytes, err := os.ReadFile(app.FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusConflict, errorBody("feature has no spec to ground the diagram"))
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	if !doccheck.HasRealContent(specBytes) {
		writeJSON(w, http.StatusConflict, errorBody("feature has no spec to ground the diagram"))
		return
	}

	// Load the config per-request: delegation (or no .cernerc) means there is no
	// provider to synthesize for the human — signal needs_provider, write nothing.
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil || llm.ResolveMode(cfg.LLM.Mode) == llm.ModeDelegation {
		writeJSON(w, http.StatusOK, generateDiagramResponse{Generated: false, NeedsProvider: true})
		return
	}
	prov, err := llm.NewProvider(cfg.LLM)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	// Project structure grounds the diagram in real components (best-effort).
	structure, _ := app.ProjectStructure(projDir)
	// The provider call runs under the agent chat budget: r.Context() alone
	// lives as long as the caller waits, so a hung provider would hang the
	// request forever.
	ctx, cancel := context.WithTimeout(r.Context(), cfg.Agent.ChatTimeoutOrDefault())
	defer cancel()
	body, err := prov.Complete(ctx, app.BuildSequenceDiagramPrompt(store.DocsLanguage(repoDir), f, string(specBytes), structure))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	mermaid, err := app.SanitizeMermaid(body)
	if err != nil {
		if errors.Is(err, app.ErrNotMermaidSequence) {
			writeJSON(w, http.StatusUnprocessableEntity,
				errorBody("the model did not return a Mermaid sequence diagram — try again"))
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	if err := app.SaveArtifact(repoDir, projDir, id, name, []byte(mermaid+"\n")); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, generateDiagramResponse{Generated: true, Name: name, Mermaid: mermaid})
}

// wikiPageRef is one compiled wiki page in the index: its canonical name and
// the rel used to fetch it (GET /api/wiki/<rel>).
type wikiPageRef struct {
	Name string `json:"name"`
	Rel  string `json:"rel"`
}

// wikiIndexResponse is the GET /api/wiki payload: the compiled pages that exist
// on disk, so the human browses what `cerne compile` actually produced. With
// wiki.enabled off (F-0316) Stale lists the pages a compile would rewrite —
// the stale banner — and NeedsProvider says the browser cannot recompile them
// (delegation), so the banner shows the command instead of a button.
type wikiIndexResponse struct {
	Pages         []wikiPageRef `json:"pages"`
	Stale         []string      `json:"stale,omitempty"`
	NeedsProvider bool          `json:"needs_provider,omitempty"`
}

// wikiPageResponse is the GET /api/wiki/<rel> payload: the synthesis body with
// the provenance frontmatter stripped.
type wikiPageResponse struct {
	Rel  string `json:"rel"`
	Body string `json:"body"`
}

// safeWikiRel guards path traversal for serving wiki pages by relative path:
// non-empty, no "..", no backslash, no absolute or hidden segment. Allows a
// single "modules/" nesting (e.g. "modules/finance").
func safeWikiRel(rel string) bool {
	if rel == "" || strings.Contains(rel, "..") || strings.ContainsRune(rel, '\\') || strings.HasPrefix(rel, "/") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || strings.HasPrefix(seg, ".") {
			return false
		}
	}
	return true
}

// handleWikiIndex lists the compiled pages under content/wiki/ — the top-level
// pages (project/decisions/references) and the nested modules/ pages — so the
// human can browse the synthesis. An absent wiki dir is an empty list, not an
// error. Staleness is computed only with the wiki off — the stale banner is
// the off state's signal (F-0316 criteria 6 and 8). With the wiki on nothing
// here reports it: compile_on_push is opt-in and off by default, so freshness
// is whoever runs `cerne compile` (or opts in), and the index does not pay for
// hashing every source.
func handleWikiIndex(w http.ResponseWriter, repoDir, projDir string) {
	wikiDir := filepath.Join(repoDir, "content", "wiki")
	pages := []wikiPageRef{}
	entries, err := os.ReadDir(wikiDir)
	if errors.Is(err, os.ErrNotExist) {
		writeJSON(w, http.StatusOK, wikiIndexResponse{Pages: pages})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			if name != "modules" && name != "lessons" {
				continue
			}
			mods, err := os.ReadDir(filepath.Join(wikiDir, name))
			if err != nil {
				continue
			}
			for _, m := range mods {
				if !m.IsDir() && strings.HasSuffix(m.Name(), ".md") {
					base := strings.TrimSuffix(m.Name(), ".md")
					pages = append(pages, wikiPageRef{Name: base, Rel: name + "/" + base})
				}
			}
			continue
		}
		if strings.HasSuffix(name, ".md") {
			base := strings.TrimSuffix(name, ".md")
			pages = append(pages, wikiPageRef{Name: base, Rel: base})
		}
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].Rel < pages[j].Rel })
	resp := wikiIndexResponse{Pages: pages}
	// A wiki no compile ever produced is not stale (C4): the page's own "no
	// page compiled yet" state already says what to do. A lessons page is a
	// person's accept, not a compile (F-0752).
	if on, _ := project.WikiEnabled(projDir); !on && slices.ContainsFunc(pages, func(p wikiPageRef) bool { return !strings.HasPrefix(p.Rel, "lessons/") }) {
		// A staleness error never hides the wiki (F-0316 crit. 9): no banner.
		stale, _ := compile.Stale(repoDir)
		for _, p := range stale {
			resp.Stale = append(resp.Stale, p.Rel)
		}
		if len(resp.Stale) > 0 {
			resp.NeedsProvider = !callableLLM(projDir)
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// sameOriginJSON guards a state-changing route against the cross-site POST a
// browser sends without a preflight (C7, F-0316): an Origin that is not this
// server's, or a body type other than JSON (a form or text/plain post), is
// refused. No Origin and no body type passes here — the room client, the
// remote serve's host; on the local ui, localOnly has already refused a write
// with no Origin to any other route (B-0091).
func sameOriginJSON(r *http.Request) bool { return sameOriginAs(r, "application/json") }

// sameOriginAs is sameOriginJSON for a body of mediaType (F-0464: the vault's
// text/markdown writes).
func sameOriginAs(r *http.Request, mediaType string) bool {
	if !sameOrigin(r) {
		return false
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		if mt, _, err := mime.ParseMediaType(ct); err != nil || mt != mediaType {
			return false
		}
	}
	return true
}

// sameOrigin reports a request with no Origin, or one naming this request's
// own Host.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

// callableLLM reports whether projDir's [llm] can synthesize for a human in
// the browser: a readable .cernerc whose mode is not delegation.
func callableLLM(projDir string) bool {
	cfg, _, err := project.LoadConfig(projDir)
	return err == nil && llm.ResolveMode(cfg.LLM.Mode) != llm.ModeDelegation
}

// wikiCompileResponse is the POST /api/wiki/compile payload (F-0316). Busy
// (with 409) means a compile was already running and this request ran none.
type wikiCompileResponse struct {
	Compiled      bool `json:"compiled"`
	NeedsProvider bool `json:"needs_provider,omitempty"`
	Busy          bool `json:"busy,omitempty"`
}

// wikiCompiling holds the backends with an on-demand recompile in flight in
// this process: a second tab (or a click after navigating back) is busy at
// once, before the child would find the lock and exit 0 having done nothing.
var wikiCompiling sync.Map

// wikiCompileTimeout bounds one on-demand recompile: a hung provider must not
// pin the request, the button and the compile lock forever.
// ponytail: one fixed 10 min for every project; a setting if real wikis
// outgrow it.
const wikiCompileTimeout = 10 * time.Minute

// errWikiCompileTimeout: the recompile was killed at its deadline.
var errWikiCompileTimeout = errors.New("wiki compile timed out")

// wikiCompileRunner runs `cerne compile --dir projDir` to completion (or its
// deadline) and returns its combined output. A var so tests fake it — under
// go test the executable is the test binary (compilebg.go).
var wikiCompileRunner = func(repoDir, projDir string) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return runBounded(wikiCompileCmd(exe, projDir), wikiCompileTimeout, compile.LockPath(repoDir))
}

// runBounded runs c (started by wikiCompileCmd, so it leads its own process
// group) and returns its combined output. Past timeout it kills the whole
// group and answers errWikiCompileTimeout; the compile lock the killed run
// held — the pid it wrote is c's — is removed, since a SIGKILLed holder never
// releases it and the retry would be busy until the lock went stale.
func runBounded(c *exec.Cmd, timeout time.Duration, lockPath string) ([]byte, error) {
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	// A process gone but its pipe held open (a grandchild the kill missed)
	// must not hold Wait either.
	c.WaitDelay = time.Second
	if err := c.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		return out.Bytes(), err
	case <-time.After(timeout):
		killGroup(c.Process)
		<-done
		if data, err := os.ReadFile(lockPath); err == nil && strings.TrimSpace(string(data)) == strconv.Itoa(c.Process.Pid) {
			_ = os.Remove(lockPath)
		}
		return out.Bytes(), fmt.Errorf("%w after %s", errWikiCompileTimeout, timeout)
	}
}

// wikiCompileCmd is the on-demand compile child. Neither the request nor the
// server owns its life: not CommandContext (a closed tab must not kill a run
// holding the compile lock), and in its own process group (a Ctrl-C on
// `cerne ui` must not either — the lock would stay held until it goes stale).
func wikiCompileCmd(exe, projDir string) *exec.Cmd {
	c := exec.Command(exe, "compile", "--dir", projDir)
	c.Dir = projDir
	c.Env = project.Backgrounded(os.Environ())
	c.SysProcAttr = ownProcessGroup()
	return c
}

// handleWikiCompile is the on-demand recompile behind the stale banner
// (F-0316): the whole CLI path (single-flight lock, provenance, commit+push).
// Delegation has no provider to synthesize for the browser, so it runs nothing
// and answers needs_provider. A compile already running — here or in another
// process holding the compile lock — answers 409 busy and runs nothing. A
// failure answers the last line the compile printed, so the banner can show
// why and offer a retry.
func handleWikiCompile(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	if !sameOriginJSON(r) {
		writeJSON(w, http.StatusForbidden, errorBody("cross-origin or non-JSON request refused"))
		return
	}
	if !callableLLM(projDir) {
		writeJSON(w, http.StatusOK, wikiCompileResponse{NeedsProvider: true})
		return
	}
	if _, inFlight := wikiCompiling.LoadOrStore(repoDir, true); inFlight {
		writeJSON(w, http.StatusConflict, wikiCompileResponse{Busy: true})
		return
	}
	defer wikiCompiling.Delete(repoDir)
	// ponytail: a compile that takes the lock between this probe and the
	// child's own try makes the child exit 0 having run nothing — a window of
	// milliseconds; a distinct "already running" exit status closes it if it
	// ever shows up.
	if compile.Running(repoDir) {
		writeJSON(w, http.StatusConflict, wikiCompileResponse{Busy: true})
		return
	}
	out, err := wikiCompileRunner(repoDir, projDir)
	if err != nil {
		telemetry.Warn("wiki compile failed", "project", projDir, "error", err.Error(), "output", string(out))
		writeJSON(w, http.StatusInternalServerError, errorBody(wikiCompileError(out, err)))
		return
	}
	writeJSON(w, http.StatusOK, wikiCompileResponse{Compiled: true})
}

// maxWikiCompileErrorRunes caps the failure the browser gets: the compile's
// last line can carry a provider's whole raw response (the server log keeps it).
const maxWikiCompileErrorRunes = 300

// wikiCompileError is the one-line cause of a failed recompile for the
// banner: the compile's last output line ("Error: " dropped), or err itself
// when there is none or the run was killed at its deadline, capped.
func wikiCompileError(out []byte, err error) string {
	msg := err.Error()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" && !errors.Is(err, errWikiCompileTimeout) {
		msg = strings.TrimPrefix(last, "Error: ")
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if r := []rune(msg); len(r) > maxWikiCompileErrorRunes {
		msg = string(r[:maxWikiCompileErrorRunes-1]) + "…"
	}
	return msg
}

// handleWikiPage serves one compiled page body (frontmatter stripped) by its
// relative path, guarding traversal via safeWikiRel.
func handleWikiPage(w http.ResponseWriter, repoDir, rel string) {
	if !safeWikiRel(rel) {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid page path"))
		return
	}
	body, ok := ask.ReadWikiPage(repoDir, rel)
	if !ok {
		writeJSON(w, http.StatusNotFound, errorBody("wiki page not found"))
		return
	}
	writeJSON(w, http.StatusOK, wikiPageResponse{Rel: rel, Body: body})
}

// lintFinding is one lint problem in the API's snake_case contract,
// projected from lint.Finding (which carries no JSON tags). Advisory marks a
// finding that never blocks — an advisory rule (F-0322) or wiki debt with the
// wiki off (F-0316) — so no surface counts it as open work.
type lintFinding struct {
	Rule     string `json:"rule"`
	Entity   string `json:"entity,omitempty"`
	File     string `json:"file,omitempty"`
	Detail   string `json:"detail"`
	Line     int    `json:"line,omitempty"`
	Fix      string `json:"fix,omitempty"`
	Advisory bool   `json:"advisory,omitempty"`
	// Who can clear it (F-0726): "agent" or "person". The rest is filled for
	// the person's findings only.
	Owner    string       `json:"owner,omitempty"`
	Answers  []string     `json:"answers,omitempty"`
	Targets  []lintTarget `json:"targets,omitempty"`
	Deferred bool         `json:"deferred,omitempty"`
}

// lintTarget is one entity an answer acts on.
type lintTarget struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
}

func newLintFinding(f lint.Finding) lintFinding {
	return lintFinding{Rule: f.Rule, Entity: f.Entity, File: f.File, Detail: f.Detail, Line: f.Line, Fix: f.Fix, Advisory: !lint.Blocking(f), Owner: lint.Owner(f.Rule)}
}

// lintResponse is the GET /api/lint payload; findings come already ordered
// by lint.RuleOrder. Stale marks findings served from a superseded cache
// while the background revalidation runs (F-0155) — the SSE change event
// announces the fresh pass, so a stale response is always transient.
type lintResponse struct {
	Findings []lintFinding `json:"findings"`
	Stale    bool          `json:"stale"`
}

func handleLint(w http.ResponseWriter, r *http.Request, repoDir, projDir, projectID string) {
	var p lintParams
	var gates project.GatesConfig // zero = Gauntlet on, the fail-safe
	if cfg, _, err := project.LoadConfig(projDir); err == nil {
		gates = cfg.Gates
		p = lintParams{
			staleReadyDays:    cfg.StaleReadyWindowDays(),
			staleWorkHours:    cfg.StaleWorkWindowHours(),
			staleDecisionDays: project.StaleDecisionDays(projDir),
			ignore:            cfg.SourceIgnore(),
		}
		// `cerne serve` has no list of linked bases: every base:ID would be accused.
		if !servedRemotely(r) {
			cfg.Gates = project.GatesConfig{} // the cache keeps every rule; the mode cuts below
			p.projDir, p.cfg = projDir, &cfg
		}
	}
	// Stale-while-revalidate per backend HEAD (F-0153/F-0155): the request
	// never waits for a pass when any cache exists; histograms measure only
	// real passes (inside lintFor).
	findings, stale, err := lintFor(telemetry.OpFromContext(r.Context()), projectID, repoDir, p)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	// A copy: the findings may be the cache's, and the downgrade is this
	// request's wiki.enabled, never a stamp left on them.
	findings = app.LintMode(slices.Clone(findings), gates) // light mode, F-0364
	wikiOn, _ := project.WikiEnabled(projDir)
	lint.DowngradeWikiDebt(findings, wikiOn)
	out := make([]lintFinding, len(findings))
	deferred := readDeferrals(repoDir)
	for i, f := range findings {
		out[i] = newLintFinding(f)
		// The remote serve mounts no answer route, so it offers none.
		if !servedRemotely(r) && out[i].Owner == lint.OwnerPerson {
			offerAnswers(repoDir, f, &out[i])
			out[i].Deferred = deferred.hides(f)
		}
	}
	writeJSON(w, http.StatusOK, lintResponse{Findings: out, Stale: stale})
}

// eventsResponse is the GET /api/events payload: the lifecycle event log,
// newest first for a timeline view.
type eventsResponse struct {
	Events []domain.Event `json:"events"`
}

func handleEvents(w http.ResponseWriter, repoDir string) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	events = slices.DeleteFunc(events, domain.Event.Counting)
	// ReadEvents yields chronological order; reverse to newest-first.
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}
	writeJSON(w, http.StatusOK, eventsResponse{Events: events})
}

// createFeatureRequest is the POST /api/features body.
type createFeatureRequest struct {
	Title      string   `json:"title"`
	Module     string   `json:"module"`
	Parent     string   `json:"parent"`
	Facets     []string `json:"facets"`     // closed-set axis (D-0002/D-0003); unknown facet → 422
	Components []string `json:"components"` // curated subsystem/tool axis (D-0002/D-0003)
	// "Reportar correção" (T-0006): prefix "B" mints a bug report from the form's
	// three fields; the person at the form is the human, whoever started the server.
	Prefix   string `json:"prefix"`
	Context  string `json:"context"`
	Steps    string `json:"steps"`
	Expected string `json:"expected"`
	Level    string `json:"level"` // optional (F-0611): leve|padrão|avançado or light|standard|advanced; unknown → 422
}

// createFeatureResponse is the POST /api/features 201 payload.
type createFeatureResponse struct {
	Feature store.Feature `json:"feature"`
}

func handleCreateFeature(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	var req createFeatureRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	var f store.Feature
	var err error
	if req.Prefix == "B" {
		// The person at the form is the human, even under CERNE_ACTOR=agent;
		// an empty report is refused.
		if strings.TrimSpace(req.Context) == "" {
			writeJSON(w, http.StatusUnprocessableEntity, errorBody("the report needs its context"))
			return
		}
		level := ""
		if strings.TrimSpace(req.Level) != "" {
			var ok bool
			if level, ok = doccheck.NormalizeLevel(req.Level); !ok {
				writeJSON(w, http.StatusUnprocessableEntity, errorBody("level must be one of light, standard, advanced (or leve, padrao, avancado)"))
				return
			}
		}
		body := spectmpl.BugBodyIn(store.DocsLanguage(repoDir), req.Context, req.Steps, req.Expected, level)
		f, err = app.CreateBugByHuman(repoDir, projDir, req.Title, req.Module, req.Facets, req.Components, body, app.HumanAuthor())
	} else {
		f, err = app.CreateFeature(repoDir, projDir, req.Title, req.Module, req.Parent, req.Facets, req.Components)
	}
	if errors.Is(app.Refusals(err)[0], app.ErrSimilarExists) {
		// Duplicate-registration guard (F-0147): the human sees the same
		// match list the CLI prints. 409: the conflict is with existing state.
		writeJSON(w, http.StatusConflict, errorBody(err.Error()))
		return
	}
	if err != nil {
		// Validation/module failures surface as 422 with the same
		// message the CLI prints, matching handleTransition.
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusCreated, createFeatureResponse{Feature: f})
}

// createReferenceRequest is the POST /api/references body: an external source
// (article/doc) with optional informs backlinks. No secret travels here.
type createReferenceRequest struct {
	Title      string   `json:"title"`
	URL        string   `json:"url"`
	Content    string   `json:"content"`
	Informs    []string `json:"informs"`
	Facets     []string `json:"facets"`     // closed-set axis (D-0002); unknown facet → 422
	Components []string `json:"components"` // curated subsystem/tool axis (D-0002)
}

// createReferenceResponse is the POST /api/references 201 payload.
type createReferenceResponse struct {
	Reference store.Reference `json:"reference"`
}

func handleCreateReference(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	var req createReferenceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	ref, err := app.CreateExternalReference(repoDir, projDir, req.Title, req.URL, req.Content, req.Informs, req.Facets, req.Components, false, false)
	if errors.Is(err, app.ErrSimilarExists) {
		writeJSON(w, http.StatusConflict, dupConflictBody(err)) // F-0324: same 409 shape as the feature routes
		return
	}
	if err != nil {
		// Validation (empty url, dangling informs, unknown facet) surfaces as 422, like features.
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusCreated, createReferenceResponse{Reference: ref})
}

func handleFeatureDocPut(w http.ResponseWriter, r *http.Request, repoDir, projDir, id, doc string) {
	if !localWriteOf(w, r, "text/markdown") { // audit A4: the vault writes through it
		return
	}
	body, ok := readContentBody(w, r)
	if !ok {
		return
	}
	// F-0375: the page's editor is a human's, whoever started the server.
	// F-0612: the reason a Ready card's save sends it back with, URL-encoded
	// because a header cannot carry raw non-ASCII.
	reason, _ := url.QueryUnescape(r.Header.Get("X-Cerne-Reason"))
	err := app.SaveFeatureDocWithReason(repoDir, projDir, id, doc, string(body), ifMatch(r), reason, app.HumanAuthor())
	if writeContentConflict(w, err) {
		return
	}
	switch {
	case errors.Is(err, app.ErrSendBackReason):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
	case errors.Is(err, app.ErrUnknownDoc):
		writeJSON(w, http.StatusBadRequest, errorBody("invalid document (use spec, plan or result)"))
	case errors.Is(err, app.ErrCerneIDMismatch):
		writeJSON(w, http.StatusBadRequest, errorBody(err.Error()))
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("feature not found"))
	case errors.Is(err, app.ErrFeatureFrozen):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error())) // F-0305: names the state's path
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
	}
}

// handleEntityContentPut writes a decision, note or runbook's content from the
// vault editor (F-0464), as a human (F-0375): 404 for an id that is not of
// kind's shape or does not exist, 400 for content naming another entity in
// its cerne_id, 422 past active — history takes an errata — and 409 on a
// stale If-Match.
func handleEntityContentPut(w http.ResponseWriter, r *http.Request, repoDir, projDir, kind, id string) {
	if !localWriteOf(w, r, "text/markdown") { // audit A4: no rebound name, no cross-site write
		return
	}
	body, ok := readContentBody(w, r)
	if !ok {
		return
	}
	err := app.SaveEntityContentBy(repoDir, projDir, kind, id, string(body), ifMatch(r), app.HumanAuthor())
	if writeContentConflict(w, err) {
		return
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody(kind+" not found"))
	case errors.Is(err, app.ErrCerneIDMismatch):
		writeJSON(w, http.StatusBadRequest, errorBody(err.Error()))
	case errors.Is(err, app.ErrEntityNotLive):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody("entity is not live — append an erratum instead"))
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
	}
}

// handleNoteForbid is PUT /api/notes/{id}/forbid, body {"forbid": [...]}: the
// whole list of a glossary note (F-0550), the same validation as the CLI's
// note forbid; a refusal is a 400 with its message.
func handleNoteForbid(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	var req struct {
		Forbid []string `json:"forbid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	n, err := app.SetNoteForbid(repoDir, projDir, id, req.Forbid)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("note not found"))
	case errors.Is(err, app.ErrNoteNotActive),
		errors.Is(err, domain.ErrForbidNotGlossary),
		errors.Is(err, domain.ErrForbidTooShort),
		errors.Is(err, domain.ErrForbidIsTerm),
		errors.Is(err, domain.ErrForbidOtherTerm):
		writeJSON(w, http.StatusBadRequest, errorBody(err.Error()))
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusOK, map[string]store.Note{"note": n})
	}
}

// handleKeep is POST /api/{notes,runbooks,decisions}/{id}/keep (F-0578): the
// same keep as the CLI, answering {"<kind>": entity} with the new review. An
// unknown id is 404, an entity that is not active 400.
func handleKeep(w http.ResponseWriter, repoDir, projDir, kind, id string) {
	var (
		out any
		err error
	)
	switch kind {
	case "note":
		out, err = app.KeepNote(repoDir, projDir, id)
	case "runbook":
		out, err = app.KeepRunbook(repoDir, projDir, id)
	default:
		out, err = app.KeepDecision(repoDir, projDir, id)
	}
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{kind: out})
	case strings.Contains(err.Error(), "not found"):
		writeJSON(w, http.StatusNotFound, errorBody(kind+" not found"))
	case strings.Contains(err.Error(), "is not active"):
		writeJSON(w, http.StatusBadRequest, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	}
}

// handleNoteMerge is POST /api/notes/merge, body {ids, title, body, gist,
// reason, force} (F-0574): the same app.MergeNotes as the CLI. A refusal is a
// 422 with its message (a similar live note, 409, like the other creations).
func handleNoteMerge(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	var req struct {
		IDs                       []string `json:"ids"`
		Title, Body, Gist, Reason string
		Force                     bool `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	_, n, err := app.MergeNotes(repoDir, projDir, req.IDs, req.Title, req.Body, req.Gist, req.Reason, req.Force)
	switch {
	case errors.Is(err, app.ErrSimilarExists):
		writeJSON(w, http.StatusConflict, dupConflictBody(err))
	case err != nil:
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusOK, map[string]store.Note{"note": n})
	}
}

// maxContentBody caps the markdown body of a content write (audit A7): far
// above any document, short of letting a request hold the server's memory.
const maxContentBody = 4 << 20

// readContentBody reads a content write's body up to maxContentBody: 413 past
// it, 400 when unreadable; false once it has answered.
func readContentBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxContentBody))
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		writeJSON(w, http.StatusRequestEntityTooLarge, errorBody(fmt.Sprintf("the document is larger than %d bytes", maxContentBody)))
		return nil, false
	case err != nil:
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return nil, false
	}
	return body, true
}

// ifMatch is the base hash a write carries (F-0464): the raw content_hash the
// editor loaded, "" when the header is absent or blank — no check.
func ifMatch(r *http.Request) string { return strings.TrimSpace(r.Header.Get("If-Match")) }

// writeContentConflict answers a write refused by a stale If-Match with 409,
// the backend's content and its hash, so the editor shows the difference and
// can write over it without a second read; false for any other err.
func writeContentConflict(w http.ResponseWriter, err error) bool {
	var ce *app.ContentConflictError
	if !errors.As(err, &ce) {
		return false
	}
	writeJSON(w, http.StatusConflict, map[string]string{
		"error":        app.ErrContentConflict.Error(),
		"content":      ce.Current,
		"content_hash": app.ContentHash([]byte(ce.Current)),
	})
	return true
}

// clarifyAnswerRequest is the POST /api/clarify/{id}/answer body: the exact
// anchor of ONE open marker (backend-relative doc path, byte offset, raw
// marker text — what the UI chip already carries) plus the answer.
type clarifyAnswerRequest struct {
	Doc    string `json:"doc"`
	Offset int    `json:"offset"`
	Raw    string `json:"raw"`
	Answer string `json:"answer"`
}

// handleClarifyAnswer resolves one open [ESCLARECER]/[CLARIFY] marker through
// the same core as `cerne clarify answer` (F-0193). 409 when the anchor no
// longer matches (doc advanced under the reader — reload), 404 for an unknown
// entity, 422 for a terminal one (history is answered via errata, not here).
func handleClarifyAnswer(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	var req clarifyAnswerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	if strings.TrimSpace(req.Answer) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, errorBody("answer must not be empty"))
		return
	}
	ans, err := app.AnswerClarificationAt(repoDir, projDir, id, req.Doc, req.Offset, req.Raw, req.Answer)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("entity not found"))
	case errors.Is(err, app.ErrEntityNotLive):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody("entity is not live — append an erratum instead"))
	case errors.Is(err, app.ErrClarificationGone):
		writeJSON(w, http.StatusConflict, errorBody("clarification not found at the given anchor — reload the document"))
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusOK, ans)
	}
}

// handleClarifyCorrect is the correction twin of handleClarifyAnswer (F-0197):
// same anchored body, same error mapping — it only targets an already answered
// marker and appends to its trail instead of resolving an open one.
func handleClarifyCorrect(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	var req clarifyAnswerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	if strings.TrimSpace(req.Answer) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, errorBody("answer must not be empty"))
		return
	}
	ans, err := app.CorrectClarificationAt(repoDir, projDir, id, req.Doc, req.Offset, req.Raw, req.Answer)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("entity not found"))
	case errors.Is(err, app.ErrEntityNotLive):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody("entity is not live — append an erratum instead"))
	case errors.Is(err, app.ErrClarificationGone):
		writeJSON(w, http.StatusConflict, errorBody("clarification not found at the given anchor — reload the document"))
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusOK, ans)
	}
}

// setParentRequest is the PUT /api/features/{id}/parent body; an empty parent
// detaches the feature from its epic.
type setParentRequest struct {
	Parent string `json:"parent"`
}

func handleSetParent(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	var req setParentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	switch err := app.SetFeatureParent(repoDir, projDir, id, req.Parent); {
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("feature not found"))
	case errors.Is(err, app.ErrParentNotFound),
		errors.Is(err, app.ErrParentTerminal),
		errors.Is(err, domain.ErrParentSelf),
		errors.Is(err, domain.ErrParentCycle):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	default:
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
			return
		}
		writeJSON(w, http.StatusOK, createFeatureResponse{Feature: f})
	}
}

// renameRequest is the PUT /api/features/{id}/title body.
type renameRequest struct {
	Title string `json:"title"`
}

func handleRenameTitle(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	var req renameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	switch err := app.RenameFeature(repoDir, projDir, id, req.Title); {
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("feature not found"))
	case errors.Is(err, app.ErrTitleFrozen):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
	case err != nil && strings.TrimSpace(req.Title) == "":
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	default:
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
			return
		}
		writeJSON(w, http.StatusOK, createFeatureResponse{Feature: f})
	}
}

// transitionRequest is the POST /api/features/{id}/transition body.
type transitionRequest struct {
	Action string `json:"action"`
	By     string `json:"by"`
	Reason string `json:"reason"`
	// From is the state the human saw (F-0617): revert and reject apply to
	// many states, so a card that moved while the reason was typed is refused,
	// not moved from somewhere else.
	From string `json:"from"`
	// Seen (F-0726) is the digest of the spec the person read before approving.
	Seen string `json:"seen_spec"`
}

func handleTransition(w http.ResponseWriter, r *http.Request, repoDir, projDir, id string) {
	var req transitionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
		return
	}
	f, err := store.LoadFeature(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("feature not found"))
		return
	} else if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	// ponytail: checked on the local clone, outside the transition's lock;
	// it closes the window of a human typing a reason, not a same-millisecond
	// race. Move it into the core if that ever matters.
	if req.From != "" && string(f.State) != req.From {
		writeJSON(w, http.StatusConflict, errorBody(fmt.Sprintf("%s is now %s, not %s: nothing was changed", id, f.State, req.From)))
		return
	}
	var checks []func(store.Feature) error
	if req.Seen != "" {
		checks = append(checks, app.SeenSpec(repoDir, req.Seen))
	}
	out, err := app.TransitionFeatureFromUI(telemetry.OpFromContext(r.Context()), repoDir, projDir, id, domain.Action(req.Action), req.By, req.Reason, nil, checks...)
	if err != nil {
		// Domain, gate and validation failures surface as 422 with the
		// same message the CLI prints.
		writeJSON(w, http.StatusUnprocessableEntity, errorBody(err.Error()))
		return
	}
	resp := map[string]any{
		"id":   out.ID,
		"from": string(out.From),
		"to":   string(out.To),
	}
	// Non-blocking advisories, the lines the CLI prints on stderr: a mirrored
	// card whose tracker round failed (F-0449), the parallel-work guard.
	if len(out.Warnings) > 0 {
		resp["warnings"] = out.Warnings
	}
	// What the risk gate measured on a complete (F-0516): accepted or not,
	// and one reason per condition that held the card back.
	if r := out.Risk; r != nil {
		resp["risk"] = map[string]any{"low": r.Low(), "summary": r.Summary(), "held": r.Held()}
	}
	// An approve on an approved feature (F-0318) says what it did, so the page
	// does not just read "approved → approved".
	if out.Baseline {
		resp["approval"] = "baseline"
	} else if out.From == domain.StateApproved && domain.Action(req.Action) == domain.ActionApprove {
		resp["approval"] = "renewed"
	}
	writeJSON(w, http.StatusOK, resp)
}

// Cache policy of the embedded UI (F-0560). Vite puts a content hash in every
// name under assets/, so those never change; anything else (index.html, the
// SPA fallback, unhashed root files) must be revalidated, or the browser keeps
// the previous build's index.html after an upgrade.
const (
	uiCacheRevalidate = "no-cache"
	uiCacheImmutable  = "public, max-age=31536000, immutable"
)

// spaHandler serves the embedded ui/dist tree; any path that is not an
// existing file falls back to index.html (SPA routing).
func spaHandler() http.Handler {
	dist, err := fs.Sub(ui.Dist, "dist")
	if err != nil {
		panic(err) // embed layout is fixed at build time
	}
	fileServer := http.FileServer(http.FS(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "" {
			if f, err := dist.Open(name); err == nil {
				f.Close()
				cc := uiCacheRevalidate
				if strings.HasPrefix(name, "assets/") {
					cc = uiCacheImmutable
				}
				w.Header().Set("Cache-Control", cc)
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		// Only after the open failed: a missing assets/ path (an older
		// build's) gets index.html here and must never be marked immutable.
		w.Header().Set("Cache-Control", uiCacheRevalidate)
		http.ServeFileFS(w, r, dist, "index.html")
	})
}

func errorBody(msg string) map[string]string {
	return map[string]string{"error": msg}
}

// writeJSON writes v as the JSON response body with the given status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
