package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/store"
)

// Channel contact-point plumbing (F-0325), run by the SessionStart and
// SubagentStart scripts with the hook payload on stdin. 100% local (cache dir
// + backend clone, no network) and fail-open like every hook subcommand.

// envSessionRe admits only session ids that are inert when CLAUDE_ENV_FILE is
// sourced by bash.
var envSessionRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

func newHookChannelCmd() *cobra.Command {
	var point string
	cmd := &cobra.Command{
		Use:    "channel",
		Short:  "SessionStart/SubagentStart plumbing: export CERNE_SESSION and deliver pending channel messages (F-0325)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runHookChannel(cmd, point)
			return nil
		},
	}
	cmd.Flags().StringVar(&point, "point", "session-start", "contact point: session-start|subagent")
	return cmd
}

// newHookEnvelopeCmd wraps stdin text in the additionalContext envelope of
// --event, built with encoding/json: a shell hook that only has text (the
// SubagentStart script) never hand-escapes JSON, so a control character in a
// channel message cannot break the envelope (critic C1).
func newHookEnvelopeCmd() *cobra.Command {
	var event string
	cmd := &cobra.Command{
		Use:    "envelope",
		Short:  "Hook plumbing: wrap stdin text in a hookSpecificOutput additionalContext envelope (F-0325)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			text, err := readOptionalBody(cmd, "")
			if err != nil {
				return err
			}
			var c sessionContext
			c.HookSpecificOutput.HookEventName = event
			c.HookSpecificOutput.AdditionalContext = text
			if err := json.NewEncoder(cmd.OutOrStdout()).Encode(c); err != nil {
				return err
			}
			// F-0668: the script passes its payload by environment, so an older
			// cerne ignores it and a run without it logs nothing.
			if raw := os.Getenv("CERNE_HOOK_PAYLOAD"); raw != "" {
				if in, err := decodeHookInput(strings.NewReader(raw)); err == nil {
					recordHook(in.CWD, in, "claude", app.HookRecord{Hook: app.HookSubagent, Event: event, Bytes: len(text)})
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&event, "event", "SubagentStart", "hookEventName of the envelope")
	return cmd
}

// boardDeadline bounds the session-start board (F-0409 crit. 3); loadBoard is
// a variable so tests can fail or stall it.
var (
	boardDeadline = 2 * time.Second
	loadBoard     = loadBoardFromClone
)

// loadBoardFromClone renders the in-progress board from the shared clone.
func loadBoardFromClone(repoDir string, recentDays int, now time.Time) (string, error) {
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return "", err
	}
	handoffs, err := store.LoadAllHandoffs(repoDir)
	if err != nil {
		return "", err
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return "", err
	}
	caveats, err := store.LoadAllCaveats(repoDir)
	if err != nil {
		return "", err
	}
	return materialize.RenderBoard(works, events, handoffs, caveats, now, recentDays)
}

// caveatsSection is the board's "## Caveats" section alone (F-0699 crit. 5),
// for the starts that get no board — a subagent, the session-context hook of
// the other harnesses: read from the clone, "" on any error (fail-open).
func caveatsSection(projectID string) string {
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return ""
	}
	cs, err := store.LoadAllCaveats(filepath.Join(cacheDir, "repo"))
	if err != nil {
		return ""
	}
	out, _ := materialize.RenderCaveats(cs, time.Now())
	return out
}

// fetchAgeNotice flags a clone last fetched more than 24 h ago (F-0409 crit. 2):
// the board is only as new as the clone. "" when recent or never fetched.
func fetchAgeNotice(repoDir string, now time.Time) string {
	at, ok := gitback.FetchedAt(repoDir)
	if !ok || now.Sub(at) <= 24*time.Hour {
		return ""
	}
	h := int(now.Sub(at).Hours())
	return fmt.Sprintf("cerne: the shared clone was last fetched %d day(s) ago — run `cerne pull` to refresh it.\n", h/24)
}

// sessionBoard is the board of the project's clone, "" on any error or after
// boardDeadline (fail-open, N-0021).
func sessionBoard(projectID string, recentDays int) string {
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return ""
	}
	repoDir := filepath.Join(cacheDir, "repo")
	out := withinDeadline(func() string {
		out, err := loadBoard(repoDir, recentDays, time.Now())
		if err != nil {
			return ""
		}
		return out
	})
	if out != "" {
		out += fetchAgeNotice(repoDir, time.Now())
	}
	return out
}

func runHookChannel(cmd *cobra.Command, point string) {
	in, err := decodeHookInput(cmd.InOrStdin())
	if err != nil {
		return
	}
	writeHookChannel(cmd.OutOrStdout(), in, point, "claude")
}

// writeHookChannel is the contact point's text for the payload in, written to w.
// format is the layer the call came through: claude, or the subagent hook's own.
func writeHookChannel(w io.Writer, in hookInput, point, format string) {
	// A subagent shares its parent's session id and a context that will be
	// discarded: it peeks, so consuming there never steals the parent's
	// background.
	consume := point == "session-start"
	if consume {
		exportSession(in.SessionID, fromPlugin())
	} else if point != "subagent" {
		return
	}
	cfg, projDir, err := project.LoadConfig(in.CWD)
	if err != nil {
		return
	}
	// Run by the .claude scripts, a duplicate of a live Copilot layer says
	// nothing, and one the Copilot ignores consumes nothing (F-0625). The
	// Copilot's own hook is no duplicate of itself (B-0147).
	if cacheDir, err := project.CacheDir(cfg.ProjectID); err == nil && skipClaudeLayer(cacheDir, in, format) {
		return
	}
	// F-0668: the size of each piece, to log what the start block weighs.
	var parts app.HookParts
	total, board, channel := 0, "", ""
	if consume {
		// F-0667: the listing as Claude Code read it, before the install below;
		// not in a foreign clone (F-0434), nor for Cursor or Copilot, which
		// read other folders.
		runDir := harnessDir(cfg, projDir)
		if !in.cursor() && !copilotRunsClaudeHooks() && cloneIsOurs(cfg, projDir) {
			recordSkillListing(cfg, runDir, in.SessionID)
		}
		if !cloneIsOurs(cfg, projDir) { // F-0434: a foreign clone gets nothing written
		} else if line := ensureGuide(cfg, projDir, "claude"); line != "" { // F-0630
			fmt.Fprintln(w, line)
			parts.Guide = len(line) + 1
			total += parts.Guide
		}
		stale := staleManagedNotice(runDir, cfg.SyncSkills)
		if stale != "" && runDir != projDir {
			stale = "cerne: this session runs the hooks and skills of " + runDir + " — run the commands below there.\n" + stale
		}
		fmt.Fprint(w, stale)
		total += len(stale)
		// The rules the script printed came first; it passes their size by
		// environment, not by flag, so an older cerne ignores it (N-0134).
		n, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("CERNE_HOOK_RULES_BYTES")))
		parts.Rules = max(0, n)
		if cloneIsOurs(cfg, projDir) {
			board = sessionBoard(cfg.ProjectID, cfg.RecentWorkWindowDays())
			channel = startBlock(cfg.ProjectID, in.SessionID, deliversContext("claude"))
		}
		// F-0479, B-0158: the only caller: the claim of the once-per-version
		// marker sits next to its print.
		notice := updateNotice(projDir)
		if block := projectBlock(cfg, projDir, parts.Rules+total+len(board)+len(channel)+len(notice)); block != "" {
			fmt.Fprint(w, block)
			parts.Project = len(block)
			total += len(block)
		}
		fmt.Fprint(w, notice)
		total += len(notice)
	}
	if !cloneIsOurs(cfg, projDir) { // F-0434
		return
	}
	if consume {
		fmt.Fprint(w, board)
		total += len(board)
		// The fetch-age line closing the board counts as Other, not as work.
		if i := strings.LastIndex(board, "cerne: the shared clone was last fetched"); i >= 0 {
			board = board[:i]
		}
		work, _, found := strings.Cut(board, "## Pending handoffs")
		parts.Work = len(work)
		if found {
			parts.Handoffs = len(board) - len(work)
		}
	}
	if point == "subagent" {
		fmt.Fprint(w, caveatsSection(cfg.ProjectID))
	}
	block := channel
	if point == "subagent" {
		block = startBlock(cfg.ProjectID, in.SessionID, false)
		if task := sessionTask(cfg.ProjectID, projDir, in.SessionID, in.AgentID); task != "" {
			if block != "" {
				task += "\n"
			}
			block = task + block
		}
	}
	fmt.Fprint(w, block)
	if consume {
		parts.Channel = len(block)
		total += len(block)
		recordHook(in.CWD, in, "claude", app.HookRecord{Hook: app.HookSessionStart, Event: "SessionStart", Bytes: parts.Rules + total, Parts: &parts})
		// Last, after every read of the clone above: the refresh may reset it (F-0575).
		fireSessionRefresh(cfg.ProjectID, projDir)
	}
}

// sessionStartRunes is the most a session should start with (F-0749): of a
// longer hook output Claude Code shows the agent only the first 2 KB.
const sessionStartRunes = 10000

// projectBlock is the direction, the decisions and the general rules a session
// starts with (F-0749), in what the used characters leave; "" in a foreign
// clone and on any failure (N-0021).
func projectBlock(cfg project.Config, projDir string, used int) string {
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil || !cloneIsOurs(cfg, projDir) {
		return ""
	}
	return withinDeadline(func() string {
		return app.ProjectBlock(cacheDir, filepath.Join(cacheDir, "repo"), projDir, sessionStartRunes-used, true)
	})
}

// withinDeadline is what f returns, "" when it panics or takes longer than
// boardDeadline: a session starts anyway (N-0021).
func withinDeadline(f func() string) string {
	done := make(chan string, 1)
	go func() {
		defer func() {
			if recover() != nil {
				done <- ""
			}
		}()
		done <- f()
	}()
	select {
	case out := <-done:
		return out
	case <-time.After(boardDeadline):
		return ""
	}
}

// sessionTask is what a subagent learns of its session's task (E-0005
// criterion 10): the task the session is bound to — a feature-family id, or
// the first one a bound work refs — the index of the notes that inform it and
// the package command. "" without such a binding or on any error (fail-open).
func sessionTask(projectID, projDir, sess, agent string) string {
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return ""
	}
	repoDir := filepath.Join(cacheDir, "repo")
	bound, ok, err := app.CurrentBinding(cacheDir, repoDir, sess, agent)
	if err != nil || !ok {
		return ""
	}
	id, through := bound, ""
	if w, err := store.LoadWork(repoDir, bound); err == nil {
		id, through = taskRef(w.Refs), " (bound through "+bound+")"
		if id == "" { // a work with no card still names itself (F-0661)
			return fmt.Sprintf("THIS SESSION'S WORK: %s — %s [%s] (no card among its refs; details: cerne show %s)\n", w.ID, w.Title, w.State, w.ID)
		}
	}
	f, err := store.LoadFeature(repoDir, id)
	if id == "" || err != nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "THIS SESSION'S TASK: %s — %s [%s]%s\n", f.ID, f.Title, f.State, through)
	printTaskIndex(&b, projDir, repoDir, f.ID, "", false)
	return b.String()
}

// staleManagedNotice is the session-start check of the managed assets the
// binary embeds (F-0405): a stale canonical skill is rewritten when the project
// opted into sync_skills; then the automatic refresh (F-0477) renews the agents
// whose files no one edited, and what is left is only flagged — it may have
// been edited or be versioned in the project's git. Local, no network, "" when
// everything matches or on any error (fail-open, N-0021).
// harnessDir is the folder whose .claude Claude Code runs: $CLAUDE_PROJECT_DIR
// when it is a checkout of the same project, the main checkout of a desktop
// worktree session (B-0141); the cwd's project otherwise.
func harnessDir(cfg project.Config, projDir string) string {
	d := os.Getenv("CLAUDE_PROJECT_DIR")
	if d == "" {
		return projDir
	}
	c, dir, err := project.LoadConfig(d)
	if err != nil || c.ProjectID != cfg.ProjectID {
		return projDir
	}
	return dir
}

func staleManagedNotice(projDir string, syncSkills bool) string {
	var b strings.Builder
	// sync_skills keeps its own path for the guide, ahead of the refresh (F-0477).
	// B-0099: a skill folder the project's git tracks is not rewritten: the
	// rest is, and the tracked one falls to the out-of-date warning below,
	// with the command that renews it.
	_, firstStale := staleManaged(projDir)
	agents := staleProviders(projDir, firstStale)
	trackedFolders := trackedPaths(projDir, skills.StaleFolders(projDir, agents...))
	if syncSkills && len(firstStale) > 0 {
		var now []string
		for _, n := range firstStale {
			if !slices.Contains(trackedFolders, skillFolder(projDir, n)) {
				now = append(now, n)
			}
		}
		if len(now) > 0 {
			written := slices.DeleteFunc(slices.Clone(now), func(n string) bool { return n == retiredStale })
			if len(written) == 0 { // only old folders: renew their agents alone (F-0758)
				agents = removableAgents(projDir)
			}
			if res, err := skills.InstallExcept(projDir, trackedFolders, agents...); err == nil {
				if len(written) > 0 {
					fmt.Fprintf(&b, "cerne: updated canonical skill(s) from this cerne build: %s — the new version applies from the next session (or after reloading skills).\n", strings.Join(written, ", "))
				}
				if l := removedLine(res); l != "" {
					fmt.Fprintln(&b, l)
				}
			}
		}
	}
	// F-0544: the optional skills follow the committed skills.superpowers by
	// themselves under the automatic refresh, sync_skills or not, so a clone
	// that pulls the choice gets the folders without a command. SyncOptional
	// cannot skip one folder: a stale tracked one holds the whole sync back.
	if project.AutoRefresh(projDir) {
		var heldBack []string
		for _, o := range skills.Optional() {
			if slices.ContainsFunc(trackedFolders, func(f string) bool { return path.Base(f) == o.Name }) {
				heldBack = append(heldBack, o.Name)
			}
		}
		if len(heldBack) > 0 {
			fmt.Fprintf(&b, "cerne: Superpowers skills not synced with skills.superpowers, versioned in git: %s — run `cerne skill install` on the default branch and commit.\n", strings.Join(heldBack, ", "))
		} else {
			var changed []string
			for _, r := range skills.SyncOptional(projDir, hooks.DetectProviders(projDir)...) {
				if r.Status != skills.StatusUnchanged {
					changed = append(changed, r.Skill+" "+string(r.Status)+" in "+r.Path)
				}
			}
			if len(changed) > 0 {
				fmt.Fprintf(&b, "cerne: Superpowers skills synced with skills.superpowers: %s — they apply from the next session (or after reloading skills).\n", strings.Join(changed, ", "))
			}
		}
	}
	line, leftover := autoRefresh(projDir)
	if line != "" {
		fmt.Fprintln(&b, line)
	}
	if syncSkills {
		leftover = append(leftover, trackedFolders...)
	}
	staleHooks, staleSkills := staleManaged(projDir)
	var warns []string
	if syncSkills && len(staleSkills) == 0 {
		staleSkills = trackedFolders // beside a current .claude/skills only the folder tells (B-0174)
	}
	if len(staleSkills) > 0 && (!syncSkills || len(trackedFolders) > 0) {
		warns = append(warns, fmt.Sprintf("cerne: canonical skill(s) out of date with this cerne build: %s — run `cerne update`.", strings.Join(staleSkills, ", ")))
	}
	if n := len(staleHooks); n > 0 {
		warns = append(warns, fmt.Sprintf("cerne: %d managed hook(s) out of date with this cerne build — run `cerne update` and review the diff.", n))
	}
	if len(warns) > 0 && len(leftover) > 0 { // crit. 2: the warning names what was left and why
		warns[len(warns)-1] += " (" + leftoverNote(leftover) + ")"
	}
	for _, w := range warns {
		fmt.Fprintln(&b, w)
	}
	return b.String()
}

// skillFolder is the project-relative folder of a stale skill as skills.Stale
// names it: "x" is under the project's skills root, "x (codex)" under that
// agent's. "" for a name that is no such folder ("x (left over...)").
func skillFolder(projDir, name string) string {
	root := skills.ProjectSkillsDir(projDir)
	name, note, noted := strings.Cut(name, " (")
	if noted {
		p := hooks.Provider(strings.TrimSuffix(note, ")"))
		if !slices.Contains(hooks.AgentProviders(), p) {
			return ""
		}
		root = skills.GuideDir(projDir, p)
	}
	rel, err := filepath.Rel(projDir, filepath.Join(root, name))
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

// fromPlugin reports whether this process runs from the Claude Code plugin,
// whose entry script sets CERNE_PLUGIN=1 (F-0454).
func fromPlugin() bool { return os.Getenv("CERNE_PLUGIN") == "1" }

// withoutPluginAbsent drops, under the plugin, the canonical Claude Code
// skills and hook scripts the project does not have at all: the plugin
// delivers them, so they are not stale. A present copy that diverges stays.
func withoutPluginAbsent(projDir string, names []string) []string {
	if !fromPlugin() {
		return names
	}
	absent := map[string]bool{}
	missing := func(p string) bool { _, err := os.Stat(p); return errors.Is(err, fs.ErrNotExist) }
	for _, s := range skills.All() {
		absent[s.Name] = missing(filepath.Join(skills.ProjectSkillsDir(projDir), s.Name, "SKILL.md"))
	}
	for _, a := range hooks.Assets() {
		absent[a.Script] = missing(filepath.Join(projDir, ".claude", "hooks", a.Script))
	}
	return slices.DeleteFunc(names, func(n string) bool { return absent[n] })
}

// staleProviders is the agents a sync rewrites: every detected one, plus
// Copilot when its copies are among the stale names (F-0444). Claude Code is
// one only where .claude/ is, or in a project with no agent at all: the
// renewal connects no agent the project does not have (B-0174).
func staleProviders(projDir string, names []string) []hooks.Provider {
	ps := hooks.DetectProviders(projDir)
	if !slices.Contains(ps, hooks.ProviderCopilot) && slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, "copilot") }) {
		ps = append(ps, hooks.ProviderCopilot)
	}
	if len(ps) == 0 || hooks.Detected(projDir, hooks.ProviderClaude) {
		ps = append([]hooks.Provider{hooks.ProviderClaude}, ps...)
	}
	return ps
}

// channelBlock is session sess's pending channel block for the project, ""
// when there is nothing to deliver or on any error (fail-open, N-0021).
func channelBlock(projectID, sess string, consume bool) string {
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return ""
	}
	block, err := app.ChannelInject(cacheDir, filepath.Join(cacheDir, "repo"), sess, consume, time.Now().UTC())
	if err != nil {
		return ""
	}
	return block
}

// startBlock is channelBlock at a hook's session start, led by the session's
// card notices (F-0504). Only hooks take the notices: a hook tells a subagent
// apart (its peek, an agent_id), while `cerne next` inside a subagent runs
// under the parent's CERNE_SESSION and would hand the parent's notices away.
func startBlock(projectID, sess string, consume bool) string {
	block := channelBlock(projectID, sess, consume)
	if !consume {
		return block
	}
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return block
	}
	return withChannel(app.TakeNotices(cacheDir, sess, time.Now().UTC()), nil, block)
}

// channelThen puts session sess's card notices (F-0504) and pending channel
// block (F-0325) ahead of
// block, consuming it, at a tool call — an edit, a shell command (B-0054) —
// where an addressed message already shown waits for the next turn (F-0490).
// The prompt has its own (promptChannel). Fail-open: any error is no channel.
// Inside a subagent (agent) it is block alone: the child carries its parent's
// session id, so what it took would be the parent's (B-0147), and it had its
// peek at SubagentStart — another at every call would repeat the same text.
func channelThen(cacheDir, repoDir, sess, agent, block string) string {
	if agent != "" {
		return block
	}
	now := time.Now().UTC()
	ch, err := app.ChannelInjectTool(cacheDir, repoDir, sess, now)
	return withChannel(app.TakeNotices(cacheDir, sess, now), nil, withChannel(ch, err, block))
}

// withChannel puts the channel block ch ahead of block; an error is no channel.
func withChannel(ch string, err error, block string) string {
	switch {
	case err != nil || ch == "":
		return block
	case block == "":
		return ch
	}
	return ch + "\n\n" + block
}

// exportSession appends `export CERNE_SESSION=<id>` to CLAUDE_ENV_FILE, which
// Claude Code sources before every Bash call of the session (R-0034): the
// agent's own `cerne msg|next|status` then know which session they run in.
// With actor it also exports CERNE_ACTOR=agent, so the human gates hold: from
// the plugin, which has no settings.json env (F-0454), and from Droid, which
// documents no other way into its shell (F-0569).
func exportSession(sess string, actor bool) {
	var lines string
	if envSessionRe.MatchString(sess) {
		lines = "export CERNE_SESSION=" + sess + "\n"
	}
	if actor {
		lines += "export CERNE_ACTOR=agent\n"
	}
	path := os.Getenv("CLAUDE_ENV_FILE")
	if path == "" || lines == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprint(f, lines)
}

// printChannelLead opens an agent's text view (next, status --active) with its
// session's pending channel block and a blank line. Only CERNE_SESSION names
// the session — a human's terminal has none, so it never consumes anyone's
// watermark — and any failure prints nothing.
// Known limit (critic C7): a subagent shares its parent's CERNE_SESSION and
// the CLI cannot tell it runs in one, so `next`/`status --active`/`msg read`
// inside a subagent consume the parent's watermark; only the SubagentStart
// hook peeks.
func printChannelLead(out io.Writer, projectID string) {
	if block := channelBlock(projectID, app.CurrentSession(), true); block != "" { // F-0525
		fmt.Fprintln(out, block)
	}
}
