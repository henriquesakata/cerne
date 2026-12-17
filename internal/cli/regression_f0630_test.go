package cli

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

var updateRegression = flag.Bool("update-regression", false, "rewrite internal/cli/testdata/f0630")

// regressionTree lists "relative-path sha256" per file, sorted. Paths in
// pathOnly carry the backend or a commit hash, so only the path is listed.
func regressionTree(t *testing.T, root string, skip func(rel string, d fs.DirEntry) bool, pathOnly map[string]bool) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if skip(rel, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if pathOnly[rel] {
			lines = append(lines, rel)
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		lines = append(lines, fmt.Sprintf("%s %x", rel, sha256.Sum256(b)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n") + "\n"
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "f0630", name)
	if *updateRegression {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Errorf("%s differs from today's delivery:\n--- want\n%s\n--- got\n%s", name, want, got)
	}
}

// F-0630 crit. 10: skill install in a project with .claude/skills and the
// other agents keeps today's output and files, byte for byte.
func TestSkillInstallKeepsTodaysDelivery(t *testing.T) {
	dir := t.TempDir()
	if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/tmp/b"}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{".claude/skills", ".cursor", ".codex", ".gemini", ".factory"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out, err := execCerne(t, "skill", "install", "--dir", dir)
	if err != nil {
		t.Fatalf("skill install: %v\n%s", err, out)
	}
	out = strings.ReplaceAll(out, dir, "<proj>")
	checkGolden(t, "skill_install.out.golden", out)
	tree := regressionTree(t, dir, func(rel string, d fs.DirEntry) bool { return rel == ".cernerc" }, nil)
	checkGolden(t, "skill_install.tree.golden", tree)
}

// F-0630 crit. 10: init in an empty directory keeps today's output and files,
// bar the line about the default agent set.
func TestInitEmptyDirKeepsTodaysOutput(t *testing.T) {
	gitignoreEnv(t)
	dataRoot, cacheRoot := localBackendEnv(t)
	dir := gitRepoDir(t)
	out, err := execInit(t, "--name", "cx", "--dir", dir)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	out = strings.ReplaceAll(out, filepath.Join(dataRoot, "backends", "cx.git"), "<backend>")
	out = strings.ReplaceAll(out, cacheRoot, "<cache>")
	out = strings.ReplaceAll(out, dir, "<proj>")
	checkGolden(t, "init_empty.out.golden", out)
	tree := regressionTree(t, dir,
		func(rel string, d fs.DirEntry) bool { return rel == ".git" },
		map[string]bool{".cernerc": true, "docs.lock": true})
	checkGolden(t, "init_empty.tree.golden", tree)
}
