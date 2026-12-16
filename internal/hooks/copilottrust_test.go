package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// trustFixture writes a Copilot config.json with the given body and returns
// the Copilot home.
func trustFixture(t *testing.T, body string) string {
	t.Helper()
	cp := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(cp, "config.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return cp
}

func realDir(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=a@b.c", "-c", "user.name=t"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// F-0638 crit. 1, 2
func TestCopilotTrustStates(t *testing.T) {
	t.Setenv("COPILOT_ALLOW_ALL", "")
	proj := realDir(t, t.TempDir())
	other := realDir(t, t.TempDir())
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(proj, link); err != nil {
		t.Fatal(err)
	}
	cfg := func(entries ...string) string {
		q := make([]string, len(entries))
		for i, e := range entries {
			q[i] = `"` + e + `"`
		}
		return "// User settings\n// more\n{\"trustedFolders\":[" + strings.Join(q, ",") + "],\"loggedInUsers\":[{\"login\":\"SECRET-USER\"}]}"
	}
	cases := []struct {
		name  string
		body  string
		allow string
		want  TrustState
	}{
		{"equal", cfg(proj), "", TrustTrusted},
		{"ancestor", cfg(filepath.Dir(proj)), "", TrustTrusted},
		{"symlink entry", cfg(link), "", TrustTrusted},
		{"other only", cfg(other), "", TrustUntrusted},
		{"empty list", cfg(), "", TrustUntrusted},
		{"allow all", cfg(other), "true", TrustTrusted},
		{"missing file", "", "", TrustUnknown},
		{"invalid", "// c\n{nope", "", TrustUnknown},
		{"no key", "// c\n{\"theme\":\"dark\"}", "", TrustUnknown},
		{"comment indented", "   // c\n\t// d\n" + cfg(proj), "", TrustTrusted},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("COPILOT_ALLOW_ALL", c.allow)
			cp := trustFixture(t, c.body)
			got, path := CopilotTrust(proj, cp)
			if got != c.want {
				t.Fatalf("state = %v, want %v", got, c.want)
			}
			if path != filepath.Join(cp, "config.json") {
				t.Fatalf("path = %q", path)
			}
			if strings.Contains(path+CopilotTrustFix(), "SECRET-USER") {
				t.Fatal("loggedInUsers leaked")
			}
		})
	}
}

func TestCopilotTrustUnreadable(t *testing.T) {
	cp := t.TempDir()
	if err := os.Mkdir(filepath.Join(cp, "config.json"), 0o755); err != nil { // a directory is not readable as a file
		t.Fatal(err)
	}
	if got, _ := CopilotTrust(t.TempDir(), cp); got != TrustUnknown {
		t.Fatalf("state = %v", got)
	}
}

// F-0638 crit. 2: an entry that only matches the main worktree trusts a
// linked worktree placed outside it.
func TestCopilotTrustMainWorktree(t *testing.T) {
	t.Setenv("COPILOT_ALLOW_ALL", "")
	main := realDir(t, t.TempDir())
	gitRun(t, main, "init", "-q")
	gitRun(t, main, "commit", "-q", "--allow-empty", "-m", "x")
	wt := filepath.Join(realDir(t, t.TempDir()), "wt")
	gitRun(t, main, "worktree", "add", "-q", wt)
	cp := trustFixture(t, `{"trustedFolders":["`+main+`"]}`)
	if got, _ := CopilotTrust(wt, cp); got != TrustTrusted {
		t.Fatalf("worktree under a trusted main: %v", got)
	}
	// a subfolder of the worktree resolves its own worktree root
	sub := filepath.Join(wt, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, _ := CopilotTrust(sub, cp); got != TrustTrusted {
		t.Fatalf("subfolder: %v", got)
	}
	cp2 := trustFixture(t, `{"trustedFolders":["/nowhere"]}`)
	if got, _ := CopilotTrust(wt, cp2); got != TrustUntrusted {
		t.Fatalf("untrusted: %v", got)
	}
}
