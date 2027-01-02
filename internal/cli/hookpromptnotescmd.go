package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// Prompt notes (B-0020). The UserPromptSubmit hook delivers the session's card
// notices (F-0504), then matches the
// user's prompt against the titles of the active notes and runbooks in the
// local index and hands the agent up to notes.suggest_max `id — title (why)` lines, never the body,
// never twice in one session (the seen list is shared with the notes-on-edit
// block). Local only — it never pulls or reindexes — and fail-open: any error
// is silence.

// promptNotesBudget is the hard deadline of the lookup: a prompt is never held.
var promptNotesBudget = 200 * time.Millisecond // var: a test widens it

// promptTitleMax caps a title in the block, in runes.
const promptTitleMax = 100

func newHookPromptNotesCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:    "prompt-notes",
		Short:  "UserPromptSubmit plumbing: remind the active notes and runbooks whose titles the prompt matches (B-0020)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			in, err := decodeHookInput(cmd.InOrStdin())
			// Cursor runs the .claude hooks but discards their context: nothing to
			// print, and no id may be marked as shown (B-0020).
			if err != nil || in.cursor() || in.SessionID == "" {
				return nil
			}
			// A subagent's prompt carries its parent's session id: whatever this hook
			// takes (notices, shown notes, deliveries) would be
			// the parent's. The child got its context at
			// SubagentStart (F-0661).
			if in.AgentID != "" {
				return nil
			}
			if copilotPluginYields(in.CWD) { // F-0626
				return nil
			}
			if layerGateAt(in.CWD, in, format) || !deliversContext(format) { // F-0625
				return nil
			}
			notes, ids := shortRequestLine(in, format), []string(nil)
			if notes == "" {
				notes, ids = promptNotesBlock(in.CWD, in.SessionID, in.Prompt)
			}
			block := promptNotices(in, notes, format == "copilot")
			if block == "" {
				return nil
			}
			var payload any = copilotContext{AdditionalContext: block} // userPromptSubmitted reads it top-level (F-0625)
			if format != "copilot" {
				var c sessionContext
				c.HookSpecificOutput.HookEventName = "UserPromptSubmit"
				c.HookSpecificOutput.AdditionalContext = block
				payload = c
			}
			if json.NewEncoder(cmd.OutOrStdout()).Encode(payload) == nil {
				recordHook(in.CWD, in, format, app.HookRecord{Hook: app.HookRequestNotes, Event: "UserPromptSubmit", Bytes: len(block), Notes: ids})
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "claude", "context envelope: claude|copilot")
	return cmd
}

// promptNotices puts the session's card notices (F-0504) ahead of block: the
// user's prompt is a contact point. The Copilot CLI also runs this hook and
// ignores its output, so there it consumes nothing — unless this is the
// Copilot's own prompt hook (copilot), whose output reaches the model.
func promptNotices(in hookInput, block string, copilot bool) string {
	if !copilot && copilotRunsClaudeHooks() {
		return block
	}
	cfg, projDir, err := project.LoadConfig(in.CWD)
	if err != nil {
		return block
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return block
	}
	if _, err := guardedRepoDir(cacheDir, cfg, projDir); err != nil {
		return block // F-0434
	}
	return joinBlocks(app.TakeNotices(cacheDir, in.SessionID, time.Now().UTC()), block)
}

// promptContext is the context the reminder's deliveries are measured under:
// "prompt:<first component>" of the task the session is bound to, else "prompt"
// (F-0700). card is that task, "" without one.
func promptContext(cacheDir, repoDir, sess string) (pctx, card string) {
	bound, ok, err := app.CurrentBinding(cacheDir, repoDir, sess, "")
	if err != nil || !ok {
		return "prompt", ""
	}
	id := bound
	if w, err := store.LoadWork(repoDir, bound); err == nil {
		id = taskRef(w.Refs)
	}
	if f, err := store.LoadFeature(repoDir, id); err == nil && len(f.Components) > 0 {
		return "prompt:" + f.Components[0], id
	}
	return "prompt", id
}

// promptNotesBlock is the reminder for prompt in the project at dir, or "".
func promptNotesBlock(dir, sess, prompt string) (string, []string) {
	if strings.TrimSpace(prompt) == "" {
		return "", nil
	}
	cfg, projDir, err := project.LoadConfig(dir)
	if err != nil || !project.PromptNotes(projDir) || !cloneIsOurs(cfg, projDir) {
		return "", nil
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), promptNotesBudget)
	defer cancel()
	hits, err := index.PromptTitles(ctx, filepath.Join(cacheDir, "index.db"), prompt, 20)
	if err != nil || ctx.Err() != nil {
		return "", nil
	}
	if len(hits) == 0 {
		return aboutHint(cacheDir, sess, prompt, cfg, projDir), nil
	}
	fresh := unshownHits(cacheDir, sess, hits)
	if len(fresh) == 0 {
		return "", nil
	}
	// F-0700: the context is the first component of the task the session is
	// bound to; the measure of that context orders the unseen title matches.
	// Read only when there is something to show (the log read is not cheap).
	repoDir, repoErr := guardedRepoDir(cacheDir, cfg, projDir)
	pctx, rows := "prompt", map[string]app.NoteRow(nil)
	if repoErr == nil {
		pctx, _ = promptContext(cacheDir, repoDir, sess)
		fresh, rows = servingHits(cacheDir, repoDir, projDir, sess, prompt, pctx, fresh)
		if len(fresh) == 0 {
			return "", nil
		}
	}
	use := app.NoteUseByContext(cacheDir)
	fresh = app.OrderByUse(fresh, func(h index.TitleHit) app.NoteContext { return app.NoteContext{Note: h.ID, Context: pctx} }, use)
	fresh = fresh[:min(len(fresh), project.NoteSuggestMax(projDir))]
	var ids []string
	for _, h := range fresh {
		ids = append(ids, h.ID)
	}
	// No usable session id: dedup is impossible, and the same lines on every
	// prompt are worse than silence.
	if app.MarkPromptNotesSeen(cacheDir, sess, ids) != nil {
		return "", nil
	}
	contexts := map[string]string{}
	for _, id := range ids {
		contexts[id] = pctx
	}
	app.RecordRowDeliveries(cacheDir, time.Now(), app.DeliveryReminder, "", sess, ids, contexts, rows, false)
	var b strings.Builder
	b.WriteString("cerne: notes that may apply to this prompt (run `cerne show <id>` to read one):")
	mark := repoErr == nil && project.UnreviewedMark(projDir) // a clone we cannot vouch for is not read
	for _, h := range fresh {
		fmt.Fprintf(&b, "\n- %s — %s", h.ID, capRunes(flatTitle(h.Title), promptTitleMax))
		if mark && app.NoteUnreviewedByID(repoDir, h.ID) {
			b.WriteString(app.UnreviewedMark)
		}
		reason := "title matches the prompt" // never a word of the prompt (N-0191)
		if u := use[app.NoteContext{Note: h.ID, Context: pctx}]; u.Delivered >= app.MinMeasuredDeliveries {
			reason += fmt.Sprintf("; used %d of %d here", u.Used, u.Delivered)
		}
		fmt.Fprintf(&b, " (%s)", reason)
	}
	return b.String(), ids
}

// unshownHits are the hits the session was not shown. It reads both lists (what
// the edit block showed is not repeated) and writes only the prompt's own: a
// reminder the agent may ignore must never silence the more specific on-edit
// warning.
func unshownHits(cacheDir, sess string, hits []index.TitleHit) []index.TitleHit {
	seen := shownToAgent(cacheDir, sess, "")
	for id := range app.SeenPromptNotes(cacheDir, sess) {
		seen[id] = true
	}
	var fresh []index.TitleHit
	for _, h := range hits {
		if !seen[h.ID] {
			fresh = append(fresh, h)
		}
	}
	return fresh
}

// aboutHintLine asks for one act and says where it ends (N-0306).
const aboutHintLine = "cerne: before you write the spec, ask the base once: `cerne context --about \"<question>\"`, " +
	"repeating --about for 2 to 4 short questions; where it says nothing in force answers, go on to the code."

// aboutHintKey marks, in the prompt reminder's list, that the session got the
// line; no note id looks like it.
const aboutHintKey = "context-about-hint"

// injectedTurns open the prompts a host or another session writes: Claude Code
// runs UserPromptSubmit for them too.
var injectedTurns = []string{"<task-notification", "Another Claude session sent a message:",
	"<cross-session-message", "<teammate-message", "<system-reminder>",
	"<ci-monitor-event", "<scheduled-task", "<agent-message", "<bash-input>"}

// afterReminders is prompt without the <system-reminder> blocks at its start,
// which the app puts before what the person wrote (F-0832). A block that is
// never closed stays.
func afterReminders(prompt string) string {
	prompt = strings.TrimSpace(prompt)
	for strings.HasPrefix(prompt, "<system-reminder>") {
		_, rest, closed := strings.Cut(prompt, "</system-reminder>")
		if !closed {
			break
		}
		prompt = strings.TrimSpace(rest)
	}
	return prompt
}

// injectedTurn reports a prompt the person did not write: nothing but
// reminders, or, after them, what a host or another session writes.
func injectedTurn(prompt string) bool {
	prompt = afterReminders(prompt)
	return prompt == "" || slices.ContainsFunc(injectedTurns, func(p string) bool { return strings.HasPrefix(prompt, p) })
}

// shortRequestLine is the line for a message that is only a request for the
// board or for a card (F-0832): Claude Code alone, under hooks.prompt_notes.
// The message is read before anything else, so any other one costs nothing.
func shortRequestLine(in hookInput, format string) string {
	command := "cerne status --person"
	switch said := afterReminders(in.Prompt); strings.ToLower(said) {
	case "cards", "quadro", "board":
	default:
		id, ok := domain.SpokenCardID(said)
		if !ok {
			return ""
		}
		command += " " + id
	}
	// Codex and Droid run this hook in Claude's format.
	if format != "claude" || in.codex() || os.Getenv("CLAUDECODE") != "1" {
		return ""
	}
	if _, projDir, err := project.LoadConfig(in.CWD); err != nil || !project.PromptNotes(projDir) {
		return ""
	}
	return "cerne: the person asked to see the cards: run `" + command + "` and pass its answer on, in the language of the conversation."
}

// aboutHint is the line for a long request no title matched, in a session
// bound to no card, once per session (F-0774); "" otherwise. A missing index
// is a search that did not run.
func aboutHint(cacheDir, sess, prompt string, cfg project.Config, projDir string) string {
	if injectedTurn(prompt) || !index.LongRequest(afterReminders(prompt)) || app.SeenPromptNotes(cacheDir, sess)[aboutHintKey] {
		return ""
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "index.db")); err != nil {
		return ""
	}
	repoDir, err := guardedRepoDir(cacheDir, cfg, projDir)
	if err != nil {
		return ""
	}
	if _, card := promptContext(cacheDir, repoDir, sess); card != "" {
		return ""
	}
	if app.MarkPromptNotesSeen(cacheDir, sess, []string{aboutHintKey}) != nil {
		return ""
	}
	return aboutHintLine
}

// servingHits drops, silently, the hits a check covers (F-0754) and the ones
// the table holds back (heldNotes); a runbook is no note and stays. rows are
// the rows of the notes that stay.
func servingHits(cacheDir, repoDir, projDir, sess, prompt, pctx string, hits []index.TitleHit) ([]index.TitleHit, map[string]app.NoteRow) {
	id := func(h index.TitleHit) string { return domain.CanonicalID(h.ID) }
	covered := app.CoveredNotes(cacheDir, repoDir, projDir, itemsOf(hits, id), true)
	held, rows := heldNotes(cacheDir, repoDir, sess, "", prompt, app.ByRequest, itemsOf(hits, func(h index.TitleHit) string { return h.ID }), covered,
		func(string) string { return pctx })
	return slices.DeleteFunc(hits, func(h index.TitleHit) bool { return held[id(h)] || covered[id(h)] }), rows
}
