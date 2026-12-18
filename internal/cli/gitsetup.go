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

// inspectGitSetup reads the project's git integration. It stats projDir/.git
// first and starts no git process without one (outside git, or a project in a
// repository's subfolder: out of scope, F-0644). Then it reads .gitattributes
// as a file, skips check-ignore when .gitignore holds the .docs/ line itself,
// and asks git only for the tracked files and the driver key (N-0165).
func inspectGitSetup(projDir string) gitSetup {
	var s gitSetup
	if _, err := os.Stat(filepath.Join(projDir, ".git")); err != nil {
		return s
	}
	s.Root = true
	// Fail-open defaults: present until the reading says otherwise.
	s.DocsIgnored, s.Attr, s.Driver = true, true, true
	if !gitignoreHasDocs(projDir) {
		if _, code, ok := gitSetupGit(projDir, "check-ignore", "--no-index", "-q", ".docs/"); ok && code == 1 {
			s.DocsIgnored = false
		}
	}
	s.DocsTracked = docsTracked(projDir)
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

// gitignoreHasDocs reports a plain ".docs/" or ".docs" line in projDir/.gitignore:
// proof enough that git ignores the folder, so no process is needed. A negation
// later in the file is the rare case this skips (ponytail: a negated .docs is
// then read as ignored; the init-time check-ignore still sees it).
func gitignoreHasDocs(projDir string) bool {
	data, err := os.ReadFile(filepath.Join(projDir, ".gitignore"))
	if err != nil {
		return false
	}
	has := false
	for _, l := range strings.Split(string(data), "\n") {
		switch strings.TrimSpace(l) {
		case ".docs/", ".docs", "/.docs/", "/.docs":
			has = true
		case "!.docs/", "!.docs", "!/.docs/", "!/.docs":
			return false
		}
	}
	return has
}

// docsTracked reports whether git tracks any file under projDir/.docs. With no
// .git in projDir it starts no process; a failing git counts as not tracked.
func docsTracked(projDir string) bool {
	if _, err := os.Stat(filepath.Join(projDir, ".git")); err != nil {
		return false
	}
	out, _, ok := gitSetupGit(projDir, "ls-files", "--", ".docs")
	return ok && out != ""
}

// insideWorkTree asks git whether dir is in a work tree: init uses it for its
// closing line, once, so the process cost does not matter there.
func insideWorkTree(dir string) bool {
	out, _, ok := gitSetupGit(dir, "rev-parse", "--is-inside-work-tree")
	return ok && out == "true"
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
