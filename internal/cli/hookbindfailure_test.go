package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// F-0642: Claude Code fires PostToolUseFailure, not PostToolUse, for a Bash
// call that exits non-zero. The payload is the real one probed in R-0257: the
// output is a string in `error` ("Exit code 1\n<stdout>"), with no
// tool_response.

// asSession makes the process this session, as cerne's SessionStart hook does.
func asSession(t *testing.T, sess string) {
	t.Helper()
	t.Setenv("CERNE_SESSION", sess)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("CURSOR_AGENT", "")
	t.Setenv("COPILOT_CLI", "")
}

// failureJSON is the PostToolUseFailure payload of a call that ended in code 1.
func failureJSON(t *testing.T, sess, agent, cwd, command, stdout string) string {
	t.Helper()
	p := map[string]any{
		"session_id": sess, "cwd": cwd, "hook_event_name": "PostToolUseFailure",
		"tool_name": "Bash", "tool_input": map[string]any{"command": command},
		"tool_use_id": "toolu_1", "error": "Exit code 1\n" + stdout, "is_interrupt": false,
	}
	if agent != "" {
		p["agent_id"], p["agent_type"] = agent, "general-purpose"
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// bindCall feeds the hook the Bash call under the event ("failure" or "success").
func bindFailCall(t *testing.T, event, sess, agent, cwd, command, stdout string) string {
	t.Helper()
	payload := failureJSON(t, sess, agent, cwd, command, stdout)
	if event == "success" {
		payload = hookJSON(t, sess, cwd, "Bash", map[string]any{"command": command}, map[string]any{"stdout": stdout})
	}
	out, err := execCerneStdin(t, payload, "hook", "bind-work")
	if err != nil {
		t.Fatalf("hook bind-work: %v\n%s", err, out)
	}
	return out
}

func boundWorkOf(t *testing.T, repoDir, sess, agent string) string {
	t.Helper()
	id, ok, err := app.CurrentBinding(filepath.Dir(repoDir), repoDir, sess, agent)
	if err != nil || !ok {
		return ""
	}
	return id
}

var workIDInOut = regexp.MustCompile(`W-\d{4,}`)

func startOwnWork(t *testing.T, projDir, title string) (id, out string) {
	t.Helper()
	out, err := execCerne(t, "work", "start", title, "--dir", projDir)
	if err != nil {
		t.Fatalf("work start %q: %v\n%s", title, err, out)
	}
	return workIDInOut.FindString(out), out
}

// F-0642 crit. 2: a failed call binds through PostToolUseFailure, to the
// session key — or, inside a subagent, to the (session, agent) key (F-0376).
func TestHookBindRunsOnToolFailure(t *testing.T) {
	asSession(t, "s1")
	t.Run("work start, output piped, call failed", func(t *testing.T) {
		projDir, _, repoDir := setupProject(t)
		id, out := startOwnWork(t, projDir, "Investigar o vinculo")
		hookOut := bindFailCall(t, "failure", "s1", "", projDir, `cerne work start "Investigar o vinculo" 2>&1 | head -3; false`, out)
		if got := boundWorkOf(t, repoDir, "s1", ""); got != id {
			t.Fatalf("bound %q, want %s\n%s", got, id, hookOut)
		}
		if strings.Contains(hookOut, "NOT bound") {
			t.Fatalf("bound, yet warned:\n%s", hookOut)
		}
	})
	t.Run("inside a subagent", func(t *testing.T) {
		projDir, _, repoDir := setupProject(t)
		id, out := startOwnWork(t, projDir, "Investigar o vinculo")
		bindFailCall(t, "failure", "s1", "ag1", projDir, `cerne work start "Investigar o vinculo"; false`, out)
		if got := boundWorkOf(t, repoDir, "s1", "ag1"); got != id {
			t.Fatalf("subagent bound %q, want %s", got, id)
		}
		if got := boundWorkOf(t, repoDir, "s1", ""); got != "" {
			t.Fatalf("the main session key took %q, want nothing", got)
		}
	})
	t.Run("feature start", func(t *testing.T) {
		projDir, _, repoDir := setupProject(t)
		startedNow(t, repoDir, "F-0001")
		bindFailCall(t, "failure", "s1", "", projDir, `cerne feature start F-0001 && false`, "")
		if got := boundWorkOf(t, repoDir, "s1", ""); got != "F-0001" {
			t.Fatalf("bound %q, want F-0001", got)
		}
	})
	t.Run("handoff take", func(t *testing.T) {
		projDir, repoDir := handoffProject(t)
		out := mustCerne(t, "handoff", "take", "HO-0001", "--dir", projDir)
		id := regexp.MustCompile(`created \(active\)`).FindStringIndex(out)
		if id == nil {
			t.Fatalf("take output:\n%s", out)
		}
		want := workIDInOut.FindAllString(out, -1)
		bindFailCall(t, "failure", "s1", "", projDir, `cerne handoff take HO-0001; false`, out)
		if got := boundWorkOf(t, repoDir, "s1", ""); got != want[len(want)-1] && got != want[0] {
			t.Fatalf("bound %q, want one of %v", got, want)
		}
	})
}

// F-0642 crit. 3: the created line never reached the hook (output sent to
// /dev/null): the session's one work opened in the call binds, on both events.
func TestHookBindLostOutputBindsBySession(t *testing.T) {
	for _, event := range []string{"failure", "success"} {
		t.Run(event, func(t *testing.T) {
			asSession(t, "s1")
			projDir, _, repoDir := setupProject(t)
			id, _ := startOwnWork(t, projDir, "Investigar o vinculo")
			bindFailCall(t, event, "s1", "", projDir, `cerne work start "Investigar o vinculo" > /dev/null`, "")
			if got := boundWorkOf(t, repoDir, "s1", ""); got != id {
				t.Fatalf("bound %q, want %s", got, id)
			}
		})
	}
}

// F-0642 crit. 4: two works of the session in the window — the hook cannot
// tell which one the call made: no bind, and the warning names both.
func TestHookBindLostOutputTwoWorksIsAmbiguous(t *testing.T) {
	for _, event := range []string{"failure", "success"} {
		t.Run(event, func(t *testing.T) {
			asSession(t, "s1")
			projDir, _, repoDir := setupProject(t)
			a, _ := startOwnWork(t, projDir, "Investigar o vinculo")
			b, out := startForced(t, projDir, "Outra coisa bem diferente")
			_ = out
			hookOut := bindFailCall(t, event, "s1", "", projDir, `cerne work start "Outra coisa bem diferente" > /dev/null`, "")
			if got := boundWorkOf(t, repoDir, "s1", ""); got != "" {
				t.Fatalf("bound %q, want nothing", got)
			}
			for _, want := range []string{"NOT bound", a, b, "flags included"} { // B-0191
				if !strings.Contains(hookOut, want) {
					t.Fatalf("warning lacks %q:\n%s", want, hookOut)
				}
			}
		})
	}
}

func startForced(t *testing.T, projDir, title string) (id, out string) {
	t.Helper()
	out, err := execCerne(t, "work", "start", title, "--force", "--dir", projDir)
	if err != nil {
		t.Fatalf("work start --force: %v\n%s", err, out)
	}
	return workIDInOut.FindString(out), out
}

// F-0642 crit. 5: a start the guard refused made no work in the window: the
// hook binds nothing and does not warn, even with the output in /dev/null.
func TestHookBindRefusedStartIsSilent(t *testing.T) {
	for _, event := range []string{"failure", "success"} {
		t.Run(event, func(t *testing.T) {
			asSession(t, "s2")
			projDir, _, repoDir := setupProject(t)
			agedWork(t, projDir, repoDir, "Investigar o vinculo", 48*time.Hour) // another session's, long ago
			asSession(t, "s1")
			hookOut := bindFailCall(t, event, "s1", "", projDir, `cerne work start "Investigar o vinculo" > /dev/null`, "")
			if got := boundWorkOf(t, repoDir, "s1", ""); got != "" || strings.Contains(hookOut, "NOT bound") {
				t.Fatalf("bound %q, hook output:\n%s", got, hookOut)
			}
		})
	}
}

// F-0642 crit. 6: a work of this machine with no session on it and a lost
// output: the warning names both remedies, repeating the start alone and --from.
func TestHookBindWarnsWithBothRemedies(t *testing.T) {
	asSession(t, "")
	projDir, _, repoDir := setupProject(t)
	id, _ := startOwnWork(t, projDir, "Investigar o vinculo")
	for _, event := range []string{"failure", "success"} {
		hookOut := bindFailCall(t, event, "s1", "", projDir, `cerne work start "Investigar o vinculo" > /dev/null`, "")
		if got := boundWorkOf(t, repoDir, "s1", ""); got != "" {
			t.Fatalf("bound %q, want nothing (no session on %s)", got, id)
		}
		for _, want := range []string{"NOT bound", "alone", "--from W-", id} {
			if !strings.Contains(hookOut, want) {
				t.Fatalf("%s: warning lacks %q:\n%s", event, want, hookOut)
			}
		}
	}
}

// F-0642 crit. 8: the hook binds the work a repeated start adopted — by the
// session's proof, not by the age of the id — and only then.
func TestHookBindAdoptedLine(t *testing.T) {
	t.Run("binds an adopted work older than the window", func(t *testing.T) {
		asSession(t, "s1")
		projDir, _, repoDir := setupProject(t)
		id, _ := agedWork(t, projDir, repoDir, "Investigar o vinculo", 48*time.Hour)
		_, out := startOwnWork(t, projDir, "Investigar o vinculo")
		if !strings.Contains(out, id+" adopted (active)") {
			t.Fatalf("second start did not adopt:\n%s", out)
		}
		bindFailCall(t, "success", "s1", "", projDir, `cerne work start "Investigar o vinculo"`, out)
		if got := boundWorkOf(t, repoDir, "s1", ""); got != id {
			t.Fatalf("bound %q, want %s", got, id)
		}
	})
	t.Run("another session's work is not bound", func(t *testing.T) {
		asSession(t, "s2")
		projDir, _, repoDir := setupProject(t)
		id, _ := agedWork(t, projDir, repoDir, "Investigar o vinculo", 48*time.Hour)
		line := id + " adopted (active) — Investigar o vinculo (actor: x)"
		bindFailCall(t, "success", "s1", "", projDir, `cerne work start "Investigar o vinculo"`, line)
		if got := boundWorkOf(t, repoDir, "s1", ""); got != "" {
			t.Fatalf("bound %q, want nothing", got)
		}
	})
	t.Run("a work another session holds is not bound", func(t *testing.T) {
		asSession(t, "s1")
		projDir, _, repoDir := setupProject(t)
		id, _ := agedWork(t, projDir, repoDir, "Investigar o vinculo", 48*time.Hour)
		if err := app.BindSession(filepath.Dir(repoDir), "s2", id); err != nil {
			t.Fatal(err)
		}
		line := id + " adopted (active) — Investigar o vinculo (actor: x)"
		bindFailCall(t, "success", "s1", "", projDir, `cerne work start "Investigar o vinculo"`, line)
		if got := boundWorkOf(t, repoDir, "s1", ""); got != "" {
			t.Fatalf("bound %q, want nothing", got)
		}
	})
}

// F-0642 crit. 11: a command that only mentions the verb binds nothing and
// warns nothing on the new paths either, with a work of the session in the
// window — the I-0025 case.
func TestHookBindMentionsStaySilentOnNewPaths(t *testing.T) {
	asSession(t, "s1")
	projDir, _, repoDir := setupProject(t)
	startOwnWork(t, projDir, "Investigar o vinculo")
	for name, command := range map[string]string{
		"grep":    `grep "cerne work start" notes.md`,
		"heredoc": "cat <<'EOF' > n.md\ncerne work start \"x\"\nEOF",
		"help":    `cerne work start --help`,
	} {
		for _, event := range []string{"failure", "success"} {
			t.Run(name+"/"+event, func(t *testing.T) {
				hookOut := bindFailCall(t, event, "s1", "", projDir, command, "")
				if got := boundWorkOf(t, repoDir, "s1", ""); got != "" || strings.Contains(hookOut, "NOT bound") {
					t.Fatalf("bound %q, hook output:\n%s", got, hookOut)
				}
			})
		}
	}
}

// F-0642 crit. 3, 5: the session-proof path binds an ORPHAN only. A work some
// key (the session's or a subagent's) already holds is never rebound: not by a
// subagent whose start the guard refused, not by a main session that holds
// another work and has an older unbound one of its own.
func TestHookBindLostOutputNeverRebindsAHeldWork(t *testing.T) {
	for _, event := range []string{"failure", "success"} {
		t.Run(event+"/failed subagent start", func(t *testing.T) {
			asSession(t, "s1")
			projDir, _, repoDir := setupProject(t)
			x, _ := startOwnWork(t, projDir, "Investigar o vinculo")
			if err := app.BindSession(filepath.Dir(repoDir), "s1", x); err != nil {
				t.Fatal(err)
			}
			hookOut := bindFailCall(t, event, "s1", "ag1", projDir, `cerne work start "Investigar o vinculo" > /dev/null`, "")
			// CurrentBinding falls back to the parent's key: look at the file.
			if raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "sessions", "s1.ag1")); err == nil {
				t.Fatalf("subagent key took %q, want nothing", raw)
			}
			if strings.Contains(hookOut, "NOT bound") {
				t.Fatalf("warned although the parent holds the only work:\n%s", hookOut)
			}
		})
		t.Run(event+"/held work and an older unbound one", func(t *testing.T) {
			asSession(t, "s1")
			projDir, _, repoDir := setupProject(t)
			x, _ := startOwnWork(t, projDir, "Investigar o vinculo")
			if err := app.BindSession(filepath.Dir(repoDir), "s1", x); err != nil {
				t.Fatal(err)
			}
			startForced(t, projDir, "Outra coisa bem diferente") // W-y: own, unbound, in the window
			bindFailCall(t, event, "s1", "", projDir, `cerne work start "Zeta quase igual" > /dev/null`, "")
			if got := boundWorkOf(t, repoDir, "s1", ""); got != x {
				t.Fatalf("main key rebound to %q, want to stay on %s", got, x)
			}
		})
	}
}

// F-0642 crit. 5, 6, 9: session s2's work, left unbound, is s2's: s1 repeating
// the title is refused by the guard and its failed start gets no bind and no
// "NOT bound" — neither points s1 at --from on s2's work. A recent unbound work
// with no recorded session still warns with both remedies (see
// TestHookBindWarnsWithBothRemedies).
func TestHookBindOtherSessionsOrphanIsNotOurs(t *testing.T) {
	for _, event := range []string{"failure", "success"} {
		t.Run(event, func(t *testing.T) {
			asSession(t, "s2")
			projDir, _, repoDir := setupProject(t)
			startOwnWork(t, projDir, "Atualizar glossario") // s2's hook was lost: unbound
			asSession(t, "s1")
			out, err := execCerne(t, "work", "start", "Atualizar glossario", "--dir", projDir)
			if err == nil || strings.Contains(out, "--from") {
				t.Fatalf("s1's start must be refused without --from (err=%v):\n%s", err, out)
			}
			hookOut := bindFailCall(t, event, "s1", "", projDir, `cerne work start "Atualizar glossario"`, "")
			if got := boundWorkOf(t, repoDir, "s1", ""); got != "" || strings.TrimSpace(hookOut) != "" {
				t.Fatalf("bound %q, hook output:\n%s", got, hookOut)
			}
		})
	}
}
