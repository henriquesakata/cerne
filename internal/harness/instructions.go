package harness

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/lint"
)

// instrGitBudget bounds each git call of the instruction-file reading; a var
// so tests with a slow git can shorten it. A timeout answers like a failure.
var instrGitBudget = 2 * time.Second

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

func instrGit(projDir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), instrGitBudget)
	defer cancel()
	return exec.CommandContext(ctx, "git", append([]string{"-C", projDir}, args...)...).Output()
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
		if inGit && (!strings.Contains(rel, "/") || rel == ".github/copilot-instructions.md") {
			instrHistory(projDir, &f)
		}
		out = append(out, f)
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

// ProjectPathExists answers whether a project-relative path is present: on
// disk, or absent but ignored by git (a generated file such as .docs/CONTEXT.md
// is valid, the lint cannot know whether it would be generated). A git failure
// leaves only the disk.
func ProjectPathExists(projDir string) func(rel string) bool {
	return func(rel string) bool {
		if _, err := os.Lstat(filepath.Join(projDir, filepath.FromSlash(rel))); err == nil {
			return true
		}
		_, err := instrGit(projDir, "check-ignore", "-q", "--", rel)
		return err == nil
	}
}
