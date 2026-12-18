package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// gitSetup is the state of the project's git integration (F-0644). Read-only and
// fail-open (N-0021): a piece that cannot be read counts as present.
type gitSetup struct {
	Root        bool // projDir holds .git (a directory, or a linked worktree's file)
	WorkTree    bool // git says projDir is inside a work tree
	DocsIgnored bool // git check-ignore --no-index -q .docs/ succeeds (a tracked file does not hide the pattern)
	Attr        bool // projDir/.gitattributes has the lockMergeAttr line
	Driver      bool // git config --get merge.cerne-lock.driver answers
	DocsTracked bool // git ls-files -- .docs lists at least one file
}

// gitSetupGit runs git in dir; ok is false when git could not answer at all.
func gitSetupGit(dir string, args ...string) (out string, exit int, ok bool) {
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "LC_ALL=C")
	b, err := c.Output()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return strings.TrimSpace(string(b)), 0, true
	case errors.As(err, &ee):
		return "", ee.ExitCode(), true
	}
	return "", 0, false
}

// inspectGitSetup stats up from projDir for a .git first and starts no git
// process when none exists: outside git nothing is missing.
func inspectGitSetup(projDir string) gitSetup {
	var s gitSetup
	if _, err := os.Stat(filepath.Join(projDir, ".git")); err == nil {
		s.Root = true
	}
	inTree := s.Root
	for d := projDir; !inTree; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			inTree = true
		}
		up := filepath.Dir(d)
		if up == d {
			break
		}
		d = up
	}
	if !inTree {
		return s
	}
	// Fail-open defaults: present until git says otherwise.
	s.DocsIgnored, s.Attr, s.Driver = true, true, true
	if out, _, ok := gitSetupGit(projDir, "rev-parse", "--is-inside-work-tree"); ok {
		s.WorkTree = out == "true"
	}
	if !s.WorkTree {
		return s
	}
	if _, code, ok := gitSetupGit(projDir, "check-ignore", "--no-index", "-q", ".docs/"); ok && code == 1 {
		s.DocsIgnored = false
	}
	if out, _, ok := gitSetupGit(projDir, "ls-files", "--", ".docs"); ok && out != "" {
		s.DocsTracked = true
	}
	if !s.Root {
		return s
	}
	if data, err := os.ReadFile(filepath.Join(projDir, ".gitattributes")); err == nil {
		s.Attr = hasLockMergeAttr(data)
	} else if errors.Is(err, os.ErrNotExist) {
		s.Attr = false
	}
	if _, code, ok := gitSetupGit(projDir, "config", "--get", "merge.cerne-lock.driver"); ok && code == 1 {
		s.Driver = false
	}
	return s
}

// missing names the absent pieces in a fixed order. Empty when !Root: the
// attributes file and the driver live at the project root only (a project in a
// repository's subfolder is out of scope, F-0644).
func (s gitSetup) missing() []string {
	if !s.Root {
		return nil
	}
	var m []string
	if !s.DocsIgnored {
		m = append(m, ".docs/ in .gitignore")
	}
	if !s.Attr {
		m = append(m, lockMergeAttr+" in .gitattributes")
	}
	if !s.Driver {
		m = append(m, "the cerne-lock merge driver")
	}
	return m
}

// installGitSetup runs the init's own rules (ensureDocsIgnored,
// ensureLockMergeDriver) and returns the versioned files it changed.
func installGitSetup(projDir string) (wrote []string, err error) {
	attr, derr := ensureLockMergeDriver(projDir)
	if attr {
		wrote = append(wrote, ".gitattributes")
	}
	ign, ierr := ensureDocsIgnored(projDir)
	if ign {
		wrote = append(wrote, ".gitignore")
	}
	return wrote, errors.Join(derr, ierr)
}

// docsTrackedLine is what pull and next say when git tracks .docs/; the index
// is the user's, so cerne gives the command and never runs it.
const docsTrackedLine = "git tracks .docs/, the generated projection: run 'git rm -r --cached .docs/' and commit."
