package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// Compaction plumbing (F-0368). The PreCompact hook clears the lists of notes
// already shown to whoever compacted (B-0199), asks the compaction
// summary to keep the session's W- and its latest handoff code verbatim, and
// records the instant so the Stop can remind a handoff after a compaction.
// Local only (cache dir + local backend clone), never a backend write, and
// fail-open: a compaction is never blocked.

// compactionsSubdir holds one file per session, one RFC 3339 instant per
// compaction. Outside sessions/, where every file is read as a binding.
const compactionsSubdir = "compactions"

// compactionMaxAge is how long a recorded compaction stays eligible for the
// one-shot post-compaction resume (F-0525).
const compactionMaxAge = 24 * time.Hour

func newHookPrecompactCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:    "precompact",
		Short:  "PreCompact plumbing: keep the bound W- and its latest HO- code through the compaction (F-0368)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runHookPrecompact(cmd, format)
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "claude", "output: claude|copilot (Copilot's preCompact is observational: it records only)")
	return cmd
}

func runHookPrecompact(cmd *cobra.Command, format string) {
	in, err := decodeHookInput(cmd.InOrStdin())
	if err != nil || in.SessionID == "" {
		return
	}
	dir := in.CWD
	if dir == "" {
		dir, _ = os.Getwd()
	}
	if copilotPluginYields(dir) { // F-0626
		return
	}
	if layerGateAt(dir, in, format) { // F-0625
		return
	}
	// B-0199: before the binding, which a session with no work does not have.
	if cacheDir, err := project.CacheDirAt(dir); err == nil {
		app.ResetShownNotes(cacheDir, in.SessionID, in.AgentID)
	}
	cacheDir, repoDir, workID, ok := boundLive(dir, in.SessionID)
	if !ok {
		return
	}
	// F-0527: dedup between .cursor/hooks.json and .claude/settings.json.
	if !claimCursorHookCall(cacheDir, "precompact", in) {
		return
	}
	// B-0148, B-0199: a subagent's compaction carries its parent's session id;
	// the parent did not compact, so there is nothing to record for it, and
	// its work does not belong in the subagent's summary.
	if in.AgentID != "" {
		return
	}
	recordCompaction(cacheDir, in.SessionID, workID, time.Now().UTC())
	// Cursor's preCompact is observational: it takes no additional_context
	// and plain text on stdout breaks its hook host (R-0153, F-0525). Record
	// only; the resume rides the first postToolUse after it. Copilot's is
	// notification-only too (F-0625), and Codex hands a PreCompact hook's output to
	// neither the summary nor the model (F-0660): the resume rides SessionStart.
	if in.cursor() || format == "copilot" || format == "codex" || !strings.HasPrefix(workID, "W-") {
		return
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "cerne: this session is bound to work %s. The compaction summary MUST keep these lines verbatim:\n", workID)
	fmt.Fprintf(out, "- work: %s\n", workID)
	switch h, ok, err := latestHandoff(repoDir, workID); {
	case err != nil: // unreadable store: say nothing rather than guess "no handoff"
	case ok:
		fmt.Fprintf(out, "- latest handoff: %s (%s)\n- resume with: cerne show %s\n", h.ID, h.State, h.ID)
	default:
		fmt.Fprintf(out, "- latest handoff: no handoff yet — record one with `cerne work handoff %s --next \"…\"`\n", workID)
	}
}

// boundLive resolves the session's live binding — an active W- or an
// in_development card — from the project at dir, all local.
func boundLive(dir, sess string) (cacheDir, repoDir, workID string, ok bool) {
	cfg, projDir, err := project.LoadConfig(dir)
	if err != nil {
		return "", "", "", false
	}
	cacheDir, err = project.CacheDir(cfg.ProjectID)
	if err != nil {
		return "", "", "", false
	}
	repoDir, err = guardedRepoDir(cacheDir, cfg, projDir)
	if err != nil {
		return "", "", "", false
	}
	id, live, err := app.CurrentBinding(cacheDir, repoDir, sess, "") // validates sess as a file name
	if err != nil || !live || !strings.HasPrefix(id, "W-") && !domain.IsFeatureID(id) {
		return "", "", "", false
	}
	return cacheDir, repoDir, id, true
}

// latestHandoff is the most recently created HO- of work id in the local
// clone; err when the store cannot be read (then "none" is unknown).
func latestHandoff(repoDir, workID string) (store.Handoff, bool, error) {
	all, err := store.LoadAllHandoffs(repoDir)
	if err != nil {
		return store.Handoff{}, false, err
	}
	var best store.Handoff
	found := false
	for _, h := range all {
		if (h.FromWork == workID || h.FromWork == "" && slices.Contains(h.Refs, workID)) && (!found || h.CreatedAt.After(best.CreatedAt) || h.CreatedAt.Equal(best.CreatedAt) && h.ID > best.ID) {
			best, found = h, true
		}
	}
	return best, found, nil
}

// recordCompaction appends "<workID> <instant>" to the session's compaction
// file; best effort. sess was already validated by CurrentBinding.
func recordCompaction(cacheDir, sess, workID string, at time.Time) {
	dir := filepath.Join(cacheDir, compactionsSubdir)
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, sess), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(workID + " " + at.Format(time.RFC3339Nano) + "\n")
}

// sessionCompactions counts the session's compactions recorded under workID
// and returns the last instant. A bare-instant line (the first format) counts
// for any binding; unreadable lines are skipped.
// compactionShownPath is the sidecar that records the last compaction instant
// already delivered to the model (F-0525, N-0134).
func compactionShownPath(cacheDir, sess string) string {
	return filepath.Join(cacheDir, compactionsSubdir, sess+".shown")
}

func compactionShownAt(cacheDir, sess string) time.Time {
	b, err := os.ReadFile(compactionShownPath(cacheDir, sess))
	if err != nil {
		return time.Time{}
	}
	ts, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
	if err != nil {
		return time.Time{}
	}
	return ts
}

// markCompactionShown records that the compaction at at was injected (atomic).
func markCompactionShown(cacheDir, sess string, at time.Time) {
	if at.IsZero() {
		return
	}
	dir := filepath.Join(cacheDir, compactionsSubdir)
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, sess+".shown-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	if _, err := tmp.WriteString(at.UTC().Format(time.RFC3339Nano) + "\n"); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return
	}
	_ = os.Rename(name, compactionShownPath(cacheDir, sess))
}

// consumePendingCompactionBlock returns the post-compaction resume block when
// the session has an undelivered compaction recorded for its bound work
// (F-0525). It marks the compaction delivered on success.
func consumePendingCompactionBlock(dir, cacheDir, repoDir, sess string, now time.Time) string {
	_, _, workID, ok := boundLive(dir, sess)
	if !ok {
		return ""
	}
	n, last := sessionCompactions(cacheDir, sess, workID)
	if n == 0 || last.IsZero() {
		return ""
	}
	if compactionMaxAge > 0 && now.Sub(last) > compactionMaxAge {
		return ""
	}
	shown := compactionShownAt(cacheDir, sess)
	if !last.After(shown) || !claimCompaction(cacheDir, sess, last) {
		return ""
	}
	block := compactionResumeText(repoDir, workID)
	if block == "" {
		return ""
	}
	markCompactionShown(cacheDir, sess, last)
	return block
}

// claimCompaction is true for the one hook that delivers the compaction at
// at (F-0525): Cursor runs the post-tool hooks of parallel tool calls at once,
// and each of them can read .shown before another writes it. Creating the
// marker is the exclusive step.
// ponytail: one empty marker per compaction stays in compactions/; prune them
// with the session's compaction log if that ever grows.
func claimCompaction(cacheDir, sess string, at time.Time) bool {
	name := sess + ".claim-" + strconv.FormatInt(at.UnixNano(), 10)
	f, err := os.OpenFile(filepath.Join(cacheDir, compactionsSubdir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

// compactionResumeText is the English resume block after compaction: the
// bound W- or card with its title, the card's task and out-of-scope items
// (the spec's limits), the latest handoff and where to read more (F-0525,
// F-0660). Only ids, titles, spec items and the handoff's next step.
func compactionResumeText(repoDir, id string) string {
	line, task := id, ""
	if strings.HasPrefix(id, "W-") {
		if w, err := store.LoadWork(repoDir, id); err == nil && w.State == domain.WorkActive {
			line = id + " — " + w.Title
			task = taskRef(w.Refs)
		}
	} else {
		task = id
	}
	var b strings.Builder
	h, ok, err := latestHandoff(repoDir, id)
	switch {
	case err != nil: // unreadable store: no guess about its HO
		fmt.Fprintf(&b, "AFTER COMPACTION — this session is bound to %s.", line)
	case !ok && strings.HasPrefix(id, "W-"):
		fmt.Fprintf(&b, "AFTER COMPACTION — this session is bound to %s, with no handoff yet: `cerne work handoff %s --next \"…\"` lets the next stretch, or another session, resume by the code.", line, id)
	case !ok:
		fmt.Fprintf(&b, "AFTER COMPACTION — this session is bound to %s, with no handoff yet.", line)
	default:
		fmt.Fprintf(&b, "AFTER COMPACTION — this session is bound to %s.\nLatest handoff: %s %s %s — next: %s\nRead it first: cerne show %s",
			line, h.ID, h.State, store.ShortAge(time.Since(h.CreatedAt)), truncateBody(h.Next, handoffNextRunes, 4*handoffNextRunes), h.ID)
	}
	if task == "" {
		return b.String()
	}
	title := ""
	if f, err := store.LoadFeature(repoDir, task); err == nil {
		title = " — " + f.Title + " [" + string(f.State) + "]"
	}
	fmt.Fprintf(&b, "\nTask: %s%s", task, title)
	if items := app.SpecOutOfScope(repoDir, task); len(items) > 0 {
		fmt.Fprintf(&b, "\nOut of scope (%s spec):", task)
		for _, it := range items {
			fmt.Fprintf(&b, "\n- %s", it)
		}
	}
	fmt.Fprintf(&b, "\nDetails: cerne context %s", task)
	return b.String()
}

// compactionResumeShort is compactionResumeText down to what continues the
// work: the binding, the next step cut short, and the commands that bring the
// rest (B-0190).
func compactionResumeShort(repoDir, id string) string {
	task := id
	if strings.HasPrefix(id, "W-") {
		task = ""
		if w, err := store.LoadWork(repoDir, id); err == nil && w.State == domain.WorkActive {
			task = taskRef(w.Refs)
		}
	}
	out := "AFTER COMPACTION — this session is bound to " + id + "."
	switch h, ok, err := latestHandoff(repoDir, id); {
	case err != nil:
	case ok:
		out += "\nNext: " + truncateBody(h.Next, shortNextRunes, 4*shortNextRunes) + "\nRead it first: cerne show " + h.ID
	case strings.HasPrefix(id, "W-"):
		out += "\nNo handoff yet: `cerne work handoff " + id + " --next \"…\"`."
	}
	if task != "" {
		return out + "\nDetails: cerne context " + task
	}
	return out + "\nDetails: cerne show " + id
}

// shortNextRunes caps the next step in the short resume.
const shortNextRunes = 60

func sessionCompactions(cacheDir, sess, workID string) (int, time.Time) {
	b, err := os.ReadFile(filepath.Join(cacheDir, compactionsSubdir, sess))
	if err != nil {
		return 0, time.Time{}
	}
	n, last := 0, time.Time{}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && f[0] != workID || len(f) == 0 || len(f) > 2 {
			continue
		}
		if ts, err := time.Parse(time.RFC3339Nano, f[len(f)-1]); err == nil {
			n++
			if ts.After(last) {
				last = ts
			}
		}
	}
	return n, last
}

// truncateBody flattens body to one line and cuts it to maxRunes runes and
// maxBytes bytes (the ellipsis included), marking any cut with "…".
func truncateBody(body string, maxRunes, maxBytes int) string {
	body = strings.Join(strings.Fields(body), " ")
	if utf8.RuneCountInString(body) <= maxRunes && len(body) <= maxBytes {
		return body
	}
	const ellipsis = "…"
	n, runes := 0, 0
	for i, r := range body {
		if runes == maxRunes || i+utf8.RuneLen(r) > maxBytes-len(ellipsis) {
			break
		}
		n = i + utf8.RuneLen(r)
		runes++
	}
	return body[:n] + ellipsis
}
