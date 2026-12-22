package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// rolloutLines builds a synthetic rollout shaped like codex-cli 0.169.0's
// response_item lines, with no system prompt and no session id.
type rolloutBuilder struct{ lines []string }

func (b *rolloutBuilder) add(typ string, payload map[string]any) *rolloutBuilder {
	raw, _ := json.Marshal(map[string]any{"type": typ, "payload": payload})
	b.lines = append(b.lines, string(raw))
	return b
}

func (b *rolloutBuilder) msg(role, text string) *rolloutBuilder {
	return b.add("response_item", map[string]any{"type": "message", "role": role, "content": []any{map[string]any{"type": "input_text", "text": text}}})
}

func (b *rolloutBuilder) call(typ, name, key, args, id, out string) *rolloutBuilder {
	b.add("response_item", map[string]any{"type": typ, "name": name, "call_id": id, key: args})
	return b.add("response_item", map[string]any{"type": typ + "_output", "call_id": id, "output": out})
}

func (b *rolloutBuilder) bytes() []byte { return []byte(strings.Join(b.lines, "\n") + "\n") }

const testNonce = "Zorblax7f3a"

// fullRollout is a turn where every covered cell has its proof.
func fullRollout() *rolloutBuilder {
	b := &rolloutBuilder{}
	b.add("session_meta", map[string]any{"cli_version": "0.169.0", "originator": "codex_exec"})
	b.msg("developer", "<skills_instructions>\n## Skills\n- cerne-authoring: how to write cerne documents\n</skills_instructions>")
	b.msg("user", "# AGENTS.md instructions for __PROJ__\n\n<INSTRUCTIONS>\n<!-- cerne:authoring-guide:begin -->\ncerne authoring guide: before creating or managing cerne features, read `.agents/skills/cerne-authoring/SKILL.md`.\n</INSTRUCTIONS>")
	b.msg("developer", "cerne project rules — make in-flight work visible from minute one:\n- START a session with `cerne next`\n\nACTIVE WORK RIGHT NOW (cerne work list):\n- W-0003 — Notifications")
	b.msg("developer", "cerne: notes that may apply to this prompt (run `cerne show <id>` to read one):\n- N-0002 — "+testNonce+" probe note")
	b.msg("user", testNonce+" probe")
	b.call("custom_tool_call", "apply_patch", "input", patchText, "c1", "Command blocked by PreToolUse hook: work gate (F-0151): no live cerne registration for this session — run `cerne work start`. Command: *** Begin Patch")
	b.call("function_call", "exec_command", "arguments", `{"cmd":"cerne work start \"codex probe edit\""}`, "c2", "Chunk ID: a1\nWall time: 1.2 seconds\nProcess exited with code 0\nOutput:\n✓ W-0009 created (active)")
	b.call("custom_tool_call", "apply_patch", "input", patchText, "c3", "Success. Updated the following files:\nA src/probe.txt")
	b.call("function_call", "exec_command", "arguments", `{"cmd":"sh -c 'echo CERNE_ACTOR=$CERNE_ACTOR; echo CERNE_PROVIDER=$CERNE_PROVIDER'"}`, "c4", "Chunk ID: b2\nProcess exited with code 0\nOutput:\nCERNE_ACTOR=agent\nCERNE_PROVIDER=openai\n")
	b.add("compacted", map[string]any{"message": "summary"})
	b.msg("developer", compactResume)
	b.msg("assistant", "done")
	// B-0145: the reason of a blocked Stop comes back as a user message.
	b.msg("user", "<hook_prompt hook_run_id=\"stop:8\">cerne: work W-0009 is still active as this turn ends. Close it</hook_prompt>")
	b.msg("user", "<hook_prompt hook_run_id=\"stop:9\">cerne: this turn made 6 tool calls on W-0009 and its log is still empty.\n\ncerne: this turn ran 3 web searches/fetches and recorded no research.</hook_prompt>")
	return b
}

// unboundRollout is the second session of the run, bound to nothing (F-0707).
func unboundRollout() *rolloutBuilder {
	b := &rolloutBuilder{}
	b.add("session_meta", map[string]any{"cli_version": "0.169.0"})
	b.msg("user", workMarker)
	b.msg("user", "<hook_prompt hook_run_id=\"stop:10\">cerne: this session did work with tools and has no work open</hook_prompt>")
	return b
}

// compactResume is what the resume after a compaction looks like for the
// work the scripted turn registers.
const compactResume = "AFTER COMPACTION — this session is bound to W-0009 — codex probe edit.\nTask: F-0004 — Demo [approved]\nOut of scope (F-0004 spec):\n- Billing\nDetails: cerne context F-0004"

func fullDisc() codexDiscovery {
	var hs []codexHook
	for _, ev := range []string{"sessionStart", "preToolUse", "postToolUse", "stop"} {
		hs = append(hs, codexHook{Key: "__PROJ__/.codex/hooks.json:" + ev, EventName: ev, Command: "sh -c '... cerne hook x ...'", Source: "project", CurrentHash: "sha256:abc", TrustStatus: "untrusted"})
	}
	return codexDiscovery{Hooks: hs, Skills: []string{"cerne-authoring"}}
}

func fullObs() codexObs {
	return codexObs{Rollout: fullRollout().bytes(), Unbound: unboundRollout().bytes(), Disc: fullDisc(), Nonce: testNonce, FileAfterDeny: false, FileAtEnd: true}
}

// F-0659 crit. 2
func TestCodexMeasureFromRollout(t *testing.T) {
	cells, effects := measureCodex("exec", fullObs(), "fx")
	if n := countState(cells, "verified"); n != 16 {
		for k, c := range cells {
			t.Logf("%-70s %s %s", k, c.State, c.Note)
		}
		t.Fatalf("verified = %d, want 16", n)
	}
	if n := countState(cells, "failed"); n != 0 {
		t.Errorf("failed = %d, want 0", n)
	}
	for k, c := range cells {
		if c.State == "verified" && c.Evidence != "fx/effects.json#"+k {
			t.Errorf("%s evidence = %q", k, c.Evidence)
		}
		if c.State == "not_run" && !strings.Contains(c.Note, "redo") {
			t.Errorf("%s not_run note has no way to redo: %q", k, c.Note)
		}
	}
	for k, e := range effects {
		if len([]rune(e.Seen)) > 160+len("app-server hooks/list: 0 hooks before projects.<path>.trust_level; after it 4 cerne hooks, trustStatus untrusted, each with a currentHash") {
			t.Errorf("%s: seen is not an excerpt: %q", k, e.Seen)
		}
	}
	// Without the board message the cell is failed, naming the surface.
	o := fullObs()
	o.Rollout = []byte(strings.ReplaceAll(string(o.Rollout), boardMarker, "something else"))
	cells, _ = measureCodex("exec", o, "fx")
	if c := cells["Live board at session start"]; c.State != "failed" || !strings.Contains(c.Note, "exec") {
		t.Errorf("board without its message = %+v, want failed naming exec", c)
	}
	// A deny whose file exists anyway is not a deny.
	o = fullObs()
	o.FileAfterDeny = true
	if c, _ := measureCodex("exec", o, "fx"); c["Work gate (deny unregistered edits)"].State != "failed" {
		t.Errorf("a denied edit that wrote its file = %+v", c["Work gate (deny unregistered edits)"])
	}
	// B-0145: a Stop whose output Codex refused leaves no reason in the rollout.
	o = fullObs()
	o.Rollout = []byte(strings.ReplaceAll(string(o.Rollout), "hook_prompt", "refused"))
	if c, _ := measureCodex("exec", o, "fx"); c["Stop closeout"].State != "failed" {
		t.Errorf("stop closeout without its message = %+v", c["Stop closeout"])
	}
	// A hook listed before the project is trusted contradicts the prerequisite.
	o = fullObs()
	o.Disc.BeforeTrust = o.Disc.Hooks[:1]
	if c, _ := measureCodex("exec", o, "fx"); c["Trust prerequisite"].State != "failed" {
		t.Errorf("trust prerequisite with hooks listed before trust = %+v", c["Trust prerequisite"])
	}
}

// F-0707 crit. 8: each reminder is verified only by exactly one hook_prompt
// with its text, the work one in the unbound session's rollout.
func TestCodexTurnReminderCells(t *testing.T) {
	names := []string{"Work reminder (end of turn)", "Research reminder (end of turn)", "Findings reminder (end of turn)"}
	cells, _ := measureCodex("exec", fullObs(), "fx")
	for _, k := range names {
		if c := cells[k]; c.State != "verified" {
			t.Errorf("%s = %+v, want verified", k, c)
		}
	}
	// A reminder that came back twice is not a proof; nor is one that never came.
	o := fullObs()
	o.Rollout = append(o.Rollout, []byte((&rolloutBuilder{}).msg("user", "<hook_prompt hook_run_id=\"x\">recorded no research</hook_prompt>").bytes())...)
	o.Unbound = []byte(strings.ReplaceAll(string(o.Unbound), "has no work open", "x"))
	cells, _ = measureCodex("exec", o, "fx")
	for _, k := range names[:2] {
		if c := cells[k]; c.State != "failed" || !strings.Contains(c.Note, "exec") {
			t.Errorf("%s = %+v, want failed naming exec", k, c)
		}
	}
	// A run with no unbound session (live model) did not exercise them.
	o = fullObs()
	o.Unbound = nil
	cells, _ = measureCodex("exec", o, "fx")
	for _, k := range names {
		if c := cells[k]; c.State != "not_run" || !strings.Contains(c.Note, "redo") {
			t.Errorf("%s = %+v, want not_run with the manual step", k, c)
		}
	}
}

// F-0707 crit. 8: the script provokes the reminders: three web searches in the
// bound session, and three commands in a second session that opens no work.
func TestCodexEndpointProvokesTurnReminders(t *testing.T) {
	e, err := newEndpoint(filepath.Join(t.TempDir(), "p.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer e.close()
	tools := []any{map[string]any{"type": "custom", "name": "apply_patch"}, map[string]any{"type": "function", "name": "exec_command"}}
	ask := func(prompt string) string {
		t.Helper()
		code, body := post(t, e.url(), req(t, []any{userMsg(prompt)}, tools...))
		if code != 200 {
			t.Fatalf("status %d: %s", code, body)
		}
		return body
	}
	for range 3 {
		ask("Zorblax probe")
	}
	// Each output item is one SSE event, and each event names it twice.
	if env := ask("Zorblax probe"); strings.Count(env, `"type":"web_search_call"`) != 3 || !strings.Contains(env, "CERNE_PROVIDER") {
		t.Errorf("env step: %s", env)
	}
	for i, want := range []string{"echo", "echo", "echo", `"text":"done"`, `"text":"done"`} {
		if body := ask(workMarker); !strings.Contains(body, want) || strings.Contains(body, "work start") {
			t.Errorf("unbound request %d: %s", i+1, body)
		}
	}
}

// F-0659 crit. 3
func TestCodexCellsNeverFromInstalledFiles(t *testing.T) {
	// Installed files, a rollout with no cerne text and no discovery.
	bare := (&rolloutBuilder{}).msg("user", "# AGENTS.md instructions for __PROJ__\n\nnothing").msg("assistant", "done")
	cells, _ := measureCodex("exec", codexObs{Rollout: bare.bytes(), Nonce: testNonce}, "fx")
	if n := countState(cells, "verified"); n != 0 {
		t.Errorf("verified = %d on a rollout with no cerne text, want 0", n)
	}
	// The TUI is not driven: every cell is not_run with the reason, even with a full observation.
	cells, effects := measureCodex("cli", fullObs(), "fx")
	if len(effects) != 0 || countState(cells, "not_run") != len(cells) || len(cells) != len(codexCapabilities()) {
		t.Errorf("cli: %d cells, %d not_run, %d effects", len(cells), countState(cells, "not_run"), len(effects))
	}
	for k, c := range cells {
		if !strings.Contains(c.Note, "TUI") || !strings.Contains(c.Note, "redo") {
			t.Errorf("cli %s note = %q", k, c.Note)
		}
	}
}

// F-0659 crit. 1
func TestCodexRolloutVersionAndFields(t *testing.T) {
	r := parseRollout(fullRollout().bytes())
	if r.version != "0.169.0" {
		t.Errorf("version = %q", r.version)
	}
	// A line the parser does not know, and a garbage line, are skipped.
	raw := append([]byte("not json\n{\"type\":\"world_state\",\"payload\":{}}\n"), fullRollout().bytes()...)
	if got := parseRollout(raw); len(got.calls) != 4 {
		t.Errorf("calls = %d, want 4", len(got.calls))
	}
}

func TestCodexExcerptIsShort(t *testing.T) {
	if got := excerpt(strings.Repeat("x ", 400)+"MARK tail", "MARK"); len([]rune(got)) > 160 || !strings.HasPrefix(got, "MARK") {
		t.Errorf("excerpt = %q", got)
	}
}

func codexRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(filepath.Join(repo, "internal", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	return repo
}

// F-0659 crit. 1: a run records surface, version, date, cerne version, plan and
// cells, writes the effects, and leaves no HOME path, machine pseudonym or
// session id in any file.
func TestCodexCollectWritesTheRun(t *testing.T) {
	repo, home := codexRepo(t), t.TempDir()
	probeDir := filepath.Join(home, "probe")
	o := fullObs()
	// The deny quotes the HOME and a pseudonym; the session id is in the rollout.
	o.Rollout = []byte(strings.ReplaceAll(string(o.Rollout), "no live cerne registration", "no live cerne registration for agent:m-0a1b2c3d in "+probeDir+"/taskflow"))
	o.Rollout = append(o.Rollout, []byte(`{"type":"session_meta","payload":{"session_id":"01a29975-c3a3-7d13-84c0-b2f8efcef4c4","cli_version":"0.169.0"}}`+"\n")...)
	// A path that straddles the 160-rune cut of an excerpt must still be hidden.
	o.Rollout = []byte(strings.ReplaceAll(string(o.Rollout), "✓ W-0009 created (active)", strings.Repeat("y", 70)+" wrote to "+probeDir+"/home/probe/taskflow-docs.git\\nW-0009 created (active)"))
	norm := newNormalizer(probeDir, home)
	cells, err := writeCodexRun(repo, "exec", "0.169.0", "2026-12-21", "0.99.0", codexPlan, o, norm)
	if err != nil {
		t.Fatal(err)
	}
	if countState(cells, "verified") != 16 {
		t.Fatalf("verified = %d", countState(cells, "verified"))
	}
	var ps []hooks.ProbeRun
	readJSON(t, filepath.Join(repo, "internal/hooks/codex_probes.json"), &ps)
	if len(ps) != 1 {
		t.Fatalf("runs = %d", len(ps))
	}
	p := ps[0]
	if p.Surface != "exec" || p.SurfaceVersion != "0.169.0" || p.Date != "2026-12-21" || p.CerneVersion != "0.99.0" || p.Plan != codexPlan || len(p.Cells) != len(codexCapabilities()) {
		t.Errorf("run = %+v", p)
	}
	if err := hooks.ValidateProbes(hooks.ProviderCodex, ps, hooks.ParityRows(), repo); err != nil {
		t.Errorf("collected matrix invalid: %v", err)
	}
	if err := hooks.CheckCodexColumn(ps, hooks.ParityRows()); err != nil {
		t.Errorf("column check: %v", err)
	}
	fx := filepath.Join(repo, "internal/cli/testdata/codex/exec-0.169.0")
	filepath.WalkDir(repo, func(path string, d os.DirEntry, _ error) error {
		if d.IsDir() {
			return nil
		}
		raw, _ := os.ReadFile(path)
		for _, bad := range []string{home, home[:len(home)/2], "agent:m-0a1b2c3d", "01a29975"} {
			if strings.Contains(string(raw), bad) {
				t.Errorf("%s still holds %q", path, bad)
			}
		}
		return nil
	})
	if _, err := os.Stat(filepath.Join(fx, "effects.json")); err != nil {
		t.Errorf("effects.json: %v", err)
	}
	// The rollout's version must be the binary's: a mismatch writes nothing.
	repo2 := codexRepo(t)
	if _, err := writeCodexRun(repo2, "exec", "0.170.0", "2026-12-21", "0.99.0", codexPlan, fullObs(), norm); err == nil {
		t.Error("a rollout of another cli_version was accepted")
	}
	if _, err := os.Stat(filepath.Join(repo2, "internal/hooks/codex_probes.json")); err == nil {
		t.Error("a refused run wrote the matrix")
	}
}

func post(t *testing.T, url, body string) (int, string) {
	t.Helper()
	resp, err := http.Post(url+"/responses", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

// F-0659 crit. 2: the endpoint answers the script, one step per request, and
// records whether the denied edit left its file.
func TestCodexScriptedEndpoint(t *testing.T) {
	file := filepath.Join(t.TempDir(), "src", "probe.txt")
	e, err := newEndpoint(file)
	if err != nil {
		t.Fatal(err)
	}
	defer e.close()
	tools := `{"tools":[{"type":"custom","name":"apply_patch"},{"type":"function","name":"exec_command"}]}`
	want := []struct{ tool, marker string }{
		{"apply_patch", "Add File: src/probe.txt"},
		{"exec_command", "work start"},
		{"apply_patch", "Add File: src/probe.txt"},
		{"exec_command", "CERNE_ACTOR"},
		{"", `"text":"done"`},
	}
	for i, w := range want {
		if i == 2 { // the model's second ask: the file exists only after the gate let the edit pass
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		code, body := post(t, e.url(), tools)
		if code != 200 || !strings.Contains(body, "response.completed") || !strings.Contains(body, w.marker) || (w.tool != "" && !strings.Contains(body, w.tool)) {
			t.Fatalf("request %d: %d %s", i+1, code, body)
		}
		if i == 1 && e.fileAfterDeny { // the denied edit wrote nothing so far
			t.Error("fileAfterDeny set though the file is absent")
		}
	}
	// A catalog that offers no apply_patch is refused, and the run learns why.
	e2, _ := newEndpoint(file)
	defer e2.close()
	if code, _ := post(t, e2.url(), `{"tools":[{"type":"function","name":"exec_command"}]}`); code != 400 || e2.err == nil {
		t.Errorf("a request without apply_patch: status %d err %v, want 400 and an error", code, e2.err)
	}
	// A file that exists when the second request arrives is recorded.
	file3 := filepath.Join(t.TempDir(), "probe.txt")
	os.WriteFile(file3, []byte("x"), 0o644)
	e3, _ := newEndpoint(file3)
	defer e3.close()
	post(t, e3.url(), tools)
	post(t, e3.url(), tools)
	if !e3.fileAfterDeny {
		t.Error("fileAfterDeny not recorded when the file exists at the second request")
	}
}

// F-0659 crit. 1: nothing of the parent's environment reaches the child.
func TestCodexChildEnvIsClosed(t *testing.T) {
	for k, v := range map[string]string{"CLAUDECODE": "1", "CERNE_ACTOR": "agent", "AI_AGENT": "x", "CODEX_HOME": "/real/.codex", "CERNE_LLM_API_KEY": "sk-secret", "OPENAI_API_KEY": "sk-other", "HOME": "/real"} {
		t.Setenv(k, v)
	}
	dir := t.TempDir()
	env := strings.Join(codexChildEnv(dir, "/opt/cerne/bin/cerne", "/opt/node/bin/codex"), "\n")
	for _, bad := range []string{"CERNE_CACHE_DIR", "CLAUDECODE", "CERNE_ACTOR", "AI_AGENT", "sk-secret", "sk-other", "/real"} {
		if strings.Contains(env, bad) {
			t.Errorf("the child env holds %q:\n%s", bad, env)
		}
	}
	for _, want := range []string{"HOME=" + filepath.Join(dir, "home"), "CODEX_HOME=" + filepath.Join(dir, "home", ".codex"), "GIT_CONFIG_NOSYSTEM=1", "PATH=/opt/cerne/bin:/opt/node/bin:/usr/bin:/bin"} {
		if !strings.Contains(env, want) {
			t.Errorf("the child env lacks %q:\n%s", want, env)
		}
	}
}

// F-0659 crit. 1: the probe dir is new and outside any cerne tree.
func TestCodexRefusesACerneTree(t *testing.T) {
	base := t.TempDir()
	if err := prepareCodexDir(base); err == nil {
		t.Error("an existing dir was accepted")
	}
	inside := filepath.Join(base, "tree")
	os.MkdirAll(inside, 0o755)
	os.WriteFile(filepath.Join(inside, ".cernerc"), []byte("project_id = \"x\"\n"), 0o644)
	if err := prepareCodexDir(filepath.Join(inside, "sub", "probe")); err == nil || !strings.Contains(err.Error(), "cerne") {
		t.Errorf("a dir under a .cernerc: %v", err)
	}
	ok := filepath.Join(t.TempDir(), "probe")
	if err := prepareCodexDir(ok); err != nil {
		t.Errorf("a new dir outside any tree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ok, "home")); err != nil {
		t.Errorf("home not created: %v", err)
	}
}

// F-0659 crit. 1: without the flag the model is the scripted endpoint and no
// auth file exists; with it the provider override goes and only auth.json is copied.
func TestCodexLiveModelArgs(t *testing.T) {
	scripted := strings.Join(codexConfigArgs(false, "http://127.0.0.1:9/v1", "/p", `hooks.state={}`), " ")
	if !strings.Contains(scripted, `model_provider="probe"`) || !strings.Contains(scripted, "http://127.0.0.1:9/v1") {
		t.Errorf("scripted args = %s", scripted)
	}
	live := strings.Join(codexConfigArgs(true, "", "/p", `hooks.state={}`), " ")
	if strings.Contains(live, "model_provider") || strings.Contains(live, "base_url") {
		t.Errorf("live args override the provider: %s", live)
	}
	real, probe := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(real, "auth.json"), []byte(`{"k":"v"}`), 0o600)
	os.WriteFile(filepath.Join(real, "config.toml"), []byte("x = 1\n"), 0o600)
	if err := prepareAuth(false, real, probe); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(probe); len(ents) != 0 {
		t.Errorf("a scripted run copied %d files", len(ents))
	}
	if err := prepareAuth(true, real, probe); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(probe)
	if len(ents) != 1 || ents[0].Name() != "auth.json" {
		t.Errorf("a live run copied %v, want only auth.json", ents)
	}
	if st, _ := os.Stat(filepath.Join(probe, "auth.json")); st == nil || st.Mode().Perm() != 0o600 {
		t.Errorf("auth.json mode = %v", st)
	}
}

// F-0659 crit. 3: a not_run reason promises only a redo that works. --live-model
// measures nothing more than the scripted run, so no reason may point at it.
func TestCodexNotRunReasonsPromiseNoLiveRedo(t *testing.T) {
	for _, surface := range []string{"exec", "app-server", "cli"} {
		cells, _ := measureCodex(surface, fullObs(), "fx")
		for k, c := range cells {
			if c.State == "not_run" && strings.Contains(c.Note, "--live-model") {
				t.Errorf("%s %s promises --live-model: %q", surface, k, c.Note)
			}
		}
	}
	if strings.Contains(codexDefaultReason, "--live-model") {
		t.Errorf("default reason promises --live-model")
	}
}

// F-0659 crit. 2: an edit let through before the deny is not the binding.
func TestCodexBindingNeedsTheEditAfterWorkStart(t *testing.T) {
	b := &rolloutBuilder{}
	b.add("session_meta", map[string]any{"cli_version": "0.169.0"})
	b.call("custom_tool_call", "apply_patch", "input", patchText, "c1", "Success. Updated the following files:\nA src/probe.txt")
	b.call("function_call", "exec_command", "arguments", `{"cmd":"cerne work start \"x\""}`, "c2", "Process exited with code 0")
	b.call("custom_tool_call", "apply_patch", "input", patchText, "c3", "Command blocked by PreToolUse hook: work gate (F-0151)")
	o := codexObs{Rollout: b.bytes(), FileAtEnd: true}
	if c, _ := measureCodex("exec", o, "fx"); c["Session→work binding"].State != "failed" {
		t.Errorf("binding = %+v, want failed", c["Session→work binding"])
	}
}

// F-0659 crit. 1: a matrix that does not validate leaves no fixture behind.
func TestCodexInvalidMatrixLeavesNoFixture(t *testing.T) {
	repo, home := codexRepo(t), t.TempDir()
	bad := `[{"surface":"vscode","surface_version":"1","date":"2026-12-21","cerne_version":"d","plan":"p","cells":{}}]`
	os.WriteFile(filepath.Join(repo, "internal/hooks/codex_probes.json"), []byte(bad), 0o644)
	if _, err := writeCodexRun(repo, "exec", "0.169.0", "2026-12-21", "dev", codexPlan, fullObs(), newNormalizer(filepath.Join(home, "p"), home)); err == nil {
		t.Fatal("an invalid matrix was accepted")
	}
	if _, err := os.Stat(filepath.Join(repo, "internal/cli/testdata/codex/exec-0.169.0")); err == nil {
		t.Error("the fixture dir was left behind")
	}
}

// F-0659 crit. 1: exec and app-server need a probe folder.
func TestCodexRequiresDir(t *testing.T) {
	if code, _, e := do("codex", "--surface", "exec", "--dir", "", "--cerne", "/x"); code == 0 || !strings.Contains(e, "--dir is required") {
		t.Errorf("exit %d %q", code, e)
	}
}

// F-0659 crit. 1: the same evidence comes out byte for byte whatever the random
// nonce, the project suffix or the order of a command's output.
func TestCodexEffectsAreStable(t *testing.T) {
	run := func(nonce, suffix, startOut string) []byte {
		repo, home := codexRepo(t), t.TempDir()
		o := fullObs()
		r := strings.ReplaceAll(string(o.Rollout), testNonce, nonce)
		r = strings.ReplaceAll(r, "W-0009", "W-0006")
		r = strings.ReplaceAll(r, "✓ W-0006 created (active)", startOut+" taskflow-probe-codex-"+suffix)
		o.Rollout, o.Nonce = []byte(r), nonce
		if _, err := writeCodexRun(repo, "exec", "0.169.0", "2026-12-21", "dev", codexPlan, o, newNormalizer(filepath.Join(home, "p"), home)); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(filepath.Join(repo, "internal/cli/testdata/codex/exec-0.169.0/effects.json"))
		return raw
	}
	a := run("Zorblax1111", "aaaa1111", "W-0006 created (active)")
	b := run("Zorblax2222", "bbbb2222", `cerne: wrote to project\nW-0006 created (active)`)
	if string(a) != string(b) {
		t.Errorf("effects differ between runs:\n%s\n---\n%s", a, b)
	}
	if strings.Contains(string(a), "Zorblax1111") || strings.Contains(string(a), "aaaa1111") {
		t.Errorf("a random value reached effects.json:\n%s", a)
	}
}

func compactCell(t *testing.T, o codexObs) hooks.ProbeCell {
	t.Helper()
	cells, _ := measureCodex("exec", o, "fx")
	return cells["Handoff code through compaction"]
}

// F-0660 crit. 3: the cell is verified only by exactly one developer message
// after the last compaction that names the registered work and cerne context.
func TestCodexCompactionCellFromRollout(t *testing.T) {
	if c := compactCell(t, fullObs()); c.State != "verified" || c.Evidence != "fx/effects.json#Handoff code through compaction" {
		t.Fatalf("full run = %+v, want verified", c)
	}
	mut := func(f func(string) string) codexObs {
		o := fullObs()
		o.Rollout = []byte(f(string(o.Rollout)))
		return o
	}
	dup := fullRollout()
	dup.msg("developer", compactResume)
	cases := map[string]codexObs{
		"message missing":  mut(func(s string) string { return strings.ReplaceAll(s, "AFTER COMPACTION", "after") }),
		"message repeated": {Rollout: dup.bytes(), Disc: fullDisc(), Nonce: testNonce, FileAtEnd: true},
		"other work":       mut(func(s string) string { return strings.ReplaceAll(s, "bound to W-0009", "bound to W-0002") }),
		"no context line":  mut(func(s string) string { return strings.ReplaceAll(s, "Details: cerne context F-0004", "Details: none") }),
	}
	for name, o := range cases {
		if c := compactCell(t, o); c.State != "failed" || !strings.Contains(c.Note, "exec") {
			t.Errorf("%s: %+v, want failed naming exec", name, c)
		}
	}
	// The message before the compaction does not count: only what follows it.
	early := &rolloutBuilder{}
	early.add("session_meta", map[string]any{"cli_version": "0.169.0"})
	early.msg("developer", compactResume)
	early.add("compacted", map[string]any{"message": "summary"})
	if c := compactCell(t, codexObs{Rollout: early.bytes()}); c.State != "failed" {
		t.Errorf("a resume before the compaction = %+v, want failed", c)
	}
}

// F-0660 crit. 4: no compaction in the run is not_run with how to redo it; the
// hook listed by hooks/list or installed files never make the cell verified.
func TestCodexCompactionCellNeverFromFiles(t *testing.T) {
	o := fullObs()
	o.Rollout = []byte(strings.ReplaceAll(string(o.Rollout), `"type":"compacted"`, `"type":"other"`))
	o.Disc.Hooks = append(o.Disc.Hooks, codexHook{EventName: "preCompact", Command: "cerne hook precompact", Source: "project", CurrentHash: "sha256:abc", TrustStatus: "untrusted"})
	c := compactCell(t, o)
	if c.State != "not_run" || !strings.Contains(c.Note, "no compaction") || !strings.Contains(c.Note, "redo") {
		t.Errorf("run without compaction = %+v, want not_run with how to redo", c)
	}
	bare := (&rolloutBuilder{}).msg("assistant", "done")
	bare.add("compacted", map[string]any{"message": "summary"})
	if c := compactCell(t, codexObs{Rollout: bare.bytes(), Disc: o.Disc}); c.State == "verified" {
		t.Errorf("a preCompact hook without the message = %+v, never verified", c)
	}
	if !strings.Contains(notRunReasons["Handoff code through compaction"], "/compact") {
		t.Error("the not_run reason must say how to redo it in the TUI")
	}
}

// F-0660 crit. 3: the scripted endpoint reports a high token total at step 4,
// so Codex compacts before step 5.
func TestCodexEndpointForcesCompaction(t *testing.T) {
	e, err := newEndpoint(filepath.Join(t.TempDir(), "p.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer e.close()
	tools := `{"tools":[{"type":"custom","name":"apply_patch"},{"type":"function","name":"exec_command"}]}`
	for i := 1; i <= 4; i++ {
		_, body := post(t, e.url(), tools)
		high := strings.Contains(body, `"total_tokens":100000`)
		if high != (i == 4) {
			t.Errorf("step %d: high total_tokens = %v", i, high)
		}
	}
	args := strings.Join(codexConfigArgs(false, "http://127.0.0.1:9/v1", "/p", "hooks.state={}"), " ")
	if !strings.Contains(args, "model_auto_compact_token_limit=50000") {
		t.Errorf("scripted args lack the compaction limit: %s", args)
	}
	if live := strings.Join(codexConfigArgs(true, "", "/p", "hooks.state={}"), " "); strings.Contains(live, "model_auto_compact") {
		t.Errorf("live args set the limit: %s", live)
	}
}

// F-0660 crit. 3: re-running a surface keeps the other evidence files of its
// fixture folder (a partial run's own proof), which the matrix still cites.
func TestCodexCollectKeepsOtherEvidenceFiles(t *testing.T) {
	repo, home := codexRepo(t), t.TempDir()
	fx := filepath.Join(repo, "internal/cli/testdata/codex/exec-0.169.0")
	if err := os.MkdirAll(fx, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fx, "effects-extra.json"), []byte(`{"Extra":{"seen":"x"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	extra := hooks.ProbeRun{Surface: "exec", SurfaceVersion: "0.169.0", Date: "2026-12-21", CerneVersion: "dev", Plan: "live", Partial: true,
		Cells: map[string]hooks.ProbeCell{"Plugin": {State: "verified", Evidence: "internal/cli/testdata/codex/exec-0.169.0/effects-extra.json#Extra"}}}
	if err := writeJSON(filepath.Join(repo, "internal/hooks/codex_probes.json"), []hooks.ProbeRun{extra}); err != nil {
		t.Fatal(err)
	}
	if _, err := writeCodexRun(repo, "exec", "0.169.0", "2026-12-21", "dev", codexPlan, fullObs(), newNormalizer(filepath.Join(home, "p"), home)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(fx, "effects-extra.json")); err != nil {
		t.Errorf("the other evidence file was lost: %v", err)
	}
}
