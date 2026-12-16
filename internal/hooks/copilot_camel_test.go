package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// newestCopilotFixtures is the CLI directory of captured payloads the matchers
// are checked against (F-0631 layout).
const newestCopilotFixtures = "../cli/testdata/copilot/cli-1.0.128"

// F-0625 crit. 7: the whole file is pinned. Regenerate by writing the output
// of copilotHooksBytes to testdata/copilot-cerne.golden.json.
func TestCopilotHooksFileGolden(t *testing.T) {
	got, err := copilotHooksBytes()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/copilot-cerne.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf(".github/hooks/cerne.json changed:\n%s\nwant (golden):\n%s", got, want)
	}
}

// F-0625 crit. 7: only the documented camelCase event names, no PascalCase key.
func TestCopilotHooksFileHasOnlyCamelCaseEvents(t *testing.T) {
	raw, err := copilotHooksBytes()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	documented := []string{"sessionStart", "preToolUse", "postToolUse", "agentStop", "subagentStart", "preCompact", "userPromptSubmitted"}
	for ev := range doc.Hooks {
		if unicode.IsUpper(rune(ev[0])) || !slices.Contains(documented, ev) {
			t.Errorf("event %q is not a documented camelCase name", ev)
		}
	}
}

// matcherMatches reads a matcher as an anchored regular expression: a tool
// the matcher does not name is not run.
func matcherMatches(t *testing.T, matcher, tool string) bool {
	t.Helper()
	re, err := regexp.Compile("^(?:" + matcher + ")$")
	if err != nil {
		t.Fatalf("matcher %q: %v", matcher, err)
	}
	return re.MatchString(tool)
}

// F-0625 crit. 7: each matcher names the toolName the camelCase payload of its
// event carries. The bash matchers are checked against the captured payloads;
// the edit set is the raw names measured in the probes (create, apply_patch;
// edit for Claude models, not captured yet), and a view is never in it.
func TestCopilotMatchersMatchTheFixtureToolNames(t *testing.T) {
	raw, err := copilotHooksBytes()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Bash    string `json:"bash"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	tool := func(event string) string {
		b, err := os.ReadFile(filepath.Join(newestCopilotFixtures, "camel-"+event+".github-hooks.json"))
		if err != nil {
			t.Fatal(err)
		}
		var p struct {
			ToolName string `json:"toolName"`
		}
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		return p.ToolName
	}
	for _, ev := range []string{"preToolUse", "postToolUse"} {
		for _, e := range doc.Hooks[ev] {
			if e.Matcher == "" {
				t.Errorf("%s %q has no matcher", ev, e.Bash)
				continue
			}
			names := []string{tool(ev)} // the fixture of the event: a bash call
			isEdit := strings.Contains(e.Matcher, "apply_patch")
			if isEdit {
				names = []string{"create", "edit", "apply_patch"}
			}
			for _, n := range names {
				if !matcherMatches(t, e.Matcher, n) {
					t.Errorf("%s matcher %q does not match toolName %q", ev, e.Matcher, n)
				}
			}
			if isEdit && (matcherMatches(t, e.Matcher, "view") || matcherMatches(t, e.Matcher, tool(ev))) {
				t.Errorf("%s edit matcher %q matches a view or a bash call", ev, e.Matcher)
			}
		}
	}
}

// F-0625 crit. 7: an old PascalCase cerne.json is divergent until the next
// install rewrites it.
func TestCopilotPascalCaseHooksFileIsStaleUntilReinstalled(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir, ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if got := Stale(dir); slices.Contains(got, "copilot: "+copilotHooksFile) {
		t.Fatalf("fresh install is stale: %v", got)
	}
	old := `{"version":1,"hooks":{"SessionStart":[{"type":"command","bash":"cerne hook session-context --format copilot"}],"Stop":[{"type":"command","bash":"cerne hook stop-check"}]}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(copilotHooksFile)), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Stale(dir); !slices.Contains(got, "copilot: .github/hooks/cerne.json") {
		t.Fatalf("PascalCase file not reported stale: %v", got)
	}
	if _, err := Install(dir, ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if got := Stale(dir); slices.Contains(got, "copilot: "+copilotHooksFile) {
		t.Fatalf("still stale after the install: %v", got)
	}
}
