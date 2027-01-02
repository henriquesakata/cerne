package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// Tool notes (F-0457): the notes whose declared trigger matches a tool call,
// plus the session's card notices (F-0504), shown to the agent through the
// context channel its harness documents —
// before the tool on Claude Code and Codex (PreToolUse additionalContext),
// right after it on Cursor, Gemini, Copilot and Droid, whose pre-tool hooks can only
// deny. Local only and fail-open like every hook subcommand: any error is
// silence, and the hook decides on the tool only under [gates] accept =
// "merge", where it denies an agent's PR merge (F-0488).

func newHookToolNotesCmd() *cobra.Command {
	var format string
	var after bool
	cmd := &cobra.Command{
		Use:    "tool-notes",
		Short:  "Pre/PostToolUse plumbing: show the notes whose declared trigger matches the tool call (F-0457)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runHookToolNotes(cmd, format, after)
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "claude", "context envelope: claude|codex|cursor|gemini|copilot|droid")
	cmd.Flags().BoolVar(&after, "after", false, "post-tool mode, for the harnesses that only take context after a tool (Cursor, Gemini, Copilot, Droid)")
	return cmd
}

// toolNotesEmits says whether a call answers: before the tool only Claude
// Code and Codex take context; after it only Cursor (recognized by its
// payload, whatever the wrapper passed), Gemini, Copilot and Droid. copilotCLI marks
// the Copilot CLI running the .claude hooks, whose output it ignores: marking
// notes as seen there would silence Copilot's own post-tool hook.
func toolNotesEmits(after bool, format string, cursor, copilotCLI bool) bool {
	switch {
	case cursor:
		return after
	case format == "gemini", format == "copilot", format == "droid":
		return after
	case format == "claude", format == "codex":
		return !after && !copilotCLI
	}
	return false
}

func runHookToolNotes(cmd *cobra.Command, format string, after bool) {
	in, err := decodeHookInput(cmd.InOrStdin())
	if err != nil {
		return
	}
	if copilotPluginYields(in.CWD) { // F-0626
		return
	}
	if after && in.ToolName == "Skill" && !in.cursor() { // F-0667: Claude Code only, like the listing
		recordSkillCall(in)
		return
	}
	if !after && denyAgentMerge(cmd, in, format) {
		return
	}
	if !toolNotesEmits(after, format, in.cursor(), copilotRunsClaudeHooks()) {
		return
	}
	if in.cursor() {
		format = "cursor" // F-0428: a Cursor payload, whatever the wrapper passed
	}
	switch format { // the host env fills what the payload may lack, as in the gate
	case "gemini":
		if in.SessionID == "" {
			in.SessionID = os.Getenv("GEMINI_SESSION_ID")
		}
		if in.CWD == "" {
			if in.CWD = os.Getenv("GEMINI_CWD"); in.CWD == "" {
				in.CWD = os.Getenv("GEMINI_PROJECT_DIR")
			}
		}
	case "copilot":
		if in.CWD == "" {
			in.CWD = os.Getenv("COPILOT_PROJECT_DIR")
		}
	}
	// A path makes the call an edit, whatever else its input carries (Codex's
	// apply_patch has its patch under "command", a text editor a verb).
	var ti struct {
		Command string `json:"command"`
	}
	var edited string
	paths := editedPaths(in.ToolInput)
	if format == "copilot" && !copilotMayEdit(in.ToolName) {
		paths = nil // a view has a path too (F-0625)
	}
	if len(paths) > 0 {
		if !after {
			return // before an edit, the work gate already speaks (F-0366)
		}
		edited = paths[0]
		if !filepath.IsAbs(edited) { // patch paths are relative to the cwd
			edited = filepath.Join(in.CWD, edited)
		}
	} else if json.Unmarshal(in.ToolInput, &ti); ti.Command == "" && !(after && in.cursor()) {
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
	// F-0527: dedup between .cursor/hooks.json and .claude/settings.json; a
	// Cursor payload only gets here after the tool (toolNotesEmits).
	if !claimCursorHookCall(cacheDir, "tool-notes-after", in) {
		return
	}
	repoDir, err := guardedRepoDir(cacheDir, cfg, projDir)
	if err != nil {
		return // F-0434
	}
	if !after && ti.Command != "" {
		_ = app.SeeEnforceCommand(cacheDir, projDir, in.SessionID, in.AgentID, ti.Command) // F-0754
	}
	compactResume := ""
	if after && in.AgentID == "" && (in.cursor() || format == "copilot") { // the resume is the parent's, not a subagent's (B-0148)
		compactResume = consumePendingCompactionBlock(in.CWD, cacheDir, repoDir, in.SessionID, time.Now().UTC())
	}
	block, noteIDs := toolCallBlock(cacheDir, repoDir, projDir, in, ti.Command, edited, after)
	// A shell command is a contact point too (B-0054): a session that works only
	// through Bash would otherwise see its card notices only at start.
	block = noticesThen(cacheDir, in.SessionID, in.AgentID, block)
	if compactResume != "" {
		if block != "" {
			block = compactResume + "\n\n" + block
		} else {
			block = compactResume
		}
	}
	if block == "" {
		return
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	event, name := "PostToolUse", app.HookAfterNotes // F-0668: what the log calls this answer
	var encErr error
	switch {
	case !after:
		event, name = "PreToolUse", app.HookToolNotes
		var c sessionContext
		c.HookSpecificOutput.HookEventName = event
		c.HookSpecificOutput.AdditionalContext = block
		encErr = enc.Encode(c)
	case format == "cursor":
		encErr = enc.Encode(cursorContext{AdditionalContext: block})
	case format == "copilot":
		encErr = enc.Encode(copilotContext{AdditionalContext: block})
	case format == "droid": // Claude's PostToolUse envelope (R-0184)
		var c sessionContext
		c.HookSpecificOutput.HookEventName = event
		c.HookSpecificOutput.AdditionalContext = block
		encErr = enc.Encode(c)
	default: // gemini: appended to the tool result (R-0036)
		event = "AfterTool"
		var c sessionContext
		c.HookSpecificOutput.HookEventName = event
		c.HookSpecificOutput.AdditionalContext = block
		encErr = enc.Encode(c)
	}
	if encErr == nil {
		recordHook(in.CWD, in, format, app.HookRecord{Hook: name, Event: event, Bytes: len(block), Notes: noteIDs})
	}
}

// toolCallBlock is the notes of one tool call: of the file edited, or of the
// command and then of the files it writes (F-0823). after marks a tool that
// already ran.
func toolCallBlock(cacheDir, repoDir, projDir string, in hookInput, command, edited string, after bool) (string, []string) {
	if command == "" {
		return notesOnEditBlock(cacheDir, repoDir, projDir, in.SessionID, in.AgentID, edited, " (after this edit)")
	}
	suffix := ""
	if after {
		suffix = " (the command already ran)"
	}
	block, ids, caveats := commandBlock(cacheDir, repoDir, projDir, in.SessionID, in.AgentID, command, suffix)
	// What this answer already carries, which the files do not repeat: read from
	// the answer, not from the session's list, where other agents write too.
	given := map[string]bool{}
	for _, id := range slices.Concat(ids, caveats) {
		given[id] = true
	}
	files, more := shellFileNotesBlock(cacheDir, repoDir, projDir, in, command, suffix, given)
	return joinBlocks(block, files), append(ids, more...)
}

// commandBlock is var for a test: another agent marks the session's list while
// it runs.
var commandBlock = func(cacheDir, repoDir, projDir, sess, agent, command, suffix string) (string, []string, []string) {
	return commandNotesBlock(cacheDir, repoDir, projDir, sess, agent, command, suffix)
}

// commandNotesBlock is the project notes of command, then the cerne hints of
// a long way that has a shortcut (F-0605), each once per session; "" when
// there is nothing to say.
// The ids are those of the notes it just delivered (hints are not notes), then
// those of the caveats.
func commandNotesBlock(cacheDir, repoDir, projDir, sess, agent, command, suffix string) (string, []string, []string) {
	// The caveats first (F-0699), whatever the notes switch says: they are
	// not notes, and silencing notes must not silence a warning.
	var warned []string
	caveats := caveatsBlock(context.Background(), cacheDir, shownToAgent(cacheDir, sess, agent), func(ids []string) error {
		warned = ids
		return app.MarkNotesSeen(cacheDir, sess, ids)
	}, suffix, func(ctx context.Context) ([]store.Caveat, error) {
		return app.CaveatsForCommand(ctx, cacheDir, repoDir, command)
	})
	var notes, hints string
	var ids []string
	if project.NotesOnBash(projDir) {
		notes, ids = projectNotesBlock(cacheDir, repoDir, projDir, sess, agent, command, suffix, project.UnreviewedMark(projDir))
		hints = hintsBlock(cacheDir, sess, command, suffix)
	}
	if caveats == "" {
		warned = nil // not marked, so not shown
	}
	return joinBlocks(caveats, notes, hints), ids, warned
}

// joinBlocks joins the non-empty blocks with a blank line.
func joinBlocks(blocks ...string) string {
	return strings.Join(slices.DeleteFunc(blocks, func(b string) bool { return b == "" }), "\n\n")
}

// shownToAgent is what the command reminder does not repeat to agent: what the
// session had from the reminders, and what the file reminder showed it (F-0823).
func shownToAgent(cacheDir, sess, agent string) map[string]bool {
	seen := app.SeenNotes(cacheDir, sess)
	for id := range app.SeenFileNotes(cacheDir, sess, agent) {
		seen[id] = true
	}
	return seen
}

// caveatsBlock lists the active caveats find returns that are not in seen
// (F-0699), one "- CV-NNNN until <date> — <gist>" line each under a header
// (suffix marks a tool already run), and marks them with mark; "" with no
// index, no match, no usable session or on any failure. Never a decision: a
// caveat warns, it does not block.
func caveatsBlock(parent context.Context, cacheDir string, seen map[string]bool, mark func([]string) error, suffix string, find func(context.Context) ([]store.Caveat, error)) string {
	if _, err := os.Stat(filepath.Join(cacheDir, "index.db")); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(parent, notesBudget)
	defer cancel()
	cs, err := find(ctx)
	if err != nil || ctx.Err() != nil {
		return ""
	}
	cs = slices.DeleteFunc(cs, func(c store.Caveat) bool { return seen[c.ID] })
	if len(cs) == 0 {
		return ""
	}
	var ids []string
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	// No usable session id: the same caveat on every call is worse than the
	// board's once.
	if mark(ids) != nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "cerne caveats%s:", suffix)
	now := time.Now()
	for _, c := range cs {
		b.WriteString("\n- " + materialize.CaveatLine(c, now))
	}
	return b.String()
}

// hintsBlock lists the guide hints command matches that the session has not
// seen, one line each, and marks them seen as hint:<ID> in the notes' set.
func hintsBlock(cacheDir, sess, command, suffix string) string {
	seen := app.SeenNotes(cacheDir, sess)
	var lines, ids []string
	for _, h := range guide.HintsFor(command) {
		if id := "hint:" + h.ID; !seen[id] {
			ids = append(ids, id)
			lines = append(lines, fmt.Sprintf("cerne hint%s: %s More: `cerne guide \"%s\"`", suffix, h.Text, h.Question))
		}
	}
	if len(ids) == 0 || app.MarkNotesSeen(cacheDir, sess, ids) != nil {
		return ""
	}
	return strings.Join(lines, "\n")
}

// projectNotesBlock lists up to 3 not-yet-shown active notes whose bash:
// trigger matches command, the ones that helped a card on it first, and counts
// the rest with the command that lists them (F-0748), under a header naming the matched words (suffix
// marks a command that already ran; mark is notes.unreviewed_mark), or "" (no index, no match, no usable
// session, any failure).
func projectNotesBlock(cacheDir, repoDir, projDir, sess, agent, command, suffix string, mark bool) (string, []string) {
	if _, err := os.Stat(filepath.Join(cacheDir, "index.db")); err != nil {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), notesBudget)
	defer cancel()
	notes, err := app.NotesForCommand(ctx, cacheDir, repoDir, command)
	if err != nil || ctx.Err() != nil {
		return "", nil
	}
	seen := shownToAgent(cacheDir, sess, agent)
	fresh := slices.DeleteFunc(notes, func(n app.CommandNote) bool { return seen[n.ID] })
	if len(fresh) == 0 {
		return "", nil
	}
	fresh = offeredAtCommand(cacheDir, repoDir, projDir, sess, agent, command, fresh)
	if len(fresh) == 0 {
		return "", nil
	}
	var triggers []string
	for _, n := range fresh {
		if !slices.Contains(triggers, n.Words) {
			triggers = append(triggers, n.Words)
		}
	}
	shown := firstThree(repoDir, fresh, func(n app.CommandNote) string { return n.ID }, func(c string) bool {
		w, ok := strings.CutPrefix(c, "bash:")
		return ok && slices.Contains(triggers, w) || c == app.DeliveryBash // an answer from before the context named the trigger
	})
	var ids, words []string
	for _, n := range shown {
		ids = append(ids, n.ID)
		if w := "`" + n.Words + "`"; !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	// No usable session id: dedup is impossible, and the same notes on every
	// command are worse than silence.
	if app.MarkNotesSeen(cacheDir, sess, ids) != nil {
		return "", nil
	}
	// The target is each note's own trigger, never the command: a command can
	// carry a token (B-0110).
	for _, n := range shown {
		app.RecordHookDeliveries(cacheDir, time.Now(), app.DeliveryBash, n.Words, sess, agent, []string{n.ID}, map[string]string{n.ID: "bash:" + n.Words})
	}
	var b strings.Builder
	fmt.Fprintf(&b, "cerne notes on %s%s:", strings.Join(words, ", "), suffix)
	for _, n := range shown {
		b.WriteString(noteLine(n.ID, n.Title, n.Gist, n.Unreviewed && mark))
	}
	if rest := len(fresh) - len(shown); rest > 0 { // the triggers, never the command (B-0110)
		fmt.Fprintf(&b, "\n(+%d: cerne note list --when %s)", rest, shellArg("bash:"+strings.Join(triggers, " && ")))
	}
	return b.String(), ids
}

// firstThree is the first 3 of notes. Past 3, the ones that helped a delivered
// card in a context there takes come first (F-0748), the starred ahead of them
// (F-0824).
func firstThree[T any](repoDir string, notes []T, id func(T) string, there func(context string) bool) []T {
	if len(notes) <= 3 {
		return notes
	}
	helped := app.NotesThatHelped(repoDir, there)
	first := func(n T) int {
		starred, ok := helped[id(n)]
		switch {
		case starred:
			return 0
		case ok:
			return 1
		}
		return 2
	}
	out := slices.Clone(notes)
	slices.SortStableFunc(out, func(a, b T) int { return first(a) - first(b) })
	return out[:3]
}

// shellArg is s quoted for a shell when it needs to be.
func shellArg(s string) string {
	if strings.ContainsAny(s, " \t'\"") {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	return s
}

// mergeCmdRe matches a PR/MR merge at a command position: line start, after
// ; & | ( $( or a quoted sh -c, past env assignments and the wrappers and
// keywords that run a command (sudo, env, command, exec, if, then, { …).
// The forms: gh pr merge, glab mr merge, tea pulls/pr merge, a gh/glab api
// PUT to a merge endpoint (the GET of the same path only reads), and the
// GraphQL merge mutations. A mention inside an argument (a commit message)
// is not at a command position. Known ceilings: a heredoc line that starts
// with a merge command is denied, and a merge through git push, curl or a
// non-shell tool is not seen (F-0488).
var mergeCmdRe = regexp.MustCompile(`(?m)(?:^|[;&|(]|\$\(|\b(?:ba|z)?sh\s+-c\s+["'])\s*` +
	`(?:(?:[A-Za-z_][A-Za-z0-9_]*=\S*|sudo|env|command|exec|time|nohup|xargs|if|elif|then|else|do|while|until|!|\{)\s+)*` +
	`(?:` +
	`(?:gh|glab|tea)\s[^;&|\n]*?\b(?:pr|mr|pulls?)\s+merge\b` +
	`|(?:gh|glab)\s[^;&|\n]*?\bapi\b[^;&|\n]*?(?:(?:-X\s*|--method[\s=]+)(?i:put)\b[^;&|\n]*?/(?:pulls|merge_requests)/[0-9]+/merge\b|/(?:pulls|merge_requests)/[0-9]+/merge\b[^;&|\n]*?(?:-X\s*|--method[\s=]+)(?i:put)\b)` +
	`|gh\s[^;&|\n]*?\bapi\s+graphql\b[^\n]*?\b(?:mergePullRequest|enablePullRequestAutoMerge)\b` +
	`)`)

// mergeDenyReason is what the agent reads when its merge is refused.
const mergeDenyReason = "this project accepts a card on the merge of its PR ([gates] accept = \"merge\" or \"risk\", F-0488, F-0516): the merge is the human's acceptance, so an agent never merges — ask a human to merge the PR, then record it with 'cerne feature accept --merged'"

// denyAgentMerge refuses, before the tool, an agent's PR merge in a project
// under the merge gate (F-0488 crit. 10), in the envelope of the harness that
// runs the hook. Fail-open like every hook: no project, no gate, no match is
// a pass. It reports whether it denied.
func denyAgentMerge(cmd *cobra.Command, in hookInput, format string) bool {
	var ti struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(in.ToolInput, &ti) != nil || !mergeCmdRe.MatchString(ti.Command) {
		return false
	}
	if in.cursor() {
		format = "cursor"
	}
	cwd := in.CWD
	if cwd == "" && format == "copilot" {
		cwd = os.Getenv("COPILOT_PROJECT_DIR")
	}
	cfg, _, err := project.LoadConfig(cwd)
	if err != nil || !cfg.Gates.AcceptsOnMerge() {
		return false
	}
	// F-0527 crit. 2: the other layer of the same Cursor call has denied it.
	if cacheDir, err := project.CacheDir(cfg.ProjectID); err == nil && !claimCursorHookCall(cacheDir, "merge-deny", in) {
		return true
	}
	if encodeDeny(cmd.OutOrStdout(), format, mergeDenyReason) != nil {
		return false
	}
	recordHook(cwd, in, format, app.HookRecord{Hook: app.HookGate, Event: "PreToolUse", Bytes: len(mergeDenyReason)}) // F-0668: a gate refusal
	return true
}

// heldNotes are the ones of ids a hook or the prompt reminder does not push, by
// the table (F-0819), the cards of the session being the ones in hand and here
// the path, command or prompt. It logs the ones rows 6 and 8 held, each under
// the context context gives it. rows are the others' rows, as app.HeldNotes.
func heldNotes(cacheDir, repoDir, sess, agent, here string, way app.NoteWay, ids []string, covered map[string]bool, context func(id string) string) (map[string]bool, map[string]app.NoteRow) {
	cards := sessionCards(cacheDir, repoDir, sess, agent)
	held, rows := app.HeldNotes(repoDir, ids, way, cards, here, true)
	out := map[string]bool{}
	for i, h := range held {
		out[h.ID], held[i].Context = true, context(h.ID)
	}
	card := ""
	if len(cards) > 0 {
		card = cards[0]
	}
	// Row 1 decided the covered ones first: they are not held by a later row.
	held = slices.DeleteFunc(held, func(h app.HeldNote) bool { return covered[h.ID] })
	app.RecordHeldNotes(cacheDir, time.Now(), card, sess, held)
	return out, rows
}

// offeredAtCommand are the notes of command the table and the checks leave.
func offeredAtCommand(cacheDir, repoDir, projDir, sess, agent, command string, notes []app.CommandNote) []app.CommandNote {
	words := map[string]string{} // note -> its trigger's words
	for _, n := range notes {
		words[n.ID] = n.Words
	}
	ids := itemsOf(notes, func(n app.CommandNote) string { return n.ID })
	covered := app.CoveredNotes(cacheDir, repoDir, projDir, ids, true)
	held, _ := heldNotes(cacheDir, repoDir, sess, agent, command, app.ByCommand, ids, covered,
		func(id string) string { return "bash:" + words[id] })
	return slices.DeleteFunc(notes, func(n app.CommandNote) bool { return held[n.ID] || covered[n.ID] })
}

// sessionCards are the cards subagent agent of session sess works on by its own
// binding (F-0823), else the session's.
func sessionCards(cacheDir, repoDir, sess, agent string) []string {
	if agent != "" {
		if own := boundCards(cacheDir, repoDir, sess, agent); len(own) > 0 {
			return own
		}
	}
	return boundCards(cacheDir, repoDir, sess, "")
}

// boundCards are the cards the binding of (sess, agent) names: the one it is
// bound to, or every one its work cites.
func boundCards(cacheDir, repoDir, sess, agent string) []string {
	bound, ok, err := app.CurrentBinding(cacheDir, repoDir, sess, agent)
	if err != nil || !ok {
		return nil
	}
	refs := []string{bound}
	if w, err := store.LoadWork(repoDir, bound); err == nil {
		refs = w.Refs
	}
	return cardsAmong(refs)
}

// cardsAmong are the feature-family ids of a work's refs.
func cardsAmong(refs []string) []string {
	return slices.DeleteFunc(slices.Clone(refs), func(r string) bool { return !domain.IsFeatureID(r) })
}

// itemsOf is the id of each note.
func itemsOf[T any](notes []T, id func(T) string) []string {
	ids := make([]string, len(notes))
	for i, n := range notes {
		ids[i] = id(n)
	}
	return ids
}
