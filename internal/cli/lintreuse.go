package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
)

// openLintReuse is a variable so a test can compare with the reuse off.
var openLintReuse = app.OpenLintReuse

// lintReusing is one project lint that takes what did not change from the last
// one (F-0777).
func lintReusing(repoDir, projDir string, cfg project.Config) ([]lint.Finding, error) {
	reuse := openLintReuse(cfg)
	findings, err := projectLint(repoDir, projDir, cfg, reuse.Pass())
	if err == nil {
		app.SaveLintReuse(cfg, reuse)
	}
	return findings, err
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
		app.SaveLintReuse(p.cfg, p.reuse)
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
		app.SaveLintReuse(p.cfg, p.reuse)
		p.report(" (backend copy)", p.before)
		p.report(" (with your edits)", p.linted)
	}
	return bp
}

// report is the --verbose line of one pass.
func (p *lintPasses) report(label string, pass *lint.Pass) {
	if on, _ := p.cmd.Flags().GetBool("verbose"); !on || pass == nil {
		return
	}
	checked, reused := pass.Counts()
	fmt.Fprintf(p.cmd.ErrOrStderr(), "cerne: lint reuse%s: %d document(s) checked again, %d from the stored results\n", label, checked, reused)
}
