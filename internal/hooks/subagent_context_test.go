package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstall_WritesSubagentContext (F-0150 crit. 2/3): install lays down the
// SubagentStart context script — it must carry the condensed cerne rules, run
// `cerne work list` for the live board, emit the documented JSON envelope (built
// by `cerne hook envelope` since F-0325), and
// degrade silently (exit 0, no output) when cerne or the project is absent.
func TestInstall_WritesSubagentContext(t *testing.T) {
	projDir := t.TempDir()
	if _, err := Install(projDir); err != nil {
		t.Fatalf("Install: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(projDir, ".claude", "hooks", subagentScript))
	if err != nil {
		t.Fatalf("subagent context script missing: %v", err)
	}
	content := string(data)
	for _, frag := range []string{
		"cerne work list",  // live board injected
		"cerne work start", // registration rule
		"additionalContext",
		"SubagentStart",
		"exit 0", // silent degradation path
		"payload=$(cat)",
		"cerne hook channel --point subagent", // F-0325: the session's pending channel messages, peeked
		"cerne hook envelope --event SubagentStart", // F-0325 C1: JSON built in Go, every control char escaped
	} {
		if !strings.Contains(content, frag) {
			t.Errorf("subagent context script missing fragment %q", frag)
		}
	}
	if strings.Contains(content, "ctx=${ctx//") || strings.Contains(content, "printf '{\"hookSpecificOutput\"") {
		t.Errorf("subagent context script still hand-escapes its JSON:\n%s", content)
	}
}

// TestInstall_WiresSubagentStart (F-0150 crit. 1): settings.json gains a
// SubagentStart entry running the context script, and a re-run is idempotent.
func TestInstall_WiresSubagentStart(t *testing.T) {
	projDir := t.TempDir()
	if _, err := Install(projDir); err != nil {
		t.Fatalf("Install: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(projDir, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("settings.json missing: %v", err)
	}
	var root struct {
		Hooks struct {
			SubagentStart []struct {
				Hooks []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"SubagentStart"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatalf("settings.json invalid: %v\n%s", err, raw)
	}
	wired := false
	for _, e := range root.Hooks.SubagentStart {
		for _, h := range e.Hooks {
			if strings.Contains(h.Command, subagentScript) {
				wired = true
			}
		}
	}
	if !wired {
		t.Fatalf("settings.json does not wire %s under SubagentStart:\n%s", subagentScript, raw)
	}

	results, err := Install(projDir)
	if err != nil {
		t.Fatalf("Install (2nd): %v", err)
	}
	for _, r := range results {
		if gitHookAsset(r.Asset) {
			continue // skipped outside a real git repo (F-0173) — has its own test
		}
		if r.Status != StatusUnchanged {
			t.Errorf("second install: %s = %s, want unchanged", r.Asset, r.Status)
		}
	}
}

// TestInstall_PreservesExistingSubagentStart (F-0150 crit. 4): an existing
// SubagentStart hook from another tool survives the merge alongside ours.
func TestInstall_PreservesExistingSubagentStart(t *testing.T) {
	projDir := t.TempDir()
	settings := filepath.Join(projDir, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	existing := `{
  "hooks": {
    "SubagentStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/other-tool.sh\""
          }
        ]
      }
    ]
  }
}
`
	if err := os.WriteFile(settings, []byte(existing), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := Install(projDir); err != nil {
		t.Fatalf("Install: %v", err)
	}
	raw, err := os.ReadFile(settings)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var root struct {
		Hooks struct {
			SubagentStart []struct {
				Hooks []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"SubagentStart"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatalf("settings.json invalid after merge: %v\n%s", err, raw)
	}
	var haveOther, haveOurs bool
	for _, e := range root.Hooks.SubagentStart {
		for _, h := range e.Hooks {
			if strings.Contains(h.Command, "other-tool.sh") {
				haveOther = true
			}
			if strings.Contains(h.Command, subagentScript) {
				haveOurs = true
			}
		}
	}
	if !haveOther || !haveOurs {
		t.Fatalf("other=%v ours=%v, want both:\n%s", haveOther, haveOurs, raw)
	}
}

// F-0625 crit. 8: the Go text of the subagent rules is the script's heredoc.
func TestSubagentRulesEqualTheScriptHeredoc(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("assets", subagentScript))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(raw), "<<'RULES'\n")
	if !ok {
		t.Fatal("no RULES heredoc in the script")
	}
	body, _, ok := strings.Cut(rest, "\nRULES\n")
	if !ok {
		t.Fatal("RULES heredoc is not closed")
	}
	if got := SubagentRules(); got != body {
		t.Errorf("SubagentRules differs from the script heredoc:\n%q\nwant\n%q", got, body)
	}
}

// F-0661: the Codex variant derives from the shared rules and tells the truth
// about a block that lists no work.
func TestSubagentRulesCodexDerivesFromTheShared(t *testing.T) {
	got, shared := SubagentRulesCodex(), SubagentRules()
	if got == shared || !strings.HasPrefix(got, "cerne project rules (subagent context") {
		t.Fatalf("variant = %q", got)
	}
	for _, bad := range []string{"active work below", "ACTIVE WORK RIGHT NOW"} {
		if strings.Contains(got, bad) {
			t.Errorf("variant still says %q", bad)
		}
	}
	if n := strings.Count(got, "cerne work list"); n != 1 {
		t.Errorf("cerne work list x%d, want 1", n)
	}
	// Every other rule is the shared one, word for word.
	for _, line := range strings.Split(shared, "\n") {
		if strings.HasPrefix(line, "- BEFORE acting") || strings.HasPrefix(line, "ACTIVE WORK") || line == "" {
			continue
		}
		if !strings.Contains(got, line) {
			t.Errorf("the variant lost %q", line)
		}
	}
	if !strings.Contains(got, "join or coordinate with that work instead of duplicating it") {
		t.Error("the join rule is gone")
	}
}
