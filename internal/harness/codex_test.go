package harness

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

const codexSandboxItemName = "codex: sandbox profile"

// codexHarnessProject: a fixture HOME and a project with a .cernerc whose
// backend is remote, so cerne needs only its cache folder opened.
func codexHarnessProject(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CERNE_CACHE_DIR", "")
	t.Setenv("XDG_CACHE_HOME", "")
	proj := t.TempDir()
	writeFile(t, filepath.Join(proj, ".cernerc"), "project_id = \"demo\"\nbackend = \"git@example.com:o/r.git\"\n")
	return proj
}

// TestCodexSandboxItem (F-0563 crit. 5): with Codex detected, the inventory
// lists the sandbox profile with its state, path and fix.
func TestCodexSandboxItem(t *testing.T) { // F-0563 crit. 5
	proj := codexHarnessProject(t)
	if err := os.MkdirAll(filepath.Join(proj, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		it, ok := findItem(Inspect(Options{ProjDir: proj}), "providers", codexSandboxItemName)
		if !ok {
			t.Fatalf("item %q absent (want %s)", codexSandboxItemName, want)
		}
		if it.State != want {
			t.Errorf("state %q, want %q", it.State, want)
		}
		if it.Path != ".codex/config.toml" {
			t.Errorf("path %q", it.Path)
		}
		wantFix := ""
		if want != StateOK {
			wantFix = "cerne hook install --provider codex"
		}
		if it.Fix != wantFix {
			t.Errorf("fix %q, want %q", it.Fix, wantFix)
		}
		if len(it.Consumers) != 1 || it.Consumers[0] != "codex" {
			t.Errorf("consumers %v, want [codex]", it.Consumers)
		}
	}

	check(StateMissing)

	if _, err := hooks.InstallNetwork(proj, false, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	check(StateOK)

	writeFile(t, filepath.Join(proj, ".codex", "config.toml"), "this is = = not toml\n")
	check(StateDivergent)
}

// TestCodexSandboxItemOmittedWhenNothingNeeded (F-0563 crit. 5): no .cernerc
// means no folder to open; with no project file there is nothing to report.
func TestCodexSandboxItemOmittedWhenNothingNeeded(t *testing.T) { // F-0563 crit. 5
	t.Setenv("HOME", t.TempDir())
	proj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proj, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := findItem(Inspect(Options{ProjDir: proj}), "providers", codexSandboxItemName); ok {
		t.Fatal("sandbox item listed for a project that needs no folder and has no config.toml")
	}
}

// TestCodexSandboxItemAbsentWhenNotDetected (F-0563 crit. 7): no .codex dir,
// no item.
func TestCodexSandboxItemAbsentWhenNotDetected(t *testing.T) { // F-0563 crit. 7
	proj := codexHarnessProject(t)
	if _, ok := findItem(Inspect(Options{ProjDir: proj}), "providers", codexSandboxItemName); ok {
		t.Fatal("codex sandbox item listed for a project without .codex/")
	}
}

// codexAsset returns one row of the Codex install from the inventory.
func codexAsset(t *testing.T, proj, name string) Item {
	t.Helper()
	for _, it := range providerAssets(Options{ProjDir: proj}, hooks.ProviderCodex, nil) {
		if it.Name == name {
			return it
		}
	}
	t.Fatalf("asset %q absent", name)
	return Item{}
}

// TestCodexAssets: every file cerne delivers and Codex reads, with its real
// state, path, scope and repair. F-0662 crit. 3
func TestCodexAssets(t *testing.T) {
	const (
		fixHook  = "cerne hook install --provider codex"
		fixSkill = "cerne skill install --provider codex"
	)
	paths := map[string]string{
		"codex: hooks file":        ".codex/hooks.json",
		"codex: shell environment": ".codex/config.toml",
		"codex: skill":             ".agents/skills/cerne-authoring/SKILL.md",
		"codex: AGENTS.md pointer": "AGENTS.md",
		"codex: sandbox profile":   ".codex/config.toml",
	}
	check := func(t *testing.T, proj, name, state, fix string) Item {
		t.Helper()
		it := codexAsset(t, proj, name)
		if it.State != state || it.Fix != fix || it.Path != paths[name] || it.Origin != OriginProject {
			t.Errorf("%s: %+v, want state %q fix %q path %q origin project", name, it, state, fix, paths[name])
		}
		return it
	}
	install := func(t *testing.T, proj string) {
		t.Helper()
		if _, err := hooks.InstallNetwork(proj, false, hooks.ProviderCodex); err != nil {
			t.Fatal(err)
		}
		skills.Install(proj, hooks.ProviderCodex)
	}

	t.Run("absent", func(t *testing.T) {
		proj := codexHarnessProject(t)
		check(t, proj, "codex: hooks file", StateMissing, fixHook)
		check(t, proj, "codex: shell environment", StateMissing, fixHook)
		check(t, proj, "codex: skill", StateMissing, fixSkill)
		check(t, proj, "codex: AGENTS.md pointer", StateMissing, fixSkill)
		it := check(t, proj, "codex: sandbox profile", StateMissing, fixHook)
		if !strings.Contains(it.Detail, "CODEX_HOME") {
			t.Errorf("sandbox detail %q does not say the user's file was read", it.Detail)
		}
		for _, it := range Inspect(Options{ProjDir: proj}).Classes {
			if it.Name == "providers" && len(it.Items) != 0 {
				t.Errorf("providers rows of an undetected agent: %+v", it.Items)
			}
		}
	})
	t.Run("partial", func(t *testing.T) {
		proj := codexHarnessProject(t)
		writeFile(t, filepath.Join(proj, ".codex", "hooks.json"), `{"hooks":{"Stop":[{"hooks":[{"command":"cerne hook stop-check --format codex"}]}]}}`)
		check(t, proj, "codex: hooks file", StateDivergent, fixHook)
		check(t, proj, "codex: skill", StateMissing, fixSkill)
	})
	t.Run("Stop of an older release", func(t *testing.T) { // B-0145
		proj := codexHarnessProject(t)
		install(t, proj)
		path := filepath.Join(proj, ".codex", "hooks.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, strings.Replace(string(raw), "stop-check --format codex", "stop-check", 1))
		check(t, proj, "codex: hooks file", StateDivergent, fixHook)
		install(t, proj)
		check(t, proj, "codex: hooks file", StateOK, "")
	})
	t.Run("whole", func(t *testing.T) {
		proj := codexHarnessProject(t)
		install(t, proj)
		for name := range paths {
			check(t, proj, name, StateOK, "")
		}
		if it, ok := findItem(Inspect(Options{ProjDir: proj}), "providers", "codex: hooks file"); !ok || it.Consumers[0] != "codex" {
			t.Errorf("detected codex lacks the hooks row in providers: %+v", it)
		}
	})
	t.Run("divergent", func(t *testing.T) {
		proj := codexHarnessProject(t)
		install(t, proj)
		writeFile(t, filepath.Join(proj, ".codex", "hooks.json"), "{")
		writeFile(t, filepath.Join(proj, ".agents", "skills", "cerne-authoring", "SKILL.md"), "old\n")
		it := check(t, proj, "codex: hooks file", StateDivergent, fixHook)
		if !strings.Contains(it.Detail, "repair the file") {
			t.Errorf("detail %q", it.Detail)
		}
		check(t, proj, "codex: skill", StateDivergent, fixSkill)
	})
	t.Run("shared", func(t *testing.T) { // only Droid installed
		proj := codexHarnessProject(t)
		skills.Install(proj, hooks.ProviderDroid)
		check(t, proj, "codex: skill", StateOK, "")
		check(t, proj, "codex: AGENTS.md pointer", StateOK, "")
		check(t, proj, "codex: hooks file", StateMissing, fixHook)
	})
	t.Run("config.toml the install skips", func(t *testing.T) {
		proj := codexHarnessProject(t)
		writeFile(t, filepath.Join(proj, ".codex", "config.toml"), "model = \"x\"\n")
		it := codexAsset(t, proj, "codex: shell environment")
		if it.State != StateBroken || !strings.Contains(it.Fix, "CERNE_PROVIDER") {
			t.Errorf("%+v, want broken with the lines to add", it)
		}
	})
	t.Run("AGENTS.override.md", func(t *testing.T) {
		proj := codexHarnessProject(t)
		install(t, proj)
		writeFile(t, filepath.Join(proj, "AGENTS.override.md"), "  \n")
		check(t, proj, "codex: AGENTS.md pointer", StateOK, "")
		writeFile(t, filepath.Join(proj, "AGENTS.override.md"), "# mine\n")
		it := codexAsset(t, proj, "codex: AGENTS.md pointer")
		if it.State != StateBroken || !strings.Contains(it.Fix, ".agents/skills/cerne-authoring/SKILL.md") {
			t.Errorf("%+v, want broken with the guide path to add", it)
		}
		writeFile(t, filepath.Join(proj, "AGENTS.override.md"), "see .agents/skills/cerne-authoring/SKILL.md\n")
		check(t, proj, "codex: AGENTS.md pointer", StateOK, "")
	})
}

// TestGeminiAssets: Gemini gains the four rows of its install. F-0662 crit. 3
func TestGeminiAssets(t *testing.T) {
	proj := codexHarnessProject(t)
	rows := providerAssets(Options{ProjDir: proj}, hooks.ProviderGemini, nil)
	var got []string
	for _, it := range rows {
		got = append(got, it.Name+" "+it.State+" "+it.Fix)
	}
	want := []string{
		"gemini: hooks file missing cerne hook install --provider gemini",
		"gemini: shell environment missing cerne hook install --provider gemini",
		"gemini: skill missing cerne skill install --provider gemini",
		"gemini: GEMINI.md pointer missing cerne skill install --provider gemini",
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows:\n%q\nwant:\n%q", got, want)
	}
}

// TestAgentsSkillCopyState: the .agents/skills copy cerne manages is compared
// with the embed, not listed as unmanaged. F-0662 crit. 3
func TestAgentsSkillCopyState(t *testing.T) {
	proj := codexHarnessProject(t)
	skills.Install(proj, hooks.ProviderCodex)
	find := func() Item {
		for _, c := range Inspect(Options{ProjDir: proj}).Classes {
			for _, it := range c.Items {
				if c.Name == "skills" && it.Name == "cerne-authoring" && strings.Contains(filepath.ToSlash(it.Path), ".agents/") {
					return it
				}
			}
		}
		t.Fatal("no .agents copy")
		return Item{}
	}
	if it := find(); it.State != StateOK {
		t.Errorf("fresh copy: %+v", it)
	}
	writeFile(t, filepath.Join(proj, ".agents", "skills", "cerne-authoring", "SKILL.md"), "old\n")
	if it := find(); it.State != StateDivergent || it.Fix == "" {
		t.Errorf("stale copy: %+v", it)
	}
}
