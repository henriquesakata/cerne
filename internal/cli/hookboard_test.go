package cli

import (
	"strings"
	"testing"
)

const reminder = "<system-reminder>\nAttached by the app.\n</system-reminder>\n"

// F-0832 crit. 5: a message that only asks for the board or a card gets the
// command to run; anything more does not.
func TestPromptHookShortRequest(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("COPILOT_CLI", "")
	ask := func(prompt string) string {
		return execCerneStdinOK(t, promptJSON(t, "s", projDir, prompt), "hook", "prompt-notes")
	}
	for prompt, cmd := range map[string]string{
		"cards": "`cerne status --person`", "Quadro": "`cerne status --person`", " board\n": "`cerne status --person`",
		reminder + "board": "`cerne status --person`", reminder + reminder + "F0831": "`cerne status --person F-0831`",
		"F-0831": "`cerne status --person F-0831`", "f 0831": "`cerne status --person F-0831`", "T0002": "`cerne status --person T-0002`",
	} {
		if out := ask(prompt); !strings.Contains(out, cmd) || !strings.Contains(out, "language of the conversation") {
			t.Errorf("%q: %q, want %s", prompt, out, cmd)
		}
	}
	for _, prompt := range []string{"the board", "cards.", "cards please", "F 831", "F08311", "F0831 F0832", "F0831 please",
		"board\n" + reminder, "<system-reminder>board", "<task-notification>board",
		reminder + "<task-notification>\nF0831\n</task-notification>", reminder + "Another Claude session sent a message: board"} {
		if out := ask(prompt); strings.Contains(out, "status --person") {
			t.Errorf("%q: %q", prompt, out)
		}
	}
}

// F-0832 crit. 5: only in Claude Code, and under hooks.prompt_notes.
func TestPromptHookShortRequestOff(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("COPILOT_CLI", "")
	in := promptJSON(t, "s", projDir, "board")
	t.Setenv("CLAUDECODE", "")
	if out := execCerneStdinOK(t, in, "hook", "prompt-notes"); out != "" {
		t.Errorf("outside Claude Code: %q", out)
	}
	t.Setenv("CLAUDECODE", "1")
	codex := `{"session_id":"s","transcript_path":"/x/rollout-2027-s.jsonl","prompt":"board","cwd":` + jsonString(projDir) + `}`
	if out := execCerneStdinOK(t, codex, "hook", "prompt-notes"); out != "" {
		t.Errorf("Codex: %q", out)
	}
	if out := execCerneStdinOK(t, in, "hook", "prompt-notes", "--format", "copilot"); out != "" {
		t.Errorf("Copilot: %q", out)
	}
	setSetting(t, projDir, "hooks.prompt_notes", "false")
	if out := execCerneStdinOK(t, in, "hook", "prompt-notes"); out != "" {
		t.Errorf("key off: %q", out)
	}
	mustExec(t, projDir, "status", "--person")
}

// F-0832 crit. 5: a block the app puts before a person's message does not make
// it injected, and does not make an injected one a person's.
func TestInjectedTurnAfterReminders(t *testing.T) {
	for prompt, want := range map[string]bool{
		reminder + "fix the timeout":                            false,
		reminder + reminder + "fix it":                          false,
		reminder + "<task-notification>x":                       true,
		reminder + "Another Claude session sent a message: x":   true,
		reminder + "<cross-session-message from=\"a\">x":        true,
		reminder:                                                true,
		"<system-reminder>never closed":                         true,
		"<task-notification>x\n</task-notification>" + reminder: true,
	} {
		if got := injectedTurn(prompt); got != want {
			t.Errorf("injectedTurn(%q) = %v, want %v", prompt, got, want)
		}
	}
}

func execCerneStdinOK(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	out, err := execCerneStdin(t, stdin, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}
