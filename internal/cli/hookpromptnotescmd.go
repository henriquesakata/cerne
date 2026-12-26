package cli

import (
	"context"
	"encoding/json"
	"fmt"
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

// Prompt notes (B-0020) and the project channel (B-0054). The UserPromptSubmit
// hook delivers the session's pending channel messages, then matches the
// user's prompt against the titles of the active notes and runbooks in the
// local index and hands the agent up to notes.suggest_max `id — title (why)` lines, never the body,
// never twice in one session (the seen list is shared with the notes-on-edit
// block). Local only — it never pulls or reindexes — and fail-open: any error
// is silence.

// promptNotesBudget is the hard deadline of the lookup: a prompt is never held.
const promptNotesBudget = 200 * time.Millisecond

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
			// takes (notices, channel watermark, shown notes, deliveries) would be
			// the parent's. The child got its context and a peek of the channel at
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
			notes, ids := promptNotesBlock(in.CWD, in.SessionID, in.Prompt)
			block := promptChannel(in, notes, format == "copilot")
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

// promptChannel puts the session's pending channel messages ahead of block:
// the user's prompt is a contact point (B-0054), so a session that only
// converses still hears the channel. The Copilot CLI also runs this hook and
// ignores its output, so there it consumes nothing — unless this is the
// Copilot's own prompt hook (copilot), whose output reaches the model.
func promptChannel(in hookInput, block string, copilot bool) string {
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
	repoDir, err := guardedRepoDir(cacheDir, cfg, projDir)
	if err != nil {
		return block // F-0434
	}
	recordSessionMode(cacheDir, in, copilot)
	// F-0491 crit. 5: a turn a wake opened has the written envelope as its
	// prompt — what it shows is not repeated here.
	now := time.Now().UTC()
	ch, err := app.ChannelInjectPrompt(cacheDir, repoDir, in.SessionID, in.Prompt, now)
	return withChannel(app.TakeNotices(cacheDir, in.SessionID, now), nil, withChannel(ch, err, block)) // F-0504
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
	// Read both lists (what the edit block showed is not repeated), write only
	// the prompt's own: a reminder the agent may ignore must never silence the
	// more specific on-edit warning.
	seen := app.SeenNotes(cacheDir, sess)
	for id := range app.SeenPromptNotes(cacheDir, sess) {
		seen[id] = true
	}
	var fresh []index.TitleHit
	for _, h := range hits {
		if !seen[h.ID] {
			fresh = append(fresh, h)
		}
	}
	if len(fresh) == 0 {
		return "", nil
	}
	// F-0700: the context is the first component of the task the session is
	// bound to; the measure of that context orders the unseen title matches.
	// Read only when there is something to show (the log read is not cheap).
	repoDir, repoErr := guardedRepoDir(cacheDir, cfg, projDir)
	pctx := "prompt"
	if repoErr == nil {
		var card string
		pctx, card = promptContext(cacheDir, repoDir, sess)
		cut, _ := app.NoteCut(cacheDir, repoDir, card, nil, time.Now()) // F-0717: silently
		fresh = slices.DeleteFunc(fresh, func(h index.TitleHit) bool { _, out := cut[domain.CanonicalID(h.ID)]; return out })
		if len(fresh) > 0 { // F-0754
			covered := app.CoveredNotes(cacheDir, repoDir, projDir, true)
			fresh = slices.DeleteFunc(fresh, func(h index.TitleHit) bool { return covered[domain.CanonicalID(h.ID)] })
		}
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
	app.RecordContextDeliveries(cacheDir, time.Now(), app.DeliveryReminder, "", sess, ids, contexts)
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
