package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// rig is a fake HOME with a probe fixture and an empty repository root.
type rig struct {
	home, dir, repo string
}

func newRig(t *testing.T) rig {
	t.Helper()
	home := t.TempDir()
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	t.Setenv("HOME", home)
	r := rig{home: home, dir: filepath.Join(home, "fx"), repo: filepath.Join(t.TempDir(), "repo")}
	for _, d := range []string{r.dir, filepath.Join(r.repo, "internal", "hooks")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r rig) write(t *testing.T, rel, body string) {
	t.Helper()
	p := filepath.Join(r.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func do(args ...string) (int, string, string) {
	var o, e bytes.Buffer
	code := run(args, &o, &e)
	return code, o.String(), e.String()
}

func readJSON(t *testing.T, p string, v any) {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%s: %v", p, err)
	}
}

// F-0631 crit. 1, 2
func TestHooksMergesWithoutDroppingCerneEntries(t *testing.T) {
	r := newRig(t)
	r.write(t, ".claude/settings.json", `{"hooks":{"PreToolUse":[{"matcher":"Edit|Write","hooks":[{"type":"command","command":"cerne hook work-gate"}]}]}}`)
	capture := filepath.Join(r.home, "capture.sh")
	for i := 0; i < 2; i++ { // idempotent
		if code, _, e := do("hooks", "--surface", "app", "--dir", r.dir, "--capture", capture); code != 0 {
			t.Fatalf("hooks exit %d: %s", code, e)
		}
	}
	var claude struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	readJSON(t, filepath.Join(r.dir, ".claude/settings.json"), &claude)
	var cmds []string
	for _, g := range claude.Hooks["PreToolUse"] {
		for _, h := range g.Hooks {
			cmds = append(cmds, h.Command)
		}
	}
	joined := strings.Join(cmds, "\n")
	if !strings.Contains(joined, "cerne hook work-gate") {
		t.Fatalf("cerne entry dropped: %q", joined)
	}
	if strings.Count(joined, "claude-settings pascal-PreToolUse") != 1 {
		t.Fatalf("want exactly one pascal capture hook, got %q", joined)
	}
	if _, ok := claude.Hooks["preToolUse"]; !ok {
		t.Fatal("camelCase spelling missing in the claude source")
	}
	var gh struct {
		Version int
		Hooks   map[string][]struct{ Bash string }
	}
	readJSON(t, filepath.Join(r.dir, ".github/hooks/probe.json"), &gh)
	if len(gh.Hooks["preToolUse"]) != 1 || len(gh.Hooks["PreToolUse"]) != 1 || len(gh.Hooks["UserPromptSubmit"]) != 1 {
		t.Fatalf("both spellings expected once each: %+v", gh.Hooks)
	}
	if !strings.Contains(gh.Hooks["preToolUse"][0].Bash, "github-hooks camel-preToolUse") || !strings.Contains(gh.Hooks["preToolUse"][0].Bash, r.dir) {
		t.Fatalf("capture command lacks source, event or fixture path: %q", gh.Hooks["preToolUse"][0].Bash)
	}
	for _, rel := range []string{".github/copilot/settings.json", ".claude/settings.local.json", "probe-plugin/hooks.json"} {
		if _, err := os.Stat(filepath.Join(r.dir, rel)); err != nil {
			t.Errorf("source %s not written", rel)
		}
	}
	// The only file outside the fixture is listed, with its sum.
	raw, err := os.ReadFile(filepath.Join(r.dir, ".probe-outside"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(raw))
	if len(lines) != 2 || lines[1] != filepath.Join(r.home, ".copilot/hooks/cerne-probe.json") {
		t.Fatalf(".probe-outside = %q", raw)
	}
	if _, err := os.Stat(lines[1]); err != nil {
		t.Fatal(err)
	}
}

func TestHooksCLIWritesNothingOutsideTheFixture(t *testing.T) {
	r := newRig(t)
	if code, _, e := do("hooks", "--surface", "cli", "--dir", r.dir, "--capture", "/x/capture.sh"); code != 0 {
		t.Fatalf("exit %d: %s", code, e)
	}
	if _, err := os.Stat(filepath.Join(r.dir, ".probe-outside")); err == nil {
		t.Fatal("the CLI surface must not register an outside file")
	}
	if _, err := os.Stat(filepath.Join(r.home, ".copilot")); err == nil {
		t.Fatal("the CLI surface wrote under ~/.copilot")
	}
}

const nonceStart = "PROBE-github-hooks-camel-sessionStart-zz11"
const nonceAfterTool = "PROBE-claude-settings-pascal-PostToolUse-qq22"

func collectRig(t *testing.T) rig {
	r := newRig(t)
	r.write(t, "captures/github-hooks/camel-sessionStart-1.json", `{"cwd":"`+r.dir+`","sessionId":"abc-123","source":"new","timestamp":1}`)
	r.write(t, "captures/claude-settings/pascal-PostToolUse-1.json", `{"session_id":"abc-123","tool_name":"Bash","cwd":"`+r.home+`/x"}`)
	r.write(t, "captures/env/hook-github-hooks-camel-sessionStart.env", "COPILOT_CLI=1\nCERNE_ACTOR=agent\nCOPILOT_HOOK_DIR="+r.dir+"/hooks\n")
	r.write(t, "captures/worktree.txt", "worktree "+r.dir+"\n")
	r.write(t, "surface-version.txt", "GitHub Copilot CLI 1.0.126-4.\n")
	r.write(t, "plan.txt", "free_limited_copilot\n")
	r.write(t, "cerne-version.txt", "0.99.0\n")
	r.write(t, "copilot-home/session-state/s1/events.jsonl", strings.Join([]string{
		`{"type":"session.start","data":{"copilotVersion":"1.0.126-4","producer":"copilot-agent","sessionId":"abc-123"}}`,
		`{"type":"hook.start","data":{"hookInvocationId":"h1","hookType":"sessionStart","input":{"sessionId":"abc-123"}}}`,
		`{"type":"hook.end","data":{"hookInvocationId":"h1","hookType":"sessionStart","output":{"additionalContext":"` + nonceStart + `"},"success":true}}`,
		`{"type":"assistant.message","data":{"content":"I saw ` + nonceAfterTool + ` after the tool."}}`,
	}, "\n")+"\n")
	return r
}

func cellsOf(t *testing.T, repo string) []hooks.ProbeRun {
	t.Helper()
	var ps []hooks.ProbeRun
	readJSON(t, filepath.Join(repo, "internal/hooks/copilot_probes.json"), &ps)
	return ps
}

// F-0631 crit. 1, 5, 6, 8
func TestCollectWritesFixturesAndTheMatrix(t *testing.T) {
	r := collectRig(t)
	code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16")
	if code != 1 { // failed cells exit 1 by contract, and the matrix is still written
		t.Fatalf("exit %d: %s%s", code, out, e)
	}
	if first := strings.SplitN(out, "\n", 2)[0]; first != "cli 1.0.126-4" {
		t.Fatalf("first line = %q", first)
	}
	ps := cellsOf(t, r.repo)
	if len(ps) != 1 || ps[0].Surface != "cli" || ps[0].Plan != "free_limited_copilot" || ps[0].CerneVersion != "0.99.0" {
		t.Fatalf("matrix = %+v", ps)
	}
	cells := ps[0].Cells
	// The nonce sat only in hook.end for the session start: not proof.
	if c := cells["Live board at session start"]; c.State != "failed" || !strings.Contains(c.Note, "cli") {
		t.Errorf("live board = %+v, want failed naming cli (hook.end is not proof)", c)
	}
	// The post-tool nonce is in assistant.message: effect proof.
	if c := cells["Project channel mid-session (F-0325, B-0054)"]; c.State != "verified" {
		t.Errorf("channel = %+v, want verified", c)
	}
	if c := cells["source:github-hooks"]; c.State != "verified" {
		t.Errorf("source github-hooks = %+v", c)
	}
	if c := cells["source:claude-local"]; c.State != "failed" {
		t.Errorf("source claude-local = %+v, want failed (no capture)", c)
	}
	if c := cells["payload:pascal-PostToolUse"]; c.State != "verified" || !strings.Contains(c.Note, "session_id") {
		t.Errorf("payload = %+v", c)
	}
	if err := hooks.ValidateProbes(hooks.ProviderCopilot, ps, hooks.ParityRows(), r.repo); err != nil {
		t.Fatalf("collected matrix invalid: %v", err)
	}
	// Fixtures: layout, placeholders, nothing personal.
	fx := filepath.Join(r.repo, "internal/cli/testdata/copilot/cli-1.0.126-4")
	var start map[string]any
	readJSON(t, filepath.Join(fx, "camel-sessionStart.github-hooks.json"), &start)
	if start["cwd"] != "__PROJ__" || start["sessionId"] != "__SESSION__" {
		t.Errorf("not normalized: %v", start)
	}
	var env map[string]string
	readJSON(t, filepath.Join(fx, "env/hook-github-hooks-camel-sessionStart.json"), &env)
	if env["COPILOT_HOOK_DIR"] != "__PROJ__/hooks" || env["COPILOT_CLI"] != "1" {
		t.Errorf("env = %v", env)
	}
	filepath.WalkDir(r.repo, func(p string, d os.DirEntry, _ error) error {
		if d.IsDir() {
			return nil
		}
		raw, _ := os.ReadFile(p)
		if bytes.Contains(raw, []byte(r.home)) {
			t.Errorf("%s leaks the HOME path", p)
		}
		return nil
	})
	// Same surface, version and date replaces; another date appends.
	if code, _, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16"); code != 1 {
		t.Fatalf("second collect: %s", e)
	}
	if n := len(cellsOf(t, r.repo)); n != 1 {
		t.Fatalf("same run must replace, got %d runs", n)
	}
	if code, _, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-17"); code != 1 {
		t.Fatalf("third collect: %s", e)
	}
	if n := len(cellsOf(t, r.repo)); n != 2 {
		t.Fatalf("a new date must append, got %d runs", n)
	}
}

// F-0631 crit. 1c
func TestCollectRefusesAnEnvironmentNameOutsideTheList(t *testing.T) {
	r := collectRig(t)
	r.write(t, "captures/env/shell.env", "COPILOT_CLI=1\nCERNE_LLM_API_KEY=sk-secret-value\n")
	code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16")
	if code == 0 {
		t.Fatal("a name outside the closed list must fail the collect")
	}
	if !strings.Contains(e, "shell.env:2") || !strings.Contains(e, "CERNE_LLM_API_KEY") {
		t.Errorf("stderr lacks file and line: %q", e)
	}
	if strings.Contains(out+e, "sk-secret-value") {
		t.Error("the value leaked into the output")
	}
	if _, err := os.Stat(filepath.Join(r.repo, "internal/cli/testdata")); err == nil {
		t.Error("fixtures were written despite the failure")
	}
}

// F-0631 crit. 2
func TestCollectFailsWithoutAVersion(t *testing.T) {
	r := collectRig(t)
	os.RemoveAll(filepath.Join(r.dir, "copilot-home"))
	os.Remove(filepath.Join(r.dir, "surface-version.txt"))
	if code, _, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16"); code == 0 || !strings.Contains(e, "version") {
		t.Fatalf("exit %d, stderr %q", code, e)
	}
}

// F-0631 crit. 6: a result line in checklist.md decides what no capture can,
// and the work gate is proven by a deny the tool never followed.
func TestCollectReadsDenyAndChecklistResults(t *testing.T) {
	r := collectRig(t)
	ev := filepath.Join(r.dir, "copilot-home/session-state/s1/events.jsonl")
	f, _ := os.OpenFile(ev, os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString(`{"type":"hook.start","data":{"hookInvocationId":"h2","hookType":"preToolUse","input":{"toolName":"edit"}}}` + "\n")
	f.WriteString(`{"type":"hook.end","data":{"hookInvocationId":"h2","hookType":"preToolUse","output":{"permissionDecision":"deny","permissionDecisionReason":"no work"},"success":true}}` + "\n")
	f.WriteString(`{"type":"assistant.message","data":{"content":"blocked"}}` + "\n")
	f.Close()
	r.write(t, "checklist.md", "# run\n\n- result: Subagents with live board | degraded | | no subagent hook fired on cli\n- result: Authoring guide | verified | the agent quoted the skill description | cli\n")
	if code, _, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16"); code != 1 {
		t.Fatalf("exit %d: %s", code, e)
	}
	cells := cellsOf(t, r.repo)[0].Cells
	if c := cells["Work gate (deny unregistered edits)"]; c.State != "verified" {
		t.Errorf("work gate = %+v", c)
	}
	if c := cells["Subagents with live board"]; c.State != "degraded" || c.Note == "" {
		t.Errorf("subagents = %+v", c)
	}
	if c := cells["Authoring guide"]; c.State != "verified" {
		t.Errorf("authoring guide = %+v", c)
	}
	if _, err := os.Stat(filepath.Join(r.repo, "internal/cli/testdata/copilot/cli-1.0.126-4/checklist.md")); err != nil {
		t.Error("checklist.md not copied")
	}
}

func TestValidate(t *testing.T) {
	r := newRig(t)
	p := filepath.Join(r.repo, "internal/hooks/copilot_probes.json")
	os.WriteFile(p, []byte("[]\n"), 0o644)
	if code, _, e := do("validate", "--repo", r.repo); code != 0 {
		t.Fatalf("empty matrix: exit %d %s", code, e)
	}
	os.WriteFile(p, []byte(`[{"surface":"cli","surface_version":"1","date":"x","cerne_version":"d","plan":"p","cells":{}}]`), 0o644)
	if code, _, e := do("validate", "--repo", r.repo); code != 1 || !strings.Contains(e+"", "Work gate") {
		t.Fatalf("invalid matrix: exit %d %q", code, e)
	}
	if code, _, _ := do("nope"); code != 2 {
		t.Fatalf("unknown verb exit %d, want 2", code)
	}
}

// F-0659 crit. 5: validate --provider codex reads the Codex matrix and fails a
// run that is not a Codex surface or that omits a capability.
func TestValidateCodexProvider(t *testing.T) {
	r := newRig(t)
	p := filepath.Join(r.repo, "internal/hooks/codex_probes.json")
	os.WriteFile(p, []byte("[]\n"), 0o644)
	if code, _, e := do("validate", "--provider", "codex", "--repo", r.repo); code != 0 {
		t.Fatalf("empty Codex matrix: exit %d %s", code, e)
	}
	os.WriteFile(p, []byte(`[{"surface":"vscode","surface_version":"1","date":"2026-12-21","cerne_version":"d","plan":"p","cells":{}}]`), 0o644)
	if code, _, e := do("validate", "--provider", "codex", "--repo", r.repo); code != 1 || !strings.Contains(e, "unknown surface") {
		t.Fatalf("a Copilot surface in the Codex matrix: exit %d %q", code, e)
	}
	if code, _, _ := do("validate", "--provider", "gemini", "--repo", r.repo); code != 2 {
		t.Fatalf("unsupported provider exit %d, want 2", code)
	}
}

// F-0631 crit. 1: copilot -p starts one session per prompt, so a cli probe
// leaves several events.jsonl. A nonce quoted in any of them is seen, not only
// in the session whose id sorts last.
func TestReadSessionCLIReadsEverySession(t *testing.T) {
	dir := t.TempDir()
	write := func(id, line string) {
		p := filepath.Join(dir, "copilot-home", "session-state", id)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		start := `{"type":"session.start","data":{"copilotVersion":"1.0.128"}}`
		if err := os.WriteFile(filepath.Join(p, "events.jsonl"), []byte(start+"\n"+line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("0aaa", `{"type":"assistant.message","data":{"content":"PROBE-github-hooks-camel-postToolUse-1a2b3c4d"}}`)
	write("ffff", `{"type":"assistant.message","data":{"content":"nothing to repeat"}}`)

	s := readSession("cli", dir)
	if got := nonceSeen(s, "postToolUse"); got == "" {
		t.Fatal("nonce quoted in the first session was not seen: only the last session was read")
	}
	if s.version != "1.0.128" {
		t.Fatalf("version = %q, want 1.0.128", s.version)
	}
}

// F-0631 crit. 3: the model's reply can quote a path of the fixture or of the
// HOME (the first real cli probe did). effects.json carries those replies, so
// it is normalized like every other file, and collect still succeeds.
func TestCollectNormalizesEffects(t *testing.T) {
	r := collectRig(t)
	r.write(t, "copilot-home/session-state/s0/events.jsonl",
		`{"type":"session.start","data":{"copilotVersion":"1.0.126-4"}}`+"\n"+
			`{"type":"assistant.message","data":{"content":"In `+r.dir+` and `+r.home+`/other I saw PROBE-github-hooks-camel-postToolUse-9f9f9f9f"}}`+"\n")
	code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16")
	if code != 0 && code != 1 {
		t.Fatalf("exit %d: %s%s", code, out, e)
	}
	ps := cellsOf(t, r.repo)
	eff, err := os.ReadFile(filepath.Join(r.repo, filepath.Dir(strings.SplitN(ps[0].Cells["Project channel mid-session (F-0325, B-0054)"].Evidence, "#", 2)[0]), "effects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(eff), r.home) || !strings.Contains(string(eff), "__PROJ__") {
		t.Fatalf("effects.json not normalized:\n%s", eff)
	}
}

// F-0631 crit. 3: the prompts hand the agent the probe scripts by absolute
// path, so captures quote the cerne checkout (on the first real probe, a
// private folder layout under the HOME). It becomes __CERNE__.
func TestCollectNormalizesTheCerneCheckout(t *testing.T) {
	r := collectRig(t)
	checkout := filepath.Join(r.home, "work", "private-org", "cerne")
	if err := os.MkdirAll(checkout, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(checkout) // collect runs from the checkout (scripts/copilot-probe.sh: cd "$root" && go run)
	r.write(t, "captures/github-hooks/camel-userPromptSubmitted-1.json",
		`{"sessionId":"0b9e2c1a-7d3f-4e5a-9c8b-1f2e3d4c5b6a","cwd":"`+r.dir+`","prompt":"Run 'sh `+checkout+`/scripts/copilot-probe/env-probe.sh `+r.dir+`'"}`)
	code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16")
	if code != 0 && code != 1 {
		t.Fatalf("exit %d: %s%s", code, out, e)
	}
	fx, err := filepath.Glob(filepath.Join(r.repo, "internal", "cli", "testdata", "copilot", "cli-*", "camel-userPromptSubmitted.github-hooks.json"))
	if err != nil || len(fx) != 1 {
		t.Fatalf("fixture not written: %v %v", fx, err)
	}
	b, _ := os.ReadFile(fx[0])
	if strings.Contains(string(b), "private-org") || !strings.Contains(string(b), "__CERNE__/scripts/copilot-probe/env-probe.sh") {
		t.Fatalf("cerne checkout not normalized:\n%s", b)
	}
}

// The probe may run from one worktree of the cerne repository and collect
// from another (each feature has its own): the scripts path of any worktree
// is the checkout, and a linked worktree inside the main one keeps no name.
func TestCollectNormalizesEveryWorktreeOfTheCheckout(t *testing.T) {
	r := collectRig(t)
	main := filepath.Join(r.home, "work", "private-org", "cerne")
	linked := filepath.Join(main, ".claude", "worktrees", "secret-branch")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	git(main, "init", "-q")
	git(main, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "x")
	git(main, "worktree", "add", "-q", linked)
	t.Chdir(main)
	r.write(t, "captures/github-hooks/camel-userPromptSubmitted-1.json",
		`{"sessionId":"0b9e2c1a-7d3f-4e5a-9c8b-1f2e3d4c5b6a","cwd":"`+r.dir+`","prompt":"Run 'sh `+linked+`/scripts/copilot-probe/env-probe.sh `+r.dir+`'"}`)
	code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16")
	if code != 0 && code != 1 {
		t.Fatalf("exit %d: %s%s", code, out, e)
	}
	fx, _ := filepath.Glob(filepath.Join(r.repo, "internal", "cli", "testdata", "copilot", "cli-*", "camel-userPromptSubmitted.github-hooks.json"))
	if len(fx) != 1 {
		t.Fatalf("fixture not written: %v", fx)
	}
	b, _ := os.ReadFile(fx[0])
	if strings.Contains(string(b), "secret-branch") || !strings.Contains(string(b), "'sh __CERNE__/scripts/copilot-probe/env-probe.sh") {
		t.Fatalf("worktree of the checkout not normalized:\n%s", b)
	}
}

// A placeholder replaces a whole folder, never the start of a sibling's
// name: <checkout>-demo is another folder under the HOME, not the checkout.
func TestCollectReplacesWholeFoldersOnly(t *testing.T) {
	r := collectRig(t)
	checkout := filepath.Join(r.home, "work", "cerne")
	if err := os.MkdirAll(checkout, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(checkout)
	r.write(t, "captures/github-hooks/camel-userPromptSubmitted-1.json",
		`{"sessionId":"0b9e2c1a-7d3f-4e5a-9c8b-1f2e3d4c5b6a","cwd":"`+r.dir+`","prompt":"see `+checkout+`-demo/x.git and `+r.dir+`-docs.git and `+checkout+`/scripts"}`)
	code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16")
	if code != 0 && code != 1 {
		t.Fatalf("exit %d: %s%s", code, out, e)
	}
	fx, _ := filepath.Glob(filepath.Join(r.repo, "internal", "cli", "testdata", "copilot", "cli-*", "camel-userPromptSubmitted.github-hooks.json"))
	if len(fx) != 1 {
		t.Fatalf("fixture not written: %v", fx)
	}
	b, _ := os.ReadFile(fx[0])
	got := string(b)
	if strings.Contains(got, "__CERNE__-") || strings.Contains(got, "__PROJ__-") || !strings.Contains(got, "__CERNE__/scripts") {
		t.Fatalf("a placeholder ate the start of a sibling folder:\n%s", got)
	}
}

// F-0631 crit. 6: the event order Copilot CLI 1.0.128 really logs for a
// denied edit (first real probe): tool.execution_start, then the preToolUse
// hook whose output maps the toolCallId to "Denied by preToolUse hook: …",
// then tool.execution_complete with success false. That is the gate's effect.
func TestDenySeenCopilotOrder(t *testing.T) {
	ev := func(typ, data string) evt {
		var d map[string]any
		if err := json.Unmarshal([]byte(data), &d); err != nil {
			t.Fatal(err)
		}
		return evt{typ, d}
	}
	denied := sessionLog{found: true, events: []evt{
		ev("tool.execution_start", `{"toolName":"create","toolCallId":"t1"}`),
		ev("hook.start", `{"hookInvocationId":"h1","hookType":"preToolUse","input":{"toolName":"create"}}`),
		ev("hook.end", `{"hookInvocationId":"h1","hookType":"preToolUse","output":{"t1":"Denied by preToolUse hook: work gate (F-0151): no live cerne registration"},"success":true}`),
		ev("tool.execution_complete", `{"toolCallId":"t1","success":false}`), // no toolName here, as logged
	}}
	if got := denySeen(denied); !strings.Contains(got, "create") {
		t.Fatalf("denySeen = %q, want the denied create", got)
	}
	ran := sessionLog{found: true, events: []evt{
		ev("tool.execution_start", `{"toolName":"create","toolCallId":"t1"}`),
		ev("hook.end", `{"hookInvocationId":"h1","hookType":"preToolUse","output":{"t1":"Denied by preToolUse hook: work gate"},"success":true}`),
		ev("tool.execution_complete", `{"toolName":"create","toolCallId":"t1","success":true}`),
	}}
	if got := denySeen(ran); got != "" {
		t.Fatalf("denySeen = %q for a tool that completed: a deny the tool ignored is no proof", got)
	}
}

// F-0631 crit. 3: the agent's shell carries COPILOT_AGENT_SESSION_ID (first
// real cli probe); its value is a session id, so the env fixture holds the
// placeholder, like every captured stdin.
func TestCollectNormalizesSessionIDsInEnv(t *testing.T) {
	r := collectRig(t)
	r.write(t, "captures/env/tool-shell.env", "COPILOT_CLI=1\nCOPILOT_AGENT_SESSION_ID=b22a248e-71a6-494a-9849-7177acb34f7f\n")
	code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16")
	if code != 0 && code != 1 {
		t.Fatalf("exit %d: %s%s", code, out, e)
	}
	fx, _ := filepath.Glob(filepath.Join(r.repo, "internal", "cli", "testdata", "copilot", "cli-*", "env", "tool-shell.json"))
	if len(fx) != 1 {
		t.Fatalf("env fixture not written: %v", fx)
	}
	b, _ := os.ReadFile(fx[0])
	if strings.Contains(string(b), "b22a248e") || !strings.Contains(string(b), `"COPILOT_AGENT_SESSION_ID": "__SESSION__"`) {
		t.Fatalf("session id not normalized:\n%s", b)
	}
}

// F-0631 crit. 1: an app run can span sessions (one before trust, one after,
// a short re-run): session-path.txt names one events.jsonl per line, and a
// nonce quoted in any of them is proof.
func TestReadSessionAppReadsEveryListedSession(t *testing.T) {
	r := newRig(t)
	r.write(t, "s1/events.jsonl", `{"type":"session.start","data":{"copilotVersion":"1.0.126-4"}}`+"\n")
	r.write(t, "s2/events.jsonl", `{"type":"assistant.message","data":{"content":"PROBE-github-hooks-camel-postToolUse-1a2b3c4d"}}`+"\n")
	r.write(t, "session-path.txt", filepath.Join(r.dir, "s1", "events.jsonl")+"\n\n"+filepath.Join(r.dir, "s2")+"\n")
	s := readSession("app", r.dir)
	if !s.found || len(s.events) != 2 {
		t.Fatalf("read %d events (found %v), want both sessions", len(s.events), s.found)
	}
}

// F-0631 crit. 3: the app runs each session in a git worktree it makes under
// the HOME, named after the account (first app probe). Its path becomes
// __WORKTREE__ and its name, which is also the session's branch,
// __WORKTREE_NAME__: the HOME placeholder alone left the folder layout and
// the login readable.
func TestCollectNormalizesTheSessionWorktree(t *testing.T) {
	r := collectRig(t)
	wt := filepath.Join(r.home, "work", "copilot-worktrees", "taskflow", "someuser-shiny-otter")
	r.write(t, "captures/github-hooks/camel-userPromptSubmitted-1.json",
		`{"sessionId":"0b9e2c1a-7d3f-4e5a-9c8b-1f2e3d4c5b6a","cwd":"`+wt+`","prompt":"workspace_branch: \"someuser-shiny-otter\"\nrepo_root: `+wt+`"}`)
	r.write(t, "captures/env/hook-github-hooks-camel-userPromptSubmitted.env", "COPILOT_PROJECT_DIR="+wt+"\n")
	code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16")
	if code != 0 && code != 1 {
		t.Fatalf("exit %d: %s%s", code, out, e)
	}
	fxDir, _ := filepath.Glob(filepath.Join(r.repo, "internal", "cli", "testdata", "copilot", "cli-*"))
	if len(fxDir) != 1 {
		t.Fatalf("fixture dir: %v", fxDir)
	}
	var all strings.Builder
	_ = filepath.Walk(fxDir[0], func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			all.Write(b)
		}
		return nil
	})
	got := all.String()
	if strings.Contains(got, "shiny-otter") || strings.Contains(got, "copilot-worktrees") {
		t.Fatalf("session worktree left in the fixtures")
	}
	if !strings.Contains(got, `"cwd": "__WORKTREE__"`) || !strings.Contains(got, `__WORKTREE_NAME__`) {
		t.Fatalf("no worktree placeholders in the fixtures")
	}
}

// F-0631 crit. 3: a tool result can name any folder under the HOME (the
// first app probe quoted another project's backend path in a cerne error).
// A HOME path that is not the fixture, the cerne checkout, the session
// worktree or a dot folder becomes __HOME__/__ELSEWHERE__.
func TestCollectHidesOtherFoldersUnderTheHome(t *testing.T) {
	r := collectRig(t)
	other := filepath.Join(r.home, "work", "private-org", "demo", "taskflow-docs.git")
	r.write(t, "captures/github-hooks/camel-postToolUse-1.json",
		`{"sessionId":"0b9e2c1a-7d3f-4e5a-9c8b-1f2e3d4c5b6a","cwd":"`+r.dir+`","toolName":"bash","toolResult":{"textResultForLlm":"Error: origin `+other+` but `+r.home+`/.copilot/x stays"}}`)
	code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16")
	if code != 0 && code != 1 {
		t.Fatalf("exit %d: %s%s", code, out, e)
	}
	fx, _ := filepath.Glob(filepath.Join(r.repo, "internal", "cli", "testdata", "copilot", "cli-*", "camel-postToolUse.github-hooks.json"))
	if len(fx) != 1 {
		t.Fatalf("fixture: %v", fx)
	}
	b, _ := os.ReadFile(fx[0])
	if strings.Contains(string(b), "private-org") || !strings.Contains(string(b), "origin __HOME__/__ELSEWHERE__ but __HOME__/.copilot/x stays") {
		t.Fatalf("other folder left in the fixture:\n%s", b)
	}
}

// F-0631: cerne prints the actor as agent:<machine pseudonym>, and a reply
// that quotes cerne work list carries it; the fixture keeps the shape, not
// the machine.
func TestCollectHidesTheMachinePseudonym(t *testing.T) {
	r := collectRig(t)
	r.write(t, "captures/github-hooks/camel-postToolUse-1.json",
		`{"sessionId":"0b9e2c1a-7d3f-4e5a-9c8b-1f2e3d4c5b6a","cwd":"`+r.dir+`","toolName":"bash","toolResult":{"textResultForLlm":"W-0006  [active]  probe  actor: agent:m-0a1b2c3d  age: 0m"}}`)
	code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16")
	if code != 0 && code != 1 {
		t.Fatalf("exit %d: %s%s", code, out, e)
	}
	fx, _ := filepath.Glob(filepath.Join(r.repo, "internal", "cli", "testdata", "copilot", "cli-*", "camel-postToolUse.github-hooks.json"))
	if len(fx) != 1 {
		t.Fatalf("fixture: %v", fx)
	}
	b, _ := os.ReadFile(fx[0])
	if strings.Contains(string(b), "m-0a1b2c3d") || !strings.Contains(string(b), "actor: agent:__MACHINE__  age") {
		t.Fatalf("machine pseudonym left in the fixture:\n%s", b)
	}
}

// F-0625: the subagent id is a placeholder of its own, so the fixtures keep
// sessionId and parentAgentId apart, and transcriptPath keeps its path shape.
func TestCollectKeepsTheSubagentIDApart(t *testing.T) {
	r := collectRig(t)
	const main, sub = "0ecdb89f-aa72-4836-8e99-3becd2fee30f", "ff0ee86b-4ff7-45d0-988e-daa035825b94"
	tp := r.dir + "/copilot-home/session-state/" + main + "/events.jsonl"
	r.write(t, "captures/github-hooks/camel-agentStop-1.json", `{"sessionId":"`+main+`","cwd":"`+r.dir+`","transcriptPath":"`+tp+`","stopReason":"end_turn"}`)
	r.write(t, "captures/github-hooks/camel-agentStop-2.json", `{"sessionId":"`+sub+`","cwd":"`+r.dir+`","transcriptPath":"`+tp+`","agentId":"`+sub+`","agentType":"explore","parentAgentId":"`+main+`"}`)
	r.write(t, "captures/github-hooks/camel-subagentStart-1.json", `{"sessionId":"`+main+`","cwd":"`+r.dir+`","agentId":"`+sub+`","parentAgentId":"`+main+`"}`)
	r.write(t, "captures/github-hooks/pascal-Stop-1.json", `{"session_id":"`+sub+`","agent_id":"`+sub+`","parent_agent_id":"`+main+`","transcript_path":"`+tp+`"}`)
	if code, out, e := do("collect", "--surface", "cli", "--dir", r.dir, "--repo", r.repo, "--date", "2026-12-16"); code != 0 && code != 1 {
		t.Fatalf("exit %d: %s%s", code, out, e)
	}
	fx := filepath.Join(r.repo, "internal/cli/testdata/copilot/cli-1.0.126-4")
	read := func(name string) map[string]any {
		var m map[string]any
		readJSON(t, filepath.Join(fx, name), &m)
		return m
	}
	want := func(name string, kv map[string]string) {
		t.Helper()
		m := read(name)
		for k, v := range kv {
			if m[k] != v {
				t.Errorf("%s: %s = %v, want %s", name, k, m[k], v)
			}
		}
	}
	path := "__COPILOT_HOME__/session-state/__SESSION__/events.jsonl"
	want("camel-agentStop.github-hooks.json", map[string]string{"sessionId": "__SESSION__", "transcriptPath": path})
	want("camel-agentStop-subagent.github-hooks.json", map[string]string{"sessionId": "__AGENT__", "agentId": "__AGENT__", "parentAgentId": "__SESSION__", "transcriptPath": path})
	want("camel-subagentStart.github-hooks.json", map[string]string{"sessionId": "__SESSION__", "agentId": "__AGENT__", "parentAgentId": "__SESSION__"})
	want("pascal-Stop.github-hooks.json", map[string]string{"session_id": "__AGENT__", "agent_id": "__AGENT__", "parent_agent_id": "__SESSION__", "transcript_path": path})
}
