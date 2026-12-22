package harness

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

var everyProvider = append([]hooks.Provider{hooks.ProviderClaude}, hooks.AgentProviders()...)

// stateFixture is codexHarnessProject with its own HOME in the options.
func stateFixture(t *testing.T) Options {
	t.Helper()
	proj := codexHarnessProject(t)
	return Options{ProjDir: proj, Home: os.Getenv("HOME")}
}

// TestCoverageStates: detection by the paths the payload names, and the state
// that follows from the assets, for the six agents. F-0662 crit. 1
func TestCoverageStates(t *testing.T) {
	for _, p := range everyProvider {
		t.Run(string(p), func(t *testing.T) {
			opts := stateFixture(t)
			c := coverageOf(t, Inspect(opts), string(p))
			if c.State != CoverageNotDetected || c.Detected {
				t.Errorf("empty project: state %q detected %v", c.State, c.Detected)
			}
			if !slices.Equal(c.DetectedBy, hooks.DetectionPaths(p)) {
				t.Errorf("detectedBy %v", c.DetectedBy)
			}
			if len(c.DetectedBy) == 0 {
				t.FailNow()
			}
			first := filepath.Join(opts.ProjDir, filepath.FromSlash(c.DetectedBy[0]))
			if p == hooks.ProviderCopilot {
				writeFile(t, first, "x\n")
			} else if err := os.MkdirAll(first, 0o755); err != nil {
				t.Fatal(err)
			}
			if c := coverageOf(t, Inspect(opts), string(p)); c.State != CoverageIncomplete || !c.Detected {
				t.Errorf("folder alone: state %q detected %v", c.State, c.Detected)
			}
		})
	}
}

// TestParityRowsAreSupported: a row of the matrix says what the agent can
// host, not that cerne checked it in the project. F-0662 crit. 1
func TestParityRowsAreSupported(t *testing.T) {
	opts := stateFixture(t)
	for _, p := range hooks.AgentProviders() {
		dir := filepath.Join(opts.ProjDir, filepath.FromSlash(hooks.DetectionPaths(p)[0]))
		if p == hooks.ProviderCopilot {
			writeFile(t, dir, "x\n")
		} else if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	inv := Inspect(opts)
	for _, row := range hooks.ParityRows() {
		for _, p := range hooks.AgentProviders() {
			it, ok := findItem(inv, "providers", string(p)+": "+row.Capability)
			if !ok {
				t.Fatalf("%s: row %q absent", p, row.Capability)
			}
			want := StateSupported
			if deg, _ := row.Degraded(p); deg {
				want = StateDegraded
			}
			if it.State != want {
				t.Errorf("%s: %q state %q, want %q", p, row.Capability, it.State, want)
			}
		}
	}
}

// TestCoverageSplitsGaps: installable gaps all have a command, unsupported ones
// none, and the three counts are the three kinds of gap. F-0662 crit. 2
func TestCoverageSplitsGaps(t *testing.T) {
	opts := stateFixture(t)
	writeFile(t, filepath.Join(opts.ProjDir, "CLAUDE.md"), "# p\n")
	writeFile(t, filepath.Join(opts.Home, ".claude", "skills", "mine", "SKILL.md"), "# m\n")
	for _, c := range Inspect(opts).Coverage {
		var n Counts
		for _, g := range c.Gaps {
			switch {
			case g.Kind == StateMissing:
				n.Installable++
				if !strings.HasPrefix(g.Fix, "cerne ") {
					t.Errorf("%s: installable %q without a command: %q", c.Provider, g.Name, g.Fix)
				}
			case g.Fix != "":
				t.Errorf("%s: degraded %q offers %q", c.Provider, g.Name, g.Fix)
			case g.Class == "providers":
				n.Unsupported++
			default:
				n.OtherSurfaces++
			}
		}
		if c.Counts != n {
			t.Errorf("%s: counts %+v, gaps say %+v", c.Provider, c.Counts, n)
		}
	}
}

// runSteps does what the "run" steps say, through the installers the commands
// call.
func runSteps(t *testing.T, proj string, steps []Step) {
	t.Helper()
	for _, s := range steps {
		if s.Kind != StepRun {
			continue
		}
		words := strings.Fields(s.Command)
		var p hooks.Provider
		if len(words) == 5 && words[3] == "--provider" {
			p = hooks.Provider(words[4])
		} else if len(words) != 3 {
			t.Fatalf("unexpected command %q", s.Command)
		}
		var err error
		switch words[1] {
		case "hook":
			if p == "" {
				_, err = hooks.InstallNetwork(proj, false, hooks.DefaultProviders(proj)...)
			} else {
				_, err = hooks.InstallNetwork(proj, false, p)
			}
		case "skill":
			if p == "" {
				_, err = skills.InstallAgents(proj, hooks.DefaultProviders(proj)...)
			} else {
				_, err = skills.InstallAgents(proj, p)
			}
		}
		if err != nil {
			t.Fatalf("%s: %v", s.Command, err)
		}
	}
}

// TestCodexStepsRepairTheCard: running what the steps say leaves the card
// configured. F-0662 crit. 4
func TestCodexStepsRepairTheCard(t *testing.T) {
	for _, p := range everyProvider {
		t.Run(string(p), func(t *testing.T) {
			opts := stateFixture(t)
			if out, err := exec.Command("git", "init", "-q", opts.ProjDir).CombinedOutput(); err != nil {
				t.Fatalf("git init: %v\n%s", err, out)
			}
			c := coverageOf(t, Inspect(opts), string(p))
			runSteps(t, opts.ProjDir, c.Steps)
			after := coverageOf(t, Inspect(opts), string(p))
			if after.State != CoverageConfigured || after.Counts.Installable != 0 {
				t.Fatalf("state %q counts %+v after %+v; assets %+v", after.State, after.Counts, c.Steps, after.Assets)
			}
		})
	}
}

// TestCodexSteps: commands first and once each, then what only a person does,
// with the trust table; a configured card keeps what cerne cannot check.
// F-0662 crit. 4
func TestCodexSteps(t *testing.T) {
	kinds := func(steps []Step) []string {
		var out []string
		for _, s := range steps {
			out = append(out, s.Kind+" "+strings.SplitN(s.Command, "\n", 2)[0])
		}
		return out
	}
	opts := stateFixture(t)
	writeFile(t, filepath.Join(opts.ProjDir, ".codex", "config.toml"), "model = \"x\"\n")
	c := coverageOf(t, Inspect(opts), "codex")
	trust := hooks.CodexTrustSnippet(opts.ProjDir)
	want := []string{
		"run cerne hook install --provider codex",
		"run cerne skill install --provider codex",
		"manual add to .codex/config.toml by hand:",
		"trust " + strings.SplitN(trust, "\n", 2)[0],
		"review_hooks /hooks",
		"restart ",
	}
	if got := kinds(c.Steps); !slices.Equal(got, want) {
		t.Errorf("steps:\n%q\nwant:\n%q", got, want)
	}
	for _, s := range c.Steps {
		if s.Text == "" {
			t.Errorf("step %s without text", s.Kind)
		}
		if s.Kind == StepTrust && s.Command != trust {
			t.Errorf("trust command %q", s.Command)
		}
	}

	if err := os.Remove(filepath.Join(opts.ProjDir, ".codex", "config.toml")); err != nil {
		t.Fatal(err)
	}
	runSteps(t, opts.ProjDir, c.Steps)
	got := kinds(coverageOf(t, Inspect(opts), "codex").Steps)
	if !slices.Equal(got, want[3:5]) {
		t.Errorf("configured steps %q, want %q", got, want[3:5])
	}
}

// captureFixture is the owner's screen capture of 2026-12-18: cerne init with
// Claude, AGENTS.md at the root, 70 user skills, no .codex/.
func captureFixture(t *testing.T) Options {
	t.Helper()
	opts := stateFixture(t)
	if out, err := exec.Command("git", "init", "-q", opts.ProjDir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if _, err := hooks.Install(opts.ProjDir); err != nil {
		t.Fatal(err)
	}
	if _, err := skills.Install(opts.ProjDir); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(opts.ProjDir, "AGENTS.md"), "# agents\n")
	for i := range 70 {
		writeFile(t, filepath.Join(opts.Home, ".claude", "skills", fmt.Sprintf("u%02d", i), "SKILL.md"), "# u\n")
	}
	return opts
}

// TestCaptureIsNot97Actions: the 97 of the capture are 5 things to install, 1
// limit and 73 items of other surfaces, never one number. F-0662 crit. 5
func TestCaptureIsNot97Actions(t *testing.T) {
	c := coverageOf(t, Inspect(captureFixture(t)), "codex")
	if c.State != CoverageNotDetected {
		t.Errorf("state %q", c.State)
	}
	if want := (Counts{Installable: 5, Unsupported: 1, OtherSurfaces: 73}); c.Total != 16 || c.Counts != want {
		t.Errorf("total %d counts %+v, want 16 and %+v", c.Total, c.Counts, want)
	}
	var commands []string
	for _, s := range c.Steps {
		if s.Kind == StepRun {
			commands = append(commands, s.Command)
		}
	}
	if want := []string{"cerne hook install --provider codex", "cerne skill install --provider codex"}; !slices.Equal(commands, want) {
		t.Errorf("commands %q", commands)
	}
}

// snapshot is path, mode, mtime and content of everything under the roots.
func snapshot(t *testing.T, roots ...string) string {
	t.Helper()
	var b strings.Builder
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			var sum [32]byte
			if d.Type().IsRegular() {
				raw, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				sum = sha256.Sum256(raw)
			}
			fmt.Fprintf(&b, "%s %v %d %x\n", p, info.Mode(), info.ModTime().UnixNano(), sum)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

// TestInspectWritesNothing: rendering the inventory changes nothing, with the
// integration absent or partial. F-0662 crit. 6
func TestInspectWritesNothing(t *testing.T) {
	for _, partial := range []bool{false, true} {
		opts := captureFixture(t)
		codexHome := t.TempDir()
		t.Setenv("CODEX_HOME", codexHome)
		writeFile(t, filepath.Join(codexHome, "config.toml"), "model = \"x\"\n")
		if partial {
			writeFile(t, filepath.Join(opts.ProjDir, ".codex", "hooks.json"), `{"hooks":{}}`)
		}
		before := snapshot(t, opts.ProjDir, opts.Home, codexHome)
		Inspect(opts)
		if after := snapshot(t, opts.ProjDir, opts.Home, codexHome); after != before {
			t.Errorf("partial=%v: inspection changed the files", partial)
		}
	}
}

// TestClaudeHookFixNamesClaude: without .claude/, a plain `cerne hook install`
// does not write Claude's hooks in a project of other agents, so the rows name
// the provider; with .claude/ the text stays. F-0662 crit. 5
func TestClaudeHookFixNamesClaude(t *testing.T) {
	opts := stateFixture(t)
	if err := os.MkdirAll(filepath.Join(opts.ProjDir, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	fixes := func() map[string]bool {
		got := map[string]bool{}
		for _, c := range Inspect(opts).Classes {
			for _, it := range c.Items {
				if c.Name == "hooks" && strings.HasPrefix(filepath.ToSlash(it.Path), ".claude/hooks/") {
					got[it.Fix] = true
				}
			}
		}
		return got
	}
	if got := fixes(); len(got) != 1 || !got["cerne hook install --provider claude"] {
		t.Errorf("without .claude/: fixes %v", got)
	}
	if err := os.MkdirAll(filepath.Join(opts.ProjDir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := fixes(); len(got) != 1 || !got["cerne hook install"] {
		t.Errorf("with .claude/: fixes %v", got)
	}
}
