package app

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// marksProject is a checkout of project "p" with its own machine cache.
func marksProject(t *testing.T, projDir string) project.Config {
	t.Helper()
	riskWrite(t, projDir, ".cernerc", "project_id = \"p\"\nbackend = \"b\"\n")
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// unreadable makes the files fail to open, so only what is stored can answer.
func unreadable(t *testing.T, paths ...string) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions do not stop the read here")
	}
	for _, p := range paths {
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	}
}

// checkoutFiles are the stored marks files of the checkouts.
func checkoutFiles(t *testing.T) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "p", "marks", "*.marks"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func marked(idx lint.TestIndex) (out []string) {
	for _, m := range idx.Marks {
		out = append(out, m.File)
	}
	return out
}

// F-0822 crit. 3: a test file already read is not opened again by the gate of
// the complete, by the epic's counts or by the risk measure.
func TestTestMarksKeptBetweenCalls(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	repoDir, projDir, f := gateFixture(t, "package x\n// F-9001 crit. 1, 2\n")
	marksProject(t, projDir)
	// stays readable: a scan that finds no test file leaves the rule inert
	riskWrite(t, projDir, "b_test.go", "package x\n")
	riskGit(t, projDir, "init", "-q", "-b", "main")
	riskGit(t, projDir, "add", "-A")
	riskGit(t, projDir, "commit", "-q", "-m", "feat (F-9001)")
	if err := CheckCriterionTests(repoDir, projDir, f); err != nil {
		t.Fatal(err)
	}
	unreadable(t, filepath.Join(projDir, "a_test.go"))
	for range 2 { // the risk measure reads part of the tree: nothing is dropped
		if err := CheckCriterionTests(repoDir, projDir, f); err != nil {
			t.Fatalf("complete: %v", err)
		}
		if n := EpicOpenCriteria(repoDir, projDir, f, []store.Feature{f}); n != 0 {
			t.Fatalf("open criteria of the epic: %d", n)
		}
		if got := marked(readRiskEnv(projDir, "").idx); !slices.Equal(got, []string{"a_test.go"}) {
			t.Fatalf("risk measure: %v", got)
		}
	}
}

// F-0822 crit. 3: the risk measure keeps the marks of what it did not read.
func TestRiskMeasureDropsNoStoredMarks(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	projDir := t.TempDir()
	cfg := marksProject(t, projDir)
	riskWrite(t, projDir, "a_test.go", "// F-9001 crit. 1\n")
	riskGit(t, projDir, "init", "-q", "-b", "main")
	riskGit(t, projDir, "add", "-A")
	riskGit(t, projDir, "commit", "-q", "-m", "base")
	riskWrite(t, projDir, "untracked_test.go", "// F-9001 crit. 2\n")
	ScanProjectTests(projDir, cfg)
	readRiskEnv(projDir, "")
	unreadable(t, filepath.Join(projDir, "a_test.go"), filepath.Join(projDir, "untracked_test.go"))
	if got := marked(ScanProjectTests(projDir, cfg)); !slices.Equal(got, []string{"a_test.go", "untracked_test.go"}) {
		t.Fatalf("marks: %v", got)
	}
}

// F-0822 crit. 3: a changed, a new and a deleted test file answer on the very
// next call.
func TestTestMarksFollowTheFiles(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	repoDir, projDir, f := gateFixture(t, "package x\n// F-9001 crit. 1, 2\n")
	marksProject(t, projDir)
	check := func(ok bool, when string) {
		t.Helper()
		if err := CheckCriterionTests(repoDir, projDir, f); (err == nil) != ok {
			t.Fatalf("%s: %v", when, err)
		}
	}
	check(true, "both marked")
	riskWrite(t, projDir, "a_test.go", "package x\n// F-9001 crit. 1, 1\n") // same size
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(projDir, "a_test.go"), later, later); err != nil {
		t.Fatal(err)
	}
	check(false, "same size, later time")
	riskWrite(t, projDir, "a_test.go", "package x\n// F-9001 crit. 1\n")
	check(false, "changed")
	riskWrite(t, projDir, "b_test.go", "package x\n// F-9001 crit. 2\n")
	check(true, "new")
	if err := os.Remove(filepath.Join(projDir, "b_test.go")); err != nil {
		t.Fatal(err)
	}
	check(false, "deleted")
}

// F-0822 crit. 4: a command in one worktree leaves the other's marks alone, and
// those of a removed worktree leave with the next write.
func TestTestMarksPerCheckout(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	var dirs []string
	var cfg project.Config
	for _, name := range []string{"one", "two"} {
		dir := filepath.Join(t.TempDir(), name)
		riskWrite(t, dir, name+"_test.go", "// F-9001 crit. 1\n")
		cfg = marksProject(t, dir)
		dirs = append(dirs, dir)
		ScanProjectTests(dir, cfg)
	}
	unreadable(t, filepath.Join(dirs[0], "one_test.go"), filepath.Join(dirs[1], "two_test.go"))
	for range 2 {
		for i, name := range []string{"one_test.go", "two_test.go"} {
			if got := marked(ScanProjectTests(dirs[i], cfg)); !slices.Equal(got, []string{name}) {
				t.Fatalf("%s: %v", dirs[i], got)
			}
		}
	}
	if n := len(checkoutFiles(t)); n != 2 {
		t.Fatalf("%d stored files, want one per checkout", n)
	}
	if err := os.RemoveAll(dirs[1]); err != nil {
		t.Fatal(err)
	}
	riskWrite(t, dirs[0], "new_test.go", "// F-9001 crit. 2\n")
	ScanProjectTests(dirs[0], cfg)
	if n := len(checkoutFiles(t)); n != 1 {
		t.Fatalf("%d stored files after the worktree left, want 1", n)
	}
}

// F-0822 crit. 4: under a read-only cache nothing is written, through any
// function of the package.
func TestTestMarksReadOnly(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("CERNE_CACHE_DIR", cache)
	repoDir, projDir, f := gateFixture(t, "")
	marksProject(t, projDir)
	refProject(t, projDir, "// F-9001 crit. 1, 2\n", "feat (F-9001)")
	release := ReadOnlyCache(true)
	defer release()
	if err := CheckCriterionTestsAt(repoDir, projDir, f, "feat"); err != nil {
		t.Fatal(err)
	}
	_ = CheckCriterionTests(repoDir, projDir, f)
	if found, _ := filepath.Glob(filepath.Join(cache, "p", "*")); len(found) != 0 {
		t.Fatalf("written under a read-only cache: %v", found)
	}
}

// F-0822 crit. 4: guide runs beside a project call on a read-only roots server,
// so one of two overlapping calls ending must not let the other one write.
func TestTestMarksReadOnlyOverlapping(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("CERNE_CACHE_DIR", cache)
	projDir := t.TempDir()
	cfg := marksProject(t, projDir)
	riskWrite(t, projDir, "a_test.go", "// F-9001 crit. 1\n")
	guideStarted, projectStarted, guideEnded := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() { // guide
		defer close(guideEnded)
		release := ReadOnlyCache(true)
		close(guideStarted)
		<-projectStarted
		release()
	}()
	<-guideStarted
	release := ReadOnlyCache(true) // the project call
	defer release()
	close(projectStarted)
	<-guideEnded
	ScanProjectTests(projDir, cfg)
	SaveLintReuse(cfg, OpenLintReuse(cfg))
	if found, _ := filepath.Glob(filepath.Join(cache, "p", "*")); len(found) != 0 {
		t.Fatalf("written while a read-only call was running: %v", found)
	}
}

// askedObjects counts the objects the package asks git for.
func askedObjects(t *testing.T) *int {
	t.Helper()
	asked, read := 0, readBlobs
	readBlobs = func(dir string, objects []string) ([][]byte, error) {
		asked += len(objects)
		return read(dir, objects)
	}
	t.Cleanup(func() { readBlobs = read })
	return &asked
}

// F-0822 crit. 5: a delivery read from a commit reads no file of the checkout,
// and an object read once is not asked of git again, under any name.
func TestTestMarksOfACommit(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	repoDir, projDir, f := gateFixture(t, "")
	marksProject(t, projDir)
	refProject(t, projDir, "// F-9001 crit. 1, 2\n", "feat (F-9001)")
	asked := askedObjects(t)
	gate := func(ref string) {
		t.Helper()
		if err := CheckCriterionTestsAt(repoDir, projDir, f, ref); err != nil {
			t.Fatal(err)
		}
	}
	gate("feat")
	if *asked != 2 { // a_test.go and other_test.go
		t.Fatalf("first call asked %d objects", *asked)
	}
	gate("feat")
	readRiskEnv(projDir, "feat")
	if *asked != 2 {
		t.Fatalf("later calls asked %d objects more", *asked-2)
	}
	if found := checkoutFiles(t); len(found) != 0 {
		t.Fatalf("the checkout was read: %v", found)
	}
	riskGit(t, projDir, "checkout", "-q", "feat")
	riskGit(t, projDir, "mv", "a_test.go", "renamed_test.go")
	riskGit(t, projDir, "commit", "-q", "-m", "rename (F-9001)")
	riskGit(t, projDir, "checkout", "-q", "main")
	idx, err := scanRefTests(projDir, marksProject(t, projDir), "feat")
	if err != nil || !slices.Equal(marked(idx), []string{"renamed_test.go"}) || *asked != 2 {
		t.Fatalf("renamed: %v %v, asked %d", marked(idx), err, *asked)
	}
}

// F-0822 crit. 5: a test root outside the repository is read from the disk, and
// once.
func TestTestMarksOfACommitWithAnOutsideRoot(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	projDir, outside := t.TempDir(), t.TempDir()
	marksProject(t, projDir)
	refProject(t, projDir, "// F-9001 crit. 1\n", "feat (F-9001)")
	riskWrite(t, outside, "e2e_test.go", "// F-9001 crit. 2\n")
	cfg := marksProject(t, projDir)
	cfg.TestRoots = []string{outside}
	scan := func() []string {
		t.Helper()
		idx, err := scanRefTests(projDir, cfg, "feat")
		if err != nil {
			t.Fatal(err)
		}
		return marked(idx)
	}
	riskWrite(t, projDir, "local_test.go", "// F-9001 crit. 3\n")
	ScanProjectTests(projDir, cfg)
	want := scan()
	unreadable(t, filepath.Join(outside, "e2e_test.go"), filepath.Join(projDir, "local_test.go"))
	// the outside root is part of what is stored: the checkout's marks stay
	if got := marked(ScanProjectTests(projDir, cfg)); !slices.Contains(got, "local_test.go") {
		t.Fatalf("the commit's scan dropped the checkout's marks: %v", got)
	}
	if got := scan(); len(got) != 2 || !slices.Equal(got, want) || !strings.HasSuffix(got[1], "e2e_test.go") {
		t.Fatalf("marks: %v, want %v", got, want)
	}
}

// F-0822 crit. 5: an object unused for 7 days leaves the stored marks.
func TestTestMarksOfAnUnusedObjectLeave(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	projDir := t.TempDir()
	cfg := marksProject(t, projDir)
	refProject(t, projDir, "// F-9001 crit. 1\n", "feat (F-9001)")
	cfg = marksProject(t, projDir)
	asked := askedObjects(t)
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := marksNow
	marksNow = func() time.Time { return now }
	t.Cleanup(func() { marksNow = clock })
	scan := func(ref string, after time.Duration, want int) {
		t.Helper()
		now = now.Add(after)
		before := *asked
		if _, err := scanRefTests(projDir, cfg, ref); err != nil {
			t.Fatal(err)
		}
		if got := *asked - before; got != want {
			t.Fatalf("%s after %v: asked %d objects, want %d", ref, after, got, want)
		}
	}
	day := 24 * time.Hour
	scan("feat", 0, 2)
	scan("feat", 6*day, 0) // used: its 7 days start over
	scan("main", 6*day, 0) // other_test.go is on both; a_test.go is not used
	scan("main", 2*day, 0)
	scan("feat", 0, 1)
}
