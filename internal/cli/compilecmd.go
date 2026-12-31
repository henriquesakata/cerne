package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/compile"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
	"github.com/henriquesakata/cerne/internal/wiki"
)

func newCompileCmd() *cobra.Command {
	var dir, scope string
	var force, ingest bool
	cmd := &cobra.Command{
		Use:   "compile",
		Short: "Compile per-module synthesis wiki pages (LLM layer)",
		Long: "Compiles per-module synthesis pages into content/wiki/, incrementally " +
			"(only what changed, by input-hash). In delegation mode (default) it emits prompts in " +
			pendingRelDir + "/ for the host agent to process; then run 'cerne compile --ingest'. " +
			"The machine contract (where to write each response and how to confirm) is in " +
			pendingRelDir + "/manifest.json — one response_path per page.",
		Example: "  # 1) emit the prompts (delegation mode, default)\n" +
			"  cerne compile\n" +
			"  # 2) for each page, write the response to the response_path declared in\n" +
			"  #    " + pendingRelDir + "/manifest.json (fields: page, prompt_path, response_path, run_id)\n" +
			"  # 3) ingest: stamp provenance and commit only this round's responses\n" +
			"  cerne compile --ingest",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCompile(cmd, dir, scope, force, ingest)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().StringVar(&scope, "scope", "", "restrict to a single module page")
	cmd.Flags().BoolVar(&force, "force", false, "recompile every page, ignoring the input-hash")
	cmd.Flags().BoolVar(&ingest, "ingest", false, "ingest agent-written pages: stamp provenance and commit")
	return cmd
}

func runCompile(cmd *cobra.Command, dir, scope string, force, ingest bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	pages, err := compile.Pages(ctx.repoDir)
	if err != nil {
		return err
	}

	// byo-key: one-phase synchronous synthesis via the configured Provider.
	if llm.ResolveMode(ctx.cfg.LLM.Mode) != llm.ModeDelegation {
		if ingest {
			return fmt.Errorf("--ingest is exclusive to delegation mode; in byo-key mode compilation is synchronous")
		}
		return compileSynchronous(cmd, ctx, pages, scope, force)
	}

	// delegation (default): two-phase via prompt files for the host agent.
	if ingest {
		return ingestPending(cmd, ctx, scope)
	}
	pages, err = settlePages(cmd, ctx, pages, scope)
	if err != nil {
		return err
	}
	dirty, err := compile.Dirty(ctx.repoDir, pages, force)
	if err != nil {
		return err
	}
	return preparePrompts(cmd, ctx, dirty, scope)
}

// compileSynchronous is the byo-key path: it builds the configured Provider and,
// for each dirty page, calls Complete with the deterministic page prompt, writes
// the synthesized body with provenance frontmatter (same stamping as ingest),
// and commits+pushes once per round when at least one page was written.
//
// It is single-flight (compile_on_push spawns one of these per push, so pushes
// in quick succession would otherwise burn N concurrent LLM runs on the same
// pages): a second process finds the lock held and returns instead of queueing.
// That is safe because the holder LOOPS — each round re-reads the sources, so a
// push that landed while it was synthesizing is absorbed by the round after,
// which is exactly the "do it all at once" the queue would have bought. The
// loop is naturally convergent (a compiled page is clean) and bounded anyway,
// so a project being pushed to continuously cannot pin one process forever.
func compileSynchronous(cmd *cobra.Command, ctx projCtx, pages []compile.Page, scope string, force bool) error {
	out := cmd.OutOrStdout()
	lock, ok := tryCompileLock(ctx.repoDir)
	if !ok {
		fmt.Fprintln(out, "Wiki compile already running — it will pick up these changes before finishing.")
		return nil
	}
	defer lock.release()
	if _, err := settlePages(cmd, ctx, pages, scope); err != nil {
		return err
	}

	op := telemetry.StartOp("compile")
	op.Project = ctx.cfg.ProjectID
	start := time.Now()
	var done []compile.Page
	err := func() error {
		for round := 0; round < maxCompileRounds; round++ {
			// Each round plans on the sources as they are: they may have changed
			// while the LLM was running.
			stop := op.Phase("compile")
			batch, err := compileDirtyPages(cmd.Context(), ctx, scope, force && len(done) == 0, lock)
			stop()
			if err != nil {
				return err
			}
			if len(batch) == 0 {
				return nil
			}
			done = appendNewPages(done, batch)
		}
		return nil
	}()
	telemetry.Default.ObserveCompile(ctx.cfg.ProjectID, time.Since(start))
	if err != nil {
		op.End("error")
		return err
	}
	op.End("ok")

	if len(done) == 0 {
		fmt.Fprintln(out, "Nothing to recompile.")
		return nil
	}
	fmt.Fprintf(out, "Compiled %d page(s) (byo-key mode).\n", len(done))
	for _, p := range done {
		fmt.Fprintf(out, "  content/wiki/%s.md\n", p.Rel)
	}
	return nil
}

// appendNewPages adds the pages of batch that are not reported yet. A page
// recompiled by a later round is the absorb loop doing its job, not a second
// page: the summary counts DISTINCT pages, not synthesis calls.
func appendNewPages(done, batch []compile.Page) []compile.Page {
	for _, p := range batch {
		seen := false
		for _, d := range done {
			if d.Rel == p.Rel {
				seen = true
				break
			}
		}
		if !seen {
			done = append(done, p)
		}
	}
	return done
}

// compileDirtyPages runs the one-phase synthesis over the dirty subset of pages:
// Complete per dirty page through the configured callable provider, provenance-
// stamped write, one commit+push when anything was written. Returns the compiled
// pages — empty means nothing was dirty, so no provider is built and no LLM is
// called. Shared by `cerne compile` (byo-key/claude-cli) and the compile_on_push
// hook (F-0117).
func compileDirtyPages(goCtx context.Context, ctx projCtx, scope string, force bool, lock *compileLock) ([]compile.Page, error) {
	dirty, err := plannedDirty(ctx.repoDir, scope, force)
	if err != nil {
		return nil, err
	}
	if len(dirty) == 0 {
		return nil, nil
	}
	prov, err := llm.NewProvider(ctx.cfg.LLM)
	if err != nil {
		return nil, err
	}
	// What waits goes first: the queue's process resets the clone this writes
	// into (F-0806). Not held through the synthesis, which takes minutes and
	// would keep every write on the spot waiting.
	release, err := app.HoldQueue(ctx.repoDir)
	if err != nil {
		return nil, err
	}
	release()
	if dirty, err = plannedDirty(ctx.repoDir, scope, force); err != nil {
		return nil, err
	}
	head, err := gitback.HeadSHA(ctx.repoDir)
	if err != nil {
		return nil, err
	}
	var done []compile.Page
	var rejected []string
	for _, p := range dirty {
		body, err := prov.Complete(goCtx, compile.BuildPagePrompt(store.DocsLanguage(ctx.repoDir), p))
		if err != nil {
			return nil, fmt.Errorf("synthesizing page %s: %w", p.Name, err)
		}
		err = writeStampedPage(ctx.repoDir, p, head, []byte(body))
		// F-0287: a response that is not a page is left dirty, never stamped —
		// but it does not cost the pages that did synthesize this round.
		if errors.Is(err, compile.ErrNotAPage) {
			rejected = append(rejected, err.Error())
			continue
		}
		if err != nil {
			return nil, err
		}
		done = append(done, p)
		afterCompileWrite()
		lock.touch() // a whole run outlives compile.LockStaleAfter; a single page must not
	}
	if len(done) > 0 {
		if err := app.CommitAndSnapshot(ctx.repoDir, ctx.projDir, fmt.Sprintf("cerne: compile %d page(s)", len(done))); err != nil {
			return nil, err
		}
	}
	if len(rejected) > 0 {
		return done, fmt.Errorf("%w (%s)", compile.ErrNotAPage, strings.Join(rejected, "; "))
	}
	return done, nil
}

// plannedDirty is the pages to synthesize, planned on the clone as it is.
func plannedDirty(repoDir, scope string, force bool) ([]compile.Page, error) {
	pages, err := compile.Pages(repoDir)
	if err != nil {
		return nil, err
	}
	return compile.Dirty(repoDir, compile.Compilable(pages, scope), force)
}

// settlePages does what a compile does before any synthesis: it removes from
// the backend the pages with no source left, naming each (F-0716), says what
// the wiki leaves out, and returns the pages worth compiling.
func settlePages(cmd *cobra.Command, ctx projCtx, pages []compile.Page, scope string) ([]compile.Page, error) {
	out := cmd.OutOrStdout()
	gone, err := orphanPages(ctx.repoDir, pages, scope)
	if err != nil {
		return nil, err
	}
	if len(gone) > 0 {
		if pages, err = removePages(out, ctx, scope); err != nil {
			return nil, err
		}
	}
	if err := reportModulelessSkipped(cmd, ctx.repoDir); err != nil {
		return nil, err
	}
	pages = compile.Compilable(pages, scope)
	for _, p := range pages {
		if p.LeftOut > 0 {
			fmt.Fprintf(out, "%s: %d feature(s) left out of the page, over its size ceiling (the newest deliveries go first); find them with cerne search.\n", p.Name, p.LeftOut)
		}
	}
	return pages, nil
}

// orphanPages is the paths of the pages of scope, or of all, with no source.
func orphanPages(repoDir string, pages []compile.Page, scope string) ([]string, error) {
	orphans, err := compile.Orphans(repoDir, pages)
	var out []string
	for _, p := range orphans {
		if scope == "" || p.Name == scope {
			out = append(out, "content/wiki/"+p.Rel+".md")
		}
	}
	return out, err
}

// removePages applies what waits, plans again on what it left, removes the
// pages with no source and commits, holding the queue until then (F-0806). It
// returns the pages as planned.
func removePages(out io.Writer, ctx projCtx, scope string) ([]compile.Page, error) {
	release, err := app.HoldQueue(ctx.repoDir)
	if err != nil {
		return nil, err
	}
	defer release()
	pages, err := compile.Pages(ctx.repoDir)
	if err != nil {
		return nil, err
	}
	gone, err := orphanPages(ctx.repoDir, pages, scope)
	if err != nil || len(gone) == 0 {
		return pages, err
	}
	for _, rel := range gone {
		if err := os.Remove(filepath.Join(ctx.repoDir, filepath.FromSlash(rel))); err != nil {
			return nil, err
		}
		afterCompileWrite()
	}
	msg := fmt.Sprintf("cerne: remove %d wiki page(s) with no source", len(gone))
	if err := app.CommitHeldAndSnapshot(ctx.repoDir, ctx.projDir, msg, release); err != nil && !errors.Is(err, gitback.ErrNothingToCommit) { // nothing: the page was never committed
		return nil, err
	}
	fmt.Fprintf(out, "Removed %d wiki page(s) with no source left (the text stays in the backend's git history):\n", len(gone))
	for _, rel := range gone {
		fmt.Fprintf(out, "  %s\n", rel)
	}
	return pages, nil
}

// commitPages sends the n pages ingested, letting the queue go.
func commitPages(ctx projCtx, n int, release func()) error {
	if n == 0 {
		return nil
	}
	return app.CommitHeldAndSnapshot(ctx.repoDir, ctx.projDir, fmt.Sprintf("cerne: compile %d page(s)", n), release)
}

// pagesAfterQueue holds the queue and plans the pages of scope, by name, on
// what it left (F-0806).
func pagesAfterQueue(repoDir, scope string) (map[string]compile.Page, func(), error) {
	release, err := app.HoldQueue(repoDir)
	if err != nil {
		return nil, nil, err
	}
	pages, err := compile.Pages(repoDir)
	if err != nil {
		release()
		return nil, nil, err
	}
	byName := map[string]compile.Page{}
	for _, p := range compile.Compilable(pages, scope) {
		byName[p.Name] = p
	}
	return byName, release, nil
}

// reportModulelessSkipped tells the user, on the prepare phase, how many live
// features the wiki omits for lacking a declared module — no silent drop. The
// deterministic index (CONTEXT.md) and search still cover them.
func reportModulelessSkipped(cmd *cobra.Command, repoDir string) error {
	n, err := compile.ModulelessSkipped(repoDir)
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(),
		"%d feature(s) without a module are left out of the wiki (see CONTEXT.md / cerne search); assign modules to synthesize them.\n", n)
	return nil
}

// pendingRelDir is the project-relative directory (forward-slash, portable)
// holding the delegation prompts, responses and manifest for the current round.
const pendingRelDir = ".docs/wiki/.pending"

// preparePrompts (delegation phase 1) writes one prompt bundle per dirty page
// under .docs/wiki/.pending/ plus a manifest.json declaring, per page, the
// response_path the agent must write and the run id it must echo. The prompt
// announces that run id so the ingest can verify freshness. It then tells the
// agent how to finish.
func preparePrompts(cmd *cobra.Command, ctx projCtx, dirty []compile.Page, scope string) error {
	out := cmd.OutOrStdout()
	if len(dirty) == 0 {
		fmt.Fprintln(out, "Nothing to recompile.")
		return nil
	}
	pendingRoot := filepath.Join(ctx.projDir, filepath.FromSlash(pendingRelDir))
	if err := os.MkdirAll(pendingRoot, 0o755); err != nil {
		return err
	}
	runID := compile.NewRunID(scope, time.Now().UTC())
	manifest := compile.Manifest{Version: compile.ManifestVersion, RunID: runID}
	for _, p := range dirty {
		promptRel := path.Join(pendingRelDir, p.Rel+".prompt.md")
		responseRel := path.Join(pendingRelDir, p.Rel+".md")
		promptPath := filepath.Join(ctx.projDir, filepath.FromSlash(promptRel))
		if err := os.MkdirAll(filepath.Dir(promptPath), 0o755); err != nil {
			return err
		}
		header := fmt.Sprintf("<!-- cerne-run-id: %s — echo it as 'run_id:' in the response frontmatter at %s -->\n\n", runID, responseRel)
		if err := os.WriteFile(promptPath, []byte(header+compile.BuildPagePrompt(store.DocsLanguage(ctx.repoDir), p)), 0o644); err != nil {
			return err
		}
		manifest.Entries = append(manifest.Entries, compile.ManifestEntry{
			Page:         p.Name,
			PromptPath:   promptRel,
			ResponsePath: responseRel,
			SourceHash:   p.InputHash(),
			RunID:        runID,
		})
	}
	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(pendingRoot, compile.ManifestName), manifestData, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "%d page(s) to compile (prompts in %s/):\n", len(dirty), pendingRelDir)
	for _, p := range dirty {
		fmt.Fprintf(out, "  %s → %s\n", p.Name, path.Join(pendingRelDir, p.Rel+".md"))
	}
	fmt.Fprintf(out, "Contract in %s/%s: write each response_path (echoing run_id: <id> in the frontmatter) and run 'cerne compile --ingest'.\n", pendingRelDir, compile.ManifestName)
	return nil
}

// ErrPendingResponseMissing is returned when a manifest entry's declared
// response_path was not written by the agent for this round. It is a hard error
// (the exact expected path is reported) — the indiscoverable "write somewhere
// and hope" path is gone.
var ErrPendingResponseMissing = errors.New("pending response missing")

// ErrPendingResponseStale is the marker for a response that does not belong to
// the current run (a stale page from a previous round). Such a page is reported
// and skipped, never committed as success — the bug this contract fixes.
var ErrPendingResponseStale = errors.New("pending response stale")

// ingestPending (delegation phase 2) reads the round's manifest and, per
// declared entry, validates the response the agent wrote at the declared
// response_path and stamps provenance on the fresh ones, commits them, and
// reports an honest per-page status (ingested / stale / skipped). A stale
// response is skipped (not committed); a missing one keeps pending and returns
// a hard error naming the exact path (crit. 2). "Compiled: N" counts only the
// pages actually ingested this round.
func ingestPending(cmd *cobra.Command, ctx projCtx, scope string) error {
	out := cmd.OutOrStdout()
	pendingRoot := filepath.Join(ctx.projDir, filepath.FromSlash(pendingRelDir))
	manifest, err := readManifest(pendingRoot)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(out, "No pending page to ingest.")
		return nil
	}
	if err != nil {
		return err
	}
	byName, release, err := pagesAfterQueue(ctx.repoDir, scope)
	if err != nil {
		return err
	}
	defer release()
	head, err := gitback.HeadSHA(ctx.repoDir)
	if err != nil {
		return err
	}

	type pageStatus struct{ page, status string }
	var statuses []pageStatus
	var done []compile.Page
	var missing []string
	for _, e := range manifest.Entries {
		responsePath := filepath.Join(ctx.projDir, filepath.FromSlash(e.ResponsePath))
		promptPath := filepath.Join(ctx.projDir, filepath.FromSlash(e.PromptPath))
		body, err := os.ReadFile(responsePath)
		if errors.Is(err, fs.ErrNotExist) {
			statuses = append(statuses, pageStatus{e.Page, fmt.Sprintf("skipped (no response at %s)", e.ResponsePath)})
			missing = append(missing, e.ResponsePath)
			continue
		}
		if err != nil {
			return err
		}
		p, ok := byName[e.Page]
		if !ok {
			return fmt.Errorf("page %s from the manifest matches no compilable page", e.Page)
		}
		// The round outlives a pull (F-0724): an answer to sources that changed
		// since would be stamped as if it had read the new ones.
		if e.SourceHash != p.InputHash() || !isFresh(e, body, promptPath, responsePath) {
			statuses = append(statuses, pageStatus{e.Page, "stale"})
			continue
		}
		err = writeStampedPage(ctx.repoDir, p, head, body)
		if errors.Is(err, compile.ErrNotAPage) {
			statuses = append(statuses, pageStatus{e.Page, "rejected (" + err.Error() + ")"})
			continue
		}
		if err != nil {
			return err
		}
		done = append(done, p)
		afterCompileWrite()
		statuses = append(statuses, pageStatus{e.Page, "ingested"})
	}

	if err := commitPages(ctx, len(done), release); err != nil {
		return err
	}
	for _, s := range statuses {
		fmt.Fprintf(out, "  %s: %s\n", s.page, s.status)
	}
	fmt.Fprintf(out, "Compiled: %d page(s).\n", len(done))

	if len(missing) > 0 {
		// Keep pending so the agent can write the missing responses and re-ingest.
		return fmt.Errorf("%d declared response(s) missing (e.g. %s): %w", len(missing), missing[0], ErrPendingResponseMissing)
	}
	// A fully-consumed round (every declared page ingested) clears pending so a
	// re-run is a clean no-op; an incomplete round (some obsolete) keeps it so
	// the agent can rewrite and re-ingest without re-preparing.
	if len(done) == len(manifest.Entries) {
		_ = os.RemoveAll(pendingRoot)
	}
	return nil
}

// isFresh reports whether the agent's response belongs to the current round. The
// run id echoed in the response frontmatter is the source of truth: present and
// equal → fresh; present but different → stale. When the response carries no
// frontmatter run id at all, fall back to mtime (response no older than its
// prompt) — never accept a present-but-divergent run id on mtime grounds.
func isFresh(e compile.ManifestEntry, body []byte, promptPath, responsePath string) bool {
	if echoed := doccheck.FrontmatterValue(body, "run_id"); echoed != "" {
		return echoed == e.RunID
	}
	rp, err := os.Stat(responsePath)
	if err != nil {
		return false
	}
	pp, err := os.Stat(promptPath)
	if err != nil {
		return false
	}
	return !rp.ModTime().Before(pp.ModTime())
}

// readManifest loads the delegation manifest from a pending directory. A missing
// manifest is returned as fs.ErrNotExist so callers can treat "nothing pending"
// distinctly from a malformed one.
func readManifest(pendingRoot string) (compile.Manifest, error) {
	data, err := os.ReadFile(filepath.Join(pendingRoot, compile.ManifestName))
	if err != nil {
		return compile.Manifest{}, err
	}
	var m compile.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return compile.Manifest{}, fmt.Errorf("reading the delegation manifest at %s: %w", pendingRoot, err)
	}
	return m, nil
}

// afterCompileWrite is tests' seam, run after each change compile makes in the
// clone and before its commit: where another process's reset would lose it.
var afterCompileWrite = func() {}

// writeStampedPage writes content/wiki/<rel>.md for the page: cerne's provenance
// frontmatter (computed from the page sources and the backend HEAD sha) followed
// by body, with any leading frontmatter the body already carried stripped first.
// Shared by the delegation ingest phase and the byo-key synchronous path so both
// emit the exact same frontmatter format.
func writeStampedPage(repoDir string, p compile.Page, head string, body []byte) error {
	if err := compile.ValidatePageBody(body); err != nil {
		return fmt.Errorf("page %s: %w", p.Name, err)
	}
	pagePath := filepath.Join(repoDir, "content", "wiki", filepath.FromSlash(p.Rel)+".md")
	if err := os.MkdirAll(filepath.Dir(pagePath), 0o755); err != nil {
		return err
	}
	prov := wiki.Provenance{Page: p.Name, Sources: sourceIDs(p), CompiledFrom: head, InputHash: p.InputHash()}
	text := string(stripLeadingFrontmatter(body))
	if p.LeftOut > 0 {
		// Right under the title, which ValidatePageBody guarantees comes first.
		title, rest, _ := strings.Cut(strings.TrimLeft(text, " \t\r\n"), "\n")
		text = title + "\n\n" + doclang.WikiLeftOut(store.DocsLanguage(repoDir), p.LeftOut) + "\n" + rest
	}
	stamped := wiki.RenderProvenance(prov) + "\n" + text
	return os.WriteFile(pagePath, []byte(stamped), 0o644)
}

// sourceIDs lists a page's source entity IDs in order.
func sourceIDs(p compile.Page) []string {
	ids := make([]string, 0, len(p.Sources))
	for _, s := range p.Sources {
		ids = append(ids, s.ID)
	}
	return ids
}

// stripLeadingFrontmatter removes a leading "---" block the agent may have
// added, so cerne's stamped provenance is the only frontmatter.
func stripLeadingFrontmatter(data []byte) []byte {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !bytes.HasPrefix(bytes.TrimLeft(data, " \t\n"), []byte("---")) {
		return data
	}
	lines := strings.SplitN(string(data), "\n", -1)
	// find the first "---" then the closing "---"
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == "---" {
			start = i
			break
		}
	}
	if start == -1 {
		return data
	}
	for i := start + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return []byte(strings.TrimLeft(strings.Join(lines[i+1:], "\n"), "\n"))
		}
	}
	return data
}
