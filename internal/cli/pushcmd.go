package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

func newPushCmd() *cobra.Command {
	var dir string
	var dryRun, force bool
	var reason string
	cmd := &cobra.Command{
		Use:   "push",
		Short: "Send locally edited .docs/ documents back to the backend",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return sendChanges(cmd, dir, dryRun, force, reason)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "validate and show what would go to the backend, without committing or sending")
	cmd.Flags().BoolVar(&force, "force", false, "send documents whose remote version a pull stashed in .docs/.conflicts/, overwriting that remote edit")
	cmd.Flags().StringVar(&reason, "reason", "", "why the result of an implemented feature changed: required when .docs/ holds an edited result of one (it is recorded as an amend)")
	return withFinalLine(cmd)
}

// errPushNeedsReason refuses a push carrying an amend of an implemented
// result with no --reason (F-0555).
var errPushNeedsReason = errors.New("a push that amends the result of an implemented feature needs a reason")

// errUnreconciledConflict refuses a push of a document whose remote version a
// pull stashed under .docs/.conflicts/ and nobody has reconciled yet (B-0041).
var errUnreconciledConflict error = classed{"unreconciled conflict", app.ErrConflict}

// errPushOnlyNotChanged is runPush with a document filter that matches no changed document (F-0610).
var errPushOnlyNotChanged = errors.New("the document to send has no local change")

// assetsRel is the .docs/ folder of the images, as a manifest key prefix.
const assetsRel = "current/assets/"

// pushedDoc is one changed materialized document mapped back to its
// backend destination.
type pushedDoc struct {
	rel        string // manifest key, slash-separated relative to .docs/
	backendRel string // destination inside the backend clone, slash-separated
	body       []byte
	sum        string         // sha256 hex of body
	amend      bool           // result.md of an implemented feature: sent by app.AmendFeatureResult (F-0555)
	raw        []byte         // a feature document as it is on disk, its cerne_base line included
	from       *app.DraftBase // what its cerne_base line names, nil when it has none (B-0154)
	asset      bool           // an image of current/assets/ (F-0760): bytes, never a document
	refused    error          // why the backend does not take this image, naming it; it is not read further
}

// sendChanges is the push of the push and sync commands: it says in the call
// log whether anything reached the backend (F-0805).
func sendChanges(cmd *cobra.Command, dir string, dryRun, force bool, reason string) error {
	before := gitback.Pushes()
	err := runPush(cmd, dir, dryRun, force, reason, "")
	if err == nil && !dryRun {
		telemetry.NoEffect(gitback.Pushes() == before)
	}
	return err
}

func runPush(cmd *cobra.Command, dir string, dryRun, force bool, reason, only string, also ...func() error) error {
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	base, err := syncedSnapshot(ctx.projDir)
	if errors.Is(err, project.ErrNoLock) {
		return fmt.Errorf("no docs.lock found — run 'cerne pull' first")
	}
	if err != nil {
		return err
	}

	docsDir := filepath.Join(ctx.projDir, ".docs")
	manifest, err := project.LoadManifest(ctx.projDir)
	if err != nil {
		return err
	}
	if err := checkContextUntouched(docsDir, manifest); err != nil {
		return err
	}
	endRead := startPhase(cmd.ErrOrStderr(), "reading changed documents")
	changed, err := collectChangedDocs(ctx.repoDir, docsDir, manifest, cmd.ErrOrStderr())
	endRead(err == nil)
	if err != nil {
		return err
	}
	if only != "" { // F-0610: send a single document, leave the other edits in .docs/
		kept := changed[:0]
		for _, d := range changed {
			if filepath.ToSlash(d.rel) == filepath.ToSlash(only) {
				kept = append(kept, d)
			}
		}
		if len(kept) == 0 {
			return fmt.Errorf("%w: %s (nothing sent)", errPushOnlyNotChanged, only)
		}
		changed = kept
	}
	// After the filter: an image refused elsewhere never holds back one document.
	for _, d := range changed {
		if d.refused != nil {
			return fmt.Errorf("%w (nothing sent)", d.refused)
		}
	}
	if len(changed) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "Nothing to send.")
		return nil
	}
	if !force {
		if err := checkReconciled(docsDir, changed); err != nil {
			return err
		}
	}

	for i, d := range changed {
		from, err := draftBase(cmd, "", string(d.raw))
		if err != nil {
			return fmt.Errorf("%s: %w (nothing sent)", d.rel, err)
		}
		if from.Hash != "" {
			from.Pushed = true
			changed[i].from = from
		}
	}

	if dryRun {
		return reportDryRun(cmd, ctx, changed)
	}

	// F-0555: an edited result of an implemented feature goes by the amend path,
	// ahead of the ordinary documents; any refusal aborts the whole push.
	docs, amends := splitAmends(changed)
	if len(amends) > 0 && strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: pass --reason \"<why>\" (nothing sent)", errPushNeedsReason)
	}
	_, okfProject := manifest["index.md"]
	for i, a := range amends {
		id := parseCerneID(a.body)
		// The base is the copy .docs/ received ("" when it never did); skipped under
		// OKF, whose form never hashes like the backend file.
		amend := func() (err error) {
			if okfProject {
				_, _, err = app.AmendFeatureResultFromDraft(ctx.repoDir, ctx.projDir, id, string(a.body), reason, a.from, also...)
			} else {
				_, _, err = app.AmendFeatureResultOnBase(ctx.repoDir, ctx.projDir, id, string(a.body), reason, manifest[a.rel], a.from, also...)
			}
			return err
		}
		if err := amend(); err != nil {
			return fmt.Errorf("%s: amend refused; %d earlier amend(s) in this push were recorded, nothing else sent: %w", a.rel, i, err)
		}
		// Recorded: write the stored form back to .docs/ (the backend normalizes the
		// body) and realign the manifest to it, as a pull would, so a later failure
		// never asks for the reason again and the next base check sees the backend's form.
		a.sum = sha256Hex(a.body)
		if err := dropDraftLine(cmd, docsDir, a); err != nil {
			return err
		}
		if stored, err := os.ReadFile(filepath.Join(ctx.repoDir, "content", "features", id, "result.md")); err == nil && !okfProject {
			if err := os.WriteFile(filepath.Join(docsDir, filepath.FromSlash(a.rel)), stored, 0o644); err != nil {
				return err
			}
			a.sum = sha256Hex(stored)
		}
		manifest[a.rel] = a.sum
		if err := project.SaveManifest(ctx.projDir, manifest); err != nil {
			return err
		}
	}
	if len(docs) == 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "Sent: %d result amend(s).\n", len(amends))
		return nil
	}

	// Reconcile per document against the latest backend, starting from the
	// snapshot we pulled: a remote advance on a DIFFERENT document never blocks
	// this push (auto-rebase + retry); only the SAME document changed both ways
	// is a real conflict. Each document carries the version .docs/ last
	// received (B-0041): the snapshot may be past it. Its hash is not checked
	// under OKF, whose .docs/ form never hashes like the backend file (index.md
	// marks it); a document .docs/ never received must be absent there anyway.
	_, okf := manifest["index.md"]
	changes := make([]app.FileChange, len(docs))
	for i, d := range docs {
		sum, tracked := manifest[d.rel]
		changes[i] = app.FileChange{Path: d.backendRel, Content: d.body, New: !tracked, Draft: d.from}
		// An image is materialized byte for byte, under OKF too.
		if tracked && (!okf || d.asset) {
			changes[i].BaseSum = sum
		}
	}
	staleBefore := pushedSpecStaleness(ctx.repoDir, docs)
	// F-0375: who writes the feature documents, read before the lock below —
	// the transcript read never holds the shared clone.
	author := app.PushAuthor(ctx.projDir, changes)
	for i := range changes {
		changes[i].By = author
	}
	// The lock wait, the fetch and the push live in this one call and can each
	// take long: the phase beats on stderr so the wait never looks like a hang.
	endReconcile := startPhase(cmd.ErrOrStderr(), "reconciling with the backend")
	head, conflicts, remints, err := app.ReconcileCommitPushMutate(
		ctx.repoDir, ctx.projDir, base,
		fmt.Sprintf("cerne: push %d document(s)", len(docs)), changes,
		pushedWrites(ctx, changes, author, also))
	endReconcile(err == nil && len(conflicts) == 0)
	if err != nil {
		return err
	}
	if len(conflicts) > 0 {
		return reportPushConflicts(cmd, conflicts)
	}
	for _, old := range slices.Sorted(maps.Keys(remints)) {
		fmt.Fprintf(cmd.ErrOrStderr(), "cerne: auto-work id %s was taken upstream; registered as %s\n", old, remints[old])
	}

	// The backend now matches our docs (applied or already present): realign the
	// manifest hashes. The snapshot pin was advanced inside the reconcile.
	for _, d := range docs {
		manifest[d.rel] = d.sum
	}
	if err := project.SaveManifest(ctx.projDir, manifest); err != nil {
		return err
	}
	// Sent over --force: the stashed remote copy no longer guards anything.
	for _, d := range docs {
		_ = os.Remove(conflictCopyPath(docsDir, d.rel))
		if err := dropDraftLine(cmd, docsDir, d); err != nil {
			return err
		}
	}
	if head == "" {
		fmt.Fprintln(cmd.OutOrStdout(), "Nothing to send.")
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Sent: %d document(s) (snapshot %s).\n", len(docs), shortSHA(head))
	if len(amends) > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "Sent: %d result amend(s).\n", len(amends))
	}
	printCardStatus(cmd.OutOrStdout(), ctx, docs)
	// A push that leaves an approved feature stale says so (F-0318): the
	// comparison is the one every surface reads, so a format-only push or a
	// revert to the approved text prints nothing.
	staleAfter := pushedSpecStaleness(ctx.repoDir, docs)
	for _, id := range slices.Sorted(maps.Keys(staleAfter)) {
		if staleAfter[id] && !staleBefore[id] {
			fmt.Fprintf(cmd.OutOrStdout(), approvalNowStale, id, id)
		}
	}
	maybeCompileOnPush(cmd, ctx)
	return nil
}

// pushedWrites is what a push of changes writes in their commit: the auto-work
// (F-0208), who wrote each feature document (F-0375) and also (F-0805).
func pushedWrites(ctx projCtx, changes []app.FileChange, author app.DocAuthor, also []func() error) func() error {
	return func() error {
		if err := app.OpenAutoWorkForPush(ctx.repoDir, ctx.projDir, changes); err != nil {
			return err
		}
		if err := app.RecordPushedDocs(ctx.repoDir, changes, author); err != nil {
			return err
		}
		for _, write := range also {
			if err := write(); err != nil {
				return err
			}
		}
		return nil
	}
}

// splitAmends separates the amends from the ordinary documents of a push.
func splitAmends(changed []pushedDoc) (docs, amends []pushedDoc) {
	for _, d := range changed {
		if d.amend {
			amends = append(amends, d)
		} else {
			docs = append(docs, d)
		}
	}
	return docs, amends
}

// pushedSpecStaleness maps the feature of each spec in docs to whether its
// approval is stale in the backend clone right now (lint.SpecChangedAfterApproval).
func pushedSpecStaleness(repoDir string, docs []pushedDoc) map[string]bool {
	out := map[string]bool{}
	for _, d := range docs {
		rest, ok := strings.CutPrefix(d.backendRel, "content/features/")
		id, isSpec := strings.CutSuffix(rest, "/spec.md")
		if !ok || !isSpec || strings.Contains(id, "/") {
			continue
		}
		if f, err := store.LoadFeature(repoDir, id); err == nil {
			out[id], _, _ = lint.SpecChangedAfterApproval(repoDir, f)
		}
	}
	return out
}

// maybeCompileOnPush (F-0117) recompiles the dirty wiki pages after a
// successful push when the project opts in (compile_on_push = true). It runs
// DETACHED: one page is one LLM call and routinely takes minutes, so doing it
// inline held `cerne push` — and whoever waited on it — for tens of minutes.
// The push now spawns `cerne compile` and returns; the wiki is a derived
// projection, so it may lag by seconds without anyone losing anything.
//
// Two pushes racing do not queue: the second compile finds the single-flight
// lock held and exits, because the holder re-reads the dirty set before
// releasing and absorbs that round too (compileSynchronous).
//
// wiki.enabled off (F-0316) silences it whatever compile_on_push says, the
// delegation warning included: auto-compile needs the wiki on AND the opt-in
// AND a callable mode. An explicit `cerne compile` is never blocked.
//
// Failures stay informational — a stderr warning, never a failed push.
// Delegation mode has no callable provider, so the hook warns instead of
// leaving surprise two-phase .pending files behind. `cerne sync` inherits the
// hook through runPush.
func maybeCompileOnPush(cmd *cobra.Command, ctx projCtx) {
	if !ctx.cfg.CompileOnPush || !wikiEnabled(cmd, ctx.projDir) {
		return
	}
	if llm.ResolveMode(ctx.cfg.LLM.Mode) == llm.ModeDelegation {
		fmt.Fprintln(cmd.ErrOrStderr(), "warning: compile_on_push requires a callable [llm] (claude-cli/byo-key) — run 'cerne compile' to recompile the wiki")
		return
	}
	if err := startBackgroundCompile(ctx); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not start the wiki recompilation (push OK) — run 'cerne compile': %v\n", err)
		return
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Wiki recompiling in background (log: %s).\n", compileLogPath(ctx.repoDir))
}

// dropDraftLine takes the cerne_base line out of the .docs/ copy of a document
// that was sent (B-0154): what the copy starts from now is the version the
// manifest holds. It also prints the warning the check of the line left. A copy
// edited since the push read it stays as it is.
func dropDraftLine(cmd *cobra.Command, docsDir string, d pushedDoc) error {
	if d.from == nil {
		return nil
	}
	printDraftWarning(cmd.OutOrStdout(), d.from)
	if cur, err := os.ReadFile(filepath.Join(docsDir, filepath.FromSlash(d.rel))); err != nil || !bytes.Equal(cur, d.raw) {
		return nil
	}
	return writeDocsFile(docsDir, d.rel, []byte(app.StripDraftBase(string(d.raw))))
}

// reportPushConflicts prints each same-document conflict with its diff and a
// non-destructive resolution path, then returns a non-nil error so the command
// exits non-zero. Nothing was written to the backend.
func reportPushConflicts(cmd *cobra.Command, conflicts []app.Conflict) error {
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Conflict in %d document(s) — push aborted, nothing sent:\n", len(conflicts))
	for _, c := range conflicts {
		fmt.Fprintf(out, "\n  %s\n", c.Path)
		for _, line := range strings.Split(strings.TrimRight(c.Diff, "\n"), "\n") {
			fmt.Fprintf(out, "    %s\n", line)
		}
	}
	// A draft of an old version says its own way out: a pull has nothing to bring.
	if slices.ContainsFunc(conflicts, func(c app.Conflict) bool { return !c.Draft }) {
		fmt.Fprintln(out, "\nThe same document changed in the backend since your copy. Run 'cerne pull': it merges the remote edit into yours when they touch different lines, or keeps yours and stashes the remote one in .docs/.conflicts/. Then run 'cerne push'.")
	}
	return classed{fmt.Sprintf("%d document(s) in conflict", len(conflicts)), app.ErrConflict}
}

// reportDryRun validates a push without performing it: it lists the documents
// that would go to the backend and lints the staged tree with the same engine,
// committing and pushing nothing. It returns a non-zero error when the staged
// docs would lint dirty, so it is usable as a pre-push gate. Remote-drift was
// already enforced before this point, identical to a real push.
func reportDryRun(cmd *cobra.Command, ctx projCtx, docs []pushedDoc) error {
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Dry-run: %d document(s) would go to the backend (nothing committed/sent):\n", len(docs))
	for _, d := range docs {
		if d.amend {
			fmt.Fprintf(out, "  %s (amend: needs --reason)\n", d.backendRel)
			continue
		}
		fmt.Fprintf(out, "  %s\n", d.backendRel)
	}
	findings, err := dryRunLint(ctx)
	if err != nil {
		return err
	}
	lint.DowngradeWikiDebt(findings, wikiEnabled(cmd, ctx.projDir))
	if len(findings) == 0 {
		fmt.Fprintln(out, "Lint: no problems found.")
		return nil
	}
	printFindings(out, findings)
	return lintFailure(findings)
}

// syncedSnapshot is the backend commit .docs/ was last synced to: the session
// sidecar when present (with pin_branch set, the committed docs.lock is stale
// on feature branches by design — F-0102), falling back to docs.lock for a
// pre-0102 checkout. Push reconciles over it; pull merges over it (B-0041).
func syncedSnapshot(projDir string) (string, error) {
	base, err := project.LoadSessionSnapshot(projDir)
	if !errors.Is(err, project.ErrNoSessionSnapshot) {
		return base, err
	}
	lock, err := project.LoadLock(projDir)
	return lock.Snapshot, err
}

// checkReconciled refuses the docs whose remote version a pull stashed under
// .docs/.conflicts/ (B-0041): that pull already moved the snapshot past the
// remote edit, so sending the doc would erase it without a conflict. Deleting
// the stashed copy is what marks the document reconciled.
func checkReconciled(docsDir string, docs []pushedDoc) error {
	var rels []string
	for _, d := range docs {
		rels = append(rels, d.rel)
	}
	if open := unreconciled(docsDir, rels...); len(open) > 0 {
		return fmt.Errorf("%w in %d document(s), nothing sent:\n%s\nFold the remote changes you want to keep into your file, delete its copy under .docs/.conflicts/, and run 'cerne push' again; 'cerne push --force' sends your version over the remote one",
			errUnreconciledConflict, len(open), strings.Join(open, "\n"))
	}
	return nil
}

// unreconciled lists, one line each, the docs of rels whose remote version a
// pull stashed under .docs/.conflicts/ and nobody has reconciled.
func unreconciled(docsDir string, rels ...string) []string {
	var open []string
	for _, rel := range rels {
		if _, err := os.Stat(conflictCopyPath(docsDir, rel)); err == nil {
			open = append(open, fmt.Sprintf("  %s — the remote version is in .docs/.conflicts/%s", rel, rel))
		}
	}
	return open
}

// checkContextUntouched errors when the generated CONTEXT.md was edited
// locally; a missing CONTEXT.md is ignored (pull restores it).
func checkContextUntouched(docsDir string, manifest map[string]string) error {
	want, tracked := manifest["CONTEXT.md"]
	if !tracked {
		return nil
	}
	body, err := os.ReadFile(filepath.Join(docsDir, "CONTEXT.md"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if sha256Hex(body) != want {
		return fmt.Errorf("CONTEXT.md is generated — don't edit it (run 'cerne pull' to restore)")
	}
	return nil
}

// collectChangedDocs walks .docs/current/** and returns every image of
// current/assets/ that is new or changed (changedAsset) and every tracked *.md
// whose content no longer matches the docs.lock manifest, mapped back to its
// backend path via the cerne_id frontmatter. Files in the manifest but
// missing on disk are ignored (deletion is not a push operation). A changed
// document of a feature past the live states — read in the cache clone at
// repoDir — refuses the whole collection with app.ErrFeatureFrozen and the
// state's path (F-0305): between `complete` and the next pull the docs are
// still tracked, and push must not be the write that skips the boundary.
func collectChangedDocs(repoDir, docsDir string, manifest map[string]string, warn io.Writer) ([]pushedDoc, error) {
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
	var docs []pushedDoc
	var frozen []string // every frozen document's block: one refusal names them all
	err = filepath.WalkDir(currentDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		// B-0042: cerne never materializes a hidden entry, so one is an
		// editor's (.obsidian/, .trash/, swap files), not a document to send.
		if p != currentDir && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		relOS, err := filepath.Rel(docsDir, p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relOS)
		if strings.HasPrefix(rel+"/", assetsRel) {
			switch {
			case d.IsDir() && rel+"/" == assetsRel:
				return nil
			case d.IsDir():
				fmt.Fprintf(warn, "cerne: skipped .docs/%s: images live directly in .docs/current/assets/, with no subfolders\n", rel)
				return filepath.SkipDir
			}
			img, err := changedAsset(p, rel, d, manifest, warn)
			if img != nil {
				docs = append(docs, *img)
			}
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		body, raw, sum, unchanged := sentForm(blocks, manifest, rel, body)
		if unchanged {
			return nil // tracked and unchanged
		}
		if _, tracked := manifest[rel]; !tracked && !acceptableNewDoc(rel, manifest) {
			if block, ok := untrackedFrozenBlock(repoDir, rel, body); ok {
				frozen = append(frozen, block)
				return nil
			}
			return fmt.Errorf("untracked file: %s — run 'cerne pull' to resync", rel)
		}
		stripped, err := store.StripErrataBlock(body, blocks[rel])
		if err != nil {
			return fmt.Errorf("%s: %w — %s", rel, err, errataBlockFix)
		}
		id := parseCerneID(body)
		if id == "" {
			return fmt.Errorf("document without cerne_id in frontmatter: %s — new documents are born from 'cerne feature new'", rel)
		}
		backendRel, err := backendRelPath(rel, id)
		if err != nil {
			return err
		}
		current, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(backendRel)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := store.CheckNoNewErrataMarker(stripped, current); err != nil {
			return fmt.Errorf("%s: %w — %s", rel, err, errataBlockFix)
		}
		if strings.HasPrefix(rel, "current/features/") {
			// ponytail: state read in the local cache clone before the push; its reconcile
			// fetches inside the lock but does not re-check state, so a complete made
			// elsewhere and not yet fetched slips through. Re-check there if that matters.
			f, err := store.LoadFeature(repoDir, id)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
			if err == nil && f.State == domain.StateImplemented && path.Base(rel) == "result.md" {
				docs = append(docs, pushedDoc{rel: rel, backendRel: backendRel, body: stripped, sum: sum, amend: true, raw: raw})
				return nil
			}
			if err == nil && !domain.TitleEditable(f.State) {
				frozen = append(frozen, frozenBlock(rel, id, f.State))
				return nil
			}
		}
		docs = append(docs, pushedDoc{rel: rel, backendRel: backendRel, body: stripped, sum: sum, raw: raw})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(frozen) > 0 {
		return nil, fmt.Errorf("%w: %s", app.ErrFeatureFrozen, strings.Join(frozen, "\n"))
	}
	return docs, nil
}

// sentForm is what push sends of the .docs/ document rel, its raw bytes (a
// feature document only) and its manifest hash; unchanged when the manifest
// already holds it, so push and the end-of-turn reminder agree (F-0771).
func sentForm(blocks, manifest map[string]string, rel string, body []byte) (send, raw []byte, sum string, unchanged bool) {
	want, tracked := manifest[rel]
	if strings.HasPrefix(rel, "current/features/") {
		// F-0714: the cerne_base line of a draft is never sent, and alone it
		// is no change.
		if tracked && docHash(blocks, rel, body) == want {
			return body, body, want, true
		}
		raw, body = body, []byte(app.StripDraftBase(string(body)))
	}
	sum = docHash(blocks, rel, body)
	return body, raw, sum, tracked && sum == want
}

// changedAsset is the image at p when push has to send it, nil otherwise. A
// link or a file of another type is skipped with a warning, so a loose file
// never holds the documents back; an image the backend does not take (name,
// size, content) comes back with refused set, for the caller to refuse.
func changedAsset(p, rel string, d fs.DirEntry, manifest map[string]string, warn io.Writer) (*pushedDoc, error) {
	if !d.Type().IsRegular() || rel+"/" == assetsRel {
		fmt.Fprintf(warn, "cerne: skipped .docs/%s: only regular files are sent, and symbolic links are never followed\n", rel)
		return nil, nil
	}
	want, tracked := manifest[rel]
	image := app.AssetMediaType(d.Name()) != ""
	if !tracked {
		if !image {
			fmt.Fprintf(warn, "cerne: skipped .docs/%s: not a PNG, JPEG, WebP, GIF or SVG image\n", rel)
			return nil, nil
		}
		// The size is checked before the file is read.
		if info, err := d.Info(); err != nil {
			return nil, err
		} else if info.Size() > app.MaxAssetBytes {
			return &pushedDoc{rel: rel, refused: fmt.Errorf("%s: %w: larger than 10 MB", rel, app.ErrAsset)}, nil
		}
	}
	body, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	sum := sha256Hex(body)
	if tracked && sum == want {
		return nil, nil
	}
	if err := app.ValidateAsset(d.Name(), body); err != nil {
		return &pushedDoc{rel: rel, refused: fmt.Errorf("%s: %w", rel, err)}, nil
	}
	return &pushedDoc{rel: rel, backendRel: "content/assets/" + d.Name(), body: body, sum: sum, asset: true}, nil
}

// errataBlockFix is the way out of a refused errata block.
const errataBlockFix = "delete the whole generated block, markers included (push then sends the rest), restore it verbatim, or run 'cerne pull --force' to regenerate it (it discards unsent edits: save yours first)"

// frozenDirIDRe takes the feature id off the front of a materialized folder name.
var frozenDirIDRe = regexp.MustCompile(`^([A-Z]+-\d+)(?:-|$)`)

// untrackedFrozenBlock explains an untracked .docs/<rel> that belongs to a
// closed feature — the file an agent recreates by hand after a pull that did
// not materialize it (F-0307). The id comes from the cerne_id frontmatter, else
// from the folder name; the state from the cache clone, with no fetch, so a
// stale state only misleads the hint. nil when rel is not a spec/plan/result of
// a known closed feature: the caller keeps its untracked-file phrase (ok false).
func untrackedFrozenBlock(repoDir, rel string, body []byte) (string, bool) {
	doc := strings.TrimSuffix(path.Base(rel), ".md")
	if !strings.HasPrefix(rel, "current/features/") || (doc != "spec" && doc != "plan" && doc != "result") {
		return "", false
	}
	id := parseCerneID(body)
	if id == "" {
		if m := frozenDirIDRe.FindStringSubmatch(path.Base(path.Dir(rel))); m != nil {
			id = m[1]
		}
	}
	if id == "" {
		return "", false
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil || domain.TitleEditable(f.State) {
		return "", false
	}
	return frozenBlock(rel, id, f.State), true
}

// frozenBlock is push's refusal of a .docs/<rel> of a closed feature, tracked
// and changed or recreated untracked alike: the state, the correction the table
// gives (lint.Correction), how to read the text and how to unblock. The local
// copy blocks every push until removed — pull never re-materializes it — so the
// block says to remove it; an amend reads it first (--file may point at it), so
// no edit is lost. Nothing is deleted for the user.
func frozenBlock(rel, id string, s domain.FeatureState) string {
	doc := strings.TrimSuffix(path.Base(rel), ".md")
	local := ".docs/" + rel
	kind, cmd := lint.Correction(s, id, doc)
	fix := strings.Replace(cmd, "<"+doc+".md>", local, 1)
	if kind == lint.CorrectNone {
		fix = app.NoCorrectionNote(id)
	}
	unblock := "remove " + local + " (it blocks every push until removed)"
	if kind == lint.CorrectByAmend {
		unblock = "remove " + local + " (it blocks every push until removed; the amend reads it, so run that first)"
	}
	// `show --doc` has no errata document: where the path is an erratum (or none),
	// `show <id> --all` is the read that includes it; plain show is a summary (F-0778).
	read := "cerne show " + id + " --all"
	if kind == lint.CorrectByAmend {
		read = "cerne show " + id + " --doc " + doc
	}
	return fmt.Sprintf("frozen document: %s — %s is %s and 'cerne pull' does not materialize it.\n  correct it: %s\n  read it:    %s\n  unblock:    %s",
		rel, id, s, fix, read, unblock)
}

// acceptableNewDoc reports whether rel is a net-new plan.md/result.md authored
// alongside an already-tracked feature — a sibling under the same feature folder
// is in the manifest. This lets the cerne-native flow push a plan/result after
// the feature-new spec stub, without accepting arbitrary untracked files.
func acceptableNewDoc(rel string, manifest map[string]string) bool {
	if !strings.HasPrefix(rel, "current/features/") {
		return false
	}
	switch path.Base(rel) {
	case "plan.md", "result.md":
	default:
		return false
	}
	folder := path.Dir(rel) + "/"
	for k := range manifest {
		if strings.HasPrefix(k, folder) {
			return true
		}
	}
	return false
}

// backendRelPath maps a materialized doc path back to its backend content
// path: feature docs keep their filename under content/features/<ID>/;
// decisions, runbooks, notes and references collapse to content/<kind>/<ID>.md.
func backendRelPath(rel, id string) (string, error) {
	switch {
	case strings.HasPrefix(rel, "current/features/"):
		return "content/features/" + id + "/" + path.Base(rel), nil
	case strings.HasPrefix(rel, "current/decisions/"):
		return "content/decisions/" + id + ".md", nil
	case strings.HasPrefix(rel, "current/runbooks/"):
		return "content/runbooks/" + id + ".md", nil
	case strings.HasPrefix(rel, "current/notes/"):
		return "content/notes/" + id + ".md", nil
	case strings.HasPrefix(rel, "current/references/"):
		return "content/references/" + id + ".md", nil
	}
	return "", fmt.Errorf("untracked file: %s — run 'cerne pull' to resync", rel)
}

// parseCerneID extracts the cerne_id value from the leading frontmatter
// block ("---" delimited); empty when the block or the key is absent.
func parseCerneID(data []byte) string {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	lines := strings.Split(string(data), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for _, line := range lines[1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" {
			return ""
		}
		if v, ok := strings.CutPrefix(trimmed, "cerne_id:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// sha256Hex returns the sha256 hex digest of body, matching the manifest
// hashes written by materialize.
func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// docHash is sha256Hex of a materialized document's body: the errata block the
// pull recorded for rel (B-0012) is derived, never a local edit. An altered block
// hashes the raw file, so it reads as an edit and push then refuses it. Every
// manifest-vs-disk comparison of a document goes through it.
func docHash(blocks map[string]string, rel string, body []byte) string {
	if b, err := store.StripErrataBlock(body, blocks[rel]); err == nil {
		body = b
	}
	return sha256Hex(body)
}

// shortSHA returns the first 8 chars of sha (sha itself when shorter).
func shortSHA(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}
