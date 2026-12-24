package gitback

// B-0163, review of PR 569.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// uncheckoutable is a bare backend whose head holds a file name no file system
// takes, so the clone fetches it and then fails to write it.
func uncheckoutable(t *testing.T) string {
	t.Helper()
	requireGitBin(t)
	bare := filepath.Join(t.TempDir(), "long.git")
	if err := InitBare(bare); err != nil {
		t.Fatal(err)
	}
	run := func(stdin string, args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", bare, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	blob := run("x\n", "hash-object", "-w", "--stdin")
	tree := run("100644 blob "+blob+"\t"+strings.Repeat("a", 300)+"\n", "mktree")
	run("", "update-ref", "refs/heads/main", run("", "commit-tree", "-m", "long", tree))
	return bare
}

// assertNothingAt fails when a clone, or the folder it was built in, is left.
func assertNothingAt(t *testing.T, workdir string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(workdir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("left behind: %s", e.Name())
	}
}

// B-0163: an unfinished clone never sits at workdir, where every later command
// would take it for a clone.
func TestCloneBranchFailedCheckoutLeavesNothing(t *testing.T) {
	for _, path := range []string{"git binary", "go-git"} {
		t.Run(path, func(t *testing.T) {
			bare := uncheckoutable(t)
			if path == "go-git" {
				withoutGitBin(t)
			} else {
				nativeGit(t)
			}
			workdir := filepath.Join(t.TempDir(), "repo")
			if err := CloneBranch(bare, workdir, "main"); err == nil {
				t.Fatal("clone succeeded")
			}
			assertNothingAt(t, workdir)
		})
	}
}

// B-0163: an empty workdir is taken over; a finished clone stays as it was.
func TestCloneBranchExistingWorkdir(t *testing.T) {
	origin, _, sha := fixture(t)
	nativeGit(t)
	parent := t.TempDir()
	workdir := filepath.Join(parent, "repo")
	if err := os.Mkdir(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CloneBranch(origin, workdir, "main"); err != nil {
		t.Fatalf("into an empty dir: %v", err)
	}
	writeFile(t, workdir, "uncommitted", "mine")
	if err := CloneBranch(origin, workdir, "main"); err == nil {
		t.Error("a second clone over a finished one succeeded")
	}
	if got, err := HeadSHA(workdir); err != nil || got != sha {
		t.Errorf("HeadSHA = %q (%v)", got, err)
	}
	if _, err := os.Stat(filepath.Join(workdir, "uncommitted")); err != nil {
		t.Errorf("the first clone was replaced: %v", err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 1 {
		t.Errorf("siblings left: %v (%v)", entries, err)
	}
}

// B-0163: another process finished its clone while this one was running.
func TestPlaceCloneKeepsTheFirstOne(t *testing.T) {
	origin, first, _ := fixture(t)
	mine := filepath.Join(t.TempDir(), "mine")
	if err := CloneBranch(origin, mine, "main"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, first, "theirs", "x")
	if err := placeClone(mine, first, origin, "main"); err != nil {
		t.Errorf("same backend and branch: %v", err)
	}
	if err := placeClone(mine, first, origin, "other"); err == nil {
		t.Error("another branch there: want an error")
	}
	if _, err := os.Stat(filepath.Join(first, "theirs")); err != nil {
		t.Errorf("the first clone was replaced: %v", err)
	}
}

// B-0163: no askpass program runs, from the environment or from the config, and
// a credential helper still answers.
func TestCloneBranchNeverAsksButUsesHelpers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the askpass is a shell script")
	}
	nativeGit(t)
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a := r.Header.Get("Authorization"); a != "" {
			auth = a
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	home := t.TempDir()
	asked := filepath.Join(home, "asked")
	ask := filepath.Join(home, "ask")
	if err := os.WriteFile(ask, []byte("#!/bin/sh\necho x >> '"+asked+"'\necho nope\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1") // the machine's keychain stays out
	t.Setenv("SSH_ASKPASS", ask)
	for _, env := range []string{ask, ""} {
		t.Setenv("GIT_ASKPASS", env)
		if env == "" {
			os.Unsetenv("GIT_ASKPASS")
			writeFile(t, home, ".gitconfig", "[core]\n\taskPass = "+ask+"\n")
		}
		err := CloneBranch(srv.URL+"/x.git", filepath.Join(t.TempDir(), "c"), "main")
		if !errors.Is(err, ErrHTTPAuthRequired) {
			t.Errorf("err = %v, want ErrHTTPAuthRequired", err)
		}
		if _, err := os.Stat(asked); err == nil {
			t.Fatalf("an askpass ran (GIT_ASKPASS=%q)", env)
		}
	}

	writeFile(t, home, ".gitconfig", "[credential]\n\thelper = \"!f() { echo username=u; echo password=p; }; f\"\n")
	_ = CloneBranch(srv.URL+"/x.git", filepath.Join(t.TempDir(), "c"), "main")
	if auth != "Basic dTpw" { // u:p
		t.Errorf("Authorization = %q, want the helper's credential", auth)
	}
}

// fakeSSH puts an ssh on PATH that logs its arguments and refuses the key.
func fakeSSH(t *testing.T) (log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake ssh is a shell script")
	}
	bin := t.TempDir()
	log = filepath.Join(bin, "args")
	script := "#!/bin/sh\necho \"$@\" >> '" + log + "'\necho 'git@host.invalid: Permission denied (publickey).' >&2\nexit 255\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{"GIT_SSH_COMMAND", "GIT_SSH"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	return log
}

// B-0163: core.sshCommand of the project the command runs in is not the
// clone's, so it does not turn BatchMode off.
func TestCloneBranchBatchModeIgnoresTheCurrentRepo(t *testing.T) {
	nativeGit(t)
	log := fakeSSH(t)
	project := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "core.sshCommand", "ssh"}} {
		if out, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	t.Chdir(project)
	_ = CloneBranch("git@host.invalid:o/r.git", filepath.Join(t.TempDir(), "c"), "main")
	got, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(got), "BatchMode=yes") {
		t.Errorf("ssh args = %q (%v), want BatchMode=yes", got, err)
	}
}

// B-0163: a key refused over SSH says what to try.
func TestCloneBranchSSHRefusalSaysWhatToTry(t *testing.T) {
	nativeGit(t)
	fakeSSH(t)
	err := CloneBranch("git@host.invalid:o/r.git", filepath.Join(t.TempDir(), "c"), "main")
	if err == nil {
		t.Fatal("clone succeeded")
	}
	for _, want := range []string{"Permission denied", "ssh-add", "ssh -T git@host.invalid"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "Cloning into") {
		t.Errorf("err opens with git's progress: %v", err)
	}
}
