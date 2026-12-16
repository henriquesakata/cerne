package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// layerRig is a project with a work W-0001 just started, the way a
// postToolUse of `cerne work start` finds it.
type layerRig struct {
	projDir, cacheDir, repoDir string
}

func newLayerRig(t *testing.T) layerRig {
	t.Helper()
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "work", "start", "Investigar erro X", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	return layerRig{projDir, filepath.Dir(repoDir), repoDir}
}

// startPost is the postToolUse of `cerne work start` in each spelling.
func (r layerRig) startPost(t *testing.T, sess string, camel bool) string {
	t.Helper()
	res := "W-0001 created (active) — Investigar erro X (actor: agent)\n<shellId: 0 completed with exit code 0>"
	if camel {
		return `{"sessionId":` + jsonString(sess) + `,"cwd":` + jsonString(r.projDir) + `,"toolName":"bash","toolArgs":{"command":"cerne work start \"Investigar erro X\""},"toolResult":{"resultType":"success","textResultForLlm":` + jsonString(res) + `}}`
	}
	return copilotPayload(sess, r.projDir, "PostToolUse", "Bash", `{"command":"cerne work start \"Investigar erro X\""}`,
		`,"tool_result":{"result_type":"success","text_result_for_llm":`+jsonString(res)+`}`)
}

func layerLedgerLines(t *testing.T, cacheDir string) int {
	t.Helper()
	n := 0
	for _, f := range []string{"costbind.ndjson", "sessionmarks.ndjson"} {
		b, err := os.ReadFile(filepath.Join(cacheDir, f))
		if err == nil {
			n += strings.Count(string(b), "\n")
		}
	}
	return n
}

func runHook(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	out, err := execCerneStdin(t, stdin, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

// F-0625 crit. 11: once a --format copilot call of the session has run, the
// same hook through the .claude layer exits before any effect.
func TestCopilotLayerLiveSilencesTheClaudeLayer(t *testing.T) {
	t.Setenv("COPILOT_CLI", "1")
	t.Setenv("CLAUDECODE", "")
	r := newLayerRig(t)
	const sess = "sess-both"

	runHook(t, `{"sessionId":"`+sess+`","cwd":`+jsonString(r.projDir)+`,"source":"new"}`, "hook", "session-context", "--format", "copilot")
	runHook(t, r.startPost(t, sess, true), "hook", "bind-work", "--format", "copilot")
	after := layerLedgerLines(t, r.cacheDir)
	if after == 0 {
		t.Fatal("the Copilot layer wrote no ledger line")
	}
	runHook(t, r.startPost(t, sess, false), "hook", "bind-work")
	if got := layerLedgerLines(t, r.cacheDir); got != after {
		t.Errorf("the .claude layer wrote %d more ledger line(s) for the same call", got-after)
	}

	// The stop-check of the .claude layer prints nothing and keeps the closeout.
	if out := runHook(t, `{"session_id":"`+sess+`","cwd":`+jsonString(r.projDir)+`}`, "hook", "stop-check"); out != "" {
		t.Errorf(".claude stop-check printed %q", out)
	}
	out := runHook(t, copilotStopIn(t, sess, r.projDir, nil), "hook", "stop-check", "--format", "copilot")
	if !strings.Contains(out, `"decision":"block"`) || !strings.Contains(out, "W-0001") {
		t.Errorf("the closeout was consumed by the other layer: %q", out)
	}

	// A Claude Code opened from a Copilot shell inherits COPILOT_CLI but is
	// not the Copilot's .claude layer: it behaves as Claude Code.
	t.Setenv("CLAUDECODE", "1")
	if out := runHook(t, `{"session_id":"`+sess+`","cwd":`+jsonString(r.projDir)+`}`, "hook", "stop-check"); out != "" && !strings.Contains(out, "Stop") {
		t.Errorf("CLAUDECODE=1: %q", out)
	}
}

// F-0625 crit. 12: with no marker (a surface that loads no .github/hooks),
// the .claude layer keeps its effects but marks nothing as delivered.
func TestCopilotWithoutMarkerKeepsEffectsAndDeliversNothing(t *testing.T) {
	t.Setenv("COPILOT_CLI", "1")
	t.Setenv("CLAUDECODE", "")
	r := newLayerRig(t)
	const sess = "sess-only-claude"

	runHook(t, r.startPost(t, sess, false), "hook", "bind-work")
	if id, ok, err := app.CurrentBinding(r.cacheDir, r.repoDir, sess, ""); err != nil || !ok || id != "W-0001" {
		t.Fatalf("the .claude layer lost its binding: (%q, %v, %v)", id, ok, err)
	}

	// The stop-check marks no reminder: the Copilot layer, when it arrives,
	// still delivers the closeout.
	if out := runHook(t, `{"session_id":"`+sess+`","cwd":`+jsonString(r.projDir)+`}`, "hook", "stop-check"); out != "" {
		t.Errorf("stop-check printed %q", out)
	}
	if out := runHook(t, copilotStopIn(t, sess, r.projDir, nil), "hook", "stop-check", "--format", "copilot"); !strings.Contains(out, "W-0001") {
		t.Errorf("the .claude stop-check consumed the closeout: %q", out)
	}

	// The prompt hook marks no note as seen and prints nothing.
	seedEditNotes(t, r.repoDir, map[string][2]string{
		"N-0001": {"Webhook do cliente retorna timeout após deploy", "body"},
	})
	if out := runHook(t, promptJSON(t, sess, r.projDir, promptSymptom), "hook", "prompt-notes"); out != "" {
		t.Errorf("prompt-notes printed %q", out)
	}
	if seen := app.SeenPromptNotes(r.cacheDir, sess); len(seen) != 0 {
		t.Errorf("prompt-notes marked notes seen: %v", seen)
	}
	in := `{"sessionId":"` + sess + `","cwd":` + jsonString(r.projDir) + `,"prompt":` + jsonString(promptSymptom) + `}`
	if out := runHook(t, in, "hook", "prompt-notes", "--format", "copilot"); !strings.Contains(out, "N-0001") {
		t.Errorf("the note was spent before the Copilot layer: %q", out)
	}

	// With CLAUDECODE=1 as well, it is Claude Code: the prompt hook delivers.
	t.Setenv("CLAUDECODE", "1")
	if out := runHook(t, promptJSON(t, "sess-cc", r.projDir, promptSymptom), "hook", "prompt-notes"); !strings.Contains(out, "N-0001") {
		t.Errorf("CLAUDECODE=1 prompt-notes: %q", out)
	}
}
