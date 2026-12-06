package app

import (
	"time"

	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// ProjectLint is the lint pass under the project's settings — the windows,
// the source ignores and the Gauntlet mode (F-0364) — the one entry point
// every lint surface shares (lint, lint --staged, push --dry-run, next).
// projDir resolves the registry settings (lint.stale_decision_days, F-0385);
// repoDir may be a staged copy of the backend.
func ProjectLint(repoDir, projDir string, cfg project.Config) ([]lint.Finding, error) {
	findings, err := lint.RunConfig(repoDir, cfg.StaleReadyWindowDays(), cfg.StaleWorkWindowHours(), project.StaleDecisionDays(projDir), cfg.SourceIgnore()...)
	if err != nil {
		return nil, err
	}
	findings = append(findings, undeliveredFindings(repoDir, cfg)...)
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
func undeliveredFindings(repoDir string, cfg project.Config) []lint.Finding {
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return nil
	}
	return lint.NoteUndeliveredFindings(notes, lastDeliveries(cacheDir), NoteDeliveriesSince(cacheDir), lintNow())
}

// LintMode applies the project's Gauntlet mode to lint findings: in light
// mode spec-missing-bar and result-missing-gauntlet are dropped. The server
// calls it after its cache (the cache key carries no settings); everything
// else reaches it through ProjectLint.
func LintMode(findings []lint.Finding, g project.GatesConfig) []lint.Finding {
	return lint.DropGauntletRules(findings, g.GauntletEnabled())
}
