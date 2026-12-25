package gitback

// B-0163: CloneBranch runs the installed git binary (go-git takes minutes on a
// backend of real size) and must behave as the go-git path did.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// nativeGit pins the git-binary path: present, and no cerne credential that
// would keep the clone on go-git.
func nativeGit(t *testing.T) {
	t.Helper()
	requireGitBin(t)
	t.Setenv("CERNE_GIT_TOKEN", "")
	t.Setenv("CERNE_SSH_DIR", "")
}

// brokenGitBin points the binary at nothing, so a clone that takes the native
// path fails and one that stays on go-git does not notice.
func brokenGitBin(t *testing.T) {
	t.Helper()
	nativeGit(t)
	prev := gitBin
	missing := filepath.Join(t.TempDir(), "no-git")
	gitBin = func() string { return missing }
	t.Cleanup(func() { gitBin = prev })
}

// B-0163
func TestCloneBranchRunsTheGitBinary(t *testing.T) {
	origin, _, _ := fixture(t)
	brokenGitBin(t)
	workdir := filepath.Join(t.TempDir(), "c")
	err := CloneBranch(origin, workdir, "main")
	if err == nil || !strings.Contains(err.Error(), "no-git") {
		t.Fatalf("err = %v, want the git binary's failure", err)
	}
}

// B-0163
func TestCloneBranchBothPathsAgree(t *testing.T) {
	for _, path := range []string{"git binary", "go-git"} {
		t.Run(path, func(t *testing.T) {
			origin, _, sha := fixture(t)
			if path == "go-git" {
				withoutGitBin(t)
			} else {
				nativeGit(t)
			}
			workdir := filepath.Join(t.TempDir(), "c")
			if err := CloneBranch(origin, workdir, "main"); err != nil {
				t.Fatalf("CloneBranch: %v", err)
			}
			if got, err := HeadSHA(workdir); err != nil || got != sha {
				t.Errorf("HeadSHA = %q (%v), want %s", got, err, sha)
			}
			if got, err := OriginURL(workdir); err != nil || got != origin {
				t.Errorf("origin = %q (%v), want %q", got, err, origin)
			}
			repo, err := openRepo(workdir)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := repo.Config()
			if err != nil {
				t.Fatal(err)
			}
			if b := cfg.Branches["main"]; b == nil || b.Remote != "origin" || b.Merge != mainBranch {
				t.Errorf("branch main does not track origin: %+v", b)
			}
			if sh, err := repo.Storer.Shallow(); err != nil || len(sh) != 0 {
				t.Errorf("shallow = %v (%v)", sh, err)
			}

			// Empty remote: the branch starts locally, wired to origin.
			empty := filepath.Join(t.TempDir(), "empty.git")
			if err := InitBare(empty); err != nil {
				t.Fatal(err)
			}
			w := filepath.Join(t.TempDir(), "e")
			if err := CloneBranch(empty, w, "feature/cerne"); err != nil {
				t.Fatalf("empty remote: %v", err)
			}
			assertUnborn(t, w, empty, "feature/cerne")

			// A tag named like the branch is not the branch.
			tagged, err := openRepo(origin)
			if err != nil {
				t.Fatal(err)
			}
			head, err := tagged.Head()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tagged.CreateTag("release", head.Hash(), nil); err != nil {
				t.Fatal(err)
			}
			for _, branch := range []string{"absent", "release"} {
				w = filepath.Join(t.TempDir(), branch)
				if err := CloneBranch(origin, w, branch); err != nil {
					t.Fatalf("branch %s: %v", branch, err)
				}
				assertUnborn(t, w, origin, branch)
			}

			// A wrong path fails and leaves nothing behind.
			for _, bad := range []string{filepath.Join(t.TempDir(), "nope.git"), t.TempDir()} {
				w = filepath.Join(t.TempDir(), "bad")
				if err := CloneBranch(bad, w, "main"); err == nil {
					t.Errorf("clone of %s succeeded", bad)
				}
				if _, err := os.Stat(w); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("clone of %s left %s behind", bad, w)
				}
			}
		})
	}
}

func assertUnborn(t *testing.T, workdir, url, branch string) {
	t.Helper()
	if got, err := CurrentBranch(workdir); err != nil || got != branch {
		t.Errorf("branch = %q (%v), want %q", got, err, branch)
	}
	if _, err := HeadSHA(workdir); !errors.Is(err, ErrNoCommits) {
		t.Errorf("HeadSHA err = %v, want ErrNoCommits", err)
	}
	if got, err := OriginURL(workdir); err != nil || got != url {
		t.Errorf("origin = %q (%v), want %q", got, err, url)
	}
}

// B-0163: the user's git configuration does not reach the clone.
func TestCloneBranchIgnoresUserConfigAndHooks(t *testing.T) {
	origin, _, sha := fixture(t)
	nativeGit(t)
	home := t.TempDir()
	ran := filepath.ToSlash(filepath.Join(home, "hook-ran"))
	hook := "#!/bin/sh\necho x > '" + ran + "'\n"
	for _, dir := range []string{"hooks", "template/hooks"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, dir, "post-checkout"), []byte(hook), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	slash := filepath.ToSlash(home)
	writeFile(t, home, ".gitconfig", "[core]\n\thooksPath = "+slash+"/hooks\n"+
		"[init]\n\ttemplateDir = "+slash+"/template\n\tdefaultRefFormat = reftable\n"+
		"[clone]\n\tdefaultRemoteName = upstream\n")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	workdir := filepath.Join(t.TempDir(), "c")
	if err := CloneBranch(origin, workdir, "main"); err != nil {
		t.Fatalf("CloneBranch: %v", err)
	}
	if _, err := os.Stat(filepath.FromSlash(ran)); err == nil {
		t.Error("a user hook ran during the clone")
	}
	if _, err := os.Stat(filepath.Join(workdir, ".git", "hooks", "post-checkout")); err == nil {
		t.Error("the user's template installed a hook in the clone")
	}
	if got, err := HeadSHA(workdir); err != nil || got != sha {
		t.Errorf("go-git cannot read the clone: %q (%v)", got, err)
	}
	if got, err := OriginURL(workdir); err != nil || got != origin {
		t.Errorf("origin = %q (%v)", got, err)
	}
}

// B-0163: a password in the URL must not reach argv, so that clone stays on
// go-git, and no error prints it.
func TestCloneBranchKeepsURLCredentialsOffArgv(t *testing.T) {
	brokenGitBin(t)
	secret := "s3" + "cret" // split: no scanner flags the literal (N-0253)
	for _, u := range []string{
		"https://u:" + secret + "@host.invalid/x.git",
		"https://" + secret + "@host.invalid/x.git",
		"ssh://git:" + secret + "@host.invalid/x.git",
	} {
		t.Setenv("CERNE_SSH_DIR", "")
		err := CloneBranch(u, filepath.Join(t.TempDir(), "c"), "main")
		if err == nil || strings.Contains(err.Error(), "no-git") || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: err = %v", RedactURL(u), err)
		}
	}
}

// B-0163: a refused git binary still names the fix.
func TestCloneBranchNativeAuthHint(t *testing.T) {
	nativeGit(t)
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		workdir := filepath.Join(t.TempDir(), "c")
		err := CloneBranch(srv.URL+"/x.git", workdir, "main")
		srv.Close()
		if !errors.Is(err, ErrHTTPAuthRequired) {
			t.Errorf("%d: err = %v, want ErrHTTPAuthRequired", status, err)
		}
		if _, err := os.Stat(workdir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%d: partial clone left behind", status)
		}
	}
}

// B-0163: ssh never prompts on the terminal, and a wrapper the user chose stays.
func TestCloneBranchSSHNeverPrompts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake ssh is a shell script")
	}
	nativeGit(t)
	bin := t.TempDir()
	log := filepath.Join(bin, "args")
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\necho \"$@\" >> '"+log+"'\nexit 255\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_SSH_COMMAND", "")
	os.Unsetenv("GIT_SSH_COMMAND")
	t.Setenv("GIT_SSH", "")
	os.Unsetenv("GIT_SSH")
	if err := CloneBranch("git@host.invalid:o/r.git", filepath.Join(t.TempDir(), "c"), "main"); err == nil {
		t.Fatal("clone succeeded")
	}
	got, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(got), "BatchMode=yes") {
		t.Errorf("ssh args = %q (%v), want BatchMode=yes", got, err)
	}
}

// B-0163: git refuses a non-empty target; go-git cloned into it and still does.
func TestCloneBranchIntoLeftoverDirStaysOnGoGit(t *testing.T) {
	origin, _, sha := fixture(t)
	brokenGitBin(t)
	workdir := t.TempDir()
	writeFile(t, workdir, "leftover", "x")
	if err := CloneBranch(origin, workdir, "main"); err != nil {
		t.Fatalf("CloneBranch: %v", err)
	}
	if got, err := HeadSHA(workdir); err != nil || got != sha {
		t.Errorf("HeadSHA = %q (%v)", got, err)
	}
}
