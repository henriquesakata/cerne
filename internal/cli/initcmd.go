package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/slug"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// ErrCacheBackendMismatch: the project id's cache already holds a clone of a
// different backend — another project with the same name, or a leftover from
// a failed init. init refuses rather than deleting it (it may be a live
// project's clone with unpublished state) (F-0335).
// ErrDocsLanguageMismatch reports an init that joins an existing backend
// while asking for a documentation language other than the backend's.
var ErrDocsLanguageMismatch = errors.New("documentation language differs from the backend's")

var ErrCacheBackendMismatch = errors.New("cached backend clone points at a different backend")

func newInitCmd() *cobra.Command {
	var (
		name      string
		backend   string
		modules   []string
		dir       string
		docs      string
		knowledge bool
		commitAs  string
		branch    string
		agents    []string
	)
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize a cerne project in the current directory",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			targetDir := dir
			if targetDir == "" {
				wd, err := os.Getwd()
				if err != nil {
					return err
				}
				targetDir = wd
			}
			return runInit(cmd, targetDir, name, backend, modules, docs, knowledge, project.GitConfig{CommitAs: commitAs, BackendBranch: branch}, agents)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "project name")
	cmd.Flags().StringVar(&backend, "backend", "", "backend git URL or local path (default: a local bare repo in the per-user data dir)")
	cmd.Flags().StringArrayVar(&modules, "module", nil, "module to register (repeatable)")
	cmd.Flags().StringVar(&docs, "docs-language", "", "language cerne scaffolds documents in, for a new backend: en (default) or pt-BR")
	cmd.Flags().BoolVar(&knowledge, "knowledge", false, "mark a knowledge-only project: the first steps are notes, references and questions, not features")
	cmd.Flags().StringVar(&branch, "backend-branch", "", "backend branch cerne clones, fetches and pushes (default main), for a host that forbids pushing to main; saved as git.backend_branch")
	cmd.Flags().StringVar(&commitAs, "commit-as", "", "whose commits cerne writes in the backend: cerne (default, unsigned) or user (your git identity, signed by git per commit.gpgsign); saved as git.commit_as")
	cmd.Flags().StringSliceVar(&agents, "agents", nil, "agents to connect (claude|cursor|codex|gemini|copilot|droid); default: every agent found in the project or on PATH, Claude Code when none is")
	cmd.Flags().StringVar(&dir, "dir", "", "target project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func runInit(cmd *cobra.Command, targetDir, name, backend string, modules []string, docs string, knowledge bool, git project.GitConfig, agentNames []string) (err error) {
	// Validated before anything is cloned or written.
	switch git.CommitAs {
	case "", "cerne":
		git.CommitAs = "" // the default is not written
	case "user":
		// F-0557 crit. 11: the same human-only guard as cerne settings set.
		if err := app.CheckHumanSetting("git.commit_as"); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: --commit-as %q: want cerne or user", project.ErrInvalidSettingValue, git.CommitAs)
	}
	if git.BackendBranch == "main" {
		git.BackendBranch = "" // the default is not written
	}
	if err := project.CheckBackendBranch(git.BackendBranch); err != nil {
		return err
	}
	agents, byDefault, err := initAgents(targetDir, agentNames)
	if err != nil {
		return err
	}
	docsLang := doclang.EN
	if docs != "" {
		if docsLang, err = doclang.Parse(docs); err != nil {
			return err
		}
	}
	projectID := slug.Make(name)
	if projectID == "" {
		return fmt.Errorf("project name %q yields an empty project id", name)
	}
	// No --backend: the backend is a local bare repo at a stable per-project
	// path outside the cache; it is created below unless it already exists, in
	// which case init joins it like any existing backend (F-0365).
	localBackend := backend == ""
	if localBackend {
		if backend, err = project.BackendDataDir(projectID); err != nil {
			return err
		}
	}
	if gitback.IsLocalPath(backend) {
		// Absolute before anything records it: the URL is stored verbatim as
		// the clone's origin, and later git runs inside the cache, where a
		// relative path points elsewhere (F-0335).
		if backend, err = filepath.Abs(backend); err != nil {
			return err
		}
	}
	if _, foundDir, err := project.LoadConfig(targetDir); err == nil {
		msg := "project already initialized: .cernerc found in " + foundDir
		// F-0644: a repository that lacks cerne's git integration gets the command.
		if gs := inspectGitSetup(foundDir); len(gs.missing()) > 0 {
			msg += "; to install cerne's git integration in this repository, run 'cerne pull'"
		}
		return errors.New(msg)
	} else if !errors.Is(err, project.ErrNoProject) {
		return err
	}

	if localBackend {
		if _, err := os.Stat(filepath.Join(backend, "HEAD")); errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(filepath.Dir(backend), 0o755); err != nil {
				return err
			}
			if err := gitback.InitBare(backend); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return err
	}
	repoDir := filepath.Join(cacheDir, "repo")
	// created marks a clone this init made: until the project is configured
	// it owns it, and a failure removes it so the retry clones fresh instead
	// of refreshing a dead origin or "joining" an unpublished layout (F-0335).
	created := false
	defer func() {
		if created && err != nil {
			_ = os.RemoveAll(repoDir)
		}
	}()
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); err == nil {
		// The cache is keyed by project id alone: a clone of another backend
		// is another project with the same name (or a pre-F-0335 leftover).
		cached, err := gitback.OriginURL(repoDir)
		if err != nil {
			return err
		}
		if cached != backend {
			return fmt.Errorf("%w: %s tracks %s, not %s (another project named %q, or a leftover from a failed init): delete that directory or pick a different --name",
				ErrCacheBackendMismatch, repoDir, cached, backend, projectID)
		}
		if err := gitback.CheckBranch(repoDir, git.Branch()); err != nil {
			return err
		}
		// Cache already holds a clone of this project's backend: refresh it.
		// SafePull, not Pull — the clone is shared with concurrent cerne
		// processes (a ui pull loop, a synthesis in flight), and a raw Pull on
		// a dirty worktree poisons it (ref moved, files left behind).
		// Now, not the eliding variant: init is a one-shot setting the project
		// up, so a skipped fetch (F-0200) saves nothing and risks initializing
		// against a stale snapshot.
		if err := gitback.SafePullNow(repoDir); err != nil {
			return cacheRefreshError("refreshing cached backend clone", repoDir, backend, err)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			return err
		}
		created = true
		if err := gitback.CloneBranch(backend, repoDir, git.Branch()); err != nil {
			return err
		}
	} else {
		return err
	}

	joined := true
	if _, err := store.LoadProject(repoDir); errors.Is(err, store.ErrNotFound) {
		joined = false
		// A new backend is born English unless told otherwise (F-0359).
		if err := store.InitLayout(repoDir, store.Project{Name: name, Modules: modules, DocsLanguage: string(docsLang)}); err != nil {
			return err
		}
		// No .cernerc yet: the identity comes from the flags (F-0557).
		if err := gitback.SetCommitAs(repoDir, app.CommitAs(project.Config{Git: git})); err != nil {
			return err
		}
		if _, err := gitback.CommitAndPush(repoDir, "cerne: initialize backend layout"); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if have := store.DocsLanguage(repoDir); docs != "" && have != docsLang {
		// The language belongs to the backend: a second checkout joins it, it
		// does not pick its own.
		return fmt.Errorf("%w: this backend's documents are in %s; drop --docs-language to join it", ErrDocsLanguageMismatch, have)
	}

	head, err := gitback.HeadSHA(repoDir)
	if err != nil {
		return err
	}
	// A new project starts in light mode (F-0364): the bar and the Gauntlet
	// record are an opt-in, not the first hour's wall. The invitation below
	// says how to turn it on. Joining an existing backend picks no mode: that
	// project may run with the Gauntlet, and its own .cernerc says so.
	cfg := project.Config{ProjectID: projectID, Backend: backend, Git: git}
	if !joined {
		cfg.Gates.Gauntlet = "off"
	}
	// F-0546: pin docs.lock to the default branch and commit it there, so
	// branches and worktrees of a new project stop leaving "M docs.lock".
	// Outside a repository, or detached, neither key is written.
	if b, err := gitback.DefaultBranch(targetDir); err == nil && b != "" {
		cfg.PinBranch, cfg.AutocommitLock, cfg.PushPin = b, true, knowledge // F-0809
	}
	if knowledge {
		cfg.Gates.WorkGate = "on" // F-0615: not a registry key, so written here
	}
	if err := project.SaveConfig(targetDir, cfg); err != nil {
		return err
	}
	created = false // the configured project owns the clone now
	if knowledge {
		if err := project.SetSetting(targetDir, "project.knowledge", project.ScopeProject, "true"); err != nil {
			return err
		}
		// F-0589: a knowledge project starts without the feature flow.
		if err := project.SetSetting(targetDir, "features.enabled", project.ScopeProject, "false"); err != nil {
			return err
		}
		// F-0615: the checks that only serve features start off.
		for _, kv := range [][2]string{{"gates.gauntlet", "off"}, {"lint.criterion_tests", "false"}} {
			if err := project.SetSetting(targetDir, kv[0], project.ScopeProject, kv[1]); err != nil {
				return err
			}
		}
	}
	lock := project.Lock{Version: 1, Backend: backend, Snapshot: head}
	if err := project.SaveLock(targetDir, lock); err != nil {
		return err
	}
	docsDir := filepath.Join(targetDir, ".docs")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(docsDir, ".gitkeep"), nil, 0o644); err != nil {
		return err
	}

	out := cmd.OutOrStdout()
	if joined {
		fmt.Fprintf(out, "Joined existing backend %s as project %q.\n", backend, projectID)
	} else {
		fmt.Fprintf(out, "Initialized project %q with backend %s.\n", projectID, backend)
	}

	if localBackend {
		fmt.Fprintf(out, "Backend is local: %s. To move it to a remote: cerne backend move <url>.\n", backend)
	}

	// Install cerne's canonical Claude Code skills so a new project ships with
	// the agent guide. The project is already provisioned at this point, so a
	// skills failure must not fail init — warn and continue.
	// The per-file detail is for --verbose; the default is one summary line.
	verbose := cmd.Flag("verbose").Value.String() == "true"
	var installed []string
	var connected, missing []string
	installFailed := false
	if results, err := skills.InstallAgents(targetDir, agents...); err != nil {
		installFailed = true
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not install cerne's skills: %v\n", err)
	} else {
		// A merged skill's folder, removed or kept, is not an installed one.
		told := retiredResults(results)
		written := len(results) - len(told)
		// A skipped delivery is a warning, not detail: keep its manual step.
		for _, r := range results {
			if r.Status == skills.StatusSkipped {
				told = append(told, r)
			}
		}
		installed = append(installed, plural(written, "skill"))
		connected, missing = skills.AgentSummary(results, agents)
		if verbose {
			printSkillResults(out, results)
			printAgentLines(out, targetDir, results, slices.DeleteFunc(slices.Clone(agents), func(p hooks.Provider) bool { return p == hooks.ProviderClaude }))
		} else {
			printSkillResults(out, told)
		}
	}

	// Install the hooks of every connected agent (F-0139, F-0630): the
	// provenance gate and the SessionStart registration reminder, so a new
	// project is born with the register-before-implementing rules injected.
	// The explicit install `cerne hook install` makes. Same non-fatal stance.
	if results, err := hooks.InstallNetwork(targetDir, false, agents...); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not install cerne's hooks: %v\n", err)
	} else {
		installed = append(installed, fmt.Sprintf("%d hook files", len(results)))
		if verbose {
			printHookResults(out, results)
		}
	}
	if len(installed) > 0 {
		fmt.Fprintf(out, "Installed %s (--verbose lists each file).\n", strings.Join(installed, " and "))
	}

	// Wire docs.lock to the merge driver so concurrent branches don't conflict
	// on the snapshot pin. Non-fatal: the project is already provisioned.
	if _, err := ensureLockMergeDriver(targetDir); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not register the docs.lock merge driver: %v\n", err)
	}

	// Before the .gitignore line: the first-week guide quotes the output from there on.
	printPin(out, cfg)

	// Keep the generated projection out of version control (F-0370). Same
	// non-fatal stance as the merge driver above.
	docsIgnored, err := ensureDocsIgnored(targetDir)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %v\n", err)
	} else if docsIgnored {
		fmt.Fprintln(out, "Added .docs/ to .gitignore (the generated projection; never commit it).")
	}

	printGauntletNotice(out, targetDir, joined, knowledge)
	toCommit := ".cernerc, docs.lock and .gitattributes"
	if docsIgnored {
		toCommit = ".cernerc, docs.lock, .gitattributes and .gitignore"
	}
	fmt.Fprintln(out, "Next steps:")
	fmt.Fprintln(out, "  1. Open the dashboard: cerne ui  (http://localhost:7717)")
	step := 2
	if names, flags := detectedUnconnected(missing); len(names) > 0 {
		// F-0474: connect a detected agent before asking it for the first feature.
		fmt.Fprintf(out, "  2. Connect %s (found on your PATH): cerne hook install --provider %s && cerne skill install\n", strings.Join(names, ", "), flags)
		step = 3
	}
	if !joined {
		// F-0580: a new backend asks for the interview first. Literal quotes,
		// not %q: the request names `cerne guide "interview"`.
		fmt.Fprintf(out, "  %d. Ask your agent: \"%s\"\n", step, guide.InterviewAsk)
		step++
		if files := longInstructionFiles(targetDir); files != "" {
			fmt.Fprintf(out, "  %d. Ask your agent: \"%s\"\n", step, guide.SlimAsk(files))
			step++
		}
	}
	if project.KnowledgeMode(targetDir) {
		fmt.Fprintf(out, "  %d. Ask your agent: %q\n", step, guide.FirstNoteAsk)
		fmt.Fprintf(out, "  %d. Register an external source: cerne reference new \"<title>\" --url <url>\n", step+1)
		fmt.Fprintf(out, "  %d. %s\n", step+2, guide.KnowledgeAskLine)
	} else {
		fmt.Fprintf(out, "  %d. Ask your agent: %q\n", step, guide.FirstFeatureAsk)
		fmt.Fprintf(out, "  %d. Approve the spec on the dashboard, if a critic agent has not approved it yet.\n", step+1)
	}
	line := "Agents connected: none (see the skipped lines above)."
	switch {
	case installFailed:
		line = "Agents connected: none (skills install failed, see the warning above)."
	case len(connected) > 0:
		line = "Agents connected: " + strings.Join(connected, ", ") + "."
		if byDefault {
			line += " Claude Code is the default: no agent was found in this folder or on PATH (choose with --agents)."
		}
	}
	if len(missing) > 0 {
		line += " To connect " + strings.Join(missing, ", ") + ": cerne hook install --provider <name>, then cerne skill install"
	}
	fmt.Fprintln(out, line)
	if insideWorkTree(targetDir) {
		fmt.Fprintf(out, "Commit %s to your project repository.\n", toCommit)
	} else {
		// F-0644: init wrote none of the git files here; the pull installs them later.
		fmt.Fprintln(out, "This folder is not a git repository yet: after 'git init', run 'cerne pull' to ignore .docs/, write .gitattributes and register the docs.lock merge driver, then commit .cernerc, docs.lock, .gitattributes and .gitignore.")
	}
	fmt.Fprintln(out, "First week: "+guide.FirstWeekURL)
	return nil
}

// printPin says where docs.lock is written and, when the pin is published on
// its own (F-0809), how to undo it.
func printPin(out io.Writer, cfg project.Config) {
	if cfg.PinBranch != "" {
		fmt.Fprintf(out, "docs.lock is pinned to %s: other branches and worktrees keep the snapshot in .docs/.snapshot (pin_branch in .cernerc).\n", cfg.PinBranch)
	}
	if cfg.PushPin {
		fmt.Fprintln(out, "With this folder at the root of the repository, and once this repository has an origin, its commit is pushed on its own, never together with a commit of yours. Undo: cerne settings set push_pin false --scope project.")
	}
}

// printGauntletNotice says how a new project starts without the Gauntlet and,
// to a new or a joining one, what it costs (F-0772). A new project reads both
// on one line, under the ceiling of the closing (F-0580).
func printGauntletNotice(out io.Writer, dir string, joined, knowledge bool) {
	if joined {
		printGauntletCost(out, dir)
	} else {
		fmt.Fprint(out, `Gauntlet is off (light mode). Turn it on in the Settings screen of cerne ui, or run: cerne settings set gates.gauntlet on --scope project — `)
		printGauntletCost(out, dir)
	}
	if knowledge {
		fmt.Fprintln(out, "Because this is a knowledge project, the Gauntlet and criterion tests are off and the edit gate is on. Undo: cerne settings set gates.gauntlet on --scope project; cerne settings set lint.criterion_tests true --scope project; remove work_gate under [gates] in .cernerc.")
	}
}

// instructionLimit is the size above which init asks to slim an instruction
// file (F-0722): it enters every session whole.
const instructionLimit = 6 * 1024

// longInstructionFiles names each instruction file at dir's root that is over
// instructionLimit, cerne's own block aside, as "AGENTS.md (43 KB)", joined by
// " and "; "" when none is. A symlink is skipped: its target is listed itself
// or lives elsewhere.
func longInstructionFiles(dir string) string {
	var long []string
	for _, name := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"} {
		path := filepath.Join(dir, name)
		if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if n := len(skills.StripManagedBlock(raw)); n > instructionLimit {
			long = append(long, fmt.Sprintf("%s (%d KB)", name, n/1024))
		}
	}
	return strings.Join(long, " and ")
}

// ErrGitignoreSymlink: .gitignore is a symlink, so init will not write through it.
var ErrGitignoreSymlink = errors.New(`.gitignore is a symlink; add ".docs/" to it yourself`)

// ensureDocsIgnored appends ".docs/" to dir's .gitignore unless git already
// ignores it by any rule (F-0370). Append-only, mirrors the file's line ending,
// never creates a .gitignore outside a git work tree and never writes through a
// symlink. init requires the git binary, so there is no git-less fallback.
func ensureDocsIgnored(dir string) (changed bool, err error) {
	git := func(args ...string) (string, string, error) {
		var o, e strings.Builder
		c := exec.Command("git", args...)
		c.Dir, c.Stdout, c.Stderr = dir, &o, &e
		c.Env = append(os.Environ(), "LC_ALL=C")
		defer telemetry.Git()()
		err := c.Run()
		return strings.TrimSpace(o.String()), e.String(), err
	}
	out, stderr, err := git("rev-parse", "--is-inside-work-tree")
	if err != nil {
		if strings.Contains(stderr, "not a git repository") {
			return false, nil
		}
		return false, fmt.Errorf("could not check .gitignore: %w: %s", err, strings.TrimSpace(stderr))
	}
	if out != "true" {
		return false, nil // bare repository or inside .git: no work tree
	}
	switch _, stderr, err := git("check-ignore", "--no-index", "-q", ".docs/"); {
	case err == nil:
		return false, nil // already ignored
	case isExit(err, 1):
		// not ignored: append below
	default:
		return false, fmt.Errorf("could not check .gitignore: %w: %s", err, strings.TrimSpace(stderr))
	}

	path := filepath.Join(dir, ".gitignore")
	if fi, lerr := os.Lstat(path); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
		return false, ErrGitignoreSymlink
	}
	eol, prefix := "\n", ""
	if b, rerr := os.ReadFile(path); rerr == nil {
		if strings.Contains(string(b), "\r\n") {
			eol = "\r\n"
		}
		if len(b) > 0 && b[len(b)-1] != '\n' {
			prefix = eol
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return false, fmt.Errorf("could not update .gitignore: %w", err)
	}
	if _, err := f.WriteString(prefix + ".docs/" + eol); err != nil {
		f.Close()
		return false, fmt.Errorf("could not update .gitignore: %w", err)
	}
	return true, f.Close()
}

func isExit(err error, code int) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee) && ee.ExitCode() == code
}

// agentCLIs maps a provider to the executable that signals the person uses it.
var agentCLIs = map[string]string{"cursor": "cursor-agent", "codex": "codex", "gemini": "gemini", "copilot": "copilot", "droid": "droid"}

// detectedUnconnected returns the providers in missing whose CLI is on PATH,
// and the comma-joined list for --provider.
func detectedUnconnected(missing []string) (names []string, flags string) {
	onPath := map[string]bool{}
	for _, c := range project.FoundSubscriptionCLIs() {
		onPath[c] = true
	}
	for _, m := range missing {
		// Droid is an agent, not a subscription CLI of the AI layer (F-0569).
		if bin := agentCLIs[m]; onPath[bin] || bin == "droid" && project.AgentOnPath(bin) {
			names = append(names, m)
		}
	}
	return names, strings.Join(names, ",")
}

// initAgents is the agents init connects (F-0630): the names given, or every
// agent found in the project folder or on PATH (Claude Code when .claude/ is a
// directory or claude is on PATH). With none found it is Claude Code, byDefault.
// A name outside the known agents is refused before anything is written.
func initAgents(targetDir string, names []string) (agents []hooks.Provider, byDefault bool, err error) {
	known := append([]hooks.Provider{hooks.ProviderClaude}, hooks.AgentProviders()...)
	want := map[hooks.Provider]bool{}
	for _, n := range names {
		p := hooks.Provider(n)
		if !slices.Contains(known, p) {
			return nil, false, fmt.Errorf("%w: --agents %q", hooks.ErrUnknownProvider, n)
		}
		want[p] = true
	}
	if len(names) == 0 {
		onPath := map[string]bool{}
		for _, c := range project.FoundSubscriptionCLIs() {
			onPath[c] = true
		}
		if fi, err := os.Stat(filepath.Join(targetDir, ".claude")); (err == nil && fi.IsDir()) || onPath["claude"] {
			want[hooks.ProviderClaude] = true
		}
		for _, p := range hooks.DetectProviders(targetDir) {
			want[p] = true
		}
		for name, bin := range agentCLIs {
			if onPath[bin] || bin == "droid" && project.AgentOnPath(bin) {
				want[hooks.Provider(name)] = true
			}
		}
		if len(want) == 0 {
			return []hooks.Provider{hooks.ProviderClaude}, true, nil
		}
	}
	for _, p := range known {
		if want[p] {
			agents = append(agents, p)
		}
	}
	return agents, false, nil
}
