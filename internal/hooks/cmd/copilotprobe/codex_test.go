package main

import (
	"encoding/json"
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

const patchText = "*** Begin Patch\n*** Add File: src/probe.txt\n+x\n*** End Patch\n"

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
	b.call("function_call", "exec_command", "arguments", `{"cmd":"cerne work start \"codex probe edit\""}`, "c2", "Chunk ID: a1\nWall time: 1.2 seconds\nProcess exited with code 0\nOutput:\n✓ W-0009 started")
	b.call("custom_tool_call", "apply_patch", "input", patchText, "c3", "Success. Updated the following files:\nA src/probe.txt")
	b.call("function_call", "exec_command", "arguments", `{"cmd":"sh -c 'echo CERNE_ACTOR=$CERNE_ACTOR; echo CERNE_PROVIDER=$CERNE_PROVIDER'"}`, "c4", "Chunk ID: b2\nProcess exited with code 0\nOutput:\nCERNE_ACTOR=agent\nCERNE_PROVIDER=openai\n")
	b.msg("assistant", "done")
	return b
}

func fullDisc() codexDiscovery {
	var hs []codexHook
	for _, ev := range []string{"sessionStart", "preToolUse", "postToolUse", "stop"} {
		hs = append(hs, codexHook{Key: "__PROJ__/.codex/hooks.json:" + ev, EventName: ev, Command: "sh -c '... cerne hook x ...'", Source: "project", CurrentHash: "sha256:abc", TrustStatus: "untrusted"})
	}
	return codexDiscovery{Hooks: hs, Skills: []string{"cerne-authoring"}}
}

func fullObs() codexObs {
	return codexObs{Rollout: fullRollout().bytes(), Disc: fullDisc(), Nonce: testNonce, FileAfterDeny: false, FileAtEnd: true}
}

func countState(cells map[string]hooks.ProbeCell, st string) int {
	n := 0
	for _, c := range cells {
		if c.State == st {
			n++
		}
	}
	return n
}

// F-0659 crit. 2
func TestCodexMeasureFromRollout(t *testing.T) {
	cells, effects := measureCodex("exec", fullObs(), "fx")
	if n := countState(cells, "verified"); n != 11 {
		for k, c := range cells {
			t.Logf("%-70s %s %s", k, c.State, c.Note)
		}
		t.Fatalf("verified = %d, want 11", n)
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
	// A hook listed before the project is trusted contradicts the prerequisite.
	o = fullObs()
	o.Disc.BeforeTrust = o.Disc.Hooks[:1]
	if c, _ := measureCodex("exec", o, "fx"); c["Trust prerequisite"].State != "failed" {
		t.Errorf("trust prerequisite with hooks listed before trust = %+v", c["Trust prerequisite"])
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
	norm := newNormalizer(probeDir, home)
	cells, err := writeCodexRun(repo, "exec", "0.169.0", "2026-12-21", "0.99.0", o, norm)
	if err != nil {
		t.Fatal(err)
	}
	if countState(cells, "verified") != 11 {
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
		for _, bad := range []string{home, "agent:m-0a1b2c3d", "01a29975"} {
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
	if _, err := writeCodexRun(repo2, "exec", "0.170.0", "2026-12-21", "0.99.0", fullObs(), norm); err == nil {
		t.Error("a rollout of another cli_version was accepted")
	}
	if _, err := os.Stat(filepath.Join(repo2, "internal/hooks/codex_probes.json")); err == nil {
		t.Error("a refused run wrote the matrix")
	}
}
