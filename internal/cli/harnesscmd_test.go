package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/harness"
	"github.com/henriquesakata/cerne/internal/hooks"
)

// cerne harness --json returns the same inventory shape the endpoint serves
// (F-0251 crit. 14); the table form lists the classes with states.
func TestHarnessCommand(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("HOME", t.TempDir()) // fixtures never read the developer's real ~
	if _, err := hooks.Install(projDir); err != nil {
		t.Fatal(err)
	}

	out, err := execCerne(t, "harness", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("harness --json: %v\noutput: %s", err, out)
	}
	var inv harness.Inventory
	if err := json.Unmarshal([]byte(out), &inv); err != nil {
		t.Fatalf("output is not the inventory JSON: %v\n%s", err, out)
	}
	var sawHooks bool
	for _, c := range inv.Classes {
		if c.Name == "hooks" && len(c.Items) > 0 {
			sawHooks = true
		}
	}
	if !sawHooks {
		t.Errorf("inventory without hooks items:\n%s", out)
	}

	out, err = execCerne(t, "harness", "--dir", projDir)
	if err != nil {
		t.Fatalf("harness: %v\noutput: %s", err, out)
	}
	for _, want := range []string{"harness inventory", "hooks", "cerne-register-reminder.sh", "ok"} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q:\n%s", want, out)
		}
	}
}

// TestHarnessHuskyLayout (F-0360 crit. 12): in a repo with husky 9's layout
// (core.hooksPath=.husky/_, runner and stubs in .husky/_/, the project's hooks
// in .husky/<slot>), the harness gives ok to both git slots when those files
// call cerne, and missing without a Fix when they do not.
func TestHarnessHuskyLayout(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("HOME", t.TempDir())
	initGitRepo(t, projDir, "main")
	if out, err := exec.Command("git", "-C", projDir, "config", "core.hooksPath", ".husky/_").CombinedOutput(); err != nil {
		t.Fatalf("git config: %v\n%s", err, out)
	}
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(projDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(".husky/_/h", "#!/usr/bin/env sh\n[ \"${HUSKY-}\" = \"0\" ] && exit 0\nn=$(basename \"$0\")\ns=$(dirname \"$(dirname \"$0\")\")/$n\n[ ! -f \"$s\" ] && exit 0\nsh -e \"$s\" \"$@\"\n")
	write(".husky/_/commit-msg", "#!/usr/bin/env sh\n. \"$(dirname \"$0\")/h\"\n")
	write(".husky/_/prepare-commit-msg", "#!/usr/bin/env sh\n. \"$(dirname \"$0\")/h\"\n")
	write(".husky/commit-msg", "npx --no -- commitlint --edit \"$1\"\ncerne guard commit-msg \"$1\"\n")
	write(".husky/prepare-commit-msg", "cerne hook commit-trailer \"$1\"\n")

	slots := func() map[string]harness.Item {
		t.Helper()
		if out, err := execCerne(t, "hook", "install", "--dir", projDir); err != nil {
			t.Fatalf("hook install: %v\noutput: %s", err, out)
		}
		out, err := execCerne(t, "harness", "--json", "--dir", projDir)
		if err != nil {
			t.Fatalf("harness --json: %v\noutput: %s", err, out)
		}
		var inv harness.Inventory
		if err := json.Unmarshal([]byte(out), &inv); err != nil {
			t.Fatalf("output is not the inventory JSON: %v\n%s", err, out)
		}
		got := map[string]harness.Item{}
		for _, c := range inv.Classes {
			for _, it := range c.Items {
				if c.Name == "hooks" && (it.Name == "commit-msg" || it.Name == "prepare-commit-msg") {
					got[it.Name] = it
				}
			}
		}
		return got
	}

	for name, it := range slots() {
		if it.State != harness.StateOK || it.Path != filepath.Join(".husky", name) || it.Fix != "" {
			t.Errorf("%s with the invocation = %+v, want ok at .husky/%s", name, it, name)
		}
	}

	write(".husky/commit-msg", "npx --no -- commitlint --edit \"$1\"\n")
	if err := os.Remove(filepath.Join(projDir, ".husky", "prepare-commit-msg")); err != nil {
		t.Fatal(err)
	}
	got := slots()
	if len(got) != 2 {
		t.Fatalf("want both git slots, got %+v", got)
	}
	for name, it := range got {
		if it.State != harness.StateMissing || it.Fix != "" || !strings.Contains(it.Detail, "core.hooksPath=.husky/_") {
			t.Errorf("%s without the invocation = %+v, want missing, no Fix, the snippet", name, it)
		}
	}
}

// TestHarnessReadsCopilotHome (F-0624 crit. 3): COPILOT_HOME names the Copilot
// user layer; its hook files show up, its config.json never does, and without
// the variable the layer is <home>/.copilot.
// F-0624 crit. 3
func TestHarnessReadsCopilotHome(t *testing.T) {
	projDir, _, _ := setupProject(t)
	home, cp := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COPILOT_HOME", cp)
	const sentinel = "SENTINEL-LOGIN-TOKEN"
	if err := os.WriteFile(filepath.Join(cp, "config.json"), []byte(sentinel), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cp, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cp, "hooks", "mine.json"), []byte(`{"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "harness", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("harness --json: %v\n%s", err, out)
	}
	if !strings.Contains(out, "mine.json") || !strings.Contains(out, "copilot-user") {
		t.Errorf("COPILOT_HOME hook file not listed:\n%s", out)
	}
	if strings.Contains(out, sentinel) {
		t.Errorf("config.json of the Copilot home leaked:\n%s", out)
	}

	t.Setenv("COPILOT_HOME", "")
	if err := os.MkdirAll(filepath.Join(home, ".copilot", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".copilot", "hooks", "fallback.json"), []byte(`{"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = execCerne(t, "harness", "--json", "--dir", projDir)
	if err != nil || !strings.Contains(out, "fallback.json") {
		t.Errorf("<home>/.copilot not read without COPILOT_HOME (err %v):\n%s", err, out)
	}
}

// TestHarnessCoverageText: the table form says, per agent, the state, the
// counts, the assets and the steps of the --json payload, never a sum of the
// counts. F-0662 crit. 5
func TestHarnessCoverageText(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")

	raw, err := execCerne(t, "harness", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("harness --json: %v\n%s", err, raw)
	}
	var inv harness.Inventory
	if err := json.Unmarshal([]byte(raw), &inv); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "harness", "--dir", projDir)
	if err != nil {
		t.Fatalf("harness: %v\n%s", err, out)
	}
	_, text, found := strings.Cut(out, "\ncoverage by provider\n")
	if !found {
		t.Fatalf("no coverage section:\n%s", out)
	}
	states := map[string]string{
		harness.CoverageNotDetected: "not detected in project",
		harness.CoverageIncomplete:  "detected but incomplete",
		harness.CoverageConfigured:  "configured",
	}
	lines := strings.Split(text, "\n")
	for _, c := range inv.Coverage {
		var line string
		for _, l := range lines {
			if strings.HasPrefix(l, "  "+c.Provider+" ") {
				line = l
				break
			}
		}
		want := states[c.State]
		counts := fmt.Sprintf("%d installable, %d unsupported, %d from other surfaces", c.Counts.Installable, c.Counts.Unsupported, c.Counts.OtherSurfaces)
		if !strings.Contains(line, want) || !strings.Contains(line, counts) {
			t.Errorf("%s line %q, want %q and %q", c.Provider, line, want, counts)
		}
		// The paths close the line: the longest list pushes no count away.
		if paths := "looked for " + strings.Join(c.DetectedBy, ", "); strings.HasSuffix(line, paths) != (c.State == harness.CoverageNotDetected) {
			t.Errorf("%s line %q: the paths looked for close the line only when not detected (%q)", c.Provider, line, paths)
		}
		if c.Provider != "codex" {
			continue
		}
		_, rows, _ := strings.Cut(text, "\ncodex assets\n")
		rows, _, _ = strings.Cut(rows, "\n\n")
		detailed := 0
		for _, it := range c.Assets {
			if !strings.Contains(rows, it.Name) || !strings.Contains(rows, it.Path) {
				t.Errorf("asset %q missing:\n%s", it.Name, text)
			}
			// The reason of a row is in the row, when there is one.
			if it.Detail != "" {
				detailed++
				if !strings.Contains(rows, it.Detail) {
					t.Errorf("asset %q without its detail %q:\n%s", it.Name, it.Detail, rows)
				}
			}
		}
		if detailed == 0 {
			t.Error("no codex asset with a detail to show")
		}
		for i, s := range c.Steps {
			if !strings.Contains(text, fmt.Sprintf("  %d. %s", i+1, s.Text)) {
				t.Errorf("step %d %q missing:\n%s", i+1, s.Text, text)
			}
			for _, l := range strings.Split(strings.TrimSpace(s.Command), "\n") {
				if !strings.Contains(text, l) {
					t.Errorf("command line %q missing:\n%s", l, text)
				}
			}
		}
	}
}
