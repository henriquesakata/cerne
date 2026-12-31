package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
)

// installGuide is swapped by tests that count or delay the install.
var installGuide = skills.InstallGuide

// ensureGuide puts back the authoring guide a new git worktree lacks (the
// skill folders are gitignored) for the agent of format, and returns the line
// the session context carries: where it is now installed, or why it could not
// be. "" when the guide is there, under a plugin that delivers it, or for a
// format with no guide folder. It never fails: a hook is fail-open (N-0021),
// and it ignores sync_skills and hooks.auto_refresh, since an absent guide is
// no question of version (F-0630).
func ensureGuide(cfg project.Config, projDir, format string) string {
	if fromPlugin() || fromCopilotPlugin() {
		return ""
	}
	p := guideProvider(format)
	if p != hooks.ProviderClaude && !slices.Contains(hooks.AgentProviders(), p) {
		return ""
	}
	rel := skills.GuidePath(projDir, p)
	present := func() bool {
		_, err := os.Stat(filepath.Join(projDir, filepath.FromSlash(rel)))
		return err == nil
	}
	if present() {
		return ""
	}
	// Two sessions starting together install once: the second waits, then
	// finds the guide there.
	run := func() error {
		if present() {
			return nil
		}
		_, err := installGuide(projDir, p)
		return err
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err == nil {
		err = gitback.WithLockWait(filepath.Join(cacheDir, "guide.lock"), sessionLockWait, run)
	}
	if err == nil || present() {
		return fmt.Sprintf("cerne: the authoring guide was missing (new worktree) and is now installed at %s. Read %s before you create or change any card.", rel, rel)
	}
	if errors.Is(err, gitback.ErrLockTimeout) {
		err = fmt.Errorf("another session is installing it: %w", err)
	}
	return fmt.Sprintf("cerne: the authoring guide is missing at %s and could not be installed (%v). Run `cerne skill install` and read %s before you create or change any card.", rel, err, rel)
}

// guideProvider is the agent whose guide folder a session start of format reads.
func guideProvider(format string) hooks.Provider {
	if format == "" {
		return hooks.ProviderClaude
	}
	return hooks.Provider(format)
}
