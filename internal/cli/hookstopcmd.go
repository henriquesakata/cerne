package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// End-of-turn closeout plumbing (F-0171). Stop hook: when the session still
// holds a live registration binding, remind the agent to close or update it
// before the turn ends — the board should never lie overnight. Advisory by
// design (additionalContext, never a blocking decision), 100% local (cache
// dir + local backend clone, the same guarantee as `cerne work current`), and
// fail-open like every hook subcommand.
//
// A Stop additionalContext continues the turn, so the reminder is rationed
// (F-0294): silent when stop_hook_active (the stop is our own continuation —
// otherwise it loops), and at most once per (session, binding).

// stopRemindedSubdir holds one marker per session naming the binding it was
// last reminded about. It lives outside sessions/, where every file is read as
// a binding.
const stopRemindedSubdir = "stop-reminded"

// stopContext is the Stop additionalContext envelope.
type stopContext struct {
	HookSpecificOutput struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

// cursorFollowup is Cursor's native stop envelope: the message is submitted
// as the next user turn, the equivalent of Claude Code's Stop context (F-0428).
type cursorFollowup struct {
	FollowupMessage string `json:"followup_message"`
}

func newHookStopCheckCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:    "stop-check",
		Short:  "Stop plumbing: end-of-turn closeout reminder for the session's live registration (F-0171)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runHookStopCheck(cmd, format)
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "claude", "stop envelope: claude|copilot|codex (Cursor is told by its payload)")
	return cmd
}

// blockStop is the stop answer Copilot (F-0625) and Codex (B-0145) act on: a
// block whose reason becomes the next prompt. Codex refuses any field outside
// its stop.command.output schema, hookSpecificOutput included.
type blockStop struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func runHookStopCheck(cmd *cobra.Command, format string) {
	in, err := decodeHookInput(cmd.InOrStdin())
	if err != nil || in.SessionID == "" {
		return
	}
	if in.StopHookActive {
		recordActiveStopToolCalls(in, format) // F-0684: silent, but the continuation's calls count
		return
	}
	copilot := format == "copilot" && !in.cursor()
	blocks := copilot || format == "codex" && !in.cursor()
	// The closeout is the main session's: blocking a subagent would make the
	// reason its next prompt (F-0625).
	if blocks && in.AgentID != "" {
		return
	}
	// Cursor auto-submits the reminder as the next user message (F-0428):
	// never after a turn the human aborted, or one that errored.
	if in.cursor() && in.Cursor.Status != "completed" {
		return
	}
	if copilotPluginYields(in.CWD) { // F-0626
		return
	}
	cfg, projDir, err := project.LoadConfig(in.CWD)
	if err != nil {
		return
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return
	}
	if layerGate(cacheDir, in, format) { // F-0625
		return
	}
	// F-0527: dedup between .cursor/hooks.json and .claude/settings.json.
	if !claimCursorHookCall(cacheDir, "stop-check", in) {
		return
	}
	repoDir, err := guardedRepoDir(cacheDir, cfg, projDir)
	if err != nil {
		return // F-0434
	}
	_ = app.TouchBinding(cacheDir, in.SessionID, "") // F-0361: sign of life, one stat + one chtimes, local

	// F-0309: keep the session's live features' cost snapshot current, so a
	// pruned transcript does not lose it before the stamp. Silent, fail-open.
	// ponytail: a changed transcript is re-read whole each Stop (~95 ms for a 30 MB main file); a byte-offset tail if Stop latency shows up.
	// A Copilot transcriptPath is its own events.jsonl, not a Claude transcript;
	// and through the .claude layer under Copilot nothing is delivered, so
	// nothing is made or marked either.
	if !deliversContext(format) {
		return
	}
	if !copilot {
		_ = cost.Harvest(cost.Inputs{CacheDir: cacheDir, RepoDir: repoDir, ProjectDir: projDir, Roots: claudeRoots()}, in.SessionID, in.TranscriptPath, time.Now().UTC())
		// F-0684: Claude Code's main session only, like the reminders below.
		if !in.cursor() && in.AgentID == "" && in.TranscriptPath != "" {
			recordToolCalls(cacheDir, in)
		}
	}

	// A Copilot turn is read from its own events.jsonl only; any other path is
	// no transcript for the reminders (never read as a Claude Code one).
	if copilot && !strings.HasSuffix(in.TranscriptPath, "events.jsonl") {
		in.TranscriptPath = ""
	}

	// Each part decides and rations itself; whatever is due goes out in ONE
	// envelope — a single continuation of the turn, never two.
	var parts []string
	var marks []func()
	if msg, mark := stopCloseout(cacheDir, repoDir, projDir, in); msg != "" {
		parts, marks = append(parts, msg), append(marks, mark)
	}
	if msg, mark := stopBornIncomplete(cacheDir, repoDir, projDir, in); msg != "" {
		parts, marks = append(parts, msg), append(marks, mark) // F-0634
	}
	if msg, mark := stopWorkReminder(cacheDir, repoDir, projDir, in); msg != "" {
		parts, marks = append(parts, msg), append(marks, mark) // F-0614
	}
	if msg, mark := stopResearch(cacheDir, repoDir, projDir, in); msg != "" {
		parts, marks = append(parts, msg), append(marks, mark) // F-0548
	}
	if msg, mark := stopFindings(cacheDir, repoDir, projDir, in); msg != "" {
		parts, marks = append(parts, msg), append(marks, mark) // F-0635
	}
	if len(parts) == 0 {
		return
	}

	var out any
	if blocks {
		out = blockStop{Decision: "block", Reason: strings.Join(parts, "\n\n")}
	} else if in.cursor() {
		out = cursorFollowup{FollowupMessage: strings.Join(parts, "\n\n")}
	} else {
		var sc stopContext
		sc.HookSpecificOutput.HookEventName = "Stop"
		sc.HookSpecificOutput.AdditionalContext = strings.Join(parts, "\n\n")
		out = sc
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	if err := enc.Encode(out); err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), err)
		return
	}
	recordHook(in.CWD, in, format, app.HookRecord{Hook: app.HookStop, Event: "Stop", Bytes: len(strings.Join(parts, "\n\n"))}) // F-0668
	// Marked only once delivered: an undelivered reminder must not count.
	for _, mark := range marks {
		mark()
	}
}

// maxLookupCalls is how many tool calls, with no edit, a turn may make and still
// be a quick lookup: it gets no work reminder (F-0646). Below minWebCalls, so a
// short research is still reminded.
const maxLookupCalls = 2

// stopWorkSubdir holds one marker per session that was reminded to open a work.
const stopWorkSubdir = "stop-work"

// stopWorkReminder (F-0614) tells a session bound to nothing, whose turn made more
// than maxLookupCalls tool calls or edited a file, to open a work now: the tokens and time of work with no
// feature are recorded only when a work is closed, and the bind it asks for
// claims this very turn (F-0528 crit. 9). Claude Code, Copilot (F-0648) and
// Codex (F-0707): the turn is read from the transcript of each, at most once per
// session, local. Any failure is silence (N-0021); mark records the reminder once
// it is delivered.
func stopWorkReminder(cacheDir, repoDir, projDir string, in hookInput) (string, func()) {
	if in.cursor() || in.AgentID != "" || in.TranscriptPath == "" || !project.WorkReminder(projDir) || in.SessionID == "" || strings.ContainsAny(in.SessionID, `/\.`) {
		return "", nil
	}
	marker := filepath.Join(cacheDir, stopWorkSubdir, in.SessionID)
	if _, err := os.Stat(marker); err == nil {
		return "", nil
	}
	if _, bound, err := app.CurrentBinding(cacheDir, repoDir, in.SessionID, ""); err != nil || bound {
		return "", nil
	}
	// A session with any bind in the ledger opened a work before, and knows the flow.
	if binds, err := cost.ReadBinds(cacheDir); err != nil || slices.ContainsFunc(binds, func(b cost.Bind) bool { return b.Session == in.SessionID }) {
		return "", nil
	}
	calls, edits, err := cost.TurnCalls(in.TranscriptPath)
	if err != nil || calls < 1 || edits == 0 && (calls <= maxLookupCalls || project.KnowledgeProject(projDir)) {
		return "", nil // F-0809: in a knowledge project an answer opens no work
	}
	earlier := "Opened in a later turn, add `--earlier-turns`: it then also takes every earlier turn of this session that no card or work owns. "
	if cost.NamedElsewhere(cacheDir, in.SessionID) { // B-0191: not taken there
		earlier = ""
	}
	msg := "cerne: this session did work with tools and has no work open, so its tokens and time are not recorded anywhere. " +
		"Open one now: `cerne work start \"<summary of what was done>\"` (a title with a verb and an object, like \"Investigate the push failure on the backend\"; add `--ref F-…` if it belongs to a feature) — " +
		"it takes this turn's tokens — and close it with `cerne work done W-… --note \"<outcome>\"` when you finish, which is what records the cost. " +
		earlier +
		"Skip it only if this turn was not a task (a greeting, a quick yes/no)."
	return msg, func() {
		if err := os.MkdirAll(filepath.Dir(marker), 0o755); err == nil {
			_ = os.WriteFile(marker, []byte("1\n"), 0o644)
		}
	}
}

// stopFindingsSubdir holds one marker per (session, W-) reminded to log its
// findings, named "<session> <W->".
const stopFindingsSubdir = "stop-findings"

// minFindingCalls is how many tool calls make a turn an investigation: a few
// calls are a lookup (F-0635).
const minFindingCalls = 5

// stopFindings (F-0635) tells a session bound to a W- whose log is still
// empty, after a turn of at least minFindingCalls tool calls, to log what it
// found as it goes and close with the conclusion: a work closed with only its
// title loses the investigation. Claude Code, Copilot (F-0648) and Codex
// (F-0707), at most once per (session, W-), under hooks.work_reminder, local. Any failure is silence (N-0021); mark
// records the reminder once it is delivered.
func stopFindings(cacheDir, repoDir, projDir string, in hookInput) (string, func()) {
	if in.cursor() || in.AgentID != "" || in.TranscriptPath == "" || !project.WorkReminder(projDir) {
		return "", nil
	}
	id, bound, err := app.CurrentBinding(cacheDir, repoDir, in.SessionID, "") // refuses an unsafe session id
	if err != nil || !bound || !strings.HasPrefix(id, "W-") {
		return "", nil
	}
	marker := filepath.Join(cacheDir, stopFindingsSubdir, in.SessionID+" "+id)
	if _, err := os.Stat(marker); err == nil {
		return "", nil
	}
	if log, err := store.LoadLog(repoDir, id); err != nil || len(log) > 0 || app.QueuedLogText(repoDir, id) != "" {
		return "", nil
	}
	calls, edits, err := cost.TurnCalls(in.TranscriptPath)
	if err != nil || calls < minFindingCalls || edits == 0 && project.KnowledgeProject(projDir) { // F-0809
		return "", nil
	}
	msg := fmt.Sprintf("cerne: this turn made %d tool calls on %s and its log is still empty. If it is an investigation or a troubleshooting, "+
		"record each finding as it appears — `cerne work log %s \"<finding>\"` — so another session can read what was found without this transcript, "+
		"and close with the conclusion: in `--note`, or in a research with `--informs %s` cited in the note.", calls, id, id, id)
	return msg, func() {
		if err := os.MkdirAll(filepath.Dir(marker), 0o755); err == nil {
			_ = os.WriteFile(marker, []byte("1\n"), 0o644)
		}
	}
}

// stopResearchSubdir holds one marker per session that was reminded to record
// a research; apart from stopRemindedSubdir, which holds the closeout's key.
const stopResearchSubdir = "stop-research"

// minWebCalls is how many WebSearch/WebFetch calls make a turn a research:
// one search, or one documentation page, is a lookup.
const minWebCalls = 3

// stopResearch is the F-0548 reminder to record a research: the turn that
// ends had at least minWebCalls web calls (its subagents' included) and no
// `cerne research new` or research_new. Claude Code, Copilot (F-0648) and Codex
// (F-0707), at most once per session, local (it reads the transcript, never the
// network). Any failure is silence (N-0021); mark records the reminder once it
// is delivered.
func stopResearch(cacheDir, repoDir, projDir string, in hookInput) (string, func()) {
	if in.cursor() || in.AgentID != "" || in.TranscriptPath == "" || !project.ResearchReminder(projDir) || in.SessionID == "" || strings.ContainsAny(in.SessionID, `/\.`) {
		return "", nil
	}
	marker := filepath.Join(cacheDir, stopResearchSubdir, in.SessionID)
	if _, err := os.Stat(marker); err == nil {
		return "", nil
	}
	calls, registered, err := cost.TurnWebResearch(in.TranscriptPath)
	if err != nil || registered || calls < minWebCalls {
		return "", nil
	}
	s := doclang.Sections(doclang.Research, store.DocsLanguage(repoDir))
	ask := "Record it so the next session can compare"
	if project.KnowledgeProject(projDir) { // F-0809: the person decides what the base keeps
		ask = "Offer the person to record it, and record it only after their yes"
	}
	msg := fmt.Sprintf("cerne: this turn ran %d web searches/fetches and recorded no research. "+ask+": "+
		"`cerne research new \"<question>\" --file <body with ## %s, ## %s, ## %s> --sources R-… [--follows Q-…:complements|confirms|contradicts]`. "+
		"Look for an earlier one first (`cerne research list`, `cerne search \"<topic>\"`) and say in --follows whether this one complements, confirms or contradicts it. Skip it if the turn was only a lookup.",
		calls, s[0], s[1], s[2])
	return msg, func() {
		if err := os.MkdirAll(filepath.Dir(marker), 0o755); err == nil {
			_ = os.WriteFile(marker, []byte("1\n"), 0o644)
		}
	}
}

// stopCloseout is the F-0171 closeout reminder for the session's live
// binding, at most once per (session, binding) (F-0294) — per (session,
// binding, compaction count) once the session compacted, when the line asking
// for a handoff joins it (F-0368); a card in development is cardCloseout's;
// mark records it.
func stopCloseout(cacheDir, repoDir, projDir string, in hookInput) (string, func()) {
	sess := in.SessionID
	id, ok, err := app.CurrentBinding(cacheDir, repoDir, sess, "")
	if err != nil || !ok {
		return "", nil
	}

	var msg string
	key := id // the once-per marker: the binding, plus the compaction count when the handoff line goes out (F-0368)
	switch {
	case strings.HasPrefix(id, "W-"):
		msg = fmt.Sprintf("cerne: work %s is still active as this turn ends. Close it — `cerne work done %s --note \"<outcome>\"` (or `cerne work abandon %s --reason \"...\"`) — or leave it open deliberately if the work continues next turn.", id, id, id)
		// B-0159: the work of an approved card is its queue mark, never to be closed here.
		if cards := app.ApprovedRefs(repoDir, id); len(cards) > 0 {
			msg = fmt.Sprintf("cerne: work %s is still active as this turn ends, and it holds %s (approved) in the queue until `cerne feature start`: leave it open. Passing it on is `cerne work handoff %s --next \"…\"`; giving up is `cerne work abandon %s --reason \"...\"`.", id, strings.Join(cards, ", "), id, id)
		}
		if n, last := sessionCompactions(cacheDir, sess, id); n > 0 {
			if h, ok, err := latestHandoff(repoDir, id); err == nil && (!ok || !h.CreatedAt.After(last)) {
				key = fmt.Sprintf("%s %d", id, n)
				msg += fmt.Sprintf("\nThis session compacted and %s has no handoff since: `cerne work handoff %s --next \"…\"` lets the next stretch, or another session, resume by the code.", id, id)
			}
		}
	case domain.IsFeatureID(id):
		return cardCloseout(cacheDir, repoDir, projDir, id, in)
	default:
		return "", nil
	}
	return rationed(cacheDir, sess, id, key, msg)
}

// rationed is msg unless session sess was already reminded of key, the binding
// id's; mark records it.
func rationed(cacheDir, sess, id, key, msg string) (string, func()) {
	// CurrentBinding already rejected an unsafe session id, so it is a safe
	// file name. A marker read/write failure never suppresses the reminder.
	marker := filepath.Join(cacheDir, stopRemindedSubdir, sess)
	// A counted marker of the same binding already covers its plain closeout.
	if prev, err := os.ReadFile(marker); err == nil {
		if p := strings.TrimSpace(string(prev)); p == key || key == id && strings.HasPrefix(p, id+" ") {
			return "", nil
		}
	}
	return msg, writeMarker(marker, key)
}

// writeMarker records a delivered reminder, best effort.
func writeMarker(path, key string) func() {
	return func() {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			_ = os.WriteFile(path, []byte(key+"\n"), 0o644)
		}
	}
}

// stopBornSubdir holds one marker per session: the cards its last
// incomplete-card reminder named (F-0634).
const stopBornSubdir = "stop-born"

// incompleteCards lists, for each of ids that is still a candidate, the line
// "ID (code, code)" of its approve impediments other than an open
// clarification — a question for the human, not the agent's failure (F-0634).
// It loads only the given cards, never the board. A card that cannot be read is
// left out (N-0021), never the others with it (B-0198).
func incompleteCards(repoDir, projDir string, ids []string) []string {
	var lines []string
	for _, id := range ids {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil || f.State != domain.StateCandidate {
			continue
		}
		ims, err := app.ApproveReadiness(repoDir, projDir, id)
		if err != nil {
			continue
		}
		var codes []string
		for _, im := range ims {
			if im.Code != app.ImpedimentOpenClarification {
				codes = append(codes, im.Code)
			}
		}
		if len(codes) > 0 {
			lines = append(lines, id+" ("+strings.Join(codes, ", ")+")")
		}
	}
	return lines
}

// owedChecks lists, for each of ids that is a candidate bug whose next step is
// an agent's independent check, the step cerne next gives (B-0198), with the
// key that rations it: a later vote or completion is another debt. A bug that
// cannot be read is left out. running are the ids whose check is announced
// less than 1 h ago (F-0821): nothing is owed, and the reminder forgets them.
func owedChecks(repoDir, projDir string, ids []string) (lines, keys, running []string) {
	for _, id := range ids {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			continue
		}
		route, _, err := app.RouteBug(repoDir, projDir, f)
		if err != nil || route != app.BugRouteCheck && route != app.BugRouteComplete && route != app.BugRouteSecondVote {
			continue
		}
		st, err := app.NextStep(repoDir, projDir, id)
		if err != nil || st.Actor != app.ActorAgent {
			continue // not the agent's: an open question is a person's first
		}
		if st.Running != nil {
			running = append(running, id)
			continue
		}
		line := id + " — next: " + st.Step
		if st.Command != "" {
			line += " (run: " + st.Command + ")"
		}
		key := fmt.Sprintf("%s=%d", id, route)
		// A check that was announced and lost is a new debt, told once more
		// (F-0821): read from the log, so no Stop has to see it running.
		if at := app.LastBugCheckStart(repoDir, id); !at.IsZero() {
			key += fmt.Sprintf("@%d", at.Unix())
		}
		lines, keys = append(lines, line), append(keys, key)
	}
	return lines, keys, running
}

// bornOwed is what the cards ids of one project still owe the session that
// opened them: the reminder's paragraphs and the key that rations them. where
// names another project, "" the session's.
func bornOwed(repoDir, projDir, where string, ids []string) (parts, keys, running []string) {
	lines := incompleteCards(repoDir, projDir, ids)
	checks, checkKeys, running := owedChecks(repoDir, projDir, ids)
	for _, l := range lines {
		id, _, _ := strings.Cut(l, " ")
		keys = append(keys, id)
	}
	if len(lines) > 0 {
		parts = append(parts, fmt.Sprintf("cerne: this session created %d card(s)%s that are not complete: %s. A card is registered complete in the same act — write each spec (cerne feature spec <id> --file spec.md, or fill .docs/ and cerne push, after 'cerne pull' if the spec is not there), tag it (cerne feature retag), link its capability (cerne feature capability), and run 'cerne feature approve <id> --check' until only open clarifications remain. Do not end the turn with seed specs; if a card is meant to wait for a human, say so in your reply.", len(lines), where, strings.Join(lines, ", ")))
	}
	if len(checks) > 0 {
		parts = append(parts, fmt.Sprintf("cerne: %d bug(s) this session registered%s still wait for the independent check, which is yours to start:\n%s\nDo not end the turn without it; if you cannot start another agent, say so to the person in your reply.", len(checks), where, strings.Join(checks, "\n")))
	}
	return parts, append(keys, checkKeys...), running
}

// stopBornIncomplete (F-0634) names the cards this session opened that are
// still not ready for approve, so a batch of seed specs is not left behind, and
// the bugs among them that still wait for their check (B-0198).
// It reads only the marks ledger and the clone — no transcript — so it holds
// in every harness.
func stopBornIncomplete(cacheDir, repoDir, projDir string, in hookInput) (string, func()) {
	if copilotSessionName(in.SessionID) == "" || !project.CardBirthReminder(projDir) {
		return "", nil
	}
	marks, err := cost.ReadMarks(cacheDir)
	if err != nil {
		return "", nil
	}
	// Each bug's route reads the event log: once per clone is enough, and
	// nothing below writes to a backend (memory is kept per clone).
	defer store.Remember()()
	var ids []string
	for _, m := range marks {
		if m.Session == in.SessionID && m.Role == app.RoleOpened && !slices.Contains(ids, m.Entity) {
			ids = append(ids, m.Entity)
		}
	}
	slices.Sort(ids)
	parts, keys, running := bornOwed(repoDir, projDir, "", ids)
	farParts, farKeys, farRunning := owedElsewhere(cacheDir, in.SessionID)
	parts, keys = append(parts, farParts...), append(keys, farKeys...)
	marker := filepath.Join(cacheDir, stopBornSubdir, in.SessionID)
	prev := toldBut(marker, append(running, farRunning...))
	// Rationed (F-0634): the same debt reminds once.
	key := strings.Join(keys, " ")
	if len(parts) == 0 || prev == key {
		return "", nil
	}
	return strings.Join(parts, "\n\n"), writeMarker(marker, key)
}

// toldBut is what the reminder's marker says without the checks that are
// running (F-0821): one that starts does not repeat the debt of the others.
func toldBut(marker string, running []string) string {
	data, _ := os.ReadFile(marker) // none yet: nothing told
	told := slices.DeleteFunc(strings.Fields(string(data)), func(k string) bool {
		id, _, check := strings.Cut(k, "=") // without "=" it is the card's completion
		return check && slices.Contains(running, id)
	})
	return strings.Join(told, " ")
}
