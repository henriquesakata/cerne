package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// copilotShell sets the environment of a Copilot agent shell in a project with
// the cerne hooks file and a Copilot home whose trustedFolders is cfg
// ("" = no config.json). It returns the project, the Copilot home and the
// project's cache dir.
func copilotShell(t *testing.T, cfg string) (projDir, cp, cacheDir string) {
	t.Helper()
	projDir, _, _ = setupProject(t)
	home := t.TempDir()
	cp = filepath.Join(home, ".copilot")
	if err := os.MkdirAll(cp, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("COPILOT_HOME", cp)
	t.Setenv("COPILOT_ALLOW_ALL", "")
	t.Setenv("COPILOT_CLI", "1")
	t.Setenv("CLAUDECODE", "")
	t.Setenv("COPILOT_AGENT_SESSION_ID", "sess-1")
	hooksFile := filepath.Join(projDir, ".github", "hooks", "cerne.json")
	if err := os.MkdirAll(filepath.Dir(hooksFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hooksFile, []byte(`{"version":1,"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg != "" {
		if err := os.WriteFile(filepath.Join(cp, "config.json"), []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return projDir, cp, filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo")
}

const untrustedCfg = `{"trustedFolders":["/elsewhere"]}`

// F-0638 crit. 6
func TestCopilotTrustNoticeOnAgentShell(t *testing.T) {
	projDir, _, _ := copilotShell(t, untrustedCfg)
	plain, _, err := execCerneSplit(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COPILOT_CLI", "")
	stdoutOff, stderrOff, _ := execCerneSplit(t, "next", "--json", "--dir", projDir)
	if strings.Contains(stderrOff, "trustedFolders") || stdoutOff != plain {
		t.Fatalf("without COPILOT_CLI: stderr %q, stdout equal %v", stderrOff, stdoutOff == plain)
	}
	t.Setenv("COPILOT_CLI", "1")
	stdout, stderr, err := execCerneSplit(t, "next", "--json", "--dir", projDir)
	if err != nil || stdout != plain {
		t.Fatalf("err %v, stdout changed: %v", err, stdout != plain)
	}
	if n := strings.Count(stderr, "trustedFolders"); n != 1 {
		t.Fatalf("notice %d times on stderr:\n%s", n, stderr)
	}
	for _, want := range []string{"hooks", "work gate", "Always trust"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("notice lacks %q:\n%s", want, stderr)
		}
	}
	if strings.Contains(stdout, "trustedFolders") {
		t.Fatal("notice on stdout")
	}
}

// F-0638 crit. 6: silent when trusted, unknown, without the hooks file, for a
// hook command, and when the session's Copilot layer is live (the hooks ran).
func TestCopilotTrustNoticeQuiet(t *testing.T) {
	quiet := func(t *testing.T, projDir string, args ...string) {
		t.Helper()
		_, stderr, _ := execCerneSplit(t, append(args, "--dir", projDir)...)
		if strings.Contains(stderr, "trustedFolders") {
			t.Fatalf("notice printed:\n%s", stderr)
		}
	}
	t.Run("trusted", func(t *testing.T) {
		projDir, _, _ := copilotShell(t, "")
		real, _ := filepath.EvalSymlinks(projDir)
		if err := os.WriteFile(filepath.Join(os.Getenv("COPILOT_HOME"), "config.json"), []byte(`{"trustedFolders":["`+real+`"]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		quiet(t, projDir, "next")
	})
	t.Run("unknown", func(t *testing.T) {
		projDir, _, _ := copilotShell(t, "")
		quiet(t, projDir, "next")
	})
	t.Run("no hooks file", func(t *testing.T) {
		projDir, _, _ := copilotShell(t, untrustedCfg)
		if err := os.Remove(filepath.Join(projDir, ".github", "hooks", "cerne.json")); err != nil {
			t.Fatal(err)
		}
		quiet(t, projDir, "next")
	})
	t.Run("hook command", func(t *testing.T) {
		projDir, _, _ := copilotShell(t, untrustedCfg)
		quiet(t, projDir, "hook", "install", "--provider", "codex")
	})
	t.Run("layer live", func(t *testing.T) {
		projDir, _, cacheDir := copilotShell(t, untrustedCfg)
		markCopilotLayer(cacheDir, "sess-1")
		quiet(t, projDir, "next")
	})
}

func copilotDirState(t *testing.T, cp string) (names []string, cfg []byte, mtime int64) {
	t.Helper()
	err := filepath.WalkDir(cp, func(p string, d os.DirEntry, err error) error {
		if err == nil {
			names = append(names, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = os.ReadFile(filepath.Join(cp, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(cp, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return names, cfg, info.ModTime().UnixNano()
}

// F-0638 crit. 3: the install, the harness and a command on the agent shell
// only read the Copilot folder.
func TestCopilotTrustReadOnly(t *testing.T) {
	projDir, cp, _ := copilotShell(t, untrustedCfg)
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(cp, "config.json"), past, past); err != nil {
		t.Fatal(err)
	}
	names0, cfg0, mt0 := copilotDirState(t, cp)
	for _, args := range [][]string{
		{"hook", "install", "--provider", "copilot", "--dir", projDir},
		{"harness", "--dir", projDir},
		{"next", "--dir", projDir},
	} {
		if _, stderr, err := execCerneSplit(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr)
		}
	}
	names1, cfg1, mt1 := copilotDirState(t, cp)
	if !reflect.DeepEqual(names0, names1) || !bytes.Equal(cfg0, cfg1) || mt0 != mt1 {
		t.Fatalf("the Copilot folder changed: %v -> %v, mtime %v -> %v", names0, names1, mt0, mt1)
	}
}

// F-0638 crit. 6: the fix sits in the first 80 characters of the line, where
// a narrow agent pane still shows it without scrolling sideways (Gauntlet
// round 1: the Copilot app cut the line before its "Fix:").
func TestCopilotTrustNoticeFixFirst(t *testing.T) {
	projDir, _, _ := copilotShell(t, untrustedCfg)
	t.Setenv("COPILOT_CLI", "1")
	_, stderr, err := execCerneSplit(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var line string
	for _, l := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(l, "cerne: Copilot does not trust this folder.") {
			line = l
		}
	}
	end := strings.Index(line, `"Always trust"`)
	if end < 0 || end+len(`"Always trust"`) > 80 || !strings.HasPrefix(line, "cerne: Copilot does not trust this folder.") {
		t.Fatalf("the fix must come first, within 80 characters:\n%s", line)
	}
}

// F-0638 crit. 6: no line of the notice is cut in a narrow agent pane, so the
// list of what is off is read without scrolling (Gauntlet round 2).
func TestCopilotTrustNoticeShortLines(t *testing.T) {
	projDir, _, _ := copilotShell(t, untrustedCfg)
	t.Setenv("COPILOT_CLI", "1")
	_, stderr, err := execCerneSplit(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(stderr, "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "cerne: Copilot does not trust this folder.") {
			start = i
		}
	}
	if start < 0 || start+3 > len(lines) {
		t.Fatalf("no three-line notice in:\n%s", stderr)
	}
	notice := lines[start : start+3]
	for _, l := range notice {
		if n := len([]rune(l)); n > 80 {
			t.Errorf("line of %d characters, over 80: %q", n, l)
		}
	}
	if !strings.Contains(notice[1], "live board, work gate, session binding, end-of-turn reminder") {
		t.Errorf("the second line must list what is off:\n%s", strings.Join(notice, "\n"))
	}
}
