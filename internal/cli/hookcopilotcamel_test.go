package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// copilotFixtureDir is the newest Copilot CLI fixture directory.
const copilotFixtureDir = "testdata/copilot/cli-1.0.128"

func copilotFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(copilotFixtureDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func decodeBytes(t *testing.T, b []byte) hookInput {
	t.Helper()
	in, err := decodeHookInput(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return in
}

// canon compacts a JSON value so two spellings of the same value compare equal.
func canon(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("not JSON: %s", raw)
	}
	return v
}

// F-0625 crit. 1
func TestDecodeHookInput_CopilotCamelCase(t *testing.T) {
	pairs := []struct{ camel, snake string }{
		{"camel-sessionStart", "pascal-SessionStart"},
		{"camel-userPromptSubmitted", "pascal-UserPromptSubmit"},
		{"camel-preToolUse", "pascal-PreToolUse"},
		{"camel-postToolUse", "pascal-PostToolUse"},
		{"camel-agentStop", "pascal-Stop"},
		{"camel-preCompact", "pascal-PreCompact"},
		{"camel-subagentStart", "pascal-SubagentStart"},
	}
	for _, p := range pairs {
		t.Run(p.camel, func(t *testing.T) {
			c := decodeBytes(t, copilotFixture(t, p.camel+".github-hooks.json"))
			s := decodeBytes(t, copilotFixture(t, p.snake+".github-hooks.json"))
			if c.SessionID == "" {
				t.Fatalf("camelCase payload decoded without a SessionID: %+v", c)
			}
			// The alias spells the tool name the Claude way; the camelCase
			// payload keeps Copilot's own.
			if c.ToolName != "" && !strings.EqualFold(c.ToolName, s.ToolName) {
				t.Errorf("ToolName = %q, snake %q", c.ToolName, s.ToolName)
			}
			c.ToolName, s.ToolName = "", ""
			for _, in := range []*hookInput{&c, &s} {
				in.ToolInput = mustJSON(t, canon(t, in.ToolInput))
				in.ToolResult = mustJSON(t, canon(t, in.ToolResult))
				in.ToolResponse = mustJSON(t, canon(t, in.ToolResponse))
			}
			if !reflect.DeepEqual(c, s) {
				t.Errorf("camelCase and snake_case decode differently:\ncamel %+v\nsnake %+v", c, s)
			}
		})
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// F-0625 crit. 1
func TestDecodeHookInput_CopilotToolArgsAndResult(t *testing.T) {
	cases := []struct {
		name, payload string
		wantInput     string // canonical JSON of ToolInput
		wantFailed    bool
	}{
		{"object", `{"sessionId":"s","toolName":"bash","toolArgs":{"command":"ls"}}`, `{"command":"ls"}`, false},
		{"string of an object", `{"sessionId":"s","toolName":"bash","toolArgs":"{\"command\":\"ls\"}"}`, `{"command":"ls"}`, false},
		{"patch string", `{"sessionId":"s","toolName":"apply_patch","toolArgs":"*** Begin Patch\n*** End Patch"}`, `"*** Begin Patch\n*** End Patch"`, false},
		{"snake wins", `{"session_id":"a","sessionId":"b","tool_name":"Bash","toolName":"bash","tool_input":{"command":"x"},"toolArgs":{"command":"y"}}`, `{"command":"x"}`, false},
		{"resultType failure", `{"sessionId":"s","toolName":"bash","toolResult":{"resultType":"failure","textResultForLlm":"boom"}}`, ``, true},
		{"shell exit code", `{"sessionId":"s","toolName":"bash","toolResult":{"resultType":"success","textResultForLlm":"out\n<shellId: 1 completed with exit code 2>"}}`, ``, true},
		{"success", `{"sessionId":"s","toolName":"bash","toolResult":{"resultType":"success","textResultForLlm":"ok\n<shellId: 1 completed with exit code 0>"}}`, ``, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := decodeBytes(t, []byte(c.payload))
			if c.wantInput != "" {
				var want any
				_ = json.Unmarshal([]byte(c.wantInput), &want)
				if got := canon(t, in.ToolInput); !reflect.DeepEqual(got, want) {
					t.Errorf("ToolInput = %s, want %s", in.ToolInput, c.wantInput)
				}
			}
			if got := toolFailed(in); got != c.wantFailed {
				t.Errorf("toolFailed = %v, want %v", got, c.wantFailed)
			}
			if c.name == "snake wins" && (in.SessionID != "a" || in.ToolName != "Bash") {
				t.Errorf("snake_case did not win: %+v", in)
			}
		})
	}
}

// F-0625 crit. 2
func TestDecodeHookInput_CopilotSubagentIdentity(t *testing.T) {
	const main = "__SESSION__"
	t.Run("agentStop inside a subagent", func(t *testing.T) {
		in := decodeBytes(t, copilotFixture(t, "camel-agentStop-subagent.github-hooks.json"))
		if in.SessionID != main || in.AgentID != "__AGENT__" || in.ParentAgentID != main {
			t.Errorf("session %q agent %q parent %q", in.SessionID, in.AgentID, in.ParentAgentID)
		}
	})
	t.Run("subagentStart names the subagent in agentId", func(t *testing.T) {
		in := decodeBytes(t, copilotFixture(t, "camel-subagentStart.github-hooks.json"))
		if in.SessionID != main || in.AgentID != "__AGENT__" {
			t.Errorf("session %q agent %q", in.SessionID, in.AgentID)
		}
	})
	t.Run("sessionId is the agent when agentId is absent", func(t *testing.T) {
		in := decodeBytes(t, []byte(`{"sessionId":"sub","parentAgentId":"main"}`))
		if in.SessionID != "main" || in.AgentID != "sub" {
			t.Errorf("session %q agent %q", in.SessionID, in.AgentID)
		}
	})
	t.Run("main session has no agent", func(t *testing.T) {
		in := decodeBytes(t, copilotFixture(t, "camel-agentStop.github-hooks.json"))
		if in.SessionID != main || in.AgentID != "" || in.ParentAgentID != "" {
			t.Errorf("%+v", in)
		}
	})
}
