package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// brokenShapes are the files an install leaves as they are. want names what the
// manual step has to mention.
var brokenShapes = []struct {
	name     string
	provider hooks.Provider
	file     string // written broken; "" leaves the fixture as it is
	body     string
	link     bool // file is a symlink to an outside copy of body
	local    bool // a local backend, whose folder is specific to the machine
	want     string
	advice   string // the repair the step asks for, followed by the test
}{
	{name: "claude settings invalid", provider: hooks.ProviderClaude, file: ".claude/settings.json", body: "{", want: ".claude/settings.json"},
	{name: "claude hooks array", provider: hooks.ProviderClaude, file: ".claude/settings.json", body: `{"hooks":[]}`, want: ".claude/settings.json"},
	{name: "claude null", provider: hooks.ProviderClaude, file: ".claude/settings.json", body: `null`, want: ".claude/settings.json"},
	{name: "claude hook entry not an object", provider: hooks.ProviderClaude, file: ".claude/settings.json", body: `{"hooks":{"PreToolUse":["s"]}}`, want: ".claude/settings.json"},
	{name: "cursor hook entry not an object", provider: hooks.ProviderCursor, file: ".cursor/hooks.json", body: `{"hooks":{"preToolUse":["s"]}}`, want: ".cursor/hooks.json"},
	{name: "codex hooks invalid", provider: hooks.ProviderCodex, file: ".codex/hooks.json", body: "{", want: ".codex/hooks.json"},
	{name: "codex hooks null", provider: hooks.ProviderCodex, file: ".codex/hooks.json", body: `{"hooks":null}`, want: ".codex/hooks.json"},
	{name: "codex hooks array", provider: hooks.ProviderCodex, file: ".codex/hooks.json", body: `[]`, want: ".codex/hooks.json", advice: "not a JSON object"},
	{name: "codex file null", provider: hooks.ProviderCodex, file: ".codex/hooks.json", body: `null`, want: ".codex/hooks.json"},
	{name: "codex config invalid", provider: hooks.ProviderCodex, file: ".codex/config.toml", body: "a = = b\n", want: ".codex/config.toml"},
	{name: "codex pointer unbalanced", provider: hooks.ProviderCodex, file: "AGENTS.md", body: "<!-- cerne:authoring-guide:begin (managed by `cerne skill install`; do not edit) -->\n", want: "AGENTS.md"},
	{name: "codex pointer symlink", provider: hooks.ProviderCodex, file: "AGENTS.md", body: "# a\n", link: true, want: "AGENTS.md", advice: "replace it with a regular file"},
	{name: "codex pointer not UTF-8", provider: hooks.ProviderCodex, file: "AGENTS.md", body: "# a\xff\n", want: "AGENTS.md", advice: "convert it to UTF-8"},
	{name: "gemini pointer symlink", provider: hooks.ProviderGemini, file: "GEMINI.md", body: "# a\n", link: true, want: "GEMINI.md", advice: "replace it with a regular file"},
	{name: "gemini pointer not UTF-8", provider: hooks.ProviderGemini, file: "GEMINI.md", body: "# a\xff\n", want: "GEMINI.md", advice: "convert it to UTF-8"},
	{name: "codex default_permissions", provider: hooks.ProviderCodex, file: ".codex/config.toml", body: "default_permissions = \"mine\"\n[shell_environment_policy]\nset = { CERNE_PROVIDER = \"openai\" }\n", want: "default_permissions"},
	{name: "codex local backend", provider: hooks.ProviderCodex, local: true, want: ".codex/config.toml"},
	{name: "gemini hooks null", provider: hooks.ProviderGemini, file: ".gemini/settings.json", body: `{"hooks":null}`, want: ".gemini/settings.json"},
	{name: "gemini hooks array", provider: hooks.ProviderGemini, file: ".gemini/settings.json", body: `[]`, want: ".gemini/settings.json", advice: "not a JSON object"},
	{name: "gemini pointer unbalanced", provider: hooks.ProviderGemini, file: "GEMINI.md", body: "<!-- cerne:authoring-guide:end -->\n", want: "GEMINI.md"},
	{name: "droid settings null", provider: hooks.ProviderDroid, file: ".factory/settings.json", body: `{"hooks":null}`, want: ".factory/settings.json"},
	{name: "droid hooks.json outranks", provider: hooks.ProviderDroid, file: ".factory/hooks.json", body: `{}`, want: ".factory/hooks.json"},
	{name: "droid mcp other server", provider: hooks.ProviderDroid, file: ".factory/mcp.json", body: `{"mcpServers":{"cerne":{"command":"x"}}}`, want: ".factory/mcp.json"},
	{name: "cursor hooks null", provider: hooks.ProviderCursor, file: ".cursor/hooks.json", body: `{"hooks":null}`, want: ".cursor/hooks.json"},
	{name: "cursor mcp shape", provider: hooks.ProviderCursor, file: ".cursor/mcp.json", body: `{"mcpServers":[]}`, want: ".cursor/mcp.json"},
	{name: "cursor sandbox shape", provider: hooks.ProviderCursor, file: ".cursor/sandbox.json", body: `{"additionalReadwritePaths":1}`, want: ".cursor/sandbox.json"},
	{name: "cursor local backend", provider: hooks.ProviderCursor, local: true, want: "sandbox.json"},
	{name: "copilot hooks invalid", provider: hooks.ProviderCopilot, file: ".github/hooks/cerne.json", body: "{", want: ".github/hooks/cerne.json"},
	{name: "copilot mcp other server", provider: hooks.ProviderCopilot, file: ".mcp.json", body: `{"mcpServers":{"cerne":{"command":"x"}}}`, want: ".mcp.json"},
}

// TestSandboxSkipLeavesTheEnvironmentRow: two rows share .codex/config.toml;
// the profile the install skips does not block the environment it writes.
// F-0662 crit. 4
func TestSandboxSkipLeavesTheEnvironmentRow(t *testing.T) {
	opts := stateFixture(t)
	backend := filepath.ToSlash(filepath.Join(t.TempDir(), "backend.git"))
	writeFile(t, filepath.Join(opts.ProjDir, ".cernerc"), "project_id = \"demo\"\nbackend = \""+backend+"\"\n")
	if out, err := exec.Command("git", "init", "-q", "--bare", backend).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	for _, it := range coverageOf(t, Inspect(opts), "codex").Assets {
		if it.Name == "codex: shell environment" && (it.State != StateMissing || it.Fix != "cerne hook install --provider codex") {
			t.Errorf("%+v, want missing with its command", it)
		}
	}
}

// TestRunStepsKeepTheirPromise: a step of kind run repairs the rows that name
// its command; a file the command leaves alone is a manual step naming it, with
// no command promised for it; once the file is repaired, the steps configure
// the agent. F-0662 crit. 4, 5
func TestRunStepsKeepTheirPromise(t *testing.T) {
	for _, s := range brokenShapes {
		t.Run(s.name, func(t *testing.T) {
			opts := stateFixture(t)
			proj := opts.ProjDir
			if out, err := exec.Command("git", "init", "-q", proj).CombinedOutput(); err != nil {
				t.Fatalf("git init: %v\n%s", err, out)
			}
			if s.local {
				backend := filepath.ToSlash(filepath.Join(t.TempDir(), "backend.git"))
				writeFile(t, filepath.Join(proj, ".cernerc"), "project_id = \"demo\"\nbackend = \""+backend+"\"\n")
				if out, err := exec.Command("git", "init", "-q", "--bare", backend).CombinedOutput(); err != nil {
					t.Fatalf("git init: %v\n%s", err, out)
				}
			}
			dir := filepath.Join(proj, filepath.FromSlash(hooks.DetectionPaths(s.provider)[0]))
			if s.provider == hooks.ProviderCopilot {
				writeFile(t, dir, "x\n")
			} else if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(proj, filepath.FromSlash(s.file))
			switch {
			case s.link:
				outside := filepath.Join(t.TempDir(), "doc")
				writeFile(t, outside, s.body)
				if err := os.Symlink(outside, path); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			case s.file != "":
				writeFile(t, path, s.body)
			}

			before := coverageOf(t, Inspect(opts), string(s.provider))
			runSteps(t, proj, before.Steps)
			after := coverageOf(t, Inspect(opts), string(s.provider))
			state := map[string]string{}
			for _, it := range after.Assets {
				state[it.Name] = it.State
			}
			for _, it := range before.Assets {
				covered := needsRepair(it) && slices.ContainsFunc(before.Steps, func(st Step) bool { return st.Kind == StepRun && st.Command == it.Fix })
				if covered && state[it.Name] != StateOK {
					t.Errorf("%q: %q ran and it is still %s", it.Name, it.Fix, state[it.Name])
				}
			}
			named := false
			for _, st := range after.Steps {
				if s.advice != "" && st.Kind == StepManual && strings.Contains(st.Text, s.want) &&
					(!strings.Contains(st.Text, s.advice) || strings.Contains(st.Text, "add this line") || strings.Contains(st.Text, "not valid JSON")) {
					t.Errorf("step %q, want %q", st.Text, s.advice)
				}
				if st.Kind == StepRun {
					t.Errorf("run step left after running them all: %q", st.Command)
				}
				named = named || st.Kind == StepManual && strings.Contains(st.Text, s.want)
			}
			if !named {
				t.Errorf("no manual step names %q: %+v", s.want, after.Steps)
			}
			if after.Counts.Installable != 0 || after.State != CoverageIncomplete {
				t.Errorf("state %q installable %d, want incomplete and 0", after.State, after.Counts.Installable)
			}

			if s.file == "" || s.name == "codex default_permissions" {
				return
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if s.link || strings.HasSuffix(s.body, "\xff\n") {
				writeFile(t, path, strings.ToValidUTF8(s.body, "?")) // its contents, as a regular UTF-8 file
			}
			runSteps(t, proj, coverageOf(t, Inspect(opts), string(s.provider)).Steps)
			if c := coverageOf(t, Inspect(opts), string(s.provider)); c.State != CoverageConfigured {
				t.Errorf("repaired: state %q, steps %+v", c.State, c.Steps)
			}
		})
	}
}
