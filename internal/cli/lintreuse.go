package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// openLintReuse is a variable so a test can compare with the reuse off.
var openLintReuse = app.OpenLintReuse

// rememberReads keeps each entity list from its first read until release, only
// in a command that runs and ends: cerne mcp answers many calls in one process,
// with guide and project tools on separate gates.
func rememberReads(cmd *cobra.Command) (release func()) {
	if _, served := cmd.Context().Value(mcpChannel{}).(bool); served {
		return func() {}
	}
	return store.Remember()
}

// saveReuse writes what the run used, unless cmd runs under a --read-only MCP
// server, which reads what is stored and writes nothing (F-0530 crit. 8).
func saveReuse(cmd *cobra.Command, cfg project.Config, reuse *lint.Reuse) {
	if readOnly, _ := cmd.Context().Value(mcpChannel{}).(bool); !readOnly {
		app.SaveLintReuse(cfg, reuse)
	}
}

// lintReusing is one project lint that takes what did not change from the last
// one (F-0777).
func lintReusing(cmd *cobra.Command, repoDir, projDir string, cfg project.Config) ([]lint.Finding, error) {
	reuse := openLintReuse(cfg)
	findings, err := projectLint(repoDir, projDir, cfg, reuse.Pass())
	if err == nil {
		saveReuse(cmd, cfg, reuse)
	}
	return findings, err
}

// scanTests is the project's test marks for one command, reading again only
// the test files that changed (F-0777).
func scanTests(cmd *cobra.Command) func(string, project.Config) lint.TestIndex {
	return func(projDir string, cfg project.Config) lint.TestIndex {
		reuse := openLintReuse(cfg)
		if reuse == nil {
			return app.ScanProjectTests(projDir, cfg)
		}
		idx := reuse.ScanTestMarks(projDir, cfg.TestRoots, cfg.TestPatterns)
		saveReuse(cmd, cfg, reuse)
		return idx
	}
}

// lintPasses are the passes of one 'cerne lint' over one reuse: the tree being
// linted and, on a staged lint of the edits, the base it is compared with.
type lintPasses struct {
	cmd            *cobra.Command
	dir, baseDir   string
	cfg            project.Config
	editOnly       bool
	reuse          *lint.Reuse
	linted, before *lint.Pass
	beforeCh       chan basePass
	passed         bool // every pass succeeded: what they used can be saved
}

// startLintPasses starts the base pass, when there is one. It is independent of
// the tree pass, so it runs alongside it (F-0404); base waits for it where the
// sequential code used to run it, so errors keep their order. A cache of the
// base by HEAD is out: time-based rules would age inside it — the reuse is per
// document, and they are judged on every call.
func startLintPasses(cmd *cobra.Command, dir string, cfg project.Config, baseDir string, editOnly bool) *lintPasses {
	p := &lintPasses{cmd: cmd, dir: dir, baseDir: baseDir, cfg: cfg, editOnly: editOnly, reuse: openLintReuse(cfg)}
	p.linted, p.before = p.reuse.Pass(), p.reuse.Pass()
	if editOnly && concurrentPasses {
		p.beforeCh = make(chan basePass, 1)
		go func() { p.beforeCh <- lintBase(baseDir, dir, cfg, p.before) }()
	}
	return p
}

// tree lints repoDir; alone, it is the whole run.
func (p *lintPasses) tree(repoDir string) ([]lint.Finding, error) {
	findings, err := projectLint(repoDir, p.dir, p.cfg, p.linted)
	if err == nil && !p.editOnly {
		p.passed = true
		p.report("", p.linted)
	}
	return findings, err
}

// base is the base pass of a staged lint, after tree.
func (p *lintPasses) base() basePass {
	var bp basePass
	if p.beforeCh != nil {
		bp = <-p.beforeCh
	} else {
		bp = lintBase(p.baseDir, p.dir, p.cfg, p.before)
	}
	if bp.err == nil {
		p.passed = true
		p.report(" (backend copy)", p.before)
		p.report(" (with your edits)", p.linted)
	}
	return bp
}

// save writes what the run used, after the rules beside the passes.
func (p *lintPasses) save() {
	if p.passed {
		app.SaveLintReuse(p.cfg, p.reuse)
	}
}

// criterionTests is the criterion-test rule over the marks of the project's
// test files, both reused while nothing of theirs changed (F-0777).
func (p *lintPasses) criterionTests(repoDir, projDir string, features []store.Feature) ([]lint.Finding, error) {
	var idx lint.TestIndex
	if p.reuse == nil {
		idx = app.ScanProjectTests(projDir, p.cfg)
	} else {
		idx = p.reuse.ScanTestMarks(projDir, p.cfg.TestRoots, p.cfg.TestPatterns)
	}
	marks := sha256.Sum256(fmt.Appendf(nil, "%v", idx))
	return p.linted.Findings("criterion-tests", hex.EncodeToString(marks[:]), func() ([]lint.Finding, error) {
		events, err := store.ReadEvents(repoDir)
		if err != nil {
			return nil, err
		}
		return lint.CriterionTestFindings(repoDir, features, events, idx), nil
	})
}

// specLiterals is spec-cli-literal-pt, kept with the files the pass lints.
func specLiterals(pass *lint.Pass, repoDir string) ([]lint.Finding, error) {
	return pass.Findings("spec-cli-literal-pt", "", func() ([]lint.Finding, error) {
		return lint.SpecCLILiteralFindings(repoDir)
	})
}

// report is the --verbose line of one pass.
func (p *lintPasses) report(label string, pass *lint.Pass) {
	if on, _ := p.cmd.Flags().GetBool("verbose"); !on || pass == nil {
		return
	}
	checked, reused := pass.Counts()
	fmt.Fprintf(p.cmd.ErrOrStderr(), "cerne: lint reuse%s: %d document(s) checked again, %d from the stored results\n", label, checked, reused)
}

// dryRunLint is the lint of the tree with the local edits, for push --dry-run.
// An equal backend and equal edits have their textual result stored, and then
// the tree is not even built (F-0777). Whatever is computed, is computed on the
// tree.
func dryRunLint(ctx projCtx) ([]lint.Finding, error) {
	defer store.Remember()()
	reuse := openLintReuse(ctx.cfg)
	if reuse == nil {
		reuse = lint.LoadReuse(nil, "") // the pass still has to carry the tree
	}
	pass := reuse.Pass()
	named, edited, err := stagedState(ctx)
	if err != nil {
		return nil, err
	}
	asked := false
	pass.State(func() string {
		if !asked { // the first answer is the one just computed
			asked = true
			return named
		}
		state, _, _ := stagedState(ctx) // unreadable now: no state, nothing kept
		return state
	})
	cleanup := func() {}
	defer func() { cleanup() }()
	pass.Tree(func() (string, error) {
		root, _, done, err := stagedLintRoot(ctx.repoDir, ctx.projDir, false)
		if err == nil {
			cleanup = done
		}
		return root, err
	}, stagedHolds(ctx.repoDir, edited), stagedRead(ctx.repoDir, edited))
	findings, err := projectLint(ctx.repoDir, ctx.projDir, ctx.cfg, pass)
	if err == nil {
		app.SaveLintReuse(ctx.cfg, reuse)
	}
	return findings, err
}

// stagedState names what the staged tree would hold: the backend's state and
// every local edit over it, whose bytes it returns by backend path; "" when the
// backend's state is unknown.
func stagedState(ctx projCtx) (string, map[string][]byte, error) {
	backend := app.BackendState(ctx.repoDir)
	manifest, err := project.LoadManifest(ctx.projDir)
	if err != nil {
		return "", nil, err
	}
	docs, err := collectChangedDocs(ctx.repoDir, filepath.Join(ctx.projDir, ".docs"), manifest, io.Discard)
	if err != nil {
		return "", nil, err
	}
	h := sha256.New()
	fmt.Fprintf(h, "staged %s\n", backend)
	edited := map[string][]byte{}
	for _, d := range docs {
		if d.refused == nil {
			edited[d.backendRel] = d.body
			fmt.Fprintf(h, "%q %x\n", d.backendRel, sha256.Sum256(d.body))
		}
	}
	if backend == "" {
		return "", edited, nil
	}
	return hex.EncodeToString(h.Sum(nil)), edited, nil
}

// stagedHolds answers whether the staged tree of edited would hold rel, without
// building it: an edit, or what stagedLintRoot copies from the clone.
func stagedHolds(repoDir string, edited map[string][]byte) func(rel string) bool {
	return func(rel string) bool {
		if slices.ContainsFunc(slices.Collect(maps.Keys(edited)), func(e string) bool { return e == rel || strings.HasPrefix(e, rel+"/") }) {
			return true
		}
		top, _, _ := strings.Cut(rel, "/")
		if rel != "." && filepath.IsLocal(rel) && top != "project.json" && !slices.Contains(stagedSubtrees, top) {
			return false
		}
		_, err := os.Stat(filepath.Join(repoDir, filepath.FromSlash(rel)))
		return err == nil
	}
}

// stagedRead is the bytes the staged tree of edited would hold at rel.
func stagedRead(repoDir string, edited map[string][]byte) func(rel string) ([]byte, error) {
	return func(rel string) ([]byte, error) {
		if body, ok := edited[rel]; ok {
			return body, nil
		}
		return os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(rel)))
	}
}
