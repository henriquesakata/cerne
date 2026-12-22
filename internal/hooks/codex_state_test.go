package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// F-0563 crit. 8: the fix the harness item names really fixes a divergent
// block. The explicit install adds the folders the cerne profile lacks (the
// .cernerc backend changed) to [permissions.cerne.filesystem], keeps the
// folders and the user lines already there, and a second run changes nothing.
func TestInstallCodexSandboxAddsMissingFolders(t *testing.T) {
	proj, home := codexProject(t, "git@example.com:o/r.git")
	t.Setenv("CODEX_HOME", "")
	if _, err := InstallNetwork(proj, false, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(proj, ".codex", "config.toml")
	raw, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(raw, []byte("\n[mcp_servers.foo]\ncommand = \"foo\"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(home, "other.git")
	bareRepo(t, other)
	if err := os.WriteFile(filepath.Join(proj, ".cernerc"), []byte("project_id = \"demo\"\nbackend = \""+other+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := CodexSandboxState(proj); got != FileDivergent {
		t.Fatalf("fixture: state %q, want divergent", got)
	}

	rs, err := InstallNetwork(proj, false, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	var r Result
	for _, x := range rs {
		if x.Asset == codexSandboxAsset {
			r = x
		}
	}
	if r.Status != StatusUpdated || !strings.Contains(r.Note, "added to [permissions.cerne.filesystem]: ~/other.git") {
		t.Errorf("result = %+v, want updated naming the added folder", r)
	}
	c, got := readCodexCfg(t, proj)
	for _, want := range []string{"~/other.git", "~/Library/Caches/cerne/demo", "~/.cache/cerne/demo"} {
		if c.Permissions["cerne"].Filesystem[want] != "write" {
			t.Errorf("filesystem missing %q:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "[mcp_servers.foo]\ncommand = \"foo\"") || strings.Count(got, codexSandboxMarker) != 1 {
		t.Errorf("user lines or the single block lost:\n%s", got)
	}
	if st := CodexSandboxState(proj); st != FileOK {
		t.Errorf("state after the fix = %q, want ok", st)
	}
	if _, err := InstallNetwork(proj, false, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(path); string(again) != got {
		t.Errorf("second run changed the file:\n%s\n---\n%s", got, again)
	}
	// Renewal still writes nothing (F-0562).
	if err := os.WriteFile(filepath.Join(proj, ".cernerc"), []byte("project_id = \"demo2\"\nbackend = \"git@example.com:o/r.git\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(proj, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(path); string(after) != got {
		t.Errorf("renewal widened the block:\n%s", after)
	}
}

// F-0563 crit. 8: a missing folder and the network requested on an existing
// block land in one write; a profile written without the filesystem table
// header is left untouched and the folders are named for a manual edit.
func TestInstallCodexSandboxAddsFoldersWithNetworkOrSkips(t *testing.T) {
	proj, home := codexProject(t, "git@example.com:o/r.git")
	t.Setenv("CODEX_HOME", "")
	if _, err := InstallNetwork(proj, false, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(home, "other.git")
	bareRepo(t, other)
	if err := os.WriteFile(filepath.Join(proj, ".cernerc"), []byte("project_id = \"demo\"\nbackend = \""+other+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallNetwork(proj, true, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	c, raw := readCodexCfg(t, proj)
	if c.Permissions["cerne"].Filesystem["~/other.git"] != "write" {
		t.Errorf("folder not added:\n%s", raw)
	}
	if en, ok := codexNetEnabled(t, raw); !ok || !en {
		t.Errorf("network not added:\n%s", raw)
	}

	path := filepath.Join(proj, ".codex", "config.toml")
	dotted := codexSandboxMarker + "\ndefault_permissions = \"cerne\"\n\n[permissions.cerne]\nextends = \":workspace\"\nfilesystem.\"~/.cache/cerne/demo\" = \"write\"\n"
	if err := os.WriteFile(path, []byte(dotted), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := InstallNetwork(proj, false, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != dotted {
		t.Errorf("a profile without the table header was edited:\n%s", got)
	}
	for _, r := range rs {
		if r.Asset == codexSandboxAsset && (r.Status != StatusSkipped || !strings.Contains(r.Note, "~/other.git")) {
			t.Errorf("result = %+v, want skipped naming the folders to add", r)
		}
	}
}

// The first write of the block names the folders it opens, as the Cursor
// install does, so the reader of the fix knows what changed.
func TestInstallCodexSandboxNamesTheFoldersItOpens(t *testing.T) {
	proj, _ := codexProject(t, "git@example.com:o/r.git")
	rs, err := InstallNetwork(proj, false, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.Asset == codexSandboxAsset {
			if want := "added to [permissions.cerne.filesystem]: ~/Library/Caches/cerne/demo, ~/.cache/cerne/demo"; r.Note != want {
				t.Errorf("note = %q, want %q", r.Note, want)
			}
			return
		}
	}
	t.Fatal("no sandbox result")
}

// F-0563 crit. 8 (critic #2): a folder the cerne profile already grants with
// another mode is named for a manual edit; the install never writes a second
// key for it (invalid TOML) nor changes the user's mode.
func TestInstallCodexSandboxNamesAFolderGrantedRead(t *testing.T) {
	proj, _ := codexProject(t, "git@example.com:o/r.git")
	if _, err := InstallNetwork(proj, false, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(proj, ".codex", "config.toml")
	raw, _ := os.ReadFile(path)
	body := strings.Replace(string(raw), "\"~/.cache/cerne/demo\" = \"write\"", "\"~/.cache/cerne/demo\" = \"read\"", 1)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	rs, err := InstallNetwork(proj, false, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Errorf("file changed:\n%s", got)
	}
	for _, r := range rs {
		if r.Asset == codexSandboxAsset && (r.Status != StatusSkipped || !strings.Contains(r.Note, `~/.cache/cerne/demo is "read"`)) {
			t.Errorf("result = %+v, want skipped naming the folder and its mode", r)
		}
	}
}

// Critic #3: merging into an existing file keeps its mode and follows a
// symlinked config.toml, as the network append did before.
func TestInstallCodexSandboxMergeKeepsModeAndSymlink(t *testing.T) {
	proj, home := codexProject(t, "git@example.com:o/r.git")
	if _, err := InstallNetwork(proj, false, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(proj, ".codex", "config.toml")
	real := filepath.Join(t.TempDir(), "dotfiles-config.toml")
	raw, _ := os.ReadFile(path)
	if err := os.WriteFile(real, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(home, "other.git")
	bareRepo(t, other)
	if err := os.WriteFile(filepath.Join(proj, ".cernerc"), []byte("project_id = \"demo\"\nbackend = \""+other+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallNetwork(proj, false, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("symlink replaced by a regular file (%v)", err)
	}
	got, _ := os.ReadFile(real)
	if !strings.Contains(string(got), `"~/other.git" = "write"`) {
		t.Errorf("folder not added through the symlink:\n%s", got)
	}
	if fi, _ := os.Stat(real); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600 kept", fi.Mode().Perm())
	}
}

// F-0662 crit. 3
func TestCodexHooksState(t *testing.T) {
	proj := t.TempDir()
	path := filepath.Join(proj, ".codex", "hooks.json")
	check := func(step, want string) {
		t.Helper()
		if got := CodexHooksState(proj); got != want {
			t.Errorf("%s: state %q, want %q", step, got, want)
		}
	}
	check("absent", FileMissing)
	writeFile(t, path, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"make lint"}]}]}}`)
	check("only the team's hooks", FileMissing)
	writeFile(t, path, "{not json")
	check("invalid JSON", FileDivergent)
	writeFile(t, path, `{"hooks":[]}`)
	check("hooks of another type", FileDivergent)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	installCodex(proj, false, false)
	check("after the install", FileOK)

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc["hooks"], "SubagentStart")
	cut, _ := json.Marshal(doc)
	writeFile(t, path, string(cut))
	check("without SubagentStart", FileDivergent)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil { // unreadable fails open
		t.Fatal(err)
	}
	check("unreadable", FileOK)
}

// F-0662 crit. 3: Gemini's hook file and the two environment files follow the
// rules of the install that writes them.
func TestGeminiAndEnvStates(t *testing.T) {
	proj := t.TempDir()
	check := func(step string, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: state %q, want %q", step, got, want)
		}
	}
	check("gemini hooks absent", GeminiHooksState(proj), FileMissing)
	check("gemini env absent", GeminiEnvState(proj), FileMissing)
	check("codex env absent", CodexEnvState(proj), FileMissing)

	writeFile(t, filepath.Join(proj, ".gemini", ".env"), "CERNE_ACTOR=agent\n")
	check("gemini env without provider", GeminiEnvState(proj), FileMissing)
	writeFile(t, filepath.Join(proj, ".codex", "config.toml"), "model = \"x\"\n")
	check("codex config the install skips", CodexEnvState(proj), FileDivergent)

	if err := os.Remove(filepath.Join(proj, ".codex", "config.toml")); err != nil {
		t.Fatal(err)
	}
	installCodex(proj, false, false)
	installGemini(proj)
	check("gemini hooks installed", GeminiHooksState(proj), FileOK)
	check("gemini env installed", GeminiEnvState(proj), FileOK)
	check("codex env installed", CodexEnvState(proj), FileOK)
}

// F-0662 crit. 1
func TestDetectionPaths(t *testing.T) {
	for _, p := range append([]Provider{ProviderClaude}, AgentProviders()...) {
		paths := DetectionPaths(p)
		if len(paths) == 0 {
			t.Errorf("%s: no detection path", p)
			continue
		}
		proj := t.TempDir()
		if Detected(proj, p) {
			t.Errorf("%s detected in an empty project", p)
		}
		first := filepath.Join(proj, filepath.FromSlash(paths[0]))
		if p == ProviderCopilot {
			writeFile(t, first, "x\n")
		} else if err := os.MkdirAll(first, 0o755); err != nil {
			t.Fatal(err)
		}
		if !Detected(proj, p) {
			t.Errorf("%s not detected with %s present", p, paths[0])
		}
	}
	if got := DetectionPaths(ProviderCodex); len(got) != 1 || got[0] != ".codex/" {
		t.Errorf("codex paths %v", got)
	}
	if got := DetectionPaths(ProviderCopilot); len(got) != 4 {
		t.Errorf("copilot paths %v", got)
	}
}

// F-0662 crit. 4: the trust step shows the table the install prints.
func TestCodexTrustSnippet(t *testing.T) {
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("[projects.%q]\ntrust_level = \"trusted\"\n", real)
	if got := CodexTrustSnippet(dir); got != want {
		t.Errorf("snippet %q, want %q", got, want)
	}
}
