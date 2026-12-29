package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/refresh"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/version"
)

// autoRefresh renews the agents whose managed files are all current or ones a
// past release wrote (F-0477), at the points where the out-of-date warning
// shows. It returns what it says it renewed and removed ("" when nothing)
// and the paths of the agents it left alone, which the warning names. It reads
// files and writes only the renewed agents' own; it opens no connection, never
// replaces the binary and connects no agent that was not connected. Off with
// hooks.auto_refresh = false, and fail-open: any problem renews nothing.
func autoRefresh(projDir string) (line string, leftover []string) {
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil || !project.AutoRefresh(projDir) {
		return "", nil
	}
	// With sync_skills on the guide is sync_skills' own (decision 3).
	withGuide := !cfg.SyncSkills
	classify := func() ([]agentPlan, []string) { return classifyAgents(projDir, withGuide) }
	renewable, leftover := classify()
	if len(renewable) == 0 {
		return "", leftover
	}
	// Two sessions starting at once: one renews, the other goes on silently.
	unlock, ok := lockRefresh(cfg.ProjectID)
	if !ok {
		return "", leftover
	}
	defer unlock()
	renewable, leftover = classify() // what the other holder did is already on disk
	var renewed []string
	var retired []skills.Result
	var extension []hooks.Result
	codexReview := false
	for _, pl := range renewable {
		p := pl.p
		hookPart, guidePart, old, ext := renewParts(projDir, []hooks.Provider{p}, pl.hooks, pl.guide)
		retired = append(retired, old...)
		extension = append(extension, ext...)
		if hookPart.state == stNotDone || guidePart.state == stNotDone {
			continue
		}
		if hookPart.state == stUpdated || guidePart.state == stUpdated { // only what really changed is said
			renewed = append(renewed, string(p))
			if p == hooks.ProviderCodex && strings.Contains(hookPart.detail, "hooks.json") {
				codexReview = true
			}
		}
	}
	var lines []string
	if len(renewed) > 0 {
		l := fmt.Sprintf("cerne: renewed %s to %s; hook changes apply from the next session.", strings.Join(renewed, ", "), version.Version)
		if codexReview {
			l += " Codex asks to review changed hooks again (/hooks)."
		}
		lines = append(lines, l)
	}
	if l := removedLine(retired); l != "" {
		lines = append(lines, l)
	}
	for _, r := range extension {
		lines = append(lines, fmt.Sprintf("cerne: %s: %s — %s", r.Asset, hookStatusLabel[r.Status], r.Note))
	}
	return strings.Join(lines, "\n"), leftover
}

// agentPlan is what the automatic refresh renews of one agent: its hooks, its
// guide, or both (B-0099: a part with a tracked file is left).
type agentPlan struct {
	p            hooks.Provider
	hooks, guide bool
}

// classifyAgents is the rule over every connected agent: the ones to renew and
// the paths of the ones it must leave (sorted, once each).
func classifyAgents(projDir string, withGuide bool) (renewable []agentPlan, leftover []string) {
	for _, p := range refresh.Connected(projDir) {
		// A plugin delivers its agent's hooks and guide: absent copies are not
		// stale there, and creating them would run every hook twice. A present
		// copy that diverges is still named by the stale notice (F-0626).
		if (p == hooks.ProviderClaude && fromPlugin()) || (p == hooks.ProviderCopilot && fromCopilotPlugin()) {
			continue
		}
		switch v := refresh.Classify(projDir, p, withGuide); v.State {
		case refresh.Renewable:
			// B-0099: a file the project's git tracks is the project's to
			// commit; renewing it here would only dirty every worktree. Each
			// part (hooks, guide) is renewed or left on its own.
			var hookDiff, guideDiff []string
			for _, d := range v.Differs {
				if refresh.IsGuide(d) {
					guideDiff = append(guideDiff, d)
				} else {
					hookDiff = append(hookDiff, d)
				}
			}
			hookTracked, guideTracked := trackedPaths(projDir, hookDiff), trackedPaths(projDir, guideDiff)
			leftover = append(leftover, hookTracked...)
			leftover = append(leftover, guideTracked...)
			if pl := (agentPlan{p, len(hookTracked) == 0, len(guideTracked) == 0}); pl.hooks || pl.guide {
				renewable = append(renewable, pl)
			}
		case refresh.Unrecognized:
			leftover = append(leftover, v.Unknown...)
		}
	}
	slices.Sort(leftover)
	return renewable, slices.Compact(leftover)
}

// trackedPaths is the subset of paths (files or folders) the git index of
// projDir tracks. Fail-open (N-0021): not a repository, an unreadable index or
// any other error says nothing is tracked, so the renewal goes on as before.
func trackedPaths(projDir string, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	tracked, err := gitback.Tracked(projDir, paths)
	if err != nil {
		return nil
	}
	return tracked
}

// heldByGit is the rule the session start and the pull share (B-0099, B-0183):
// of what an automatic install for agents would change, plus extra, what the
// project's git tracks and is therefore left for the project to renew.
func heldByGit(projDir string, agents []hooks.Provider, extra ...string) []string {
	return trackedPaths(projDir, append(skills.Pending(projDir, agents...), extra...))
}

// refreshLockStale is how long a lock file is believed: a renewal takes well
// under a second, so an older one belongs to a process that died.
const refreshLockStale = 30 * time.Second

// lockRefresh takes the project's renewal lock (an O_EXCL file in the cache
// folder); ok is false when another process holds a live one or the lock cannot
// be made (fail-open: nothing is renewed then).
func lockRefresh(projectID string) (unlock func(), ok bool) {
	dir, err := project.CacheDir(projectID)
	if err != nil || os.MkdirAll(dir, 0o755) != nil {
		return nil, false
	}
	path := filepath.Join(dir, "refresh.lock")
	for try := 0; try < 2; try++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			f.Close()
			return func() { os.Remove(path) }, true
		}
		if fi, sErr := os.Stat(path); sErr == nil && time.Since(fi.ModTime()) > refreshLockStale {
			os.Remove(path) // a dead holder's
			continue
		}
		return nil, false
	}
	return nil, false
}

// leftoverNote says why the leftover paths were not renewed.
func leftoverNote(leftover []string) string {
	return "left as they are, edited in the project, versioned in git or written by a newer cerne: " + strings.Join(leftover, ", ") +
		"; to renew the versioned ones run `cerne hook install` / `cerne skill install` on the default branch and commit"
}
