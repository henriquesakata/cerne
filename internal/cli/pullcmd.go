package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

func newPullCmd() *cobra.Command {
	var dir, scope string
	var okf, force, syncSkills bool
	cmd := &cobra.Command{
		Use:   "pull",
		Short: "Materialize the current project state into .docs/",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPull(cmd, dir, scope, okf, force, syncSkills)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().StringVar(&scope, "scope", "", "materialize only features of this module")
	cmd.Flags().BoolVar(&okf, "okf", false, "emit Open Knowledge Format-compatible frontmatter in .docs/")
	cmd.Flags().BoolVar(&force, "force", false, "discard unpushed local edits in .docs/ (overrides the guard)")
	cmd.Flags().BoolVar(&syncSkills, "sync-skills", false, "also reconcile promoted notes/runbooks into .claude/skills/learned-*")
	return cmd
}

func runPull(cmd *cobra.Command, dir, scope string, okfFlag, force, syncSkillsFlag bool) (err error) {
	op := telemetry.StartOp("pull") // the phases the call log keeps (F-0805)
	defer func() { endOp(op, err) }()
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	if scope == "" {
		scope = ctx.cfg.DefaultScope
	}
	// .cernerc sets the default; an explicit --okf flag overrides it either way.
	okf := ctx.cfg.OKF
	if cmd.Flags().Changed("okf") {
		okf = okfFlag
	}
	// Same override contract for the skill-sync step (F-0178).
	syncSkills := ctx.cfg.SyncSkills
	if cmd.Flags().Changed("sync-skills") {
		syncSkills = syncSkillsFlag
	}
	docsDir := filepath.Join(ctx.projDir, ".docs")

	var manifest map[string]string
	var head string
	var conflicts, merged []string
	var changed bool // .docs/ got something new
	// The commit .docs/ was last synced to: the merge base of an unsent edit
	// (B-0041). Unreadable means no base, and the doc falls back to a conflict.
	prevSnap, _ := syncedSnapshot(ctx.projDir)
	// Hold the backend lock for the whole clone-touching section: bring the
	// shared clone to the latest remote, materialize, and 3-way merge unsent
	// edits — so a concurrent push cannot reset the worktree mid-materialize.
	stopLockWait := op.Phase("lock_wait")
	lockErr := gitback.WithLock(gitback.LockPath(ctx.repoDir), func() error {
		stopLockWait()
		stop := op.Phase("fetch")
		err := gitback.Fetch(ctx.repoDir)
		stop()
		if err != nil {
			return err
		}
		theirs, err := gitback.TrackingHeadSHA(ctx.repoDir)
		if errors.Is(err, gitback.ErrNoCommits) {
			theirs = ""
		} else if err != nil {
			return err
		}
		if theirs != "" {
			stop := op.Phase("reset")
			err := gitback.ResetHard(ctx.repoDir, theirs)
			stop()
			if err != nil {
				return err
			}
		}

		// Capture unsent local edits (in projDir/.docs) BEFORE materialize wipes
		// them, so the merge can restore the disjoint ones afterwards.
		prevManifest, err := project.LoadManifest(ctx.projDir)
		if err != nil {
			return err
		}
		prevBlocks, err := store.LoadErrataBlocks(docsDir) // before the wipe
		if err != nil {
			return err
		}
		mine, stashed, rewritten, err := localDocs(docsDir, prevManifest, force)
		if err != nil {
			return err
		}

		stop = op.Phase("materialize")
		manifest, err = materialize.MaterializeAt(ctx.repoDir, docsDir, scope, okf, ctx.cfg.RecentWorkWindowDays(), time.Now())
		stop()
		if err != nil {
			return err
		}
		if len(mine) > 0 {
			conflicts, merged, err = reapplyUnsent(ctx.repoDir, prevSnap, docsDir, prevManifest, manifest, mine, prevBlocks)
			if err != nil {
				return err
			}
		}
		if conflicts, err = keepConflictCopies(docsDir, stashed, mine, conflicts); err != nil {
			return err
		}

		head, err = gitback.HeadSHA(ctx.repoDir)
		if errors.Is(err, gitback.ErrNoCommits) {
			head = ""
		} else if err != nil {
			return err
		}
		if err := project.SaveSessionSnapshot(ctx.projDir, head); err != nil {
			return err
		}
		// Record the user project's HEAD as the drift baseline (F-0113).
		if err := app.RecordProjectHead(ctx.projDir); err != nil {
			return err
		}
		// The committed docs.lock pin only moves where PinAllowed says so —
		// off the pin branch it stays byte-identical, so MRs never conflict
		// on it (F-0102).
		if app.PinAllowed(ctx.projDir) {
			lock, err := project.LoadLock(ctx.projDir)
			if errors.Is(err, project.ErrNoLock) {
				lock = project.Lock{Version: 1, Backend: ctx.cfg.Backend}
			} else if err != nil {
				return err
			}
			// Operational-only advances leave the pin alone (F-0645).
			if lock.Snapshot == "" || app.PinAdvances(ctx.repoDir, lock.Snapshot, head) {
				lock.Snapshot = head
				if err := project.SaveLock(ctx.projDir, lock); err != nil {
					return err
				}
			}
		}
		changed = rewritten || head != prevSnap || !maps.Equal(prevManifest, manifest)
		return project.SaveManifest(ctx.projDir, manifest)
	})
	if lockErr != nil {
		return cacheRefreshError("syncing the cache clone", ctx.repoDir, ctx.cfg.Backend, lockErr)
	}

	healGitSetup(cmd, ctx.projDir)
	// pull is the sync point: refresh the local search index alongside .docs/.
	dbPath, err := project.IndexPath(ctx.cfg.ProjectID)
	if err != nil {
		return err
	}
	stopIndex := op.Phase("index")
	err = app.PullIndex(ctx.repoDir, dbPath, now())
	stopIndex()
	if err != nil {
		return err
	}
	telemetry.NoEffect(!changed && len(conflicts)+len(merged) == 0)
	nFeatures, nDecisions, nReferences, nNotes, nRunbooks := countManifest(manifest)
	// notes and runbooks join the line only when there are some (B-0012)
	extra := ""
	if nNotes > 0 {
		extra += fmt.Sprintf(", %d note(s)", nNotes)
	}
	if nRunbooks > 0 {
		extra += fmt.Sprintf(", %d runbook(s)", nRunbooks)
	}
	snap := head
	if len(snap) > 8 {
		snap = snap[:8]
	}
	fmt.Fprintf(cmd.OutOrStdout(),
		"Materialized: %d feature(s), %d decision(s), %d reference(s)%s into .docs/ (snapshot %s).\n",
		nFeatures, nDecisions, nReferences, extra, snap)
	if len(merged) > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "Merged the remote changes into %d unsent document(s); review and run 'cerne push':\n", len(merged))
		for _, rel := range merged {
			fmt.Fprintf(cmd.OutOrStdout(), "  %s\n", rel)
		}
	}
	// Explain a known no-op instead of a mute "0 feature(s)": a scoped pull that
	// materializes nothing usually means the module's features are implemented
	// (concluded entities don't materialize — they are history).
	if scope != "" && nFeatures == 0 {
		matched := 0
		if all, err := store.LoadAllFeatures(ctx.repoDir); err == nil {
			for _, f := range all {
				if f.Module == scope {
					matched++
				}
			}
		}
		if matched == 0 {
			fmt.Fprintf(cmd.OutOrStdout(), "No feature in module %q — the scope matched no feature. Check the module name ('cerne status' lists the features).\n", scope)
		} else {
			_, amend := lint.Correction(domain.StateImplemented, "<id>", "result")
			_, errata := lint.Correction(domain.StateDone, "<id>", "result")
			fmt.Fprintf(cmd.OutOrStdout(),
				"No feature in module %q materialized: its %d feature(s) are implemented or closed, and those don't materialize content (they become history). "+
					"Use 'cerne show <id>' to read one; correct an implemented feature's result with '%s', anything else with '%s'.\n", scope, matched, amend, errata)
		}
	}
	// Skill-sync step (F-0178): the generated skills are a derived convenience —
	// a failure here warns and never fails a pull that materialized fine.
	if syncSkills {
		if err := pullSyncSkills(cmd, ctx); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: skill sync failed (docs pulled fine): %v\n", err)
		}
	}
	refreshBases(cmd, ctx)
	if len(conflicts) > 0 {
		return reportPullConflicts(cmd, conflicts)
	}
	return nil
}

// endOp ends op with the status of err.
func endOp(op *telemetry.Op, err error) {
	if err != nil {
		op.End("error")
		return
	}
	op.End("ok")
}

// healGitSetup installs what of cerne's git integration and git hooks is
// missing in projDir, and says what it wrote. Never fatal.
func healGitSetup(cmd *cobra.Command, projDir string) {
	// Self-heal the git integration (F-0644): .git/config never travels in a
	// clone and a folder may become a repository after init, so the routine
	// sync point installs what is missing and says which versioned files it
	// wrote. Non-fatal.
	wrote, err := installGitSetup(projDir)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not install cerne's git integration: %v\n", err)
	}
	if len(wrote) > 0 {
		var did []string
		for _, f := range wrote {
			if f == ".gitignore" {
				did = append(did, "added .docs/ to .gitignore")
			} else {
				_, attr := attrTarget(projDir)
				did = append(did, `added "`+attr+`" to .gitattributes`)
			}
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "cerne: installed cerne's git integration here (%s): commit %s.\n", strings.Join(did, ", "), strings.Join(wrote, " and "))
	}
	if docsTracked(projDir) {
		fmt.Fprintf(cmd.ErrOrStderr(), "cerne: %s\n", docsTrackedLine)
	}
	// F-0545: nor does .git/hooks, so the pull heals the hooks that sync the
	// Superpowers skills at git pull/checkout. A skip (core.hooksPath, not a
	// repo, a protected .git) stays silent: it would repeat on every pull.
	// With hooks.auto_refresh off the hooks would change nothing: not written.
	var installed []string
	if project.AutoRefresh(projDir) {
		for _, r := range hooks.InstallSyncGitHooks(projDir) {
			if r.Status == hooks.StatusCreated || r.Status == hooks.StatusUpdated {
				installed = append(installed, r.Asset)
			}
		}
	}
	if len(installed) > 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "cerne: installed the git hooks %s: git pull and checkout now sync the Superpowers skills with skills.superpowers\n", strings.Join(installed, ", "))
	}
}

// pullSyncSkills runs the same reconcile as 'cerne skill sync' against the
// clone the pull just refreshed, printing any change it made.
func pullSyncSkills(cmd *cobra.Command, ctx projCtx) error {
	// F-0405: the canonical skills follow the binary that runs the pull (Claude
	// Code and Copilot, whichever the project has; the other providers stay
	// with 'cerne skill install --provider', F-0630). A failure here warns and
	// the learned-skills sync still runs.
	pullAgents := slices.DeleteFunc(hooks.DefaultProviders(ctx.projDir), func(p hooks.Provider) bool {
		return p != hooks.ProviderClaude && p != hooks.ProviderCopilot
	})
	// B-0183: what the project's git tracks is the project's to commit.
	held := heldByGit(ctx.projDir, pullAgents)
	if canonical, err := skills.InstallExcept(ctx.projDir, held, pullAgents...); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: canonical skill sync failed: %v\n", err)
	} else {
		printSkillResults(cmd.OutOrStdout(), canonical)
	}
	if len(held) > 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "cerne: "+leftoverNote(held))
	}
	results, err := syncLearned(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	printSkillResults(cmd.OutOrStdout(), results)
	if project.LearnedSkills(ctx.projDir) {
		printMigrationNote(cmd.OutOrStdout(), results)
	}
	return nil
}

// readBodies reads each .docs-relative path into memory (the unsent edits to
// re-apply after materialize wipes .docs/).
func readBodies(docsDir string, rels []string) (map[string][]byte, error) {
	m := make(map[string][]byte, len(rels))
	for _, rel := range rels {
		body, err := os.ReadFile(filepath.Join(docsDir, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		m[rel] = body
	}
	return m, nil
}

// reapplyUnsent merges the captured unsent edits (mine) back over the freshly
// materialized .docs/ (theirs), guided by the pre-pull manifest (base hashes).
// Disjoint edits are restored. A document changed on both sides is merged line
// by line over its version at prevSnap (B-0041) and stays unsent; when the
// hunks overlap, or there is no base, it keeps MINE in place (non-destructive)
// and stashes THEIRS under .docs/.conflicts/. Either way the manifest keeps
// THEIRS as the version .docs/ last received, which is what push checks its
// base against; the stash, not the manifest, holds the push back until the
// conflict is reconciled. It returns the conflicting and the merged paths, sorted.
func reapplyUnsent(repoDir, prevSnap, docsDir string, prev, fresh map[string]string, mine map[string][]byte, prevBlocks map[string]string) (conflicts, merged []string, err error) {
	newBlocks, err := store.LoadErrataBlocks(docsDir)
	if err != nil {
		return nil, nil, err
	}
	for rel, raw := range mine {
		// F-0760: an image never goes through cerne_base, the errata block or a
		// line merge (an SVG is text): it is taken whole or kept whole.
		if strings.HasPrefix(rel, assetsRel) {
			stashed, err := reapplyAsset(docsDir, rel, mine, prev, fresh)
			if err != nil {
				return nil, nil, err
			}
			if stashed != "" {
				conflicts = append(conflicts, stashed)
			}
			continue
		}
		baseHash := prev[rel]
		theirsHash, theirsTracked := fresh[rel]
		// B-0154: a cerne_base line that names the version .docs/ had is this
		// merge's base, and the manifest now moves past it. One that names an
		// older version stays, for push to check.
		if v, _ := app.DraftBaseLine(string(raw)); len(v) >= 12 && theirsTracked && theirsHash != baseHash && strings.HasPrefix(baseHash, v) {
			raw = []byte(app.StripDraftBase(string(raw)))
		}
		// B-0012: mine without the block the last pull recorded for it, then under
		// the block this pull generated. A block I altered (serr) stays as I left
		// it: push refuses it with the reason.
		body, serr := store.StripErrataBlock(raw, prevBlocks[rel])
		grafted := raw
		if serr == nil {
			grafted = append(append([]byte{}, body...), newBlocks[rel]...)
		} else {
			body = raw
		}
		mineHash := sha256Hex(body)
		switch {
		case !theirsTracked:
			// Net-new local doc (e.g. result.md before first push), or removed
			// remotely: restore mine. Absent from fresh, so it stays unsent.
			if err := writeDocsFile(docsDir, rel, grafted); err != nil {
				return nil, nil, err
			}
		case theirsHash == mineHash:
			// Coincidentally identical to the remote: leave theirs in place.
		case theirsHash == baseHash:
			// Remote did not touch this doc: keep my unsent edit.
			if err := writeDocsFile(docsDir, rel, grafted); err != nil {
				return nil, nil, err
			}
		default:
			theirs, err := os.ReadFile(filepath.Join(docsDir, filepath.FromSlash(rel)))
			if err != nil {
				return nil, nil, err
			}
			// Same document changed both sides: merge mine and theirs, bodies
			// without the errata block, under the block this pull generated.
			theirsBody, terr := store.StripErrataBlock(theirs, newBlocks[rel])
			if base, ok := mergeBase(repoDir, prevSnap, rel, body, baseHash); ok && serr == nil && terr == nil {
				if out, ok := gitback.MergeFile(base, body, theirsBody); ok {
					if err := writeDocsFile(docsDir, rel, append(out, newBlocks[rel]...)); err != nil {
						return nil, nil, err
					}
					merged = append(merged, rel)
					continue
				}
			}
			// Overlapping hunks: keep MINE visible (unsent, as it differs from
			// theirs) and stash THEIRS, so nothing is silently discarded.
			if err := saveConflictCopy(docsDir, rel, theirs); err != nil {
				return nil, nil, err
			}
			if err := writeDocsFile(docsDir, rel, grafted); err != nil {
				return nil, nil, err
			}
			conflicts = append(conflicts, rel)
		}
	}
	sort.Strings(conflicts)
	sort.Strings(merged)
	return conflicts, merged, nil
}

// reapplyAsset puts back an unsent image over the pulled .docs/. When the
// backend's copy changed too, mine stays, theirs goes to .docs/.conflicts/ and
// stashed names it. A pulled image spelled like rel but for case is the same
// file to a disk that ignores case, so on every disk it gives way to mine: its
// copy is stashed under its own name, which is the one push suggests.
func reapplyAsset(docsDir, rel string, mine map[string][]byte, prev, fresh map[string]string) (stashed string, err error) {
	theirsRel := rel
	if _, ok := fresh[rel]; !ok {
		for k := range fresh {
			if _, own := mine[k]; !own && strings.EqualFold(k, rel) {
				theirsRel = k
			}
		}
	}
	theirsHash, tracked := fresh[theirsRel]
	same := tracked && theirsHash == sha256Hex(mine[rel])
	if same && theirsRel == rel {
		return "", nil
	}
	p := filepath.Join(docsDir, filepath.FromSlash(theirsRel))
	if tracked && !same && (theirsRel != rel || theirsHash != prev[rel]) {
		// Gone already: another unsent spelling of this name took its place
		// and stashed it.
		theirs, err := os.ReadFile(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return "", err
		default:
			if err := saveConflictCopy(docsDir, theirsRel, theirs); err != nil {
				return "", err
			}
			stashed = theirsRel
		}
	}
	// Removed first: a disk that ignores case would keep the pulled file's
	// name, and push would then send mine over it.
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return stashed, writeDocsFile(docsDir, rel, mine[rel])
}

// mergeBase reads rel as .docs/ last had it — its backend file at the commit
// snap — for a 3-way merge. ok only when it hashes to the manifest's base, so a
// moved snapshot or an OKF projection (whose .docs/ form is not the backend's)
// never merges over a wrong ancestor.
func mergeBase(repoDir, snap, rel string, mine []byte, baseHash string) ([]byte, bool) {
	backendRel, err := backendRelPath(rel, parseCerneID(mine))
	if snap == "" || err != nil {
		return nil, false
	}
	base, found, err := gitback.FileBlobAt(repoDir, snap, backendRel)
	if err != nil || !found || sha256Hex(base) != baseHash {
		return nil, false
	}
	return base, true
}

func writeDocsFile(docsDir, rel string, body []byte) error {
	p := filepath.Join(docsDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, body, 0o644)
}

// saveConflictCopy stashes the remote version of a conflicting doc under
// .docs/.conflicts/ (outside .docs/current/, so push and pull never read it as
// a document; push only checks it is gone — checkReconciled).
func saveConflictCopy(docsDir, rel string, theirs []byte) error {
	p := conflictCopyPath(docsDir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, theirs, 0o644)
}

// readConflictCopies reads every stashed remote copy under .docs/.conflicts/,
// keyed by the .docs-relative path of its document, before materialize wipes
// .docs/ (keepConflictCopies puts them back).
func readConflictCopies(docsDir string) (map[string][]byte, error) {
	root := filepath.Join(docsDir, ".conflicts")
	copies := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, fs.ErrNotExist) {
			return nil
		}
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(p)
		copies[filepath.ToSlash(rel)] = body
		return err
	})
	return copies, err
}

// keepConflictCopies puts back the stashed copy of each document that is
// still unsent: deleting the copy is the only thing that reconciles it, so a
// pull must not (B-0041). Each is reported with this pull's conflicts; a copy
// this pull re-stashed is already fresher. The copy of a document with no
// unsent edit is dropped: there is nothing left to reconcile.
func keepConflictCopies(docsDir string, stashed, mine map[string][]byte, conflicts []string) ([]string, error) {
	for rel, body := range stashed {
		if _, unsent := mine[rel]; !unsent || slices.Contains(conflicts, rel) {
			continue
		}
		if err := saveConflictCopy(docsDir, rel, body); err != nil {
			return nil, err
		}
		conflicts = append(conflicts, rel)
	}
	sort.Strings(conflicts)
	return conflicts, nil
}

func conflictCopyPath(docsDir, rel string) string {
	return filepath.Join(docsDir, ".conflicts", filepath.FromSlash(rel))
}

// reportPullConflicts prints the same-document conflicts a pull merged
// non-destructively (mine kept, theirs stashed) and returns a non-nil error so
// the exit code signals that resolution is needed.
func reportPullConflicts(cmd *cobra.Command, conflicts []string) error {
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "\nConflict in %d document(s): your version was kept in .docs/; the remote version is in .docs/.conflicts/:\n", len(conflicts))
	for _, rel := range conflicts {
		fmt.Fprintf(out, "  %s\n", rel)
	}
	fmt.Fprintln(out, "For each one, fold the remote changes you want to keep into your file, delete its copy under .docs/.conflicts/, then run 'cerne push' (push refuses the document while that copy is there).")
	return classed{fmt.Sprintf("%d document(s) in conflict on pull", len(conflicts)), app.ErrConflict}
}

// countManifest derives the summary counts from the manifest paths:
// features count distinct current/features/<dir>/ entries, the other kinds
// count one file each.
func countManifest(manifest map[string]string) (features, decisions, references, notes, runbooks int) {
	featureDirs := map[string]bool{}
	for rel := range manifest {
		switch {
		case strings.HasPrefix(rel, "current/features/"):
			rest := strings.TrimPrefix(rel, "current/features/")
			if i := strings.Index(rest, "/"); i > 0 {
				featureDirs[rest[:i]] = true
			}
		case strings.HasPrefix(rel, "current/decisions/"):
			decisions++
		case strings.HasPrefix(rel, "current/references/"):
			references++
		case strings.HasPrefix(rel, "current/notes/"):
			notes++
		case strings.HasPrefix(rel, "current/runbooks/"):
			runbooks++
		}
	}
	return len(featureDirs), decisions, references, notes, runbooks
}

// localDocs reads what the materialize is about to wipe from .docs/: the unsent
// edits and the conflict copies to put back, none with force. rewritten tells
// whether the pull writes back a document as it was: one deleted here, or an
// edit force throws away (F-0805).
func localDocs(docsDir string, manifest map[string]string, force bool) (mine, stashed map[string][]byte, rewritten bool, err error) {
	if len(manifest) == 0 {
		return nil, nil, false, nil
	}
	for rel := range manifest {
		if _, err := os.Stat(filepath.Join(docsDir, filepath.FromSlash(rel))); errors.Is(err, os.ErrNotExist) {
			rewritten = true
			break
		}
	}
	unsent, err := unpushedDocs(docsDir, manifest)
	if force { // a document it cannot read is one more it writes again
		return nil, nil, rewritten || err != nil || len(unsent) > 0, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	if mine, err = readBodies(docsDir, unsent); err != nil {
		return nil, nil, false, err
	}
	stashed, err = readConflictCopies(docsDir)
	return mine, stashed, rewritten, err
}

// unpushedDocs returns the .docs/current/ documents (*.md) and images (F-0760:
// any under current/assets/, a name push refuses included) whose content
// diverges from the manifest (edited or net-new) — local authoring a pull's RemoveAll would
// discard. Rels are slash-separated and sorted. Reuses docHash (pushcmd.go).
func unpushedDocs(docsDir string, manifest map[string]string) ([]string, error) {
	currentDir := filepath.Join(docsDir, "current")
	if _, err := os.Stat(currentDir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	blocks, err := store.LoadErrataBlocks(docsDir)
	if err != nil {
		return nil, err
	}
	var changed []string
	err = filepath.WalkDir(currentDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		relOS, err := filepath.Rel(docsDir, p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relOS)
		image := strings.HasPrefix(rel, assetsRel) && d.Type().IsRegular() &&
			!strings.HasPrefix(d.Name(), ".") && app.AssetMediaType(d.Name()) != ""
		if !image && !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if want, ok := manifest[rel]; !ok || docHash(blocks, rel, body) != want {
			changed = append(changed, rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(changed)
	return changed, nil
}
