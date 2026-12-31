package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// gitSetup is the state of the project's git integration (F-0644). Read-only and
// fail-open (N-0021): a piece that cannot be read counts as present.
type gitSetup struct {
	Root        bool   // projDir lives in a git work tree (B-0125: .git may be in a parent folder)
	attr        string // the .gitattributes line for this project's docs.lock
	DocsIgnored bool   // git check-ignore --no-index -q .docs/ succeeds (a tracked file does not hide the pattern)
	Attr        bool   // the repository top's .gitattributes has the project's line
	Driver      bool   // git config --get merge.cerne-lock.driver answers
	DocsTracked bool   // git ls-files -- .docs lists at least one file
}

// gitSetupGit runs git in dir; ok is false when git could not answer at all.
func gitSetupGit(dir string, args ...string) (out string, exit int, ok bool) {
	defer telemetry.Git()()
	c := exec.Command("git", gitback.CheckoutArgs(args...)...)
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

// attrTarget names where the docs.lock merge line goes: the repository top's
// .gitattributes, with the docs.lock path relative to it, forward slashes on
// every OS (B-0125). Outside a repository, or when git cannot say, it is the
// project folder's own file with the bare line (what a root project gets).
func attrTarget(projDir string) (top, line string) {
	if _, err := os.Stat(filepath.Join(projDir, ".git")); err == nil {
		return projDir, lockMergeAttr // the repository root itself: no process needed
	}
	out, _, ok := gitSetupGit(projDir, "rev-parse", "--show-toplevel")
	if !ok || out == "" {
		return projDir, lockMergeAttr
	}
	real, err := filepath.EvalSymlinks(projDir)
	if err != nil {
		return projDir, lockMergeAttr
	}
	rel, err := filepath.Rel(out, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return projDir, lockMergeAttr // git and the folder disagree: the project's own file
	}
	if rel == "." {
		return out, lockMergeAttr
	}
	return out, filepath.ToSlash(rel) + "/" + lockMergeAttr
}

// inspectGitSetup reads the project's git integration. It starts no git
// process outside a repository: with no .git in projDir it climbs the folders
// for one (B-0125, a project in a repository's subfolder). Then it reads
// .gitattributes at the repository top as a file, skips check-ignore when
// .gitignore holds the .docs/ line itself, and asks git only for the tracked
// files and the driver key (N-0165).
func inspectGitSetup(projDir string) gitSetup {
	var s gitSetup
	if !hasGitAbove(projDir) {
		return s
	}
	top, line := attrTarget(projDir)
	s.attr = line
	s.Root = true
	// Fail-open defaults: present until the reading says otherwise.
	s.DocsIgnored, s.Attr, s.Driver = true, true, true
	if !gitignoreHasDocs(projDir) {
		if _, code, ok := gitSetupGit(projDir, "check-ignore", "--no-index", "-q", ".docs/"); ok && code == 1 {
			s.DocsIgnored = false
		}
	}
	s.DocsTracked = docsTracked(projDir)
	if data, err := os.ReadFile(filepath.Join(top, ".gitattributes")); err == nil {
		s.Attr = hasLockMergeAttr(data, line)
	} else if errors.Is(err, os.ErrNotExist) {
		s.Attr = false
	}
	if _, code, ok := gitSetupGit(projDir, "config", "--get", "merge.cerne-lock.driver"); ok && code == 1 {
		s.Driver = false
	}
	return s
}

// hasGitAbove reports a .git in dir or any folder above it, without a process.
func hasGitAbove(dir string) bool {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		if filepath.Dir(d) == d {
			return false
		}
	}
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
	if !hasGitAbove(projDir) {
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

// missing names the absent pieces in a fixed order. Empty when !Root.
func (s gitSetup) missing() []string {
	if !s.Root {
		return nil
	}
	var m []string
	if !s.DocsIgnored {
		m = append(m, ".docs/ in .gitignore")
	}
	if !s.Attr {
		m = append(m, s.attr+" in .gitattributes")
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
