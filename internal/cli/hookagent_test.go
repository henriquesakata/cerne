package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// withAgent adds agent_id to a hook payload: Claude Code sets it only when
// the hook fires inside a subagent, whose session_id is the parent's.
func withAgent(payload, agent string) string {
	return strings.Replace(payload, "{", `{"agent_id":"`+agent+`",`, 1)
}

// TestHookStopIgnoresSubagentFeature (F-0376 crit. 1/3) — the case of
// 2026-11-12 and 2026-11-13: a dev subagent runs `cerne feature start` in the
// TL's session; the TL's Stop must not remind about the dev's feature, while
// the TL's own work is still reminded.
func TestHookStopIgnoresSubagentFeature(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0375", Title: "dev", State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	startedNow(t, repoDir, "F-0375")
	start := withAgent(hookJSON(t, "sess-tl", projDir, "Bash",
		map[string]any{"command": "cerne feature start F-0375"},
		map[string]any{"stdout": "F-0375: approved → in_development"}), "a0dev")
	if out, err := execCerneStdin(t, start, "hook", "bind-work"); err != nil {
		t.Fatalf("hook bind-work: %v\n%s", err, out)
	}

	out, err := execCerneStdin(t, stopPayload(t, "sess-tl", projDir), "hook", "stop-check")
	if err != nil {
		t.Fatalf("stop-check: %v\n%s", err, out)
	}
	if strings.Contains(out, "F-0375") {
		t.Fatalf("TL's Stop reminded the subagent's feature:\n%s", out)
	}

	if out, err := execCerne(t, "work", "start", "Coordenar o lote", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	if err := app.BindSession(cacheDir, "sess-tl", "W-0001"); err != nil {
		t.Fatal(err)
	}
	out, err = execCerneStdin(t, stopPayload(t, "sess-tl", projDir), "hook", "stop-check")
	if err != nil || !strings.Contains(out, "W-0001") || strings.Contains(out, "F-0375") {
		t.Fatalf("TL's Stop = %v\n%s, want its own W-0001 only", err, out)
	}
}

// TestHookWorkGateSubagentFallback (F-0376 crit. 4): inside a subagent the
// gate accepts the subagent's own binding and, without one, the main
// thread's; with neither it denies.
func TestHookWorkGateSubagentFallback(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	enableWorkGate(t, projDir)
	cacheDir := filepath.Dir(repoDir)
	for _, title := range []string{"Do TL", "Do dev"} {
		if out, err := execCerne(t, "work", "start", title, "--dir", projDir); err != nil {
			t.Fatalf("work start: %v\n%s", err, out)
		}
	}
	edit := func(agent string) string {
		t.Helper()
		out, err := execCerneStdin(t, withAgent(hookJSON(t, "sess-tl", projDir, "Edit",
			map[string]any{"file_path": filepath.Join(projDir, "internal", "a.go")}, nil), agent), "hook", "work-gate")
		if err != nil {
			t.Fatalf("work-gate: %v\n%s", err, out)
		}
		return out
	}
	if out := edit("a0dev"); !strings.Contains(out, `"deny"`) {
		t.Fatalf("unbound subagent, unbound main: want deny, got:\n%s", out)
	}
	if err := app.BindSessionAgent(cacheDir, "sess-tl", "a0dev", "", "W-0002"); err != nil {
		t.Fatal(err)
	}
	if out := edit("a0dev"); strings.Contains(out, `"deny"`) {
		t.Fatalf("subagent with its own binding denied:\n%s", out)
	}
	if err := app.BindSession(cacheDir, "sess-tl", "W-0001"); err != nil {
		t.Fatal(err)
	}
	if out := edit("a0other"); strings.Contains(out, `"deny"`) {
		t.Fatalf("subagent under the main thread's binding denied:\n%s", out)
	}
}

// TestHookBindWorkSubagentStartWithTruncatedOutput (B-0002) — the case of
// T-0005 on 2026-11-14: a dev subagent ran `cerne feature start T-0005 2>&1 |
// tail -5`; tail cut the "T-0005: approved → in_development" line, the hook
// bound nothing, and both complete's stamp and `cost --stamp` found no session
// until a manual `cost attribute`. The start did happen (the clone holds the
// feature in_development): the subagent's own key binds, the main thread's
// binding stays its own, and the cost stamps with no attribute.
func TestHookBindWorkSubagentStartWithTruncatedOutput(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	seedResultFeatures(t, repoDir, domain.StateInDevelopment, domain.StateInDevelopment) // F-0001 the dev's, F-0002 the TL's
	startedNow(t, repoDir, "F-0001")
	if err := app.BindSession(cacheDir, "sess-tl", "F-0002"); err != nil {
		t.Fatal(err)
	}
	start := withAgent(hookJSON(t, "sess-tl", projDir, "Bash",
		map[string]any{"command": "cd " + projDir + " && cerne feature start F-0001 2>&1 | tail -5"},
		map[string]any{"stdout": "Next step:\n  - before the code: consult the active notes\n  - keep progress real-time\n  - when done: fill in the result\ncerne: wrote to project \"p\""}), "x")
	if out, err := execCerneStdin(t, start, "hook", "bind-work"); err != nil {
		t.Fatalf("hook bind-work: %v\n%s", err, out)
	}
	if id, ok, err := app.CurrentBinding(cacheDir, repoDir, "sess-tl", "x"); err != nil || !ok || id != "F-0001" {
		t.Fatalf("subagent binding = (%q, %v, %v), want F-0001", id, ok, err)
	}
	if id, ok, err := app.CurrentBinding(cacheDir, repoDir, "sess-tl", ""); err != nil || !ok || id != "F-0002" {
		t.Fatalf("main binding = (%q, %v, %v), want the TL's F-0002", id, ok, err)
	}

	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	writeTranscript(t, root, "sess-tl/subagents/agent-x.jsonl",
		costLine(time.Now().UTC().Add(time.Minute).Format(time.RFC3339), "m1", "claude-sonnet-5", "x", 1, 10, 100, 1000))
	out, err := execCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	if err != nil || !stampedLine.MatchString(out) {
		t.Fatalf("complete did not stamp the subagent's cost: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "cost", "F-0001", "--stamp", "--dir", projDir); err != nil || !strings.Contains(out, "unchanged") {
		t.Fatalf("cost --stamp: %v\n%s", err, out)
	}
}

// TestHookBindWorkTruncatedStartNeedsARealStart (B-0002): without the
// transition line, only a command that runs `cerne feature start` on a
// feature the clone holds in_development binds — a mention (a commit message)
// or a refused start binds nothing.
func TestHookBindWorkTruncatedStartNeedsARealStart(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	seedResultFeatures(t, repoDir, domain.StateInDevelopment, domain.StateApproved) // F-0001 started, F-0002 not
	for _, command := range []string{
		`git commit -m "fix: cerne feature start F-0001 2>&1 | tail -5"`,
		"cerne feature start F-0002 2>&1 | tail -5",
		"cerne feature start F-0001 --help | tail -5",
	} {
		payload := withAgent(hookJSON(t, "sess-tl", projDir, "Bash",
			map[string]any{"command": command}, map[string]any{"stdout": "Next step:"}), "x")
		if out, err := execCerneStdin(t, payload, "hook", "bind-work"); err != nil {
			t.Fatalf("%s: %v\n%s", command, err, out)
		}
		if _, err := os.Stat(filepath.Join(cacheDir, "sessions", "sess-tl.x")); !os.IsNotExist(err) {
			t.Fatalf("%s: bound (%v), want no binding", command, err)
		}
	}
}

// TestHookBindWorkQuotedStartIsNotARun (B-0094): a start verb inside quoted
// text is a mention, even when another command on the line prints what a
// start would ("in_development", "W-… created (active)"). On 2026-11-27 a
// `claude -p` prompt quoting `cerne feature start F-0001`, chained with
// `cerne show F-0001`, bound the real session to the founding case. Only the
// command that runs the verb binds, with the id it names.
func TestHookBindWorkQuotedStartIsNotARun(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	seedResultFeatures(t, repoDir, domain.StateInDevelopment, domain.StateInDevelopment) // F-0001, F-0002
	startedNow(t, repoDir, "F-0001", "F-0002")
	show := mustCerne(t, "show", "F-0001", "--dir", projDir)
	if !strings.Contains(show, "in_development") {
		t.Fatalf("cerne show prints no in_development, the case reproduces nothing:\n%s", show)
	}
	for i, tc := range []struct{ command, stdout, want string }{
		{`echo 'rode cerne feature start F-0001 depois' && cerne show F-0001`, "rode cerne feature start F-0001 depois\n" + show, ""},
		{`echo 'rode cerne work start depois' && cat sessao.log`, "rode cerne work start depois\nW-0001 created (active) — x", ""},
		{`echo 'rode cerne handoff take HO-0001' && cat sessao.log`, "rode cerne handoff take HO-0001\nW-0001 created (active) — x", ""},
		{"cerne feature start F-0001", "F-0001: approved → in_development", "F-0001"},
		{"cd " + projDir + " && cerne feature start F-0001 2>&1 | tail -5", "Next step:", "F-0001"},
		{`echo 'cerne feature start F-0002' && cerne feature start F-0001`, "cerne feature start F-0002\nF-0001: approved → in_development", "F-0001"},
		{`echo 'cerne work start depois' && cerne feature start F-0001`, "cerne work start depois\nF-0001: approved → in_development", "F-0001"},
		{"./bin/cerne.exe feature start F-0001", "F-0001: approved → in_development", "F-0001"}, // the Windows dogfood build
	} {
		sess := fmt.Sprintf("sess-%d", i)
		payload := hookJSON(t, sess, projDir, "Bash", map[string]any{"command": tc.command}, map[string]any{"stdout": tc.stdout})
		if out, err := execCerneStdin(t, payload, "hook", "bind-work"); err != nil {
			t.Fatalf("%s: %v\n%s", tc.command, err, out)
		}
		raw, _ := os.ReadFile(filepath.Join(cacheDir, "sessions", sess))
		ledger, _ := os.ReadFile(filepath.Join(cacheDir, "costbind.ndjson"))
		if got := strings.TrimSpace(string(raw)); got != tc.want {
			t.Errorf("%s: bound to %q, want %q", tc.command, got, tc.want)
		}
		if tc.want == "" && strings.Contains(string(ledger), `"session_id":"`+sess+`"`) {
			t.Errorf("%s: wrote a ledger line:\n%s", tc.command, ledger)
		}
	}
}

// TestHookBindWorkStartInsideSubstitution (B-0139): a cerne verb run inside
// $( ) or backticks — bare, after an assignment, or inside double quotes,
// where the shell still runs it — is a run. On 2026-12-19
// `W=$(cerne work start "…"); echo "$W"` printed "W-1225 created (active)"
// and the hook took it for a mention: no binding and no unbound warning, so
// the work closed with "cost not measured: no session bound". Single quotes
// keep it a mention (B-0094), and so does text around a substitution.
func TestHookBindWorkStartInsideSubstitution(t *testing.T) { // B-0139
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	seedResultFeatures(t, repoDir, domain.StateInDevelopment, domain.StateInDevelopment) // F-0001, F-0002
	startedNow(t, repoDir, "F-0001", "F-0002")
	started := "F-0001: approved → in_development"
	work := mustCerne(t, "work", "start", "Avaliar o e-mail de prospecção", "--dir", projDir) // W-0001
	for i, tc := range []struct{ command, stdout, want string }{
		{`W=$(cerne work start "Avaliar o e-mail de prospecção"); echo "$W"`, work, "W-0001"},
		{`S=$(cerne feature start F-0001); echo "$S"`, started, "F-0001"},
		{`echo "$(cerne feature start F-0001)"`, started, "F-0001"},
		{`S="$(cerne feature start F-0001)"`, started, "F-0001"},
		{"S=`cerne feature start F-0001`; echo $S", started, "F-0001"},
		{`echo "$(cd ` + projDir + ` && cerne feature start F-0001)"`, started, "F-0001"},
		{`echo '$(cerne feature start F-0001)' && cerne show F-0001`, started, ""},
		{`echo "hoje $(date) rode cerne feature start F-0002" && cerne show F-0002`, started, ""},
	} {
		sess := fmt.Sprintf("sess-%d", i)
		payload := hookJSON(t, sess, projDir, "Bash", map[string]any{"command": tc.command}, map[string]any{"stdout": tc.stdout})
		if out, err := execCerneStdin(t, payload, "hook", "bind-work"); err != nil {
			t.Fatalf("%s: %v\n%s", tc.command, err, out)
		}
		raw, _ := os.ReadFile(filepath.Join(cacheDir, "sessions", sess))
		if got := strings.TrimSpace(string(raw)); got != tc.want {
			t.Errorf("%s: bound to %q, want %q", tc.command, got, tc.want)
		}
	}
	// The card opener reads the same runs.
	if c := `ID=$(cerne bug new "x" --origin agent)`; !runsCerne(c, cerneCardNewRe) {
		t.Errorf("%s: not seen as a cerne run", c)
	}
}

// B-0139: a start inside a substitution whose output never reaches the hook
// (captured and not echoed) warns like a bare one (F-0876), never in silence.
func TestHookBindWorkWarnsInsideSubstitution(t *testing.T) { // B-0139
	got, _, hookOut := bindFromBash(t, `W=$(cerne work start "Trabalho recem criado")`,
		func(_, _ string) string { return "" })
	if got != "" {
		t.Fatalf("nothing to bind from, got %q", got)
	}
	if !strings.Contains(hookOut, "NOT bound") {
		t.Fatalf("hook output has no NOT bound warning:\n%s", hookOut)
	}
}

// TestHookBindWorkBindsHandoffTake (F-0376 task 1: Claude Code exposes no
// subagent id to Bash, so the take binds through the hook, like work start):
// the real `cerne handoff take` output binds the main thread's key from the
// main thread (F-0368 crit. 3 stays green) and the subagent's own key from a
// subagent, leaving the main thread's binding alone.
func TestHookBindWorkBindsHandoffTake(t *testing.T) {
	for _, agent := range []string{"", "a0dev"} {
		t.Run("agent="+agent, func(t *testing.T) {
			projDir, repoDir := handoffProject(t)
			cacheDir := filepath.Dir(repoDir)
			mustCerne(t, "work", "start", "Coordenar o lote", "--dir", projDir) // W-0002, the TL's
			if err := app.BindSession(cacheDir, "sess-tl", "W-0002"); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CERNE_SESSION", "sess-tl")
			out := mustCerne(t, "handoff", "take", "HO-0001", "--note", "li", "--dir", projDir) // W-0003
			if _, err := os.Stat(filepath.Join(cacheDir, "sessions", "sess-tl."+agent)); agent != "" && !os.IsNotExist(err) {
				t.Fatalf("the take bound before the hook: %v", err)
			}
			payload := hookJSON(t, "sess-tl", projDir, "Bash",
				map[string]any{"command": "cerne handoff take HO-0001 --note li"}, map[string]any{"stdout": out})
			if agent != "" {
				payload = withAgent(payload, agent)
			}
			if o, err := execCerneStdin(t, payload, "hook", "bind-work"); err != nil {
				t.Fatalf("bind-work: %v\n%s", err, o)
			}
			mainWant := "W-0003"
			if agent != "" {
				mainWant = "W-0002"
				if id, ok, err := app.CurrentBinding(cacheDir, repoDir, "sess-tl", agent); err != nil || !ok || id != "W-0003" {
					t.Fatalf("subagent binding = (%q, %v, %v), want W-0003", id, ok, err)
				}
			}
			if id, ok, err := app.CurrentBinding(cacheDir, repoDir, "sess-tl", ""); err != nil || !ok || id != mainWant {
				t.Fatalf("main binding = (%q, %v, %v), want %s", id, ok, err, mainWant)
			}
		})
	}
}

// TestHookCompactionReadsMainOnly (F-0376 contract): PreCompact and the
// post-compaction SessionStart block read the main thread's binding only — a
// subagent's W- is not the session's to keep across compaction.
func TestHookCompactionReadsMainOnly(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	mustCerne(t, "work", "start", "Do dev", "--dir", projDir)
	if err := app.BindSessionAgent(filepath.Dir(repoDir), "sess-tl", "a0dev", "", "W-0001"); err != nil {
		t.Fatal(err)
	}
	payload := `{"session_id":"sess-tl","cwd":` + jsonString(projDir) + `,"hook_event_name":"PreCompact","trigger":"auto"}`
	if out, err := execCerneStdin(t, payload, "hook", "precompact"); err != nil || out != "" {
		t.Fatalf("precompact = %v %q, want silence", err, out)
	}
	out, err := execCerneStdin(t, sessionPayload("sess-tl", projDir, "compact"), "hook", "session-context")
	if err != nil || strings.Contains(out, "AFTER COMPACTION") {
		t.Fatalf("session-context compact = %v\n%s, want no compaction block", err, out)
	}
}

// TestHookUnsafeSessionIDIsVisible (F-0376 critic round 1, item 2): a session
// id with a dot cannot be a binding key. The bind hook says so on stderr
// (exit 0); the work gate stays fail-open (N-0021: such a session could never
// bind, a deny would lock it out for good) and names the cause on stderr.
func TestHookUnsafeSessionIDIsVisible(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	enableWorkGate(t, projDir)
	startedNow(t, repoDir, "F-0002")
	bind := hookJSON(t, "sess.1", projDir, "Bash",
		map[string]any{"command": "cerne feature start F-0002"},
		map[string]any{"stdout": "F-0002: approved → in_development"})
	out, err := execCerneStdin(t, bind, "hook", "bind-work")
	if err != nil || !strings.Contains(out, "warning: session binding not recorded:") || !strings.Contains(out, "unsafe session id") {
		t.Fatalf("bind-work = %v\n%q, want the stderr warning", err, out)
	}
	edit := hookJSON(t, "sess.1", projDir, "Edit", map[string]any{"file_path": filepath.Join(projDir, "internal", "a.go")}, nil)
	out, err = execCerneStdin(t, edit, "hook", "work-gate")
	if err != nil || strings.Contains(out, `"deny"`) || !strings.Contains(out, "warning:") || !strings.Contains(out, "unsafe session id") {
		t.Fatalf("work-gate = %v\n%q, want fail-open with the cause on stderr", err, out)
	}
}
