package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

var allMissing = []string{
	".docs/ in .gitignore",
	"docs.lock merge=cerne-lock in .gitattributes",
	"the cerne-lock merge driver",
}

func TestInspectGitSetup(t *testing.T) {
	t.Run("outside git nothing is missing", func(t *testing.T) {
		gitignoreEnv(t)
		s := inspectGitSetup(t.TempDir())
		if s.Root || len(s.missing()) != 0 {
			t.Fatalf("got %+v missing=%v", s, s.missing())
		}
	})
	t.Run("a bare repository names all three pieces", func(t *testing.T) {
		gitignoreEnv(t)
		dir := gitRepoDir(t)
		s := inspectGitSetup(dir)
		if !s.Root || !reflect.DeepEqual(s.missing(), allMissing) {
			t.Fatalf("got %+v missing=%v", s, s.missing())
		}
	})
	t.Run("install completes it and reports the files", func(t *testing.T) {
		gitignoreEnv(t)
		dir := gitRepoDir(t)
		wrote, err := installGitSetup(dir)
		if err != nil || !reflect.DeepEqual(wrote, []string{".gitattributes", ".gitignore"}) {
			t.Fatalf("wrote=%v err=%v", wrote, err)
		}
		if m := inspectGitSetup(dir).missing(); len(m) != 0 {
			t.Fatalf("still missing %v", m)
		}
		wrote, err = installGitSetup(dir)
		if err != nil || len(wrote) != 0 {
			t.Fatalf("second install wrote=%v err=%v", wrote, err)
		}
	})
	t.Run("each piece alone", func(t *testing.T) {
		gitignoreEnv(t)
		for i, drop := range []func(dir string){
			func(dir string) { os.Remove(filepath.Join(dir, ".gitignore")) },
			func(dir string) { os.Remove(filepath.Join(dir, ".gitattributes")) },
			func(dir string) { runGit(t, dir, "config", "--remove-section", "merge.cerne-lock") },
		} {
			dir := gitRepoDir(t)
			if _, err := installGitSetup(dir); err != nil {
				t.Fatal(err)
			}
			drop(dir)
			if m := inspectGitSetup(dir).missing(); !reflect.DeepEqual(m, allMissing[i:i+1]) {
				t.Fatalf("drop %d: missing=%v", i, m)
			}
		}
	})
	t.Run("a linked worktree counts as a repository", func(t *testing.T) {
		gitignoreEnv(t)
		main := gitRepoDir(t)
		runGit(t, main, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x")
		wt := filepath.Join(main, "wt")
		runGit(t, main, "worktree", "add", "-q", wt)
		if s := inspectGitSetup(wt); !s.Root || len(s.missing()) == 0 {
			t.Fatalf("got %+v", s)
		}
	})
	t.Run("a git that fails counts every piece as present", func(t *testing.T) {
		gitignoreEnv(t)
		dir := gitRepoDir(t)
		bin := t.TempDir()
		script := "#!/bin/sh\necho 'fatal: detected dubious ownership' >&2\nexit 128\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte(lockMergeAttr+"\n"), 0o644)
		s := inspectGitSetup(dir)
		if m := s.missing(); len(m) != 0 || s.DocsTracked {
			t.Fatalf("fail-open broken: %+v missing=%v", s, m)
		}
	})
	t.Run("an unreadable .gitattributes counts as present", func(t *testing.T) {
		gitignoreEnv(t)
		dir := gitRepoDir(t)
		// a directory where the file should be: ReadFile fails, not ErrNotExist
		if err := os.Mkdir(filepath.Join(dir, ".gitattributes"), 0o755); err != nil {
			t.Fatal(err)
		}
		if inspectGitSetup(dir).Attr != true {
			t.Fatal("unreadable file reported absent")
		}
	})
}

func gitCommitAll(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	runGit(t, dir, "add", "-A", "-f")
	runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "x")
}

func TestInspectGitSetupDocsTracked(t *testing.T) {
	gitignoreEnv(t)
	dir := gitRepoDir(t)
	if inspectGitSetup(dir).DocsTracked {
		t.Fatal("nothing tracked yet")
	}
	os.MkdirAll(filepath.Join(dir, ".docs"), 0o755)
	os.WriteFile(filepath.Join(dir, ".docs", "x.md"), []byte("x"), 0o644)
	gitCommitAll(t, dir)
	if !inspectGitSetup(dir).DocsTracked {
		t.Fatal("tracked .docs/x.md not seen")
	}
	if !strings.Contains(runGit(t, dir, "ls-files"), ".docs/x.md") {
		t.Fatal("fixture")
	}
}

// gitCalls puts a counting git first on PATH and returns the log path.
func gitCalls(t *testing.T) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available")
	}
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func callCount(log string) int {
	b, _ := os.ReadFile(log)
	return strings.Count(string(b), "\n")
}

// F-0644 (N-0165): next runs on every session, so the inspection starts as few
// git processes as it can: none without a .git in the project folder.
func TestInspectGitSetupStartsFewProcesses(t *testing.T) {
	gitignoreEnv(t)
	log := gitCalls(t)
	repo := gitRepoDir(t)
	sub := filepath.Join(repo, "sub")
	os.Mkdir(sub, 0o755)
	outside := t.TempDir()
	before := callCount(log)
	inspectGitSetup(outside)
	if n := callCount(log) - before; n != 0 {
		t.Fatalf("outside git started %d git processes", n)
	}
	// B-0125: a subfolder is inspected, at the cost of a few processes.
	if s := inspectGitSetup(sub); !s.Root {
		t.Fatal("a subfolder of a repository is not inspected")
	}
	if _, err := installGitSetup(repo); err != nil {
		t.Fatal(err)
	}
	before = callCount(log)
	if s := inspectGitSetup(repo); len(s.missing()) != 0 {
		t.Fatalf("missing %v", s.missing())
	}
	if n := callCount(log) - before; n > 2 {
		t.Fatalf("a complete repository started %d git processes, want at most 2", n)
	}
}

// B-0194: a git file watcher that never answers held cerne sync for 10 minutes.
func TestNoCommandWaitsForTheFileWatcher(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the watcher is a shell script")
	}
	projDir, _, _ := setupProject(t)
	runGit(t, projDir, "init", "-q")
	gitCommitAll(t, projDir)
	asked := filepath.Join(t.TempDir(), "asked")
	hook := filepath.Join(t.TempDir(), "watcher")
	// It answers after a second, so that a red run ends; asking it is the failure.
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho >>'"+asked+"'\nsleep 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, projDir, "config", "core.fsmonitor", hook)
	for _, verb := range []string{"sync", "pull", "next", "lint"} {
		out, _ := execCerne(t, verb, "--dir", projDir)
		if _, err := os.Stat(asked); err == nil {
			t.Errorf("cerne %s asked git's file watcher\n%s", verb, out)
			os.Remove(asked)
		}
	}
}
