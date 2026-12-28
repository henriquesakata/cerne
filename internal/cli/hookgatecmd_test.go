package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/project"
)

// execCerneStdin runs the CLI with args feeding stdin — the hook plumbing
// subcommands read their payload there.
func execCerneStdin(t testing.TB, stdin string, args ...string) (string, error) {
	t.Helper()
	root := Root()
	out := &bytes.Buffer{}
	root.SetIn(strings.NewReader(stdin))
	root.SetOut(out)
	root.SetErr(out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func hookJSON(t testing.TB, sessionID, cwd, toolName string, toolInput, toolResponse any) string {
	t.Helper()
	payload := map[string]any{
		"session_id": sessionID,
		"cwd":        cwd,
		"tool_name":  toolName,
		"tool_input": toolInput,
	}
	if toolResponse != nil {
		payload["tool_response"] = toolResponse
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal hook payload: %v", err)
	}
	return string(raw)
}

// enableWorkGate rewrites the project's .cernerc with [gates] work_gate on.
func enableWorkGate(t *testing.T, projDir string, extraAllow ...string) {
	t.Helper()
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	cfg.Gates.WorkGate = "on"
	cfg.Gates.WorkGateAllow = extraAllow
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
}

// TestHookBindWorkBindsFromWorkStart (F-0151 crit. 1): a successful
// `cerne work start` seen by the PostToolUse hook binds the session to the
// minted W- id.
func TestHookBindWorkBindsFromWorkStart(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "work", "start", "Investigar erro X", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\noutput: %s", err, out)
	}

	stdin := hookJSON(t, "sess-hook", projDir, "Bash",
		map[string]any{"command": `cerne work start "Investigar erro X"`},
		map[string]any{"stdout": "W-0001 criada (active) — Investigar erro X (ator: agent)"})
	if out, err := execCerneStdin(t, stdin, "hook", "bind-work"); err != nil {
		t.Fatalf("hook bind-work: %v\noutput: %s", err, out)
	}

	cacheDir := filepath.Dir(repoDir)
	id, ok, err := app.CurrentBinding(cacheDir, repoDir, "sess-hook", "")
	if err != nil {
		t.Fatalf("CurrentBinding: %v", err)
	}
	if !ok || id != "W-0001" {
		t.Fatalf("binding = (%q, %v), want (W-0001, true)", id, ok)
	}
}

// TestHookBindWorkRecordsAgentInLedger (F-0309; F-0376 crit. 1): a bind fired
// from inside a subagent records the payload's agent_id (and the claude-code
// harness) on the cost ledger line, and binds the (session, agent) key — never
// the main thread's.
func TestHookBindWorkRecordsAgentInLedger(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "work", "start", "Investigar erro X", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\noutput: %s", err, out)
	}
	stdin := strings.Replace(hookJSON(t, "sess-hook", projDir, "Bash",
		map[string]any{"command": `cerne work start "Investigar erro X"`},
		map[string]any{"stdout": "W-0001 criada (active) — Investigar erro X (ator: agent)"}),
		"{", `{"agent_id":"a1b2",`, 1)
	if out, err := execCerneStdin(t, stdin, "hook", "bind-work"); err != nil {
		t.Fatalf("hook bind-work: %v\noutput: %s", err, out)
	}

	cacheDir := filepath.Dir(repoDir)
	if id, ok, err := app.CurrentBinding(cacheDir, repoDir, "sess-hook", "a1b2"); err != nil || !ok || id != "W-0001" {
		t.Fatalf("agent binding = (%q, %v, %v), want (W-0001, true)", id, ok, err)
	}
	if id, ok, err := app.CurrentBinding(cacheDir, repoDir, "sess-hook", ""); err != nil || ok {
		t.Fatalf("main binding = (%q, %v, %v), want absent: the subagent bound its own key", id, ok, err)
	}
	raw, err := os.ReadFile(filepath.Join(cacheDir, "costbind.ndjson"))
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	var b cost.Bind
	if err := json.Unmarshal(bytes.TrimSpace(raw), &b); err != nil {
		t.Fatalf("ledger %q: %v", raw, err)
	}
	if b.Session != "sess-hook" || b.Agent != "a1b2" || b.Entity != "W-0001" || b.Harness != cost.HarnessClaudeCode {
		t.Fatalf("ledger line = %+v, want sess-hook/a1b2/W-0001/claude-code", b)
	}
}

// TestHookBindWorkIgnoresOtherCommands: unrelated Bash calls, and hook input
// that is not even JSON, bind nothing and never error (fail-open plumbing).
func TestHookBindWorkIgnoresOtherCommands(t *testing.T) {
	projDir, _, repoDir := setupProject(t)

	for name, stdin := range map[string]string{
		"other command": hookJSON(t, "sess-a", projDir, "Bash",
			map[string]any{"command": "go test ./..."}, map[string]any{"stdout": "ok W-0001"}),
		"failed work start (no id in response)": hookJSON(t, "sess-a", projDir, "Bash",
			map[string]any{"command": "cerne work start x"}, map[string]any{"stdout": "Error: similar exists"}),
		"not json": "garbage{",
	} {
		if out, err := execCerneStdin(t, stdin, "hook", "bind-work"); err != nil {
			t.Fatalf("%s: hook bind-work errored: %v\noutput: %s", name, err, out)
		}
	}
	if _, ok, _ := app.CurrentBinding(filepath.Dir(repoDir), repoDir, "sess-a", ""); ok {
		t.Fatal("nothing should have been bound")
	}
}

// TestHookWorkGateDeniesUnbound (F-0151 crit. 2): gate on + project file +
// unbound session -> deny JSON with an actionable reason.
func TestHookWorkGateDeniesUnbound(t *testing.T) {
	projDir, _, _ := setupProject(t)
	enableWorkGate(t, projDir)

	stdin := hookJSON(t, "sess-unbound", projDir, "Edit",
		map[string]any{"file_path": filepath.Join(projDir, "internal", "a.go")}, nil)
	out, err := execCerneStdin(t, stdin, "hook", "work-gate")
	if err != nil {
		t.Fatalf("hook work-gate: %v\noutput: %s", err, out)
	}
	var d gateDeny
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("deny output is not JSON: %v\noutput: %s", err, out)
	}
	if d.HookSpecificOutput.PermissionDecision != "deny" {
		t.Fatalf("decision = %q, want deny:\n%s", d.HookSpecificOutput.PermissionDecision, out)
	}
	if !strings.Contains(d.HookSpecificOutput.PermissionDecisionReason, "cerne work start") {
		t.Fatalf("reason not actionable:\n%s", out)
	}
}

// TestHookWorkGateAllows (crit. 3/4): bound session, allowlisted paths, and a
// disabled gate all pass silently (no output at all).
func TestHookWorkGateAllows(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	enableWorkGate(t, projDir, "docs/**")
	if out, err := execCerne(t, "work", "start", "Investigar erro X", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\noutput: %s", err, out)
	}
	cacheDir := filepath.Dir(repoDir)
	if err := app.BindSession(cacheDir, "sess-bound", "W-0001"); err != nil {
		t.Fatalf("BindSession: %v", err)
	}

	codePath := filepath.Join(projDir, "internal", "a.go")
	cases := map[string]string{
		"bound session":   hookJSON(t, "sess-bound", projDir, "Edit", map[string]any{"file_path": codePath}, nil),
		".docs path":      hookJSON(t, "sess-x", projDir, "Write", map[string]any{"file_path": filepath.Join(projDir, ".docs", "n.md")}, nil),
		"extra allowlist": hookJSON(t, "sess-x", projDir, "Write", map[string]any{"file_path": filepath.Join(projDir, "docs", "n.md")}, nil),
		"outside project": hookJSON(t, "sess-x", projDir, "Edit", map[string]any{"file_path": filepath.Join(t.TempDir(), "s.md")}, nil),
	}
	for name, stdin := range cases {
		out, err := execCerneStdin(t, stdin, "hook", "work-gate")
		if err != nil {
			t.Fatalf("%s: %v\noutput: %s", name, err, out)
		}
		if strings.TrimSpace(out) != "" {
			t.Fatalf("%s: allow must be silent, got:\n%s", name, out)
		}
	}

	// Gate off (default config): even the unbound project file passes.
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	cfg.Gates.WorkGate = ""
	cfg.Gates.WorkGateAllow = nil
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	stdin := hookJSON(t, "sess-x", projDir, "Edit", map[string]any{"file_path": codePath}, nil)
	out, err := execCerneStdin(t, stdin, "hook", "work-gate")
	if err != nil {
		t.Fatalf("gate off: %v\noutput: %s", err, out)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("gate off must be silent, got:\n%s", out)
	}
}

// TestHookBindWorkBindsFromFeatureStart (crit. 1): a confirmed
// `cerne feature start F-…` binds the F- id taken from the command.
func TestHookBindWorkBindsFromFeatureStart(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	startedNow(t, repoDir, "F-0002")
	stdin := hookJSON(t, "sess-f", projDir, "Bash",
		map[string]any{"command": "cerne feature start F-0002"},
		map[string]any{"stdout": "F-0002: approved → in_development"})
	if out, err := execCerneStdin(t, stdin, "hook", "bind-work"); err != nil {
		t.Fatalf("hook bind-work: %v\noutput: %s", err, out)
	}
	// Assert the raw bind happened, in the binding file.
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "sessions", "sess-f"))
	if err != nil {
		t.Fatalf("binding file: %v", err)
	}
	if got := strings.TrimSpace(string(raw)); got != "F-0002" {
		t.Fatalf("bound id = %q, want F-0002", got)
	}
}

// TestHookBindWorkBindsEpicAndTaskStart (F-0309 C5): `feature start` of an
// E- or T- binds it like an F- — each start writes its ledger line.
func TestHookBindWorkBindsEpicAndTaskStart(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	startedNow(t, repoDir, "T-0007", "E-0002", "F-0005")
	for i, id := range []string{"T-0007", "E-0002", "F-0005"} {
		stdin := hookJSON(t, "sess-"+id, projDir, "Bash",
			map[string]any{"command": "cerne feature start " + id},
			map[string]any{"stdout": id + ": approved → in_development"})
		if out, err := execCerneStdin(t, stdin, "hook", "bind-work"); err != nil {
			t.Fatalf("%s: hook bind-work: %v\noutput: %s", id, err, out)
		}
		raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "costbind.ndjson"))
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) != i+1 || !strings.Contains(lines[i], `"entity_id":"`+id+`"`) {
			t.Fatalf("%s: ledger =\n%s", id, raw)
		}
	}
}

// TestHookBindWorkHarnessFromFormat (F-0309 C9): a bind delivered under a
// non-Claude --format records harness "other" even with CLAUDECODE=1 inherited;
// under --format claude the CLAUDECODE check still decides.
func TestHookBindWorkHarnessFromFormat(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	projDir, _, repoDir := setupProject(t)
	startedNow(t, repoDir, "F-0002")
	for _, format := range []string{"codex", "claude"} {
		stdin := hookJSON(t, "sess-"+format, projDir, "Bash",
			map[string]any{"command": "cerne feature start F-0002"},
			map[string]any{"stdout": "F-0002: approved → in_development"})
		if out, err := execCerneStdin(t, stdin, "hook", "bind-work", "--format", format); err != nil {
			t.Fatalf("%s: %v\n%s", format, err, out)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "costbind.ndjson"))
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"harness":"other"`) || !strings.Contains(lines[1], `"harness":"claude-code"`) {
		t.Fatalf("ledger =\n%s", raw)
	}
}

// TestHookBindWorkHarnessCopilot: under COPILOT_CLI=1 a copilot payload, and
// the .claude layer's claude-format call, record harness copilot; another
// format stays other.
func TestHookBindWorkHarnessCopilot(t *testing.T) { // F-0629 crit. 1
	t.Setenv("CLAUDECODE", "")
	t.Setenv("COPILOT_CLI", "1")
	projDir, _, repoDir := setupProject(t)
	startedNow(t, repoDir, "F-0002")
	want := map[string]string{"copilot": "copilot", "claude": "copilot", "codex": "other"}
	for _, format := range []string{"copilot", "claude", "codex"} {
		stdin := hookJSON(t, "sess-"+format, projDir, "Bash",
			map[string]any{"command": "cerne feature start F-0002"},
			map[string]any{"stdout": "F-0002: approved → in_development"})
		if out, err := execCerneStdin(t, stdin, "hook", "bind-work", "--format", format); err != nil {
			t.Fatalf("%s: %v\n%s", format, err, out)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "costbind.ndjson"))
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("ledger =\n%s", raw)
	}
	for i, format := range []string{"copilot", "claude", "codex"} {
		if !strings.Contains(lines[i], `"harness":"`+want[format]+`"`) {
			t.Errorf("%s: %s", format, lines[i])
		}
	}
}

// TestHookWorkGateDenyHint (F-0170 crit. 4): with [gates] work_gate_hint set,
// the deny reason carries the project's suffix; without it, the reason stays
// free of any hint separator.
func TestHookWorkGateDenyHint(t *testing.T) {
	projDir, _, _ := setupProject(t)
	enableWorkGate(t, projDir)
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	cfg.Gates.WorkGateHint = "see the project convention catalog"
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	stdin := hookJSON(t, "sess-hint", projDir, "Edit",
		map[string]any{"file_path": filepath.Join(projDir, "internal", "a.go")}, nil)
	out, err := execCerneStdin(t, stdin, "hook", "work-gate")
	if err != nil {
		t.Fatalf("hook work-gate: %v\noutput: %s", err, out)
	}
	var d gateDeny
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("deny output is not JSON: %v\noutput: %s", err, out)
	}
	if !strings.Contains(d.HookSpecificOutput.PermissionDecisionReason, "see the project convention catalog") {
		t.Fatalf("reason missing hint:\n%s", out)
	}

	// Without the hint the reason must not carry the separator suffix.
	cfg.Gates.WorkGateHint = ""
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	out, err = execCerneStdin(t, stdin, "hook", "work-gate")
	if err != nil {
		t.Fatalf("hook work-gate (no hint): %v\noutput: %s", err, out)
	}
	if strings.Contains(out, "convention catalog") {
		t.Fatalf("reason should have no hint:\n%s", out)
	}
}

// contextEnvelope decodes a hookSpecificOutput additionalContext envelope.
func contextEnvelope(t *testing.T, out string) sessionContext {
	t.Helper()
	var c sessionContext
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		t.Fatalf("not a context envelope: %v\n%s", err, out)
	}
	return c
}

// TestHookWorkGateInjectsNotices (F-0769 crit. 11): an allowed Edit carries the
// session's card notices as PreToolUse additionalContext, once, and no
// decision.
func TestHookWorkGateInjectsNotices(t *testing.T) {
	projDir, _, block := noticeFixture(t)
	enableWorkGate(t, projDir)
	stdin := hookJSON(t, "sess-a", projDir, "Edit", map[string]any{"file_path": filepath.Join(projDir, "internal", "a.go")}, nil)
	out, err := execCerneStdin(t, stdin, "hook", "work-gate")
	if err != nil {
		t.Fatalf("hook work-gate: %v\n%s", err, out)
	}
	c := contextEnvelope(t, out)
	if c.HookSpecificOutput.HookEventName != "PreToolUse" || c.HookSpecificOutput.AdditionalContext != block {
		t.Fatalf("envelope = %+v", c)
	}
	if strings.Contains(out, "permissionDecision") {
		t.Fatalf("an allow must not carry a decision:\n%s", out)
	}
	if out, err := execCerneStdin(t, stdin, "hook", "work-gate"); err != nil || out != "" {
		t.Fatalf("second edit: %v %q, want zero bytes", err, out)
	}
}

// TestHookWorkGateInjectsWithGateOff: the notices ride the gate hook even when
// the gate itself is off, and for codex too (same envelope, R-0035).
func TestHookWorkGateInjectsWithGateOff(t *testing.T) {
	projDir, repoDir, block := noticeFixture(t)
	for _, c := range []struct {
		sess string
		args []string
	}{{"sess-a", []string{"hook", "work-gate"}}, {"sess-c", []string{"hook", "work-gate", "--format", "codex"}}} {
		seedCardNotice(t, repoDir, c.sess, cardLine) // an unregistered session still gets its notices
		stdin := hookJSON(t, c.sess, projDir, "Write", map[string]any{"file_path": filepath.Join(projDir, "x.go")}, nil)
		out, err := execCerneStdin(t, stdin, c.args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", c.args, err, out)
		}
		if got := contextEnvelope(t, out).HookSpecificOutput.AdditionalContext; got != block {
			t.Fatalf("%v: context = %q", c.args, got)
		}
	}
	seedCardNotice(t, repoDir, "sess-d", cardLine)
	for _, format := range []string{"cursor", "gemini"} {
		stdin := hookJSON(t, "sess-d", projDir, "Write", map[string]any{"file_path": filepath.Join(projDir, "x.go")}, nil)
		if out, err := execCerneStdin(t, stdin, "hook", "work-gate", "--format", format); err != nil || out != "" {
			t.Fatalf("%s: no documented allow context — want silence, got %v\n%s", format, err, out)
		}
	}
}

// TestHookWorkGateDenyUnchanged: a deny is byte-for-byte what it was, and
// takes no card notice.
func TestHookWorkGateDenyUnchanged(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	enableWorkGate(t, projDir)
	stdin := hookJSON(t, "sess-unbound", projDir, "Edit", map[string]any{"file_path": filepath.Join(projDir, "internal", "a.go")}, nil)
	before, err := execCerneStdin(t, stdin, "hook", "work-gate")
	if err != nil {
		t.Fatal(err)
	}
	seedCardNotice(t, repoDir, "sess-unbound", cardLine)
	after, err := execCerneStdin(t, stdin, "hook", "work-gate")
	if err != nil || after != before || !strings.Contains(after, `"permissionDecision":"deny"`) {
		t.Fatalf("deny changed:\nbefore %s\nafter  %s", before, after)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(repoDir), "notices", "sess-unbound.ndjson")); err != nil {
		t.Fatalf("a deny consumed the notice: %v", err)
	}
}

// TestHookWorkGateNoticesFailOpen (N-0021): a corrupt or unreadable notice file
// never breaks the Edit — exit 0, nothing printed.
func TestHookWorkGateNoticesFailOpen(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	dir := filepath.Join(filepath.Dir(repoDir), "notices")
	stdin := hookJSON(t, "sess-a", projDir, "Edit", map[string]any{"file_path": filepath.Join(projDir, "a.go")}, nil)
	run := func(name string) {
		t.Helper()
		if out, err := execCerneStdin(t, stdin, "hook", "work-gate"); err != nil || out != "" {
			t.Fatalf("%s: %v %q, want silent exit 0", name, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "sess-a.ndjson"), 0o755); err != nil {
		t.Fatal(err)
	}
	run("unreadable")
	if err := os.RemoveAll(filepath.Join(dir, "sess-a.ndjson")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sess-a.ndjson"), []byte("garbage{\n\x00\x01"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("corrupt")
}

// TestHookBindRecordsOpenedFromCardNew (F-0486 crit. 1): a card created by
// `cerne feature|task|bug|epic new` records the session as its opener, in the
// opening file only — the session's live binding and the cost ledger are
// untouched. A mention of the command, or a refused creation, records nothing.
func TestHookBindRecordsOpenedFromCardNew(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	createdNow(t, repoDir, "F-0001", "T-0002", "B-0003", "E-0004")
	run := func(command, stdout string) {
		t.Helper()
		stdin := hookJSON(t, "sess-open", projDir, "Bash", map[string]any{"command": command}, map[string]any{"stdout": stdout})
		if out, err := execCerneStdin(t, stdin, "hook", "bind-work"); err != nil {
			t.Fatalf("hook bind-work: %v\noutput: %s", err, out)
		}
	}
	run(`cerne feature new "X" --context "why"`, "✓ F-0001 created (candidate) with spec — already synced.")
	run(`cerne task new "X" --parent E-0004`, "T-0002 created (approved) with its context seeded into the spec.")
	run(`./bin/cerne bug new "X" 2>&1`, "B-0003 created (approved) with its report as the spec.")
	run(`CERNE_ACTOR=agent cerne epic new "X" --context "why"`, "E-0004 created (candidate) with its context seeded into the spec.")
	// Not a creation: a mention, a help page, a refusal.
	run(`grep -n "feature new" notes.md`, "F-0009 created (candidate)")
	run(`cerne feature new --help`, "F-0010 created (candidate)")
	run(`cerne feature new "Dup" --context "y"`, "Error: a similar live feature exists: F-0001")

	opened, err := cost.ReadMarks(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range opened {
		if b.Session != "sess-open" || b.Harness != cost.HarnessClaudeCode || b.Role != app.RoleOpened {
			t.Fatalf("opening mark %+v, want sess-open opened under claude-code", b)
		}
		got = append(got, b.Entity)
	}
	if want := []string{"F-0001", "T-0002", "B-0003", "E-0004"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("opened = %v, want %v", got, want)
	}
	if id, ok, err := app.CurrentBinding(cacheDir, repoDir, "sess-open", ""); err != nil || ok {
		t.Fatalf("live binding = (%q, %v, %v), want none: opening a card binds nothing", id, ok, err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "costbind.ndjson")); !os.IsNotExist(err) {
		t.Fatalf("cost ledger written by a card creation (stat err %v)", err)
	}
}

// TestHookBindCardNewChainStillBinds (F-0486, critic finding 6): a chain that
// creates a card and then starts one records the opening and still binds.
func TestHookBindCardNewChainStillBinds(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	createdNow(t, repoDir, "F-0006")
	startedNow(t, repoDir, "F-0007")
	stdin := hookJSON(t, "sess-chain", projDir, "Bash",
		map[string]any{"command": `cerne feature new "X" --context "y" && cerne feature start F-0007`},
		map[string]any{"stdout": "✓ F-0006 created (candidate)\nF-0007: approved → in_development"})
	if out, err := execCerneStdin(t, stdin, "hook", "bind-work"); err != nil {
		t.Fatalf("hook bind-work: %v\n%s", err, out)
	}
	marks, err := cost.ReadMarks(cacheDir)
	if err != nil || len(marks) != 1 || marks[0].Entity != "F-0006" {
		t.Fatalf("marks = %+v (%v), want the opening of F-0006", marks, err)
	}
	binds, err := cost.ReadBinds(cacheDir)
	if err != nil || len(binds) != 1 || binds[0].Entity != "F-0007" {
		t.Fatalf("binds = %+v (%v), want the start of F-0007 bound", binds, err)
	}
}

// TestHookBindWorkHarnessCodex: a payload whose transcript_path is the Codex
// rollout of its own session records harness codex; the same payload with a
// Claude transcript, or another session's rollout, keeps the older harness.
func TestHookBindWorkHarnessCodex(t *testing.T) { // F-0669 crit. 3
	t.Setenv("CLAUDECODE", "")
	t.Setenv("COPILOT_CLI", "")
	projDir, _, repoDir := setupProject(t)
	startedNow(t, repoDir, "F-0002")
	const id = "019b0000-0000-7000-8000-0000000000a1"
	cases := []struct{ session, transcript, harness string }{
		{id, "/h/sessions/2026/12/21/rollout-2026-12-21T10-00-00-" + id + ".jsonl", "codex"},
		{id + "x", "/h/.claude/projects/p/" + id + "x.jsonl", "other"},
		{id + "y", "/h/sessions/2026/12/21/rollout-2026-12-21T10-00-00-" + id + ".jsonl", "other"},
		{id + "z", "", "other"},
	}
	for _, c := range cases {
		var p map[string]any
		_ = json.Unmarshal([]byte(hookJSON(t, c.session, projDir, "Bash",
			map[string]any{"command": "cerne feature start F-0002"},
			map[string]any{"stdout": "F-0002: approved → in_development"})), &p)
		p["transcript_path"] = c.transcript
		raw, _ := json.Marshal(p)
		if out, err := execCerneStdin(t, string(raw), "hook", "bind-work", "--format", "codex"); err != nil {
			t.Fatalf("%s: %v\n%s", c.session, err, out)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "costbind.ndjson"))
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != len(cases) {
		t.Fatalf("ledger =\n%s", raw)
	}
	for i, c := range cases {
		if !strings.Contains(lines[i], `"harness":"`+c.harness+`"`) {
			t.Errorf("%s: %s", c.session, lines[i])
		}
	}
}
