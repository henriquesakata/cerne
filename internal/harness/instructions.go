package harness

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// instrGitBudget bounds each git call of the instruction-file reading; a var
// so tests with a slow git can shorten it. A timeout answers like a failure.
var instrGitBudget = 2 * time.Second

// instrFallbackBudget is the overall time of the per-path check-ignore fallback.
var instrFallbackBudget = 2 * time.Second

// instrSkipDirs hold files that are not the project's own instructions.
var instrSkipDirs = map[string]bool{"testdata": true, "fixtures": true, "vendor": true, "node_modules": true}

func instrName(rel string) bool {
	switch filepath.Base(rel) {
	case "AGENTS.md", "CLAUDE.md", "GEMINI.md":
		return true
	}
	return rel == ".github/copilot-instructions.md"
}

func instrSkipped(rel string) bool {
	for _, seg := range strings.Split(rel, "/") {
		if instrSkipDirs[seg] {
			return true
		}
	}
	return false
}

// instrGitRun runs git in projDir; a var so a test can count the calls.
var instrGitRun = func(projDir, stdin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), instrGitBudget)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", projDir}, gitback.CheckoutArgs(args...)...)...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	defer telemetry.Git()()
	return cmd.Output()
}

func instrGit(projDir string, args ...string) ([]byte, error) {
	return instrGitRun(projDir, "", args...)
}

// ProjectInstructionFiles reads the project's agent instruction files
// (F-0539): the versioned AGENTS.md, CLAUDE.md and GEMINI.md of any folder and
// .github/copilot-instructions.md, outside testdata, fixtures, vendor and
// node_modules. Root files carry their git history. Outside git the same
// names are found on disk, without history. It never fails the caller on a git
// problem: it falls back to the disk walk.
func ProjectInstructionFiles(projDir string) ([]lint.InstructionFile, error) {
	var rels []string
	inGit := false
	if out, err := instrGit(projDir, "ls-files", "-z", "--", ":(glob)**/AGENTS.md", ":(glob)**/CLAUDE.md", ":(glob)**/GEMINI.md", ".github/copilot-instructions.md"); err == nil {
		inGit = true
		for _, r := range strings.Split(string(out), "\x00") {
			if r != "" && instrName(r) && !instrSkipped(r) {
				rels = append(rels, r)
			}
		}
	} else {
		_ = filepath.WalkDir(projDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(projDir, p)
			rel = filepath.ToSlash(rel)
			if d.IsDir() && (d.Name() == ".git" || instrSkipDirs[d.Name()]) {
				return filepath.SkipDir
			}
			if !d.IsDir() && instrName(rel) {
				rels = append(rels, rel)
			}
			return nil
		})
	}

	var out []lint.InstructionFile
	for _, rel := range rels {
		full := filepath.Join(projDir, filepath.FromSlash(rel))
		li, err := os.Lstat(full)
		if err != nil {
			continue // listed by git but deleted from disk
		}
		f := lint.InstructionFile{Path: rel}
		if li.Mode()&os.ModeSymlink != 0 {
			f.Symlink = true
		} else {
			if li.Size() > maxHookFile {
				continue
			}
			b, err := os.ReadFile(full)
			if err != nil || bytes.ContainsRune(b, 0) {
				continue
			}
			f.Text = string(b)
		}
		out = append(out, f)
	}
	// The history only feeds the lagging rule, which needs two root files with
	// content of their own: with fewer, no git history call runs (latency).
	if inGit {
		var roots []int
		for i, f := range out {
			if (!strings.Contains(f.Path, "/") || f.Path == ".github/copilot-instructions.md") && f.HasOwnContent() {
				roots = append(roots, i)
			}
		}
		if len(roots) >= 2 {
			for _, i := range roots {
				instrHistory(projDir, &out[i])
			}
		}
	}
	return out, nil
}

// instrHistory fills the last edit and the commits since it; any git failure
// leaves HasHistory false.
func instrHistory(projDir string, f *lint.InstructionFile) {
	out, err := instrGit(projDir, "log", "-1", "--format=%H%x00%ct", "--", f.Path)
	sha, ts, ok := strings.Cut(strings.TrimSpace(string(out)), "\x00")
	if err != nil || !ok {
		return
	}
	secs, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return
	}
	cnt, err := instrGit(projDir, "rev-list", "--count", sha+"..HEAD")
	if err != nil {
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(cnt)))
	if err != nil {
		return
	}
	f.LastEdit, f.CommitsSince, f.HasHistory = time.Unix(secs, 0), n, true
}

// ProjectPathOnDisk answers whether a project-relative path exists on disk.
func ProjectPathOnDisk(projDir string) func(rel string) bool {
	return func(rel string) bool {
		_, err := os.Lstat(filepath.Join(projDir, filepath.FromSlash(rel)))
		return err == nil
	}
}

// ProjectPathsIgnored answers, in one git call, which of the project-relative
// paths git ignores (a generated file such as .docs/CONTEXT.md is valid: the
// lint cannot know whether it would be generated). A git failure answers none.
func ProjectPathsIgnored(projDir string) func(rels []string) map[string]bool {
	return func(rels []string) map[string]bool {
		ign := map[string]bool{}
		var paths []string
		for _, r := range rels {
			if r != ".." && !strings.HasPrefix(r, "../") { // outside the repo: git aborts
				paths = append(paths, r)
			}
		}
		if len(paths) == 0 {
			return ign
		}
		out, err := instrGitRun(projDir, strings.Join(paths, "\x00")+"\x00", "check-ignore", "--stdin", "-z")
		var ee *exec.ExitError
		if err == nil || errors.As(err, &ee) && ee.ExitCode() == 1 { // 1: none ignored
			for _, p := range strings.Split(string(out), "\x00") {
				if p != "" {
					ign[p] = true
				}
			}
			return ign
		}
		// The batch aborted (exit 128 on a path git cannot check, such as one
		// under a symlinked folder), cutting the answer: ask path by path, and a
		// path that fails on its own counts as ignored (fail-open).
		if _, err := instrGit(projDir, "rev-parse", "--git-dir"); err != nil {
			return ign // not a repository (or no git): nothing is ignored
		}
		deadline := time.Now().Add(instrFallbackBudget)
		for _, p := range paths {
			if !time.Now().Before(deadline) {
				ign[p] = true // budget spent: fail-open
				continue
			}
			_, err := instrGit(projDir, "check-ignore", "-q", "--", p)
			if !errors.As(err, &ee) || ee.ExitCode() != 1 {
				ign[p] = true
			}
		}
		return ign
	}
}
