package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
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
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/store"
)

// Session and subagent start plumbing, run by the SessionStart and
// SubagentStart scripts with the hook payload on stdin. 100% local (cache dir
// + backend clone, no network) and fail-open like every hook subcommand.

// envSessionRe admits only session ids that are inert when CLAUDE_ENV_FILE is
// sourced by bash.
var envSessionRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

func newHookChannelCmd() *cobra.Command {
	var point string
	cmd := &cobra.Command{
		Use:    "channel",
		Short:  "SessionStart/SubagentStart plumbing: export CERNE_SESSION and deliver the session start (F-0325)",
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
// SubagentStart script) never hand-escapes JSON, so a control character in
// that text cannot break the envelope (critic C1).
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
			// F-0668: the script passes its payload by environment, so an older
			// cerne ignores it and a run without it logs nothing.
			in, ok := envelopePayload()
			// B-0176: decided here, so hooks already installed get it.
			if ok {
				text = envelopeText(text, in)
			}
			var c sessionContext
			c.HookSpecificOutput.HookEventName = event
			c.HookSpecificOutput.AdditionalContext = text
			if err := json.NewEncoder(cmd.OutOrStdout()).Encode(c); err != nil {
				return err
			}
			if ok {
				recordHook(in.CWD, in, "claude", app.HookRecord{Hook: app.HookSubagent, Event: event, Bytes: len(text)})
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&event, "event", "SubagentStart", "hookEventName of the envelope")
	return cmd
}

// envelopePayload is the hook payload the SubagentStart script passes by
// environment, false without a readable one.
func envelopePayload() (hookInput, bool) {
	raw := os.Getenv("CERNE_HOOK_PAYLOAD")
	if raw == "" {
		return hookInput{}, false
	}
	in, err := decodeHookInput(strings.NewReader(raw))
	return in, err == nil
}

// boardDeadline bounds the session-start board (F-0409 crit. 3); loadBoard is
// a variable so tests can fail or stall it.
var (
	boardDeadline = 2 * time.Second
	loadBoard     = loadBoardFromClone
)

// loadBoardFromClone reads the in-progress board from the shared clone, once,
// and returns its render in at most room characters.
func loadBoardFromClone(repoDir string, recentDays int, now time.Time) (func(room int) (string, error), error) {
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return nil, err
	}
	handoffs, err := store.LoadAllHandoffs(repoDir)
	if err != nil {
		return nil, err
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	caveats, err := store.LoadAllCaveats(repoDir)
	if err != nil {
		return nil, err
	}
	return func(room int) (string, error) {
		return materialize.RenderBoard(works, events, handoffs, caveats, now, recentDays, room)
	}, nil
}

// caveatsSection is the board's "## Caveats" section alone (F-0699 crit. 5),
// for the starts that get no board — a subagent, the session-context hook of
// the other harnesses: read from the clone, in at most room characters, "" on
// any error (fail-open).
func caveatsSection(projectID string, room int) string {
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return ""
	}
	cs, err := store.LoadAllCaveats(filepath.Join(cacheDir, "repo"))
	if err != nil {
		return ""
	}
	out, _ := materialize.RenderCaveats(cs, time.Now(), room)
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
	return fmt.Sprintf("cerne: clone last fetched %d day(s) ago: `cerne pull`.\n", h/24)
}

// sessionBoard is the render of the board of the project's clone, in at most
// room characters, and the fetch-age line that goes under it; both empty on any
// error or after boardDeadline (fail-open, N-0021).
func sessionBoard(projectID string, recentDays int) (board func(room int) string, age string) {
	none := func(int) string { return "" }
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return none, ""
	}
	repoDir := filepath.Join(cacheDir, "repo")
	render := withinDeadline(func() func(int) (string, error) {
		render, err := loadBoard(repoDir, recentDays, time.Now())
		if err != nil {
			return nil
		}
		return render
	})
	if render == nil {
		return none, ""
	}
	board = func(room int) string {
		out, err := render(room)
		if err != nil {
			return ""
		}
		return out
	}
	if board(math.MaxInt) == "" {
		return none, ""
	}
	return board, fetchAgeNotice(repoDir, time.Now())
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
		// An unreadable .cernerc (N-0021): the script left the names to us.
		if consume && os.Getenv("CERNE_HOOK_RULES_CHARS") != "" {
			fmt.Fprintln(w, guide.Names(Root()))
		}
		return
	}
	// Run by the .claude scripts, a duplicate of a live Copilot layer says
	// nothing, and one the Copilot ignores consumes nothing (F-0625). The
	// Copilot's own hook is no duplicate of itself (B-0147).
	if cacheDir, err := project.CacheDir(cfg.ProjectID); err == nil && skipClaudeLayer(cacheDir, in, format) {
		return
	}
	if consume {
		writeSessionStart(w, cfg, projDir, in)
		return
	}
	if !cloneIsOurs(cfg, projDir) { // F-0434
		return
	}
	fmt.Fprint(w, caveatsSection(cfg.ProjectID, math.MaxInt))
	// The notices are the parent's: a subagent takes none.
	fmt.Fprint(w, sessionTask(cfg.ProjectID, projDir, in.SessionID, in.AgentID))
}

// writeSessionStart is what `hook channel` adds to the rules the script printed
// at a session start: its pieces, fitted to what the rules leave (B-0190).
func writeSessionStart(w io.Writer, cfg project.Config, projDir string, in hookInput) {
	ours := cloneIsOurs(cfg, projDir) // F-0434: a foreign clone gets nothing written
	// F-0667: the listing as Claude Code read it, before the install below; not
	// for Cursor or Copilot, which read other folders.
	runDir := harnessDir(cfg, projDir)
	if ours && !in.cursor() && !copilotRunsClaudeHooks() {
		recordSkillListing(cfg, runDir, in.SessionID)
	}
	var guidePart, board, age, notices startPart
	if ours {
		guidePart = guideForms(ensureGuide(cfg, projDir, "claude"), projDir, "claude") // F-0630
	}
	managed := staleManagedNotice(runDir, cfg.SyncSkills)
	if managed != "" && runDir != projDir {
		managed = thisRuns + "the hooks and skills of " + runDir + " — run the commands below there.\n" + managed
	}
	stale := staleForms(managed)
	rulesBytes, ruleRunes := scriptRulesSize()
	names := scriptNames(projDir)
	// F-0479, B-0158: the only caller: the claim of the once-per-version
	// marker sits next to its print.
	noticeLine, unclaim := updateNotice(projDir)
	update := formsOf(noticeLine, "")
	block := partOf(loadProject(cfg, projDir))
	settle := func() {}
	if ours {
		lists, fetched := sessionBoard(cfg.ProjectID, cfg.RecentWorkWindowDays())
		board, age = partOf(lists), lastingForms(fetched, "cerne: old clone: `cerne pull`.")
		var render func(int) string
		render, settle = startNotices(cfg.ProjectID, in.SessionID, deliversContext("claude"))
		notices = partOf(render)
	}
	fitStart(ruleRunes, &names, &block, &board, &notices, &update, &age, &stale, &guidePart)
	settle()
	if update.text == "" {
		unclaim()
	}
	var out int
	for _, s := range []string{names.text, guidePart.text, stale.text, block.text, update.text, board.text, age.text, notices.text} {
		fmt.Fprint(w, s)
		out += len(s)
	}
	// F-0668: the size of each piece, to log what the start block weighs.
	work, _, found := strings.Cut(board.text, "## Pending handoffs")
	parts := app.HookParts{Rules: rulesBytes + len(names.text), Guide: len(guidePart.text), Project: len(block.text), Work: len(work), Channel: len(notices.text)}
	if found {
		parts.Handoffs = len(board.text) - len(work)
	}
	recordHook(in.CWD, in, "claude", app.HookRecord{Hook: app.HookSessionStart, Event: "SessionStart", Bytes: rulesBytes + out, Parts: &parts})
	// Last, after every read of the clone above: the refresh may reset it (F-0575).
	if ours {
		fireSessionRefresh(cfg.ProjectID, projDir)
	}
}

// scriptNames is the command names for a Claude Code script that leaves them to
// the channel, which alone knows whether they fit (B-0190): one that reports
// its characters. An older script prints them itself, and the rules of a
// project in knowledge mode (marked so, or with the feature flow off) carry
// them.
func scriptNames(projDir string) startPart {
	if os.Getenv("CERNE_HOOK_RULES_CHARS") == "" || project.KnowledgeMode(projDir) {
		return startPart{}
	}
	return formsOf(guide.Names(Root())+"\n", namesByCommand+"\n")
}

// namesByCommand stands in for the command names where they do not fit.
const namesByCommand = "commands: `cerne --help`, `cerne guide \"<question>\"`."

// lastingForms is a warning that lasts until someone acts: whole, as the command
// that answers it, ended as the whole one is, or, last, not at all, since the
// next start says it again.
func lastingForms(lines, short string) startPart {
	if lines == "" {
		return startPart{}
	}
	if strings.HasSuffix(lines, "\n") {
		short += "\n"
	}
	return formsOf(lines, short, "")
}

// staleForms is what the start says of the managed files: warnings, and what was
// done (the lines with no command to run), said only once, so a short form of
// it always stays.
func staleForms(lines string) startPart {
	done, lasting := "", false
	for l := range strings.Lines(lines) {
		if strings.Contains(l, "run `cerne ") || strings.HasPrefix(l, thisRuns) {
			lasting = true
		} else {
			done = "cerne: managed files were renewed or updated; they apply from the next session."
		}
	}
	if done == "" {
		return lastingForms(lines, shortStale)
	}
	if strings.Contains(lines, "(/hooks)") {
		done += " Review the changed hooks (/hooks)."
	}
	end := ""
	if strings.HasSuffix(lines, "\n") {
		end = "\n"
	}
	if lasting {
		return formsOf(lines, done+"\n"+shortStale+end, done+end)
	}
	return formsOf(lines, done+end)
}

// thisRuns opens the warning of a session that runs another checkout's files.
const thisRuns = "cerne: this session runs "

const shortStale = "cerne: managed files changed or are out of date: `cerne update`."

// guideForms is the line about the guide this start installed, whole or short;
// it is said once, so it never goes.
func guideForms(line, projDir, format string) startPart {
	if line == "" {
		return startPart{}
	}
	short := "cerne: read " + skills.GuidePath(projDir, guideProvider(format)) + " before you create or change any card."
	if format == "claude" {
		return formsOf(line+"\n", short+"\n")
	}
	return formsOf(line, short)
}

// scriptRulesSize is the size of the rules the script printed, which came
// first; it passes it by environment, not by flag, so an older cerne ignores it
// (N-0134). The limit counts characters (B-0190): a script older than this one
// reports only the bytes, which can only overcount.
func scriptRulesSize() (bytes, runes int) {
	n, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("CERNE_HOOK_RULES_BYTES")))
	bytes = max(0, n)
	if c, err := strconv.Atoi(strings.TrimSpace(os.Getenv("CERNE_HOOK_RULES_CHARS"))); err == nil && c >= 0 {
		return bytes, c
	}
	return bytes, bytes
}

// sessionStartRunes is the most a session should start with (F-0749): under
// 10,000 characters, since of a longer hook output Claude Code shows the agent
// only the first 2 KB.
const sessionStartRunes = 9999

// loadProject is the render of the direction, the decisions and the general
// rules a session starts with (F-0749); it renders "" in a foreign clone and on
// any failure (N-0021).
func loadProject(cfg project.Config, projDir string) func(room int) string {
	none := func(int) string { return "" }
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil || !cloneIsOurs(cfg, projDir) {
		return none
	}
	render := withinDeadline(func() func(int) string {
		return app.ProjectBlock(cacheDir, filepath.Join(cacheDir, "repo"), projDir, true)
	})
	if render == nil {
		return none
	}
	return render
}

// withinDeadline is what f returns, the zero value when it panics or takes
// longer than boardDeadline: a session starts anyway (N-0021).
func withinDeadline[T any](f func() T) T {
	var zero T
	done := make(chan T, 1)
	go func() {
		defer func() {
			if recover() != nil {
				done <- zero
			}
		}()
		done <- f()
	}()
	select {
	case out := <-done:
		return out
	case <-time.After(boardDeadline):
		return zero
	}
}

// sessionTask is what a subagent learns of its session's task (E-0005
// criterion 10): the task of sessionCard, the index of the notes that inform it
// and the package command. "" without such a binding, while the session is
// judging (B-0176) or on any error (fail-open).
func sessionTask(projectID, projDir, sess, agent string) string {
	repoDir, id, w, ok := sessionCard(projectID, sess, agent)
	if !ok || judging(projectID, sess, agent) {
		return ""
	}
	through := ""
	var cards []string
	if w != nil {
		cards = cardsAmong(w.Refs)
		if id == "" { // a work with no card still names itself (F-0661)
			return fmt.Sprintf("THIS SESSION'S WORK: %s — %s [%s] (no card among its refs; details: cerne show %s)\n", w.ID, w.Title, w.State, w.ID)
		}
		through = " (bound through " + w.ID + ")"
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "THIS SESSION'S TASK: %s — %s [%s]%s\n", f.ID, f.Title, f.State, through)
	printTaskIndex(&b, projDir, repoDir, f.ID, "", false, cards...)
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
	trackedFolders := heldByGit(projDir, agents)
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
	if file := skills.InstructionsPath(name); file != "" {
		return file
	}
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

// startNotices is the session's card notices (F-0504) at a hook's session
// start, as a piece of its text: both do nothing when the hook delivers nothing
// (consume false). Only hooks take the notices: a hook tells a subagent apart
// (its agent_id), while `cerne next` inside a subagent runs under the parent's
// CERNE_SESSION and would hand the parent's notices away.
func startNotices(projectID, sess string, consume bool) (render func(room int) string, settle func()) {
	render, settle = func(int) string { return "" }, func() {}
	if !consume {
		return render, settle
	}
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return render, settle
	}
	return app.PendingNotices(cacheDir, sess, time.Now().UTC())
}

// noticesThen puts session sess's card notices (F-0504) ahead of block, at a
// tool call — an edit, a shell command. Inside a subagent (agent) it is block
// alone: the child carries its parent's session id, so what it took would be
// the parent's (B-0147).
func noticesThen(cacheDir, sess, agent, block string) string {
	if agent != "" {
		return block
	}
	return joinBlocks(app.TakeNotices(cacheDir, sess, time.Now().UTC()), block)
}

// exportSession appends `export CERNE_SESSION=<id>` to CLAUDE_ENV_FILE, which
// Claude Code sources before every Bash call of the session (R-0034): the
// agent's own cerne commands then know which session they run in.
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
