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
			cell := row.For(p)
			it, ok := findItem(inv, "providers", string(p)+": "+row.Capability)
			gap, isGap := unsupportedGap(coverageOf(t, inv, string(p)), row.Capability)
			// B-0151: the forms of the matrix that say the agent does not get it.
			switch reason, miss := missedCell(cell); {
			case cell == hooks.NotApplicable:
				if ok || isGap {
					t.Errorf("%s: %q is n/a, row %v (%q) gap %v", p, row.Capability, ok, it.State, isGap)
				}
			case !ok:
				t.Errorf("%s: row %q absent", p, row.Capability)
			case miss:
				if it.State != StateDegraded || it.Detail != reason || !isGap || gap.Detail != reason {
					t.Errorf("%s: %q = %q: state %q detail %q gap %v %q, want unsupported %q",
						p, row.Capability, cell, it.State, it.Detail, isGap, gap.Detail, reason)
				}
			default:
				if it.State != StateSupported || isGap {
					t.Errorf("%s: %q state %q gap %v, want supported", p, row.Capability, it.State, isGap)
				}
			}
		}
	}
}

// missedCell reads a matrix cell on its own, apart from the rule under test.
func missedCell(cell string) (string, bool) {
	for _, form := range []string{"degraded: ", "not delivered: "} {
		if reason, ok := strings.CutPrefix(cell, form); ok {
			return reason, true
		}
	}
	return cell, cell == "no plugin shipped"
}

func unsupportedGap(c ProviderCoverage, capability string) (Gap, bool) {
	for _, g := range c.Gaps {
		if g.Class == "providers" && g.Kind == StateDegraded && g.Name == capability {
			return g, true
		}
	}
	return Gap{}, false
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
			// B-0151: what the agent does not get is not an incomplete setup.
			if p != hooks.ProviderCopilot && p != hooks.ProviderClaude && after.Counts.Unsupported == 0 {
				t.Errorf("%s: no unsupported capability", p)
			}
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
		"manual [shell_environment_policy]",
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

// TestCaptureIsNot97Actions: the 97 of the capture are 5 things to install, the
// limits and 72 items of other surfaces (73 until F-0758 merged the second skill), never one number. F-0662 crit. 5
// B-0151: the limits are the reminders, the MCP server and the plugin Codex
// lacks. F-0707 crit. 8: the three reminders are delivered, so 6 became 3;
// F-0769: the wake line left, so 3 became 2.
func TestCaptureIsNot97Actions(t *testing.T) {
	c := coverageOf(t, Inspect(captureFixture(t)), "codex")
	if c.State != CoverageNotDetected {
		t.Errorf("state %q", c.State)
	}
	if want := (Counts{Installable: 5, Unsupported: 2, OtherSurfaces: 72}); c.Total != 16 || c.Counts != want {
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

// TestClaudeHookFixNamesClaude: without .claude/, a plain install command
// leaves Claude Code out of a project of other agents, so the rows of its hooks
// and skills name the provider; with .claude/ the text stays. F-0662 crit. 5
func TestClaudeHookFixNamesClaude(t *testing.T) {
	opts := stateFixture(t)
	if err := os.MkdirAll(filepath.Join(opts.ProjDir, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	fixes := func(class string) []string {
		var got []string
		for _, c := range Inspect(opts).Classes {
			for _, it := range c.Items {
				if c.Name == class && strings.HasPrefix(filepath.ToSlash(it.Path), ".claude/") && !slices.Contains(got, it.Fix) {
					got = append(got, it.Fix)
				}
			}
		}
		return got
	}
	check := func(class string, want ...string) {
		t.Helper()
		if got := fixes(class); !slices.Equal(got, want) {
			t.Errorf("%s: fixes %q, want %q", class, got, want)
		}
	}
	check("hooks", "cerne hook install --provider claude")
	check("skills", "cerne skill install --provider claude")
	if err := os.MkdirAll(filepath.Join(opts.ProjDir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	check("hooks", "cerne hook install")
	check("skills", "cerne skill install")
}

// commandFixes are the install commands the inventory and the codex card show.
func commandFixes(inv Inventory) []Step {
	var out []Step
	add := func(cmd string) {
		if (strings.HasPrefix(cmd, "cerne hook ") || strings.HasPrefix(cmd, "cerne skill install")) &&
			!slices.ContainsFunc(out, func(s Step) bool { return s.Command == cmd }) {
			out = append(out, Step{Kind: StepRun, Command: cmd})
		}
	}
	for _, c := range inv.Classes {
		for _, it := range c.Items {
			add(it.Fix)
		}
	}
	for _, c := range inv.Coverage {
		if c.Provider == "codex" {
			for _, s := range c.Steps {
				add(s.Command)
			}
		}
	}
	return out
}

// TestShownFixesRepair: in a Codex-only project, running every command the
// inventory shows leaves nothing a command is still shown for, with a remote
// backend and with one whose folder is specific to this machine.
// F-0662 crit. 5
func TestShownFixesRepair(t *testing.T) {
	for name, backend := range map[string]string{"remote": "git@example.com:o/r.git", "local": ""} {
		t.Run(name, func(t *testing.T) {
			opts := stateFixture(t)
			if backend == "" {
				backend = filepath.ToSlash(filepath.Join(t.TempDir(), "backend.git"))
				writeFile(t, filepath.Join(opts.ProjDir, ".cernerc"), "project_id = \"demo\"\nbackend = \""+backend+"\"\n")
				// The sandbox only opens a local backend that is a repository.
				if out, err := exec.Command("git", "init", "-q", "--bare", backend).CombinedOutput(); err != nil {
					t.Fatalf("git init: %v\n%s", err, out)
				}
			}
			if out, err := exec.Command("git", "init", "-q", opts.ProjDir).CombinedOutput(); err != nil {
				t.Fatalf("git init: %v\n%s", err, out)
			}
			if err := os.MkdirAll(filepath.Join(opts.ProjDir, ".codex"), 0o755); err != nil {
				t.Fatal(err)
			}
			// The git hook rows alone (B-0146): their command, on its own, writes
			// them in a project without Claude Code.
			gitHook := func() Item {
				it, ok := findItem(Inspect(opts), "hooks", "commit-msg")
				if !ok {
					t.Fatal("no commit-msg row")
				}
				return it
			}
			if it := gitHook(); it.State != StateMissing || it.Fix != "cerne hook install" {
				t.Fatalf("commit-msg %+v", it)
			}
			runSteps(t, opts.ProjDir, []Step{{Kind: StepRun, Command: gitHook().Fix}})
			if it := gitHook(); it.State != StateOK {
				t.Errorf("commit-msg after its command: %+v", it)
			}

			runSteps(t, opts.ProjDir, commandFixes(Inspect(opts)))

			inv := Inspect(opts)
			if left := commandFixes(inv); len(left) != 0 {
				t.Errorf("still shown after running them: %+v", left)
			}
			c := coverageOf(t, inv, "codex")
			if c.Counts.Installable != 0 {
				t.Errorf("installable %d: %+v", c.Counts.Installable, c.Assets)
			}
			sandbox := codexAsset(t, opts.ProjDir, codexSandboxItemName)
			switch {
			case name == "remote" && sandbox.State != StateOK:
				t.Errorf("sandbox %+v", sandbox)
			case name == "local" && (sandbox.State != StateBroken || !strings.Contains(sandbox.Fix, "[permissions.cerne.filesystem]") || !strings.Contains(sandbox.Detail, "~/.codex/config.toml")):
				t.Errorf("sandbox %+v, want broken with the profile to add by hand", sandbox)
			}
		})
	}
}

// TestUndetectedFixNamesTheProvider: without --provider the installs take only
// the agents the project has. F-0662 crit. 5
func TestUndetectedFixNamesTheProvider(t *testing.T) {
	inv := Inspect(stateFixture(t))
	for _, p := range []string{"cursor", "copilot", "droid"} {
		c := coverageOf(t, inv, p)
		if c.Detected || len(c.Assets) == 0 {
			t.Fatalf("%s: %+v", p, c)
		}
		for _, it := range c.Assets {
			if it.Fix != "" && !strings.HasSuffix(it.Fix, " --provider "+p) {
				t.Errorf("%s: %q offers %q", p, it.Name, it.Fix)
			}
		}
		for _, s := range c.Steps {
			if s.Kind == StepRun && !strings.HasSuffix(s.Command, " --provider "+p) {
				t.Errorf("%s: step %q", p, s.Command)
			}
		}
	}
}
