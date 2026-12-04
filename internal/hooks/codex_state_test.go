package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0563 crit. 1, 2, 3, 4: CodexSandboxState checks the folders cerne needs
// (sandboxPaths, portable and machine-specific) against the "write" folders of
// the cerne profile in the project's .codex/config.toml and in the user's
// $CODEX_HOME/config.toml (~/.codex by default), the same union rule as
// CursorSandboxState.
func TestCodexSandboxState(t *testing.T) {
	profile := func(paths ...string) string {
		return "default_permissions = \"cerne\"\n\n" + codexProfileTables(paths, false)
	}
	write := func(t *testing.T, path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// machineProject: a backend outside the home, so the install writes nothing
	// to the project and the folders split into portable (cache) and machine.
	machineProject := func(t *testing.T) (proj, home string, portable, machine []string) {
		t.Helper()
		proj, home = codexProject(t, "x")
		backend := filepath.Join(t.TempDir(), "demo.git")
		bareRepo(t, backend)
		write(t, filepath.Join(proj, ".cernerc"), "project_id = \"demo\"\nbackend = \""+backend+"\"\n")
		portable, machine, _, err := sandboxPaths(proj)
		if err != nil || len(portable) == 0 || len(machine) == 0 {
			t.Fatalf("fixture: portable %v, machine %v, err %v", portable, machine, err)
		}
		return proj, home, portable, machine
	}
	projFile := func(proj string) string { return filepath.Join(proj, ".codex", "config.toml") }
	userFile := func(home string) string { return filepath.Join(home, ".codex", "config.toml") }

	t.Run("crit. 2: no .cernerc needs nothing", func(t *testing.T) {
		_, _ = codexProject(t, "x")
		if got := CodexSandboxState(t.TempDir()); got != FileOK {
			t.Errorf("= %q, want ok", got)
		}
	})
	t.Run("crit. 3: a folder needed and no profile anywhere", func(t *testing.T) {
		proj, _ := codexProject(t, "git@example.com:o/r.git")
		t.Setenv("CODEX_HOME", "")
		if got := CodexSandboxState(proj); got != FileMissing {
			t.Errorf("no files = %q, want missing", got)
		}
		write(t, projFile(proj), "model = \"gpt-x\"\n") // a config with no cerne profile
		if got := CodexSandboxState(proj); got != FileMissing {
			t.Errorf("config without the profile = %q, want missing", got)
		}
	})
	t.Run("crit. 2: the explicit install opens everything", func(t *testing.T) {
		proj, _ := codexProject(t, "git@example.com:o/r.git")
		t.Setenv("CODEX_HOME", "")
		if _, err := InstallNetwork(proj, false, ProviderCodex); err != nil {
			t.Fatal(err)
		}
		if got := CodexSandboxState(proj); got != FileOK {
			t.Errorf("= %q, want ok", got)
		}
	})
	t.Run("crit. 4: the .cernerc backend changed after the install", func(t *testing.T) {
		proj, home := codexProject(t, "git@example.com:o/r.git")
		t.Setenv("CODEX_HOME", "")
		if _, err := InstallNetwork(proj, false, ProviderCodex); err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(home, "other.git")
		bareRepo(t, other)
		write(t, filepath.Join(proj, ".cernerc"), "project_id = \"demo\"\nbackend = \""+other+"\"\n")
		if got := CodexSandboxState(proj); got != FileDivergent {
			t.Errorf("= %q, want divergent", got)
		}
	})
	t.Run("crit. 4: the project file is not TOML", func(t *testing.T) {
		proj, _ := codexProject(t, "git@example.com:o/r.git")
		t.Setenv("CODEX_HOME", "")
		write(t, projFile(proj), "this is = = not toml\n")
		if got := CodexSandboxState(proj); got != FileDivergent {
			t.Errorf("= %q, want divergent", got)
		}
	})
	t.Run("crit. 4: a folder granted read, not write", func(t *testing.T) {
		proj, _ := codexProject(t, "git@example.com:o/r.git")
		t.Setenv("CODEX_HOME", "")
		portable, _, _, _ := sandboxPaths(proj)
		write(t, projFile(proj), "[permissions.cerne.filesystem]\n\""+portable[0]+"\" = \"read\"\n\""+portable[1]+"\" = \"write\"\n")
		if got := CodexSandboxState(proj); got != FileDivergent {
			t.Errorf("= %q, want divergent", got)
		}
	})
	t.Run("crit. 1: dotted keys parse like the table form", func(t *testing.T) {
		proj, _ := codexProject(t, "git@example.com:o/r.git")
		t.Setenv("CODEX_HOME", "")
		portable, _, _, _ := sandboxPaths(proj)
		write(t, projFile(proj), "[permissions.cerne]\nfilesystem.\""+portable[0]+"\" = \"write\"\nfilesystem.\""+portable[1]+"\" = \"write\"\n")
		if got := CodexSandboxState(proj); got != FileOK {
			t.Errorf("= %q, want ok", got)
		}
	})
	t.Run("crit. 1, 3: machine folder, nothing written anywhere", func(t *testing.T) {
		proj, _, _, _ := machineProject(t)
		t.Setenv("CODEX_HOME", "")
		if _, err := InstallNetwork(proj, false, ProviderCodex); err != nil {
			t.Fatal(err)
		}
		if got := CodexSandboxState(proj); got != FileMissing {
			t.Errorf("= %q, want missing", got)
		}
	})
	t.Run("crit. 1, 2: machine folder, the printed block merged into the user file", func(t *testing.T) {
		proj, home, portable, machine := machineProject(t)
		t.Setenv("CODEX_HOME", "")
		write(t, userFile(home), profile(append(append([]string(nil), portable...), machine...)...))
		if got := CodexSandboxState(proj); got != FileOK {
			t.Errorf("= %q, want ok", got)
		}
		write(t, userFile(home), profile(portable...)) // the machine folder left out
		if got := CodexSandboxState(proj); got != FileDivergent {
			t.Errorf("machine folder left out = %q, want divergent", got)
		}
	})
	t.Run("crit. 1, 2: half in the project, half in the user file", func(t *testing.T) {
		proj, home, portable, machine := machineProject(t)
		t.Setenv("CODEX_HOME", "")
		write(t, projFile(proj), profile(portable...))
		write(t, userFile(home), profile(machine...))
		if got := CodexSandboxState(proj); got != FileOK {
			t.Errorf("= %q, want ok", got)
		}
	})
	t.Run("crit. 1: the user file lives in CODEX_HOME", func(t *testing.T) {
		proj, home, portable, machine := machineProject(t)
		codexHome := t.TempDir()
		t.Setenv("CODEX_HOME", codexHome)
		all := append(append([]string(nil), portable...), machine...)
		write(t, userFile(home), profile(all...)) // not read: CODEX_HOME wins
		if got := CodexSandboxState(proj); got != FileMissing {
			t.Errorf("profile only in ~/.codex with CODEX_HOME set = %q, want missing", got)
		}
		write(t, filepath.Join(codexHome, "config.toml"), profile(all...))
		if got := CodexSandboxState(proj); got != FileOK {
			t.Errorf("profile in CODEX_HOME = %q, want ok", got)
		}
	})
	t.Run("crit. 4: an unreadable project file fails open", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads any file")
		}
		proj, _ := codexProject(t, "git@example.com:o/r.git")
		t.Setenv("CODEX_HOME", "")
		write(t, projFile(proj), "model = \"gpt-x\"\n")
		if err := os.Chmod(projFile(proj), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(projFile(proj), 0o644) })
		if got := CodexSandboxState(proj); got != FileOK {
			t.Errorf("= %q, want ok", got)
		}
	})
}
