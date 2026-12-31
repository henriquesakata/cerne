package cli

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/oslock"
	"github.com/henriquesakata/cerne/internal/project"
)

// holdKeptTree takes the kept copy as another running check would, so a check
// made until release builds its tree as if there were none.
func holdKeptTree(t *testing.T, repoDir string) (release func()) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(filepath.Dir(repoDir), "lintbase.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := oslock.TryLock(f); err != nil {
		t.Fatal(err)
	}
	return func() { _ = f.Close() }
}

// keptForms are the outputs that read the tree with the local edits.
var keptForms = [][]string{
	{"lint", "--staged"},
	{"lint", "--staged", "--all"},
	{"lint", "--staged", "--json"},
	{"push", "--dry-run"},
}

// sameAsFresh fails when a form prints something else with the kept copy than
// with a tree built for the call. The reuse is off: it would answer a whole run
// without reading the tree.
func sameAsFresh(t *testing.T, projDir, repoDir, when string) {
	t.Helper()
	on := openLintReuse
	openLintReuse = func(project.Config) *lint.Reuse { return nil }
	defer func() { openLintReuse = on }()
	for _, args := range keptForms {
		release := holdKeptTree(t, repoDir)
		want := run(t, projDir, args...)
		release()
		if got := run(t, projDir, args...); got != want {
			t.Errorf("%s, %s:\n%s\nwant:\n%s", when, strings.Join(args, " "), got, want)
		}
	}
}

func keptPath(repoDir string, elem ...string) string {
	return filepath.Join(append([]string{filepath.Dir(repoDir), "lintbase"}, elem...)...)
}

func statOf(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// F-0805 crit. 17: the copy is kept between calls, is a real copy, and only
// what changed is replaced in it.
func TestKeptTreeReplacesOnlyWhatChanged(t *testing.T) {
	projDir, repoDir := reusedProject(t, 20, 1)
	editSpec(t, projDir)
	run(t, projDir, "lint", "--staged")
	same, changed := "content/features/F-0001/spec.md", "content/features/F-0002/spec.md"
	before := statOf(t, keptPath(repoDir, same))
	if os.SameFile(before, statOf(t, filepath.Join(repoDir, same))) {
		t.Fatal("the kept copy must be a copy, not a link to the clone")
	}
	old := statOf(t, keptPath(repoDir, changed))
	writeBackendDoc(t, repoDir, changed, "---\ncerne_id: F-0002\n---\n\nnovo\n")
	commitBackend(t, repoDir)
	run(t, projDir, "lint", "--staged")
	if !os.SameFile(before, statOf(t, keptPath(repoDir, same))) {
		t.Error("an unchanged file was written again")
	}
	if os.SameFile(old, statOf(t, keptPath(repoDir, changed))) {
		t.Error("a changed file was not replaced")
	}
}

// F-0805 crit. 17: the findings are those of a tree built for the call, byte
// for byte, after the base moves forward, back and sideways.
func TestKeptTreeFollowsTheBase(t *testing.T) {
	projDir, repoDir := reusedProject(t, 60, 1)
	editSpec(t, projDir)
	sameAsFresh(t, projDir, repoDir, "first")

	start := strings.TrimSpace(gitHead(t, repoDir))
	writeBackendDoc(t, repoDir, "content/features/F-0007/result.md", "---\ncerne_id: F-0007\n---\n\n## Aceitação\n\nsem prova.\n")
	writeBackendDoc(t, repoDir, "content/features/F-0008/extra.md", "[z](./nada.md)\n")
	if err := os.Remove(filepath.Join(repoDir, "content", "features", "F-0009", "plan.md")); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	sameAsFresh(t, projDir, repoDir, "forward")

	gitRun(t, repoDir, "reset", "-q", "--hard", start)
	sameAsFresh(t, projDir, repoDir, "back")

	writeBackendDoc(t, repoDir, "content/features/F-0010/result.md", "---\ncerne_id: F-0010\n---\n\n## Aceitação\n\noutra.\n")
	gitRun(t, repoDir, "add", "-A")
	gitRun(t, repoDir, "-c", "user.name=t", "-c", "user.email=t@localhost", "commit", "-qm", "another history")
	sameAsFresh(t, projDir, repoDir, "sideways")

	// an edit the clone holds without a commit, and a file git does not know
	mustWrite(t, filepath.Join(repoDir, "content", "features", "F-0011", "spec.md"), "[q](./nada.md)\n")
	mustWrite(t, filepath.Join(repoDir, "content", "features", "F-0011", "solto.md"), "[q](./nada.md)\n")
	sameAsFresh(t, projDir, repoDir, "dirty")
}

// F-0805 crit. 17: a check that died in the middle, after laying its edit or
// half way through a file, changes nothing for the next one.
func TestKeptTreeAfterACheckThatDied(t *testing.T) {
	projDir, repoDir := reusedProject(t, 60, 1)
	editSpec(t, projDir)
	run(t, projDir, "lint", "--staged")

	// a check of another worktree laid its edits and was killed: the cleanup
	// never ran
	other := reusedEdit(t, projDir)
	root, _, release, err := stagedLintRoot(repoDir, projDir, false)
	if err != nil {
		t.Fatal(err)
	}
	release() // the system drops the lock of a dead process
	if root != keptPath(repoDir) {
		t.Fatalf("the check did not use the kept copy: %s", root)
	}
	mustWrite(t, filepath.Join(root, "content", "features", "F-0001", "spec.md"), "[z](./nada.md)\n")
	mustMkdir(t, filepath.Join(root, "content", "features", "F-9999"))
	mustWrite(t, filepath.Join(root, "content", "features", "F-9999", "spec.md"), "[z](./nada.md)\n")
	mustWrite(t, filepath.Join(root, "content", "features", "F-0002", "spec.md"), "")
	mustWrite(t, filepath.Join(root, "project.json"), "{")
	mustWrite(t, filepath.Join(root, "solto"), "x")
	if err := os.RemoveAll(filepath.Join(root, "content", "features", "F-0003")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "content", "features", "F-0004", "spec.md")); err != nil {
		t.Fatal(err)
	}
	mustMkdir(t, filepath.Join(root, "content", "features", "F-0004", "spec.md"))
	other()
	sameAsFresh(t, projDir, repoDir, "after the dead check")
	for _, gone := range []string{"solto", "content/features/F-9999"} {
		if _, err := os.Stat(keptPath(repoDir, gone)); !os.IsNotExist(err) {
			t.Errorf("%s stayed in the kept copy: %v", gone, err)
		}
	}
}

// reusedEdit changes the local edit set; the returned function restores it.
func reusedEdit(t *testing.T, projDir string) (restore func()) {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", "F-0904-*", "spec.md"))
	if err != nil || len(found) != 1 {
		t.Fatalf("spec of F-0904: %v %v", found, err)
	}
	b, err := os.ReadFile(found[0])
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, found[0], string(b)+"\n[w](./outro.md)\n")
	return func() { mustWrite(t, found[0], string(b)) }
}

// F-0805 crit. 17: while another check holds the copy, a second one does not
// wait and finds the same; two at once find the same too.
func TestKeptTreeTwoChecksAtOnce(t *testing.T) {
	projDir, repoDir := reusedProject(t, 60, 1)
	editSpec(t, projDir)
	want := run(t, projDir, "lint", "--staged", "--all")

	release := holdKeptTree(t, repoDir)
	root, _, cleanup, err := stagedLintRoot(repoDir, projDir, false)
	if err != nil {
		t.Fatal(err)
	}
	if root == keptPath(repoDir) {
		t.Error("a second check used the copy another one holds")
	}
	if got := run(t, projDir, "lint", "--staged", "--all"); got != want {
		t.Errorf("with the copy taken:\n%s\nwant:\n%s", got, want)
	}
	cleanup()
	release()

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if got := run(t, projDir, "lint", "--staged", "--all"); got != want {
				t.Errorf("at once:\n%s\nwant:\n%s", got, want)
			}
		})
	}
	wg.Wait()
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

// F-0805 crit. 17: a tree of links a killed check of an older cerne left is
// still swept, also by a check that uses the kept copy.
func TestKeptTreeSweepsStaleLinkedTrees(t *testing.T) {
	projDir, repoDir := reusedProject(t, 5, 1)
	editSpec(t, projDir)
	left := filepath.Join(filepath.Dir(repoDir), "stagedlint-left")
	mustMkdir(t, left)
	old := time.Now().Add(-2 * staleTreeAge)
	if err := os.Chtimes(left, old, old); err != nil {
		t.Fatal(err)
	}
	run(t, projDir, "lint", "--staged")
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Errorf("the stale tree stayed: %v", err)
	}
}
