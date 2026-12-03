package gitback

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const testUserEmail = "ada@example.com"

// userGitHome points HOME at a fresh directory whose .gitconfig carries the
// test identity (email may be empty) and, with sign, a throwaway SSH signing
// key with commit.gpgsign on. Every git child process then reads only this
// config: never the machine's real identity or signing key. scrubbedEnv drops
// GIT_CONFIG_GLOBAL, so HOME is cerne's only door to the global config.
func userGitHome(t *testing.T, email string, sign bool) string {
	t.Helper()
	if gitBin() == "" {
		t.Skip("needs the git binary")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// cerne drops GIT_CONFIG_GLOBAL (scrubbedEnv); point it at the same file so
	// the test's own git log verifies with this config (preflight sets /dev/null).
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("EMAIL", "")
	cfg := "[user]\n\tname = Ada Tester\n"
	if email != "" {
		cfg += "\temail = " + email + "\n"
	}
	if sign {
		if _, err := exec.LookPath("ssh-keygen"); err != nil {
			t.Skip("ssh-keygen is not on PATH: no throwaway signing key")
		}
		key := filepath.Join(home, "signing")
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", testUserEmail, "-f", key).CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen: %v\n%s", err, out)
		}
		pub, err := os.ReadFile(key + ".pub")
		if err != nil {
			t.Fatal(err)
		}
		allowed := filepath.Join(home, "allowed_signers")
		if err := os.WriteFile(allowed, []byte(testUserEmail+" "+string(pub)), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg += "\tsigningkey = " + filepath.ToSlash(key) + "\n[gpg]\n\tformat = ssh\n" +
			"[gpg \"ssh\"]\n\tallowedSignersFile = " + filepath.ToSlash(allowed) + "\n[commit]\n\tgpgsign = true\n"
	}
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

// lastCommit is `git log -1` of dir in format f (signature status, emails).
func lastCommit(t *testing.T, dir, f string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "-1", "--format="+f).CombinedOutput()
	if err != nil {
		t.Fatalf("git log: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// stagedFiles lists what dir's index holds beyond HEAD.
func stagedFiles(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "diff", "--cached", "--name-only").CombinedOutput()
	if err != nil {
		t.Fatalf("git diff --cached: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// userCommitCases run each commit primitive once, after a change only it
// commits; CommitPaths and CommitAll read the clone's choice, CommitPath takes
// it as an argument.
var userCommitCases = []struct {
	name   string
	commit func(t *testing.T, dir string, as CommitAs) (string, error)
}{
	{"CommitPaths", func(t *testing.T, dir string, as CommitAs) (string, error) {
		writeFile(t, dir, "b.md", "b\n")
		if err := SetCommitAs(dir, as); err != nil {
			t.Fatal(err)
		}
		return CommitPaths(dir, []string{"b.md"}, "cerne: b")
	}},
	{"CommitAll", func(t *testing.T, dir string, as CommitAs) (string, error) {
		writeFile(t, dir, "c.md", "c\n")
		if err := SetCommitAs(dir, as); err != nil {
			t.Fatal(err)
		}
		return CommitAll(dir, "cerne: c")
	}},
	{"CommitPath", func(t *testing.T, dir string, as CommitAs) (string, error) {
		writeFile(t, dir, "docs.lock", "{\"snapshot\":\"2\"}\n")
		return CommitPath(dir, "docs.lock", "chore(docs): pin docs.lock", as)
	}},
}

// TestCommitAsUserSignedByGit: with AsUser every primitive commits as the git
// config's user and git signs with its key — a good signature, the config's
// email as author and committer.
// F-0557 crit. 1, 2
func TestCommitAsUserSignedByGit(t *testing.T) {
	userGitHome(t, testUserEmail, true)
	for _, c := range userCommitCases {
		t.Run(c.name, func(t *testing.T) {
			dir := initRepoWith(t, map[string]string{"a.md": "a\n", "docs.lock": "{\"snapshot\":\"1\"}\n"})
			sha, err := c.commit(t, dir, AsUser)
			if err != nil {
				t.Fatalf("commit: %v", err)
			}
			if sha != headOf(t, dir) {
				t.Errorf("sha %s is not HEAD", sha)
			}
			if got, want := lastCommit(t, dir, "%G?|%an|%ae|%cn|%ce"), "G|Ada Tester|"+testUserEmail+"|Ada Tester|"+testUserEmail; got != want {
				t.Errorf("commit = %q, want %q", got, want)
			}
		})
	}
}

// TestCommitAsUserSigningFails: a signature that cannot be made fails the
// write with git's message, and no commit lands, signed or not.
// F-0557 crit. 3
func TestCommitAsUserSigningFails(t *testing.T) {
	home := userGitHome(t, testUserEmail, true)
	if err := os.Remove(filepath.Join(home, "signing")); err != nil {
		t.Fatal(err)
	}
	for _, c := range userCommitCases {
		t.Run(c.name, func(t *testing.T) {
			dir := initRepoWith(t, map[string]string{"a.md": "a\n", "docs.lock": "{\"snapshot\":\"1\"}\n"})
			before := headOf(t, dir)
			_, err := c.commit(t, dir, AsUser)
			if err == nil {
				t.Fatal("commit with a missing signing key succeeded")
			}
			if !strings.Contains(err.Error(), "sign") {
				t.Errorf("err = %v, want git's signing failure", err)
			}
			if after := headOf(t, dir); after != before {
				t.Errorf("HEAD moved %s -> %s on a failed signature", before, after)
			}
			// The project repository is the user's: a failed pin leaves
			// nothing staged there. The backend clone's index is reset by the
			// next reconcile, so only CommitPath is held to this.
			if c.name == "CommitPath" {
				if staged := stagedFiles(t, dir); staged != "" {
					t.Errorf("a failed signature left %q staged in the project repository", staged)
				}
			}
		})
	}
}

// TestCommitAsUserNeedsIdentity: no user.email, or no git binary, refuses the
// write with ErrNoCommitIdentity — never a commit under the cerne identity or
// one git made up from the host name.
// F-0557 crit. 4
func TestCommitAsUserNeedsIdentity(t *testing.T) {
	userGitHome(t, "", false)
	for _, c := range userCommitCases {
		t.Run(c.name+"/no-email", func(t *testing.T) {
			dir := initRepoWith(t, map[string]string{"a.md": "a\n", "docs.lock": "{\"snapshot\":\"1\"}\n"})
			before := headOf(t, dir)
			if _, err := c.commit(t, dir, AsUser); !errors.Is(err, ErrNoCommitIdentity) {
				t.Fatalf("err = %v, want ErrNoCommitIdentity", err)
			}
			if headOf(t, dir) != before {
				t.Error("HEAD moved")
			}
			if staged := stagedFiles(t, dir); staged != "" {
				t.Errorf("the refusal left %q staged", staged)
			}
		})
	}
	userGitHome(t, testUserEmail, false)
	for _, c := range userCommitCases {
		t.Run(c.name+"/no-binary", func(t *testing.T) {
			dir := initRepoWith(t, map[string]string{"a.md": "a\n", "docs.lock": "{\"snapshot\":\"1\"}\n"})
			before := headOf(t, dir)
			withoutGitBin(t)
			if _, err := c.commit(t, dir, AsUser); !errors.Is(err, ErrNoCommitIdentity) {
				t.Fatalf("err = %v, want ErrNoCommitIdentity", err)
			}
			if headOf(t, dir) != before {
				t.Error("HEAD moved")
			}
			if staged := stagedFiles(t, dir); staged != "" {
				t.Errorf("the refusal left %q staged", staged)
			}
		})
	}
}

// TestCommitAsCerneUnchanged: without the opt-in every primitive still writes
// "cerne" <cerne@local> unsigned, even when the user's config signs by
// default — on both the git binary and the go-git paths.
// F-0557 crit. 5
func TestCommitAsCerneUnchanged(t *testing.T) {
	userGitHome(t, testUserEmail, true)
	for _, noBin := range []bool{false, true} {
		for _, c := range userCommitCases {
			name := c.name
			if noBin {
				name += "/go-git"
			}
			t.Run(name, func(t *testing.T) {
				dir := initRepoWith(t, map[string]string{"a.md": "a\n", "docs.lock": "{\"snapshot\":\"1\"}\n"})
				if noBin {
					withoutGitBin(t)
				}
				if _, err := c.commit(t, dir, AsCerne); err != nil {
					t.Fatalf("commit: %v", err)
				}
				if got, want := lastCommit(t, dir, "%G?|%an|%ae|%cn|%ce"), "N|cerne|cerne@local|cerne|cerne@local"; got != want {
					t.Errorf("commit = %q, want %q", got, want)
				}
			})
		}
	}
}

// TestSetCommitAs: the choice round-trips through the clone's git config, a
// repeated choice writes nothing, and going back to cerne leaves no [cerne]
// section behind.
func TestSetCommitAs(t *testing.T) {
	dir := initRepoWith(t, map[string]string{"a.md": "a\n"})
	cfgPath := filepath.Join(dir, ".git", "config")
	original, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetCommitAs(dir, AsCerne); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(cfgPath); !bytes.Equal(now, original) {
		t.Fatalf("SetCommitAs(AsCerne) on a clone that never opted in rewrote its config:\n%s", now)
	}
	if err := SetCommitAs(dir, AsUser); err != nil {
		t.Fatal(err)
	}
	if as, err := commitAsOf(dir); err != nil || as != AsUser {
		t.Fatalf("commitAsOf = %v, %v; want AsUser", as, err)
	}
	opted, _ := os.ReadFile(cfgPath)
	info, _ := os.Stat(cfgPath)
	if err := SetCommitAs(dir, AsUser); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.Stat(cfgPath); !again.ModTime().Equal(info.ModTime()) {
		t.Error("a repeated SetCommitAs(AsUser) rewrote the config")
	}
	if !bytes.Contains(opted, []byte("[cerne]")) {
		t.Errorf("config after AsUser lacks [cerne]:\n%s", opted)
	}
	if err := SetCommitAs(dir, AsCerne); err != nil {
		t.Fatal(err)
	}
	back, _ := os.ReadFile(cfgPath)
	if bytes.Contains(back, []byte("[cerne]")) {
		t.Errorf("config after AsCerne still has [cerne]:\n%s", back)
	}
	if as, _ := commitAsOf(dir); as != AsCerne {
		t.Errorf("commitAsOf after AsCerne = %v", as)
	}
}
