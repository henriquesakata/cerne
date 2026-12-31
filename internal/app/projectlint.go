package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// ProjectLint is the lint pass under the project's settings — the windows,
// the source ignores and the Gauntlet mode (F-0364) — the one entry point
// every lint surface shares (lint, lint --staged, push --dry-run, next).
// projDir resolves the registry settings (lint.stale_decision_days, F-0385);
// repoDir may be a staged copy of the backend. pass, when not nil, takes what
// did not change from what an earlier call kept (F-0777).
func ProjectLint(repoDir, projDir string, cfg project.Config, pass *lint.Pass) ([]lint.Finding, error) {
	if !pass.HasState() {
		pass.State(func() string { return BackendState(repoDir) })
	}
	findings, err := lint.RunBases(repoDir, cfg.StaleReadyWindowDays(), cfg.StaleWorkWindowHours(), project.StaleDecisionDays(projDir), (&baseReader{projDir: projDir}).look, pass, cfg.SourceIgnore()...)
	if err != nil {
		return nil, err
	}
	if notes, err := store.LoadAllNotes(repoDir); err == nil { // a failure only drops the two rules
		findings = append(findings, undeliveredFindings(notes, cfg)...)
		findings = append(findings, deadTriggerFindings(repoDir, projDir, notes)...)
	}
	linked := ""
	if bases, err := project.LinkedBases(projDir); err == nil && len(bases) > 0 {
		linked = bases[0].Name
	}
	findings = append(findings, lint.DirectionTooLong(repoDir, linked)...)
	lint.Sort(findings)
	return LintMode(findings, cfg.Gates), nil
}

// lintNow is the clock of the rules that read the delivery log; tests move it.
var lintNow = time.Now

// UndeliveredNoteIDs lists the notes note-undelivered names (F-0573): the
// Notes tab filters by it, so the filter and the warning never disagree.
// cacheDir is the project cache, where the delivery log lives.
func UndeliveredNoteIDs(cacheDir string, notes []store.Note) []string {
	return lint.UndeliveredNotes(notes, lastDeliveries(cacheDir), NoteDeliveriesSince(cacheDir), lintNow())
}

func lastDeliveries(cacheDir string) map[string]time.Time {
	last := map[string]time.Time{}
	for id, s := range NoteDeliveries(cacheDir) {
		last[id] = s.Last
	}
	return last
}

// undeliveredFindings feeds the lint rule the delivery log, which lives in the
// project cache (internal/lint cannot import this package). The cache comes
// from the project, not from beside repoDir: lint --staged and push --dry-run
// lint a staged copy elsewhere. A read failure only drops the rule.
func undeliveredFindings(notes []store.Note, cfg project.Config) []lint.Finding {
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return nil
	}
	return lint.NoteUndeliveredFindings(notes, lastDeliveries(cacheDir), NoteDeliveriesSince(cacheDir), lintNow())
}

// gitLsFilesBudget bounds the one listing dead-trigger reads; past it the rule
// is skipped.
const gitLsFilesBudget = 2 * time.Second

// gitLsFiles lists, relative to the root of the repository holding dir, what
// git tracks (with its mode) and, without one, what it does not: untracked and
// ignored files, a folder of them collapsed into one entry ending in "/". A var
// so a test can count or fail the call.
var gitLsFiles = func(ctx context.Context, dir string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, gitLsFilesBudget)
	defer cancel()
	defer telemetry.Git()()
	cmd := exec.CommandContext(ctx, "git", gitback.CheckoutArgs("-C", dir, "ls-files", "-z", "--stage", "--cached", "--others",
		"--directory", "--no-empty-directory", "--full-name", "--", ":/")...)
	cmd.Env = gitback.ScrubbedEnv() // inside a hook git's variables override -C
	cmd.WaitDelay = time.Second     // a child holding stdout cannot outlast the budget
	return cmd.Output()
}

// deadTriggerFindings feeds the lint rule the repository's paths, which
// internal/lint cannot list (F-0727). They come from projDir, never from
// repoDir, and git is asked only when an active edit: trigger exists. Any
// failure only drops the rule.
func deadTriggerFindings(repoDir, projDir string, notes []store.Note) []lint.Finding {
	caveats, err := store.LoadAllCaveats(repoDir)
	if err != nil {
		return nil
	}
	isEdit := func(t string) bool { return strings.HasPrefix(t, "edit:") }
	if !slices.ContainsFunc(notes, func(n store.Note) bool { return n.State == domain.NoteActive && slices.ContainsFunc(n.When, isEdit) }) &&
		!slices.ContainsFunc(caveats, func(c store.Caveat) bool {
			return c.State == domain.CaveatActive && slices.ContainsFunc(c.When, isEdit)
		}) {
		return nil
	}
	return lint.DeadTriggerFindings(notes, caveats, repoPaths(projDir))
}

// repoPaths is what a trigger can match, both from the repository root (how
// triggers are written) and from the project folder (what the edit hook
// matches): a trigger is dead only when neither has it. The hook fires on any
// file on disk, so untracked and ignored ones count; a folder git does not list
// into (submodule, ignored or new) ends in "/". Nil outside git, when git
// fails, or when nothing under the project folder is versioned (an unversioned
// folder inside someone else's repository).
func repoPaths(projDir string) []string {
	if _, root, err := project.LoadConfig(projDir); err == nil {
		projDir = root
	}
	dir, err := filepath.Abs(projDir)
	if err != nil {
		return nil
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return nil
	}
	top := dir
	for {
		if _, err := os.Stat(filepath.Join(top, ".git")); err == nil {
			break
		}
		if filepath.Dir(top) == top {
			return nil
		}
		top = filepath.Dir(top)
	}
	out, err := gitLsFiles(context.Background(), dir)
	if err != nil {
		return nil
	}
	prefix, err := filepath.Rel(top, dir)
	if err != nil {
		return nil
	}
	prefix = filepath.ToSlash(prefix) + "/"
	if prefix == "./" {
		prefix = ""
	}
	var files, inProject []string
	versioned := false
	for _, f := range strings.Split(string(out), "\x00") {
		// a tracked entry is "<mode> <object> <stage>\t<path>", any other the path
		meta, path, tracked := strings.Cut(f, "\t")
		if !tracked {
			path = f
		} else if strings.HasPrefix(meta, "160000 ") {
			path += "/" // a submodule
		}
		if path == "" {
			continue
		}
		files = append(files, path)
		if rest, ok := strings.CutPrefix(path, prefix); ok {
			inProject = append(inProject, rest)
			versioned = versioned || tracked
		}
	}
	if !versioned {
		return nil
	}
	if prefix != "" {
		files = append(files, inProject...)
	}
	return files
}

// LintMode applies the project's Gauntlet mode to lint findings: in light
// mode spec-missing-bar and result-missing-gauntlet are dropped. The server
// calls it after its cache (the cache key carries no settings); everything
// else reaches it through ProjectLint.
func LintMode(findings []lint.Finding, g project.GatesConfig) []lint.Finding {
	return lint.DropGauntletRules(findings, g.GauntletEnabled())
}
