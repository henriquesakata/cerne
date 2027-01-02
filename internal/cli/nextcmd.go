package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/forge"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// nextGroup pairs an active feature state with its work-queue header and the
// action that advances it. queue names the group in --json; stale selects the
// approved features whose approval went stale (F-0318) — their start is
// refused, so they are never READY TO START.
type nextGroup struct {
	state  domain.FeatureState
	stale  bool
	queue  string
	header string
	action string
}

// nextGroups is the work-queue order of cerne next: what to finish, then what
// to start, then what waits on a human approve, then what to specify.
// Implemented/terminal states are omitted.
var nextGroups = []nextGroup{
	{domain.StateInDevelopment, false, "in_progress", "IN PROGRESS", "finish and run 'cerne feature complete'"},
	{domain.StateApproved, false, "ready_to_start", "READY TO START", "run 'cerne feature start'"},
	// F-0371: complete is not the end — the cost stamp and the delivery link are
	// the agent's last steps; each line carries the exact command still missing.
	{domain.StateImplemented, false, "finish_delivery", "FINISH DELIVERY", "run the command on each line"},
	// F-0318: the spec changed since approval; start is refused until a human re-approves.
	{domain.StateApproved, true, "awaiting_reapproval", "WAITING FOR RE-APPROVAL", "start is blocked: ask a human to run 'cerne feature approve <id>' (a human act)"},
	// F-0308: rehearse with --check; the approve itself is a human act (F-0131).
	{domain.StateCandidate, false, "candidates", "CANDIDATES", "write the spec, run 'cerne feature approve <id> --check', then ask a human to approve (a human act)"},
	// F-0371: nothing left for the agent — cost and delivery are in; the accept is a human act (F-0131).
	{domain.StateImplemented, false, "awaiting_accept", "WAITING FOR HUMAN ACCEPT", "ask a human to run 'cerne feature accept <id>' (a human act)"},
}

// awaitingMerge comes before awaiting_accept under [gates] accept = "merge" or
// "risk" (F-0488): the human acts on the forge, the agent records the merge
// after. An epic has no PR: it stays in awaiting_accept (F-0598).
var awaitingMerge = nextGroup{domain.StateImplemented, false, "awaiting_merge", "WAITING FOR THE MERGE", "the human's merge of the PR into the default branch is the acceptance — after it, run 'cerne feature accept --merged'"}

// queueGroups is the order of the queue: under a merge gate, the merge wait
// comes before the accept, which keeps the epics (F-0598).
func queueGroups(mergeGate bool) []nextGroup {
	if !mergeGate {
		return nextGroups
	}
	i := slices.IndexFunc(nextGroups, func(g nextGroup) bool { return g.queue == "awaiting_accept" })
	return slices.Insert(slices.Clone(nextGroups), i, awaitingMerge)
}

// nextPendingCap bounds the open-pendings block of cerne next; the rest is
// counted and left to 'cerne pending list'.
const nextPendingCap = 10

func isNextState(s domain.FeatureState) bool {
	for _, g := range nextGroups {
		if g.state == s {
			return true
		}
	}
	return false
}

// nextCollisionFileCap bounds the files listed per epic in the COLLISIONS
// block of cerne next (F-0600); the rest is counted.
const nextCollisionFileCap = 5

// printCollisions is the COLLISIONS block: per epic, the merge order and its
// rule, each shared file with the children that change it (capped unless
// all), and the live children no branch was found for.
func printCollisions(out io.Writer, cs []app.Collision, all bool) {
	fmt.Fprintf(out, "COLLISIONS (%d) — children of one epic change the same files: merge them in the order shown, each one after the previous merged\n", len(cs))
	for _, c := range cs {
		fmt.Fprintf(out, "  %s  merge order: %s (implemented first, then the earliest start)\n", c.Epic, strings.Join(c.Order, ", "))
		shown := c.Files
		if !all && len(shown) > nextCollisionFileCap {
			shown = shown[:nextCollisionFileCap]
		}
		for _, f := range shown {
			fmt.Fprintf(out, "    %s  %s\n", f.Path, strings.Join(f.Features, ", "))
		}
		if rest := len(c.Files) - len(shown); rest > 0 {
			fmt.Fprintf(out, "    … and %d more\n", rest)
		}
		if len(c.NoBranch) > 0 {
			fmt.Fprintf(out, "    no branch found: %s\n", strings.Join(c.NoBranch, ", "))
		}
	}
	fmt.Fprintln(out)
}

func newNextCmd() *cobra.Command {
	var dir string
	var asJSON, all bool
	cmd := &cobra.Command{
		Use:   "next [id]",
		Short: "Work queue: active features (by action) plus lint debts; with an id, that feature's next step",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer rememberReads(cmd)()                    // one run reads each list once (F-0777)
			if n := app.MissingSessionNotice(); n != "" { // F-0588: the hook that would have warned never ran
				fmt.Fprintln(cmd.ErrOrStderr(), n)
			}
			if len(args) == 1 {
				return runNextByID(cmd, dir, args[0], asJSON)
			}
			return runNext(cmd, dir, asJSON, all)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output (the same sections)")
	cmd.Flags().BoolVar(&all, "all", false, "text only: list every DEBTS finding (default: 3 of yours and the totals), and lift the caps on OPEN PENDINGS (10) and COLLISIONS (5 files per epic); --json is never capped")
	return cmd
}

// nextFeature is one feature of the queue: the entity plus whether its
// approval went stale (F-0318) — then its start is refused until re-approved.
type nextFeature struct {
	store.Feature
	ApprovalStale bool `json:"approval_stale"`
	// Commands (F-0371): the exact commands still missing, finish_delivery only.
	Commands []string `json:"commands,omitempty"`
	// Next (F-0789): a candidate bug's own next step.
	Next app.Step `json:"next,omitzero"`
	// PRs (F-0599): the state of each open delivery PR, as the forge reports it.
	PRs []app.PRStatus `json:"prs,omitempty"`
	// Holders (F-0650): the works of another session or actor on an
	// in-development or approved card (F-0674).
	Holders []app.Holder `json:"holders,omitempty"`
	// Handoff (F-0811): the pending handoff the card waits for, when no holder
	// line names it.
	Handoff *app.CardHandoff `json:"handoff,omitempty"`
	// MergedPR (F-0650): the merged PR whose branch cites an in-development
	// card, which then misses only complete and the accept.
	MergedPR string `json:"merged_pr,omitempty"`
	// CriticConvergence (F-0595): the last three critic passes when they found
	// at most one major each after the judge's win.
	CriticConvergence []gauntlet.PassMajors `json:"critic_convergence,omitempty"`
}

type nextGroupJSON struct {
	Queue    string              `json:"queue"`
	State    domain.FeatureState `json:"state"`
	Action   string              `json:"action"`
	Features []nextFeature       `json:"features"`
	header   string
}

// nextFinding is lint.Finding with JSON names (lint.Finding has no tags).
type nextFinding struct {
	Rule   string `json:"rule"`
	Entity string `json:"entity,omitempty"`
	File   string `json:"file,omitempty"`
	Detail string `json:"detail"`
	Line   int    `json:"line,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

func newNextFinding(f lint.Finding) nextFinding {
	return nextFinding{f.Rule, f.Entity, f.File, f.Detail, f.Line, f.Fix}
}

// nextJSON is `cerne next --json`: the text output's sections, as data.
type nextJSON struct {
	Groups            []nextGroupJSON `json:"groups"`
	EpicsReadyToClose []store.Feature `json:"epics_ready_to_close"`
	OpenPendings      []store.Pending `json:"open_pendings"`
	// WaitingForYou (F-0831): the cards whose next move is a person's, out of
	// the groups an agent takes work from.
	WaitingForYou []nextWaiting `json:"waiting_for_you,omitempty"`
	Debts             []nextFinding   `json:"debts"`
	// OnHold (F-0810): the candidates waiting to be released, out of the queue.
	OnHold       []onHoldMark `json:"on_hold,omitempty"`
	DriftPending int          `json:"drift_pending"`
	// RunbookPreflight (F-0874): runs in progress whose next step has open preconditions.
	RunbookPreflight []nextPreflight `json:"runbook_preflight,omitempty"`
	// Refreshed (F-0477): the line saying which agents' hooks and guide the
	// automatic refresh renewed, when it did.
	Refreshed string `json:"refreshed,omitempty"`
	// RiskQuestions (F-0518): under the risk gate in calibration, the cards
	// accepted on the merge whose owner has not said whether they needed them.
	RiskQuestions []string `json:"risk_questions,omitempty"`
	// GateProposals (F-0518): the open changes to the risk gate's lists, each
	// with the exact command that applies it — the owner's to run.
	GateProposals []app.GateProposal `json:"gate_proposals,omitempty"`
	// PRStateNote (F-0599): the stderr line when a PR state was not read.
	PRStateNote string `json:"pr_state_note,omitempty"`
	// Collisions (F-0600): the epics whose live children change the same files.
	Collisions []app.Collision `json:"collisions,omitempty"`
	// GitSetupMissing (F-0644): the pieces of cerne's git integration a
	// repository lacks; 'cerne pull' installs them.
	GitSetupMissing []string `json:"git_setup_missing,omitempty"`
	// DocsTracked (F-0644): git tracks files of the generated .docs/.
	DocsTracked bool `json:"docs_tracked,omitempty"`
	// LocalBackend (F-0643): the backend is a local folder with no remote.
	LocalBackend *nextLocalBackend `json:"local_backend,omitempty"`
	// Caveats (F-0699): the active caveats, the overdue ones to close or extend.
	Caveats []nextCaveat `json:"caveats,omitempty"`
	// DreamPending (F-0723): the dream proposals, of the project and personal,
	// that wait for a person.
	DreamPending int `json:"dream_pending,omitempty"`
	// Candidates (F-0767): the notes marked for a linked base, waiting for a
	// person to promote them.
	Candidates int `json:"candidates,omitempty"`
	// NoDirection (F-0749): no active decision says where the project goes.
	NoDirection bool `json:"no_direction,omitempty"`
	// WriteQueue (F-0806): the writes set aside or waiting too long.
	WriteQueue []app.QueuedRequest `json:"write_queue,omitempty"`
	riskGate   app.RiskGateView
}

// nextCaveat is an active caveat (F-0699) and whether its date passed.
type nextCaveat struct {
	store.Caveat
	Overdue bool `json:"overdue"`
}

// nextLocalBackend is the F-0643 warning as data: where the backend lives and
// the command that moves it to a remote.
type nextLocalBackend struct {
	Path    string `json:"path"`
	Command string `json:"command"`
}

// dreamReminders is what the dreaming has to read. on is dream.enabled.
// shortPass says that the line of the short pass is among them.
func dreamReminders(ctx projCtx, on bool, events []domain.Event) (out []string, shortPass bool) {
	if !on {
		return nil, false
	}
	// F-0618: sessions piled up since the last pass; file times only.
	if app.DreamDue(ctx.projDir, filepath.Dir(ctx.repoDir), on, project.DreamIntervalDays(ctx.projDir), events, cost.ClaudeRoots(), time.Now()) {
		out = append(out, "The project has sessions that no dream pass has read: run 'cerne dream' to look for what repeats across them.")
	}
	if line := shortPassLine(ctx); line != "" {
		out, shortPass = append(out, line), true
	}
	return out, shortPass
}

// printDreamReminders prints the dreaming's lines, says whether there was any,
// and takes out of findings the lint line the short pass's one already says.
func printDreamReminders(out io.Writer, ctx projCtx, on bool, events []domain.Event, findings []lint.Finding) ([]lint.Finding, bool) {
	lines, shortPass := dreamReminders(ctx, on, events)
	for _, line := range lines {
		fmt.Fprintln(out, line)
	}
	if shortPass {
		findings = slices.DeleteFunc(findings, func(f lint.Finding) bool { return f.Rule == lint.RuleNoteUnreachable && f.Fix == lint.NoteReachPass })
	}
	return findings, len(lines) > 0
}

// shortPassLine is the one line about the notes the short pass takes, "" with
// none to say: the ones with signals once they reach dream.notes_due (F-0801),
// and the ones with no condition once they are many (F-0820). Only where the
// pass runs, and not with the key at 0.
func shortPassLine(ctx projCtx) string {
	limit := project.DreamNotesDue(ctx.projDir)
	if limit <= 0 || !dreamNotesRunIn(llm.ResolveMode(ctx.cfg.LLM.Mode)) {
		return ""
	}
	signal, bare, err := app.NotesWaiting(ctx.repoDir)
	if err != nil {
		return ""
	}
	var said []string
	if signal >= limit {
		said = append(said, fmt.Sprintf("%d notes the cards showed in the wrong place since their last review", signal))
	}
	if bare >= lint.NoteReachMany {
		said = append(said, fmt.Sprintf("%d notes with no condition yet", bare))
	}
	if len(said) == 0 {
		return ""
	}
	return fmt.Sprintf("Notes wait for the short dreaming pass: %s. Run '%s' to propose where each should show up: it takes 15 at a time and spends tokens; a person accepts each change.",
		strings.Join(said, "; "), dreamPassCommand(true))
}

// runNext consolidates `status --active` and `lint` into one agent-facing work
// queue. Unlike lint it is informational: it never fails the command, even with
// findings — it answers "what should I do next", not "is the backend clean".
func runNext(cmd *cobra.Command, dir string, asJSON, all bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	refreshBases(cmd, ctx)
	features, err := store.LoadAllFeatures(ctx.repoDir)
	if err != nil {
		return err
	}
	prStates := startPRStates(ctx.cfg, ctx.projDir, features)
	findings, err := lintReusing(ctx.repoDir, ctx.projDir, ctx.cfg)
	if err != nil {
		return err
	}
	instr, err := instructionFindings(ctx.projDir)
	if err != nil {
		return err
	}
	findings = append(findings, instr...)
	lint.Sort(findings)
	lint.DowngradeWikiDebt(findings, wikiEnabled(cmd, ctx.projDir))

	missing, err := implementedMissing(ctx.repoDir, ctx.projDir, features)
	if err != nil {
		return err
	}

	mergeGate := ctx.cfg.Gates.AcceptsOnMerge() // merge, or risk (F-0516)
	groups := queueGroups(mergeGate)
	var inDev []string // in development or approved: a planned card waiting in the queue is held too (F-0674)
	for _, f := range features {
		if f.State == domain.StateInDevelopment || f.State == domain.StateApproved {
			inDev = append(inDev, f.ID)
		}
	}
	holders, handoffs := queueHolds(ctx.repoDir, inDev)
	q := nextJSON{Groups: []nextGroupJSON{}, EpicsReadyToClose: []store.Feature{}, OpenPendings: []store.Pending{}, Debts: []nextFinding{}, WriteQueue: heldWrites(queuedOf(ctx.repoDir), time.Now())}
	for _, g := range groups {
		var fs []nextFeature
		for _, f := range features {
			if f.State != g.state {
				continue
			}
			if g.state == domain.StateImplemented {
				if cmds, owes := missing[f.ID]; implementedQueue(owes, mergeGate, lint.IsEpic(f.ID, features)) == g.queue {
					fs = append(fs, nextFeature{Feature: f, Commands: cmds})
				}
				continue
			}
			if stale, _, _ := lint.SpecChangedAfterApproval(ctx.repoDir, f); stale == g.stale {
				fs = append(fs, nextFeature{Feature: f, ApprovalStale: stale, CriticConvergence: criticConvergence(ctx.repoDir, f), Holders: holders[f.ID], Handoff: unnamedHandoff(handoffs[f.ID], holders[f.ID])})
			}
		}
		if len(fs) > 0 {
			q.Groups = append(q.Groups, nextGroupJSON{g.queue, g.state, g.action, fs, g.header})
		}
	}

	addPRStates(cmd, &q, prStates)
	addCardSteps(ctx, &q)
	events, eventsErr := takeWaiting(ctx, &q, features)

	// Epics ready to close (F-0214): in_development with every child concluded
	// or dead (implemented/done/rejected/superseded) and no criterion open — the result is likely
	// already scaffolded by the last child's complete, but this block is a
	// backstop for any session that missed that stdout line.
	byParent := store.ChildrenByParent(features)
	for _, f := range features {
		if f.State != domain.StateInDevelopment {
			continue
		}
		children := byParent[f.ID]
		if len(children) == 0 {
			continue
		}
		allConcluded := true
		for _, c := range children {
			if domain.TitleEditable(c.State) {
				allConcluded = false
				break
			}
		}
		// Concluded children are not enough: the epic's complete still charges
		// its criteria (B-0144).
		if allConcluded && (!app.Marked(f) || app.MarkOverdue(f)) && app.EpicOpenCriteria(ctx.repoDir, ctx.projDir, f, features) == 0 {
			q.EpicsReadyToClose = append(q.EpicsReadyToClose, f)
		}
	}

	// Collisions (F-0600): children of one epic changing the same files, read
	// from the refs already in the clone; any git failure leaves it empty.
	q.Collisions = app.EpicCollisions(ctx.projDir, ctx.cfg.PinBranch, features, events)

	// Open pendings (F-0322): a reminder, not an interruption — after the
	// active work, before the lint debts; oldest first, capped.
	pendings, err := store.LoadAllPendings(ctx.repoDir)
	if err != nil {
		return err
	}
	for _, p := range pendings {
		if p.State == domain.PendingOpen {
			q.OpenPendings = append(q.OpenPendings, p)
		}
	}
	// LoadAllPendings is id-ordered; the stable sort keeps it as the tie-break.
	sort.SliceStable(q.OpenPendings, func(i, j int) bool { return q.OpenPendings[i].CreatedAt.Before(q.OpenPendings[j].CreatedAt) })

	// A stale pending is already in OPEN PENDINGS with its age, and a stale
	// approval on its feature's line (F-0318): not twice. Wiki debt with the
	// wiki off is nobody's work (F-0316), and the tag cleanup and the reach of
	// the notes are the curator's, not a session's (E-0005): lint still shows
	// them. Many notes without a condition are one command away (F-0783).
	caveats, err := activeCaveats(ctx.repoDir)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, c := range caveats {
		q.Caveats = append(q.Caveats, nextCaveat{c, domain.CaveatOverdue(c.Until, now)})
	}
	// ... and an overdue caveat is in CAVEATS with its two commands (F-0699).
	// The person's total counts before that filter, as the Lint screen does.
	person := countPerson(findings)
	findings = slices.DeleteFunc(findings, func(f lint.Finding) bool {
		return f.Rule == lint.RuleStalePending || f.Rule == lint.RuleOverdueCaveat || f.Rule == lint.RuleSpecChangedAfterApproval || f.Downgraded ||
			f.Rule == lint.RuleComponentSingleUse || f.Rule == lint.RuleComponentSameRoot || f.Rule == lint.RuleComponentNoteOnly ||
			(f.Rule == lint.RuleNoteUnreachable && f.Fix != lint.NoteReachPass)
	})
	for _, f := range findings {
		q.Debts = append(q.Debts, newNextFinding(f))
	}

	// Pending automatic drift updates (F-0115, D-0005): informational, so the
	// human notices what the agent applied without being asked.
	if pending, err := app.PendingDriftReviews(ctx.repoDir); err == nil {
		q.DriftPending = len(pending)
	}

	if ds, err := store.LoadAllDecisions(ctx.repoDir); err == nil {
		q.NoDirection = !slices.ContainsFunc(ds, func(d store.Decision) bool { return d.State == domain.DecisionActive && d.IsDirection() })
	}

	dreamOn, _ := project.DreamEnabled(ctx.projDir)
	if open, err := app.DreamPending(ctx.repoDir, filepath.Dir(ctx.repoDir)); err == nil && dreamOn {
		for _, p := range open {
			if _, stale := app.DreamStale(ctx.repoDir, ctx.projDir, p); stale == "" { // a stale one waits for nobody (F-0724)
				q.DreamPending++
			}
		}
	}

	q.Candidates = candidateCount(ctx.repoDir)
	q.RunbookPreflight = nextPreflights(ctx.repoDir, app.MRHost(ctx.cfg.Delivery))

	// What the risk gate asks its owner (F-0518): informational, never the agent's.
	if ctx.cfg.Gates.AcceptGate() == project.GateRisk {
		if q.riskGate, err = app.ReadRiskGate(ctx.repoDir, ctx.projDir, time.Time{}); err != nil {
			return err
		}
		q.RiskQuestions, q.GateProposals = q.riskGate.Questions, q.riskGate.Proposals
	}

	if p, ok := app.LocalBackendWithoutRemote(ctx.cfg, ctx.projDir); ok {
		q.LocalBackend = &nextLocalBackend{Path: p, Command: "cerne backend move <url>"}
	}
	gs := inspectGitSetup(ctx.projDir)
	q.GitSetupMissing, q.DocsTracked = gs.missing(), gs.DocsTracked
	out := cmd.OutOrStdout()
	// F-0477: the automatic refresh runs for the text and the JSON alike; the
	// line shows what is left (text) or comes as "refreshed" (JSON).
	line, leftover := autoRefresh(ctx.projDir)
	if asJSON {
		q.Refreshed = line
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(q)
	}
	// F-0476 crit. 4: managed files older than this binary, on top.
	spoke := line != ""
	if line != "" {
		fmt.Fprintln(out, line)
	}
	if h, g := staleManaged(ctx.projDir); len(h)+len(g) > 0 {
		spoke = true
		warn := "cerne: this project's hooks or guide are older than this cerne build — run 'cerne update'"
		if len(leftover) > 0 {
			warn += " (" + leftoverNote(leftover) + ")"
		}
		fmt.Fprintln(out, warn)
	}
	spoke = printPinHints(out, ctx) || spoke
	// F-0643: the backend is a local folder nobody else can reach.
	if lb := q.LocalBackend; lb != nil {
		spoke = true
		fmt.Fprintf(out, "The backend is a local folder with no remote (%s): the documentation exists only on this machine, and a clone of this project elsewhere cannot reach it. Move it to an empty git repository: %s — see cerne guide \"move a local backend to a remote\". Local on purpose: cerne settings set git.local_backend_ok true --scope project.\n", lb.Path, lb.Command)
	}
	// F-0644: a repository that lacks cerne's git integration, or tracks .docs/.
	if m := gs.missing(); len(m) > 0 {
		spoke = true
		fmt.Fprintf(out, "This repository lacks cerne's git integration (%s): run 'cerne pull' to install it, then commit .gitattributes and .gitignore.\n", strings.Join(m, ", "))
	}
	if gs.DocsTracked {
		spoke = true
		fmt.Fprintln(out, docsTrackedLine)
	}
	var reminded bool
	findings, reminded = printDreamReminders(out, ctx, dreamOn, events, findings)
	spoke = spoke || reminded
	if spoke {
		fmt.Fprintln(out)
	}

	width := 0
	for _, f := range features {
		if isNextState(f.State) {
			if n := utf8.RuneCountInString(f.Module); n > width {
				width = n
			}
		}
	}

	printed := printHeldWrites(out, q.WriteQueue)
	// Caveats (F-0699): every agent's warning, on top of the queue.
	if len(q.Caveats) > 0 {
		printed = true
		fmt.Fprintf(out, "CAVEATS (%d) — a warning to every agent until its date; close it when it no longer holds\n", len(q.Caveats))
		for _, c := range q.Caveats {
			fmt.Fprintln(out, "  "+materialize.CaveatLine(c.Caveat, now))
			if c.Overdue {
				fmt.Fprintf(out, "    close: cerne caveat done %s · or: cerne caveat extend %s --until <date> --reason \"…\"\n", c.ID, c.ID)
			}
		}
		fmt.Fprintln(out)
	}
	printed = printForThePerson(out, q) || printed
	if q.NoDirection { // F-0749
		fmt.Fprint(out, "No decision says where the project goes, so no session starts knowing it. Tell the person: they write it, you may draft it — cerne guide \"how do I write the direction of the project\".\n\n")
	}
	// First steps (E-0004): derived from the event log, shown above the
	// sections until the first accept; nothing is stored for them.
	if eventsErr == nil {
		knowledge := project.KnowledgeMode(ctx.projDir)
		if steps := app.FirstSteps(events, knowledge); len(steps) > 0 {
			printed = true
			printFirstSteps(out, steps, knowledge)
		}
	}
	for _, g := range q.Groups {
		printed = true
		fmt.Fprintf(out, "%s (%d) — %s\n", g.header, len(g.Features), g.Action)
		for _, f := range g.Features {
			fmt.Fprintln(out, statusLine(f.Feature, width))
			if len(f.CriticConvergence) > 0 {
				fmt.Fprintln(out, "    "+criticConvergenceLine(f.CriticConvergence))
			}
			if f.ApprovalStale {
				fmt.Fprintln(out, "    "+approvalStaleLine(f.ID))
			}
			printCardWaits(out, f)
			if f.MergedPR != "" {
				fmt.Fprintf(out, "    merged PR: complete and accept are missing (%s)\n", f.MergedPR)
			}
			printPRLines(out, f, g.Queue == awaitingMerge.queue)
			for _, c := range f.under() {
				fmt.Fprintln(out, "    "+c)
			}
		}
		fmt.Fprintln(out)
	}
	if len(q.Collisions) > 0 {
		printed = true
		printCollisions(out, q.Collisions, all)
	}

	if len(q.RiskQuestions) > 0 {
		printed = true
		c := q.riskGate.Calibration
		fmt.Fprintf(out, "RISK CALIBRATION (%d) — the owner answers, never the agent: Did this delivery need you? (%d of %d answers; the gate holds every delivery until then)\n", len(q.RiskQuestions), c.Answers, c.Target)
		for _, id := range q.RiskQuestions {
			if i := slices.IndexFunc(features, func(f store.Feature) bool { return f.ID == id }); i >= 0 {
				fmt.Fprintln(out, statusLine(features[i], width))
			}
			fmt.Fprintf(out, "    it did: cerne feature feedback %s --should-have-asked · it did not: cerne feature feedback %s --not-needed\n", id, id)
		}
		fmt.Fprintln(out)
	}

	if len(q.GateProposals) > 0 {
		printed = true
		fmt.Fprintf(out, "GATE PROPOSALS (%d) — the owner applies or dismisses each one (Settings screen of cerne ui, or the command below); an agent never does\n", len(q.GateProposals))
		for _, p := range q.GateProposals {
			change := "drop " + strings.Join(p.Remove, ", ") + " from " + p.Setting
			if p.Kind == "tighten" {
				change = "add " + strings.Join(p.Add, ", ") + " to " + p.Setting
			}
			fmt.Fprintf(out, "  %s — %s (%s)\n", p.ID, change, strings.Join(p.Cards, ", "))
			for _, s := range p.Signals {
				fmt.Fprintln(out, "    "+s)
			}
			fmt.Fprintln(out, "    apply: "+p.Command)
		}
		fmt.Fprintln(out)
	}

	if len(q.EpicsReadyToClose) > 0 {
		printed = true
		fmt.Fprintf(out, "EPICS READY TO CLOSE (%d) — fill the result and run 'cerne feature complete <id>'\n", len(q.EpicsReadyToClose))
		for _, f := range q.EpicsReadyToClose {
			fmt.Fprintln(out, statusLine(f, width))
		}
		fmt.Fprintln(out)
	}

	if open := q.OpenPendings; len(open) > 0 {
		printed = true
		fmt.Fprintf(out, "OPEN PENDINGS (%d) — resolve, drop or promote: 'cerne pending resolve|drop|promote <id>'\n", len(open))
		now := time.Now().UTC()
		shown := min(len(open), nextPendingCap)
		if all {
			shown = len(open)
		}
		for _, p := range open[:shown] {
			fmt.Fprintf(out, "  %s  %s  %s  %s\n", p.ID, pendingAge(now, p), p.From, p.Title)
		}
		if rest := len(open) - shown; rest > 0 {
			fmt.Fprintf(out, "  … and %d more ('cerne pending list')\n", rest)
		}
		fmt.Fprintln(out)
	}

	// Runbook in execution with an open precondition at its next step (F-0874):
	// informational, it does not block the step.
	for _, np := range q.RunbookPreflight {
		printed = true
		fmt.Fprintf(out, "RUNBOOK PREFLIGHT (%s %s window %s, next step %s) — %d pending, %d manual; 'cerne runbook preflight %s --ate %s'\n",
			np.Run, np.Runbook, np.Window, np.NextStep, np.Pending, np.Manual, np.Runbook, np.NextStep)
		writePreResults(out, np.openItems, false)
		fmt.Fprintln(out)
	}

	if len(findings) > 0 || (!all && person > 0) {
		printed = true
		fmt.Fprintln(out, "DEBTS (cerne lint):")
		if all {
			printFindings(out, findings)
		} else {
			states := map[string]domain.FeatureState{}
			for _, f := range features {
				states[f.ID] = f.State
			}
			printNextDoses(out, findings, person, entityTimes(ctx.repoDir, features, findings), states)
		}
	}

	if q.DriftPending > 0 {
		printed = true
		fmt.Fprintf(out, "⚠ %d automatic update(s) awaiting review — cerne drift pending\n", q.DriftPending)
	}

	if !printed {
		fmt.Fprintln(out, "Nothing pending. ✓")
	}
	return nil
}

// prReads is what startPRStates read: the open delivery PRs by card
// (F-0599), the merged PR citing each in-development card (F-0650) and the
// stderr line of a failed read.
type prReads struct {
	states map[string][]app.PRStatus
	merged map[string]forge.MergedPR
	note   string
}

// startPRStates reads the open delivery PRs of the queue's cards once
// (F-0599) while runNext builds the rest: the queue holds exactly the
// features in a next state. The merged-PR read (F-0650) runs beside it. The
// func it returns waits for both, which app.PRStateBudget bounds.
func startPRStates(cfg project.Config, projDir string, features []store.Feature) func() prReads {
	cards := slices.DeleteFunc(slices.Clone(features), func(f store.Feature) bool { return !isNextState(f.State) })
	var wg sync.WaitGroup
	var r prReads
	var mergedNote string
	wg.Add(2)
	go func() {
		defer wg.Done()
		r.states, r.note = app.ReadPRStates(cfg, projDir, cards)
	}()
	go func() {
		defer wg.Done()
		r.merged, mergedNote = app.ReadMergedPRs(cfg, projDir, cards)
	}()
	return func() prReads {
		wg.Wait()
		r.note = strings.Join(slices.DeleteFunc([]string{r.note, mergedNote}, func(n string) bool { return n == "" }), "\n")
		return r
	}
}

// addPRStates hangs each open PR's state, and the merged PR of an
// in-development card, on its card; a failed read is one stderr line, also
// kept for --json.
func addPRStates(cmd *cobra.Command, q *nextJSON, read func() prReads) {
	r := read()
	for _, g := range q.Groups {
		for i := range g.Features {
			g.Features[i].PRs = r.states[g.Features[i].ID]
			if g.State == domain.StateInDevelopment {
				g.Features[i].MergedPR = r.merged[g.Features[i].ID].URL
			}
		}
	}
	if r.note != "" {
		q.PRStateNote = r.note
		fmt.Fprintln(cmd.ErrOrStderr(), r.note)
	}
}

// printPRLines prints the state line of each open delivery PR under its card
// (F-0599). Under WAITING FOR THE MERGE the latest PR's URL line (F-0554)
// stays only when that PR has no state line.
func printPRLines(out io.Writer, f nextFeature, waitsMerge bool) {
	for _, s := range f.PRs {
		fmt.Fprintln(out, "    "+s.Line())
	}
	if mrs := f.DeliveryMRs(); waitsMerge && len(mrs) > 0 {
		latest := mrs[len(mrs)-1]
		if !slices.ContainsFunc(f.PRs, func(s app.PRStatus) bool { return s.URL == latest }) {
			fmt.Fprintln(out, "    "+latest)
		}
	}
}

// firstStepText is the line each first step shows, by key.
var firstStepText = map[string]string{
	"interview": `Ask your agent: "` + guide.InterviewAsk + `"`,
	"ask":       `Ask your agent: "` + guide.FirstFeatureAsk + `"`,
	"approve":   "Approve the spec, if a critic agent has not approved it yet: cerne ui → Kanban, or cerne feature approve <id>",
	"accept":    "Accept the delivery: cerne feature accept <id>",
	"note":      `Ask your agent: "` + guide.FirstNoteAsk + `"`,
	"reference": `Register an external source: cerne reference new "<title>" --url <url>`,
}

func printFirstSteps(out io.Writer, steps []app.FirstStep, knowledge bool) {
	fmt.Fprintf(out, "FIRST STEPS (guide: %s):\n", guide.FirstWeekURL)
	for _, s := range steps {
		mark := " "
		if s.Done {
			mark = "x"
		}
		fmt.Fprintf(out, "  [%s] %s\n", mark, firstStepText[s.Key])
	}
	if knowledge {
		fmt.Fprintf(out, "      %s\n", guide.KnowledgeAskLine)
	}
	fmt.Fprintln(out)
}

// implementedQueue is the group of an implemented card: what it still owes,
// else the merge wait under the merge gate (F-0488), else the human accept —
// an epic has no PR to merge (F-0598).
func implementedQueue(owes, mergeGate, epic bool) string {
	switch {
	case owes:
		return "finish_delivery"
	case mergeGate && !epic:
		return awaitingMerge.queue
	}
	return "awaiting_accept"
}

// implementedMissing maps each implemented feature whose next step is the
// agent's to the lines under it (F-0371): the exact commands still owed, or the
// failed check. The decision is app.NextStep's, per feature — the queue and
// `next <id>` share one rule.
func implementedMissing(repoDir, projDir string, features []store.Feature) (map[string][]string, error) {
	missing := map[string][]string{}
	for _, f := range features {
		if f.State != domain.StateImplemented {
			continue
		}
		st, err := app.NextStep(repoDir, projDir, f.ID)
		if err != nil {
			return nil, err
		}
		switch {
		case st.Actor != app.ActorAgent:
		// The merge record waits on the human's merge (F-0488): not a delivery debt.
		case st.Command == app.WaitDoneCommand(f.ID):
		case len(st.Commands) > 0:
			missing[f.ID] = st.Commands
		case st.Command != "":
			missing[f.ID] = []string{st.Command}
		default:
			missing[f.ID] = []string{st.Step}
		}
	}
	return missing, nil
}

// runNextByID prints the one next step of feature id (F-0371): who acts, what,
// and the exact command when there is one. Read-only.
func runNextByID(cmd *cobra.Command, dir, id string, asJSON bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	refreshBases(cmd, ctx)
	st, err := cardNextStep(ctx, id)
	if err != nil {
		return err
	}
	if f, err := store.LoadFeature(ctx.repoDir, domain.CanonicalID(id)); err == nil {
		st.Hold = app.MarkLine(f)
		if waitsInColumn(f.State) {
			if all, err := app.CardHandoffs(ctx.repoDir); err == nil && all[f.ID].ID != "" {
				st.Handoff = all[f.ID].Line()
			}
		}
	}
	if st.Actor == app.ActorAgent {
		st.Turn = app.PersonTurn(ctx.repoDir, ctx.projDir, domain.CanonicalID(id))
	}
	out := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(st)
	}
	if st.Turn != nil {
		fmt.Fprintln(out, st.Turn.Text())
	}
	fmt.Fprintf(out, "%s [%s] — next: %s\n", domain.CanonicalID(id), st.State, st.Step)
	if st.Hold != "" {
		fmt.Fprintln(out, st.Hold)
	}
	if st.Handoff != "" {
		fmt.Fprintln(out, st.Handoff)
	}
	switch {
	case st.Command != "":
		fmt.Fprintf(out, "run: %s\n", st.Command)
	case st.Actor == app.ActorHuman:
		fmt.Fprintln(out, "waiting on a human: no command for the agent")
	}
	return nil
}

// criticConvergence is the window Converging reads for an in-development
// feature (F-0595): its recorded critic passes against the judge's last round.
// Unreadable passes or result mean no warning, never a failed next.
func criticConvergence(repoDir string, f store.Feature) []gauntlet.PassMajors {
	if f.State != domain.StateInDevelopment {
		return nil
	}
	result, _ := os.ReadFile(filepath.Join(repoDir, "content", "features", f.ID, "result.md"))
	verdict, _ := lint.GauntletVerdict(result)
	if verdict != "win" && verdict != "tie" {
		return nil // no other verdict converges: the event log is not read
	}
	passes, err := app.CriticPasses(repoDir, f.ID)
	if err != nil {
		return nil
	}
	var pm []gauntlet.PassMajors
	for _, p := range passes {
		pm = append(pm, gauntlet.PassMajors{N: p.N, Majors: p.Majors})
	}
	window, _ := gauntlet.Converging(pm, verdict)
	return window
}

func criticConvergenceLine(w []gauntlet.PassMajors) string {
	var ns, ms []string
	for _, p := range w {
		ns, ms = append(ns, strconv.Itoa(p.N)), append(ms, strconv.Itoa(p.Majors))
	}
	return fmt.Sprintf("critic converging: passes %s found %s majors after the judge's win — ask the owner for a cap on critic passes; what is left becomes a documented limit", strings.Join(ns, ", "), strings.Join(ms, ", "))
}

// candidateCount is how many notes in force are marked for a linked base
// (F-0767); a failure to read them counts none.
func candidateCount(repoDir string) int {
	notes, _ := store.LoadAllNotes(repoDir)
	count := 0
	for _, n := range notes {
		if n.State == domain.NoteActive && n.CandidateFor != nil {
			count++
		}
	}
	return count
}

// printForThePerson prints what only a person decides, and reports whether it
// printed. The person reads no `cerne next`, so each line asks the agent to
// pass it on (F-0723, F-0618).
func printForThePerson(out io.Writer, q nextJSON) bool {
	waiting := printWaiting(out, q.WaitingForYou)
	held := printOnHold(out, len(q.OnHold), q.OnHold)
	if q.DreamPending > 0 {
		fmt.Fprintf(out, "DREAM PROPOSALS (%d) — tell the person: they decide, never the agent, on the Dreaming screen of cerne ui (Knowledge › Notes) or with 'cerne dream accept|reject <n|pN>'; 'cerne dream pending' lists them\n\n", q.DreamPending)
	}
	if q.Candidates > 0 {
		fmt.Fprintf(out, "CANDIDATES (%d) — notes marked for a linked base wait for a person to promote them ('cerne note promote', or the Notes screen of cerne ui); 'cerne note list --candidate' lists them\n\n", q.Candidates)
	}
	return waiting || held || q.DreamPending > 0 || q.Candidates > 0
}

// printPinHints suggests the keys that keep docs.lock out of the way, and
// says whether it suggested one. Both need a remote.
func printPinHints(out io.Writer, ctx projCtx) bool {
	if _, err := gitback.RemoteURL(ctx.projDir); err != nil {
		return false
	}
	if ctx.cfg.PinBranch == "" {
		// F-0546/F-0551: an unpinned docs.lock is rewritten on every branch (and
		// worktree) of a project with a remote.
		b, err := gitback.DefaultBranch(ctx.projDir)
		if err != nil || b == "" {
			return false
		}
		fmt.Fprintf(out, "docs.lock is written on every branch here: run 'cerne settings set pin_branch %s --scope project' to write it only on %s (F-0102).\n", b, b)
		return true
	}
	written := func(s project.ResolvedSetting) bool { return s.ID == "push_pin" && s.Origin == project.ScopeProject }
	if !project.KnowledgeProject(ctx.projDir) || slices.ContainsFunc(project.ResolveSettings(ctx.projDir).Settings, written) {
		return false
	}
	// F-0809
	fmt.Fprintln(out, "The docs.lock commits stay on this machine until someone pushes them: run 'cerne settings set push_pin true --scope project' to have cerne publish them, or set it to false to keep it so.")
	return true
}
