package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
