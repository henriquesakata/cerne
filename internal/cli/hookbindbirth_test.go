package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// F-0634 crit. 6: the PostToolUse that sees a card born incomplete tells the
// agent at once, in the envelope of its harness; a complete card says nothing;
// a simultaneous unbound-work warning shares the one envelope.
func TestBindWorkBirthHint(t *testing.T) {
	projDir, _, _ := setupProject(t)
	seedOut, err := execCerne(t, "feature", "new", "Semente", "--context", "ctx", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	seed := bindEffectIDRe.FindString(seedOut)
	doneOut, err := execCerne(t, "feature", "new", "Completo", "--file", writeSpecFile(t, strings.TrimPrefix(realDoc("F-0002", "Problema real descrito aqui."), "---\ncerne_id: F-0002\n---\n\n")), "--facet", "code", "--component", "test", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	full := bindEffectIDRe.FindString(doneOut)
	seedCmd := `cerne feature new "Semente" --context ctx`
	fullCmd := `cerne feature new "Completo" --file spec.md --facet code --component test`

	t.Run("claude", func(t *testing.T) {
		out := runBindWork(t, "sess-birth", projDir, seedCmd, seedOut)
		var env postToolContext
		if err := json.Unmarshal([]byte(out), &env); err != nil || env.HookSpecificOutput.HookEventName != "PostToolUse" {
			t.Fatalf("not a PostToolUse envelope: %v\n%s", err, out)
		}
		msg := env.HookSpecificOutput.AdditionalContext
		for _, w := range []string{seed + " was born incomplete (", "cerne feature spec " + seed + " --file spec.md", "approve " + seed + " --check"} {
			if !strings.Contains(msg, w) {
				t.Fatalf("hint missing %q:\n%s", w, msg)
			}
		}
		if out := runBindWork(t, "sess-birth-full", projDir, fullCmd, doneOut); strings.TrimSpace(out) != "" {
			t.Fatalf("complete card %s: want silence, got:\n%s", full, out)
		}
	})
	t.Run("cursor", func(t *testing.T) {
		p := cursorFixture(t, "post-tool-use-feature-start.json", projDir)
		p["tool_input"] = map[string]any{"command": seedCmd, "cwd": ""}
		p["tool_output"] = cursorShellOutput(t, seedOut)
		out, err := execCerneStdin(t, payloadString(t, p), "hook", "bind-work")
		if err != nil {
			t.Fatal(err)
		}
		assertCursorContext(t, out, "additional_context", seed+" was born incomplete (")
	})
	t.Run("copilot", func(t *testing.T) {
		in := `{"sessionId":"sess-birth-cp","cwd":` + jsonString(projDir) + `,"toolName":"bash","toolArgs":{"command":` + jsonString(seedCmd) + `},"toolResult":{"resultType":"success","textResultForLlm":` + jsonString(seedOut) + `}}`
		out := runHook(t, in, "hook", "bind-work", "--format", "copilot")
		var env copilotContext
		if err := json.Unmarshal([]byte(out), &env); err != nil || !strings.Contains(env.AdditionalContext, seed+" was born incomplete (") {
			t.Fatalf("want a top-level additionalContext: %v\n%s", err, out)
		}
	})
	t.Run("one envelope with the unbound warning", func(t *testing.T) {
		// F-0642: the warning is the backend's call — an orphan of this
		// machine, created in the window, that no session holds.
		if _, err := execCerne(t, "work", "start", "Z orfao", "--dir", projDir); err != nil {
			t.Fatal(err)
		}
		out := runBindWork(t, "sess-birth-both", projDir, seedCmd+` && cerne work start "Z" > /dev/null`, seedOut)
		if n := strings.Count(strings.TrimSpace(out), "\n"); n != 0 {
			t.Fatalf("want ONE JSON line, got:\n%s", out)
		}
		for _, w := range []string{"was born incomplete (", "NOT bound"} {
			if !strings.Contains(out, w) {
				t.Fatalf("envelope missing %q:\n%s", w, out)
			}
		}
	})
}
