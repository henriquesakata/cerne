package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/store"
)

// Session context plumbing (F-0174). Emits the canonical registration rules
// plus the LIVE work list in the envelope of the requested provider — the
// SessionStart injection every provider gets, so an agent on Cursor, Codex or
// Gemini starts a session as informed as one on Claude Code. Local-only (the
// work list comes from the backend clone; a missing projection is built from
// that clone too, B-0017) and fail-open: outside a cerne
// project, or on any error loading works, it degrades gracefully.

// cursorContext is Cursor's native sessionStart output envelope.
type cursorContext struct {
	AdditionalContext string `json:"additional_context"`
}

// copilotContext is Copilot's SessionStart/PostToolUse context envelope:
// top-level, not nested under hookSpecificOutput (F-0444).
type copilotContext struct {
	AdditionalContext string `json:"additionalContext"`
}

// sessionContext is the Claude Code-style SessionStart envelope, also
// accepted by Codex (documented identical) and Gemini (Claude-compatible
// hooks contract, `hooks migrate --from-claude`).
type sessionContext struct {
	HookSpecificOutput struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

// newHookGauntletRuleCmd prints the GAUNTLET session rule for Claude Code's
// SessionStart script (F-0364): nothing when the project runs in light mode,
// the rule otherwise — including outside a project or on an unreadable
// .cernerc (fail-safe toward the Gauntlet). It never reads stdin, so the
// script's later call still gets the hook payload.
func newHookGauntletRuleCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "gauntlet-rule",
		Short:  "SessionStart plumbing: the GAUNTLET rule, or nothing in light mode (F-0364)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := os.Getenv("CLAUDE_PROJECT_DIR")
			if dir == "" {
				dir, _ = os.Getwd()
			}
			if cfg, _, err := project.LoadConfig(dir); err == nil && !cfg.Gates.GauntletEnabled() {
				return nil
			}
			fmt.Fprintln(cmd.OutOrStdout(), hooks.GauntletRule)
			return nil
		},
	}
}

// sessionProject is the project's backend clone and its project.json for the
// session text; ok is false when they cannot be resolved (no clone yet, a
// foreign clone, no project.json): the hooks fail open.
func sessionProject(cfg project.Config, projDir string) (string, store.Project, bool) {
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return "", store.Project{}, false
	}
	repoDir, err := guardedRepoDir(cacheDir, cfg, projDir)
	if err != nil {
		return "", store.Project{}, false
	}
	p, err := store.LoadProject(repoDir)
	return repoDir, p, err == nil
}

// sessionDocsLang is the project's documentation language for the session
// text, or "" when it cannot be resolved: the text then stays neutral (F-0475).
func sessionDocsLang(cfg project.Config, projDir string) doclang.Lang {
	repoDir, _, ok := sessionProject(cfg, projDir)
	if !ok {
		return ""
	}
	return store.DocsLanguage(repoDir)
}

// sessionModules is the project's modules, none when they cannot be read.
func sessionModules(cfg project.Config, projDir string) []string {
	_, p, _ := sessionProject(cfg, projDir)
	return p.Modules
}

// newHookModuleRulesCmd filters, for Claude Code's SessionStart script, the
// rules it built on stdin into the ones that name the project's modules
// (F-0775). Outside a project the text comes back as it went in.
func newHookModuleRulesCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "module-rules",
		Short:  "SessionStart plumbing: name the project's modules in the rules on stdin (F-0775)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// A silent pipe reads as empty (F-0157): nothing comes out.
			rules, err := readOptionalBody(cmd, "")
			if err != nil {
				return nil // the script keeps its own text
			}
			dir := os.Getenv("CLAUDE_PROJECT_DIR")
			if dir == "" {
				dir, _ = os.Getwd()
			}
			var modules []string
			if cfg, projDir, err := project.LoadConfig(dir); err == nil {
				modules = sessionModules(cfg, projDir)
			}
			fmt.Fprint(cmd.OutOrStdout(), hooks.WithModules(rules, modules))
			return nil
		},
	}
}

// newHookCommandNamesCmd prints the two-line "cerne commands (names only)" block for Claude Code's
// SessionStart script in a project that is not a knowledge project (F-0605);
// the script cannot build it, the cobra tree is in the binary. No stdin, no
// project needed; in one, the list may give way (commandNames).
func newHookCommandNamesCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "command-names",
		Short:  "SessionStart plumbing: the two-line list of command names (F-0605)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			names := guide.Names(cmd.Root())
			dir := os.Getenv("CLAUDE_PROJECT_DIR")
			if dir == "" {
				dir, _ = os.Getwd()
			}
			if cfg, projDir, err := project.LoadConfig(dir); err == nil {
				rules := hooks.WithModules(sessionRules(cfg, projDir)+linkedNoteRule(projDir), sessionModules(cfg, projDir))
				names = commandNames(rules, cmd.Root(), leastLists(cfg, projDir))
			}
			fmt.Fprintln(cmd.OutOrStdout(), names)
			return nil
		},
	}
}

// newHookLangRulesCmd prints, for Claude Code's SessionStart script, the
// planning item and the DOCS LANGUAGE line in the project's language
// (F-0475); outside a project, or with the language unresolved, only the
// neutral planning item. It never reads stdin, like gauntlet-rule.
func newHookLangRulesCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "lang-rules",
		Short:  "SessionStart plumbing: the planning item and the DOCS LANGUAGE line (F-0475)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := os.Getenv("CLAUDE_PROJECT_DIR")
			if dir == "" {
				dir, _ = os.Getwd()
			}
			var l doclang.Lang
			var rule string // F-0767: here, so an installed script carries it too
			if cfg, projDir, err := project.LoadConfig(dir); err == nil {
				l, rule = sessionDocsLang(cfg, projDir), linkedNoteRule(projDir)
			}
			fmt.Fprintln(cmd.OutOrStdout(), hooks.LangRules(l)+rule)
			return nil
		},
	}
}

// sessionRules is the ruleset of the project: the one of a knowledge project
// (F-0809), of a project whose feature flow is off (F-0589), or the full one.
func sessionRules(cfg project.Config, projDir string) string {
	l := sessionDocsLang(cfg, projDir)
	if project.KnowledgeProject(projDir) {
		return hooks.KnowledgeRules(l)
	}
	return hooks.SessionRules(cfg.Gates.GauntletEnabled(), l, !project.FeaturesEnabled(projDir))
}

// newHookSessionRulesCmd prints the knowledge ruleset for Claude Code's
// SessionStart script (F-0547): the whole block when project.knowledge is on,
// nothing otherwise (outside a project, on an unreadable .cernerc), so the
// script keeps its static text. It never reads stdin, like gauntlet-rule.
func newHookSessionRulesCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "session-rules",
		Short:  "SessionStart plumbing: the knowledge-project rules, or nothing (F-0547)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := os.Getenv("CLAUDE_PROJECT_DIR")
			if dir == "" {
				dir, _ = os.Getwd()
			}
			cfg, projDir, err := project.LoadConfig(dir)
			if err != nil || !project.KnowledgeMode(projDir) {
				return nil
			}
			rules := sessionRules(cfg, projDir) + linkedNoteRule(projDir)
			fmt.Fprintln(cmd.OutOrStdout(), rules+"\n\n"+commandNames(rules, cmd.Root(), leastLists(cfg, projDir)))
			return nil
		},
	}
}

func newHookSessionContextCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:    "session-context",
		Short:  "SessionStart plumbing: registration rules + live work list, per provider envelope (F-0174)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runHookSessionContext(cmd, format)
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "claude", "output envelope: claude|codex|cursor|gemini|copilot|droid")
	return cmd
}

// sessionLockWait bounds the wait for the backend lock when SessionStart
// materializes a missing projection (B-0017). The hook never touches the
// network, so this is the only wait it can have.
var sessionLockWait = 3 * time.Second

// materializeHook runs after the projection is built and before it is
// installed; tests use it to move the clone mid-build.
var materializeHook = func(repoDir string) {}

const (
	docsFromCacheNotice = "cerne: .docs/ was missing and was just materialized from the local cache without contacting the backend, so it may be stale — `cerne pull` refreshes it."
	docsMissingNotice   = "cerne: .docs/ is missing and could not be materialized from the local cache — run `cerne pull` before reading .docs/CONTEXT.md."
)

// materializeIfMissing builds .docs/ from the local backend clone AS IT IS —
// no fetch, no reset, so unpushed local state is never discarded — when projDir
// has no .docs/CONTEXT.md (a fresh git worktree: .docs/ is gitignored). It
// returns the one-line notice to inject, "" when nothing is wrong (B-0017).
//
// It builds only when .docs/ does not exist at all: an existing one without
// CONTEXT.md is left alone (unpushed edits, .conflicts/) and only noticed. It
// runs under the backend lock and, for writers that do not take it, discards
// the build if the clone HEAD moved meanwhile. It builds in a git-invisible
// staging directory renamed into place only when complete: an interrupted run
// leaves no .docs/ at all, never one that passes the CONTEXT.md check without
// its manifest. Unlike `cerne pull` it does not touch docs.lock, the search
// index or the merge driver.
func materializeIfMissing(cfg project.Config, projDir string) string {
	docs := filepath.Join(projDir, ".docs")
	present := func() bool {
		_, err := os.Stat(filepath.Join(docs, "CONTEXT.md"))
		return err == nil
	}
	if present() {
		return ""
	}
	if _, err := os.Lstat(docs); err == nil {
		return docsMissingNotice // exists without CONTEXT.md: may hold unpushed edits, never touched
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return docsMissingNotice
	}
	repoDir := filepath.Join(cacheDir, "repo")
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); err != nil || !cloneIsOurs(cfg, projDir) {
		return docsMissingNotice
	}
	err = gitback.WithLockWait(gitback.LockPath(repoDir), sessionLockWait, func() error {
		if present() { // another session finished while we waited
			return nil
		}
		return stageDocs(cfg, projDir, repoDir)
	})
	switch {
	case err == nil:
		if present() {
			return docsFromCacheNotice
		}
		return docsMissingNotice
	case errors.Is(err, gitback.ErrLockTimeout) && present():
		return ""
	default:
		return docsMissingNotice
	}
}

// errCloneMoved reports the clone HEAD changing under a build.
var errCloneMoved = errors.New("the backend clone moved while the projection was built")

// stageDocs materializes the clone into <projDir>/.docs-staging-*/.docs with
// the manifest and session snapshot `cerne pull` writes after its reset (both
// land in <stage>/.docs: the helpers take the parent of .docs), then renames it
// to .docs/. Stale staging dirs from killed runs are swept first (the caller
// holds the lock). The staging dir starts with a `.gitignore` of `*`, which
// hides the dir and the file itself, so a `git add -A` never picks it up.
func stageDocs(cfg project.Config, projDir, repoDir string) error {
	if old, _ := filepath.Glob(filepath.Join(projDir, ".docs-staging-*")); len(old) > 0 {
		for _, d := range old {
			_ = os.RemoveAll(d)
		}
	}
	stage, err := os.MkdirTemp(projDir, ".docs-staging-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.WriteFile(filepath.Join(stage, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		return err
	}
	headBefore, err := gitback.HeadSHA(repoDir)
	if errors.Is(err, gitback.ErrNoCommits) {
		headBefore = ""
	} else if err != nil {
		return err
	}
	manifest, err := materialize.MaterializeAt(repoDir, filepath.Join(stage, ".docs"), cfg.DefaultScope, cfg.OKF, cfg.RecentWorkWindowDays(), time.Now())
	if err != nil {
		return err
	}
	materializeHook(repoDir)
	head, err := gitback.HeadSHA(repoDir)
	if errors.Is(err, gitback.ErrNoCommits) {
		head = ""
	} else if err != nil {
		return err
	}
	if head != headBefore {
		return errCloneMoved
	}
	if err := project.SaveSessionSnapshot(stage, head); err != nil {
		return err
	}
	if err := project.SaveManifest(stage, manifest); err != nil {
		return err
	}
	docs := filepath.Join(projDir, ".docs")
	if _, err := os.Lstat(docs); err == nil {
		return fmt.Errorf(".docs/ appeared while the projection was built")
	}
	if err := os.Rename(filepath.Join(stage, ".docs"), docs); err != nil {
		return err
	}
	_ = app.RecordProjectHead(projDir) // drift baseline, as pull records it
	return nil
}

func runHookSessionContext(cmd *cobra.Command, format string) {
	in, _ := decodeHookInput(cmd.InOrStdin()) // best effort: some providers send no payload
	if in.cursor() {
		format = "cursor" // F-0428: a Cursor payload, whatever the wrapper passed
	}
	dir := in.CWD
	if dir == "" {
		for _, env := range []string{"GEMINI_PROJECT_DIR", "GEMINI_CWD", "CURSOR_PROJECT_DIR", "CLAUDE_PROJECT_DIR"} {
			if v := os.Getenv(env); v != "" {
				dir = v
				break
			}
		}
	}
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return
		}
		dir = wd
	}
	if copilotPluginYields(dir) { // F-0626
		return
	}
	cfg, projDir, err := project.LoadConfig(dir)
	if err != nil {
		return // not a cerne project: never inject
	}
	if format == "droid" { // F-0569: the actor and the session reach Droid's shell only this way
		exportSession(in.SessionID, true)
	}
	if in.cursor() {
		if cacheDir, cerr := project.CacheDir(cfg.ProjectID); cerr == nil {
			if !claimCursorHookCall(cacheDir, "session-context", in) {
				return
			}
		}
	}

	if in.SessionID != "" {
		if cacheDir, err := project.CacheDir(cfg.ProjectID); err == nil {
			if layerGate(cacheDir, in, format) { // F-0625
				return
			}
			_ = app.TouchBinding(cacheDir, in.SessionID, "") // F-0361: sign of life
		}
	}

	guideLine := ""
	if cloneIsOurs(cfg, projDir) { // F-0434: a foreign clone gets nothing written
		guideLine = ensureGuide(cfg, projDir, format) // F-0630
	}

	missingDocs := materializeIfMissing(cfg, projDir) // B-0017

	stale := ""
	if format == "copilot" {
		stale = copilotStaleNotice(projDir)
	} else { // F-0477: every agent's session start renews its untouched files
		stale, _ = autoRefresh(projDir)
	}
	ours := cloneIsOurs(cfg, projDir) // F-0434: never list another backend's work
	var parts app.HookParts           // F-0668: what each piece weighs, before they are joined
	text := hooks.WithModules(sessionRules(cfg, projDir), sessionModules(cfg, projDir)) + linkedNoteRule(projDir)
	parts.Rules = len(text)
	if guideLine != "" {
		text += "\n\n" + guideLine
		parts.Guide = len(guideLine)
	}
	// What follows the live lists is built first: the lists take what it leaves.
	after := ""
	if stale != "" {
		after += "\n\n" + stale
	}
	if missingDocs != "" {
		after += "\n\n" + missingDocs
	}
	resume := compactionResume(cfg, dir, in, format, ours)
	render, names, resumed, notices := namesAndNotices(cfg, projDir, in.SessionID, format, ours, text+after, resume, cmd.Root())
	after += resumed
	text += "\n\n" + names
	parts.Rules += len(names)
	if notices != "" {
		after += "\n\n" + notices
		parts.Channel = len(notices)
	}

	activeWork, block := liveSections(cfg, ours, in.Source == "compact" && format == "codex", text+after, render)
	parts.Work = len(activeWork)
	if block != "" {
		text += "\n\n" + strings.TrimSuffix(block, "\n")
		parts.Project = len(block)
	}
	text += "\n\n" + activeWork + after
	if ours {
		fireSessionRefresh(cfg.ProjectID, projDir) // F-0575: after every read of the clone above
	}

	enc := json.NewEncoder(cmd.OutOrStdout())
	var payload any
	if format == "cursor" {
		payload = cursorContext{AdditionalContext: text}
	} else if format == "copilot" {
		payload = copilotContext{AdditionalContext: text}
	} else {
		var sc sessionContext
		sc.HookSpecificOutput.HookEventName = "SessionStart"
		sc.HookSpecificOutput.AdditionalContext = text
		payload = sc
	}
	if err := enc.Encode(payload); err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), err)
		return
	}
	recordHook(dir, in, format, app.HookRecord{Hook: app.HookSessionStart, Event: "SessionStart", Bytes: len(text), Parts: &parts})
}

// compactionResume is what a session start after a compaction adds: the resume
// of what the session is bound to, whole and in the short form that fits where
// the whole does not (B-0190); both "" without a binding or when this
// compaction was already shown, or outside one.
func compactionResume(cfg project.Config, dir string, in hookInput, format string, ours bool) (resume [2]string) {
	if in.Source != "compact" || !ours {
		return resume
	}
	if cacheDir, err := project.CacheDir(cfg.ProjectID); err == nil {
		app.ResetBindNotesShown(cacheDir, in.SessionID) // F-0700 crit. 5: the lists are gone from the agent's context
	}
	cacheDir, repoDir, id, ok := boundLive(dir, in.SessionID)
	if !ok {
		return resume
	}
	at := time.Now().UTC()
	n, last := sessionCompactions(cacheDir, in.SessionID, id)
	if !last.IsZero() {
		at = last
	}
	// The same event replayed: its compaction was already shown (F-0660).
	// With no PreCompact marker a new compaction cannot be told apart.
	if n > 0 && !last.IsZero() && !last.After(compactionShownAt(cacheDir, in.SessionID)) {
		return resume
	}
	resume = [2]string{"\n\n" + compactionResumeText(repoDir, id), "\n\n" + compactionResumeShort(repoDir, id)}
	if deliversContext(format) {
		markCompactionShown(cacheDir, in.SessionID, at)
	}
	return resume
}

// namesAndNotices is what the least the lists take decides, beside the fixed
// text (B-0190): the command names, the form of the compaction resume, the
// session's card notices and the render of the project block.
func namesAndNotices(cfg project.Config, projDir, sess, format string, ours bool, fixed string, resume [2]string, root *cobra.Command) (render func(int) string, names, resumed, notices string) {
	render, names = func(int) string { return "" }, guide.Names(root)
	if !ours {
		return render, names, "", ""
	}
	render = loadProject(cfg, projDir)
	least := utf8.RuneCountInString(render(0) + sessionBoard(cfg.ProjectID, cfg.RecentWorkWindowDays())(0))
	resumed = resume[0]
	if utf8.RuneCountInString(fixed+resumed)+least+resumeSpareRunes > sessionStartRunes {
		resumed = resume[1]
	}
	names = commandNames(fixed+resumed, root, least)
	room := sessionStartRunes - utf8.RuneCountInString(fixed+resumed+names) - least
	return render, names, resumed, startNotices(cfg.ProjectID, sess, deliversContext(format), room)
}

// liveSections is the caveats and the active works, then the project block:
// they take what fixed and the least the block can be leave, and its lists take
// what they leave (B-0190). compacted lists no work: only this session's resume
// matters, not who else is active (F-0660).
func liveSections(cfg project.Config, ours, compacted bool, fixed string, render func(int) string) (activeWork, block string) {
	const activeHead = "ACTIVE WORK RIGHT NOW (cerne work list):\n"
	room := sessionStartRunes - utf8.RuneCountInString(fixed+render(0)+activeHead) - len("\n\n\n\n\n\n")
	caveats := ""
	if ours { // F-0699: the caveats before the work
		caveats = caveatsSection(cfg.ProjectID, room-workCountRunes)
	}
	activeWork = "Who else is active: cerne work list."
	if !compacted {
		work := "- none"
		if ours {
			work = activeWorkLines(cfg.ProjectID, room-utf8.RuneCountInString(caveats))
		}
		activeWork = activeHead + work
	}
	if caveats != "" {
		activeWork = strings.TrimSuffix(caveats, "\n") + "\n\n" + activeWork
	}
	return activeWork, render(sessionStartRunes - utf8.RuneCountInString(fixed+activeWork) - len("\n\n\n\n"))
}

// resumeSpareRunes is what stays beside a whole compaction resume: the line in
// place of the command names and the count of the card notices.
const resumeSpareRunes = 150

// sessionUnknownRunes is kept beside the command names for what is not known
// where they are decided: the Claude Code script prints them before the update
// notice, the out-of-date warnings and the count of the card notices.
const sessionUnknownRunes = 500

// commandNames is the list of command names, or, where fixed and the least the
// lists take leave no room for it, how to get it (B-0190): the list is the one
// fixed part a command brings back.
func commandNames(fixed string, root *cobra.Command, least int) string {
	names := guide.Names(root)
	if utf8.RuneCountInString(fixed+names)+least+sessionUnknownRunes <= sessionStartRunes {
		return names
	}
	return "commands: `cerne --help`, `cerne guide \"<question>\"`."
}

// leastLists is how many characters the project block and the board take with
// every list counted.
func leastLists(cfg project.Config, projDir string) int {
	if !cloneIsOurs(cfg, projDir) {
		return 0
	}
	return utf8.RuneCountInString(loadProject(cfg, projDir)(0) + sessionBoard(cfg.ProjectID, cfg.RecentWorkWindowDays())(0))
}

// workCountRunes is what the list of works takes when only its count is left.
const workCountRunes = 60

// activeWorkLines renders the live activity roster from the local backend
// clone in at most room characters, the oldest giving way to their count —
// "- none" when empty or unreadable (a session must start even when the clone
// is missing).
func activeWorkLines(projectID string, room int) string {
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return "- none"
	}
	works, err := store.LoadAllWorks(filepath.Join(cacheDir, "repo"))
	if err != nil {
		return "- none"
	}
	var lines []string
	for _, w := range works {
		if w.State != domain.WorkActive {
			continue
		}
		lines = append(lines, "- "+w.ID+" — "+w.Title+" ("+w.Actor+")")
	}
	if len(lines) == 0 {
		return "- none"
	}
	out := strings.Join(lines, "\n")
	for n := 1; n <= len(lines) && utf8.RuneCountInString(out) > room; n++ {
		out = strings.Join(append(slices.Clone(lines[n:]), fmt.Sprintf("- %d active work(s) not shown: cerne work list", n)), "\n")
	}
	return out
}

// handoffNextRunes caps the next step in the compact block.
const handoffNextRunes = 280

// copilotStaleNotice is the F-0405 session-start check over the Copilot files:
// only the Copilot entries of the shared stale lists, so a Copilot-only
// project is not told about the Claude Code skills it never installed.
func copilotStaleNotice(projDir string) string {
	line, leftover := autoRefresh(projDir)
	// Copilot reads the project's own skills folder when the two coincide
	// (F-0630): then a stale skill name needs no "copilot" in it.
	shared := skills.CopilotDir(projDir) == skills.ProjectSkillsDir(projDir)
	var names []string
	for _, n := range hooks.Stale(projDir) {
		if strings.Contains(n, "copilot") {
			names = append(names, n)
		}
	}
	for _, n := range skills.Stale(projDir) {
		if shared || strings.Contains(n, "copilot") {
			names = append(names, n)
		}
	}
	notice := ""
	if len(names) > 0 {
		notice = "cerne: managed Copilot file(s) out of date with this cerne build: " + strings.Join(names, ", ") + " — run `cerne update`."
		if len(leftover) > 0 {
			notice += " (" + leftoverNote(leftover) + ")"
		}
	}
	return strings.TrimSpace(line + "\n" + notice)
}
