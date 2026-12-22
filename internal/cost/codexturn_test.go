package cost

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The testdata/codex-turn fixtures are rollouts the real codex-cli 0.169.0
// wrote against a scripted local endpoint, no model, with ids, paths and text
// replaced and only the lines around the ones the reader reads.

// codexFixture is the main rollout of a fixture case.
func codexFixture(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Glob(filepath.Join("testdata", "codex-turn", name, "sessions", "2026", "12", "22", "*-000000000001.jsonl"))
	if err != nil || len(p) != 1 {
		t.Fatalf("fixture %s: %v %v", name, p, err)
	}
	return p[0]
}

type codexWant struct {
	web, calls, edits int
	registered        bool
}

func checkCodexTurn(t *testing.T, path string, want codexWant) {
	t.Helper()
	ts, err := scanTurn(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := (codexWant{ts.web, ts.calls, ts.edits, ts.registered}); got != want {
		t.Errorf("scanTurn = %+v; want %+v", got, want)
	}
}

// F-0707 crit. 2, 4, 5
func TestScanCodexTurn(t *testing.T) {
	cases := map[string]codexWant{
		// 5 commands (one failed, one long with two write_stdin), 1 edit, 2
		// web items; the blocked Stop and its continuation open no turn.
		"classic-one-turn":  {web: 2, calls: 8, edits: 1},
		"classic-two-turns": {calls: 1},
		// Compaction in the middle of the turn keeps the calls before it.
		"compaction": {calls: 3},
		// A command turn 1 left running completes during turn 2, with turn 1's
		// id: it is not one of the two calls of turn 2.
		"background-command": {calls: 2},
		// Code mode: the nested calls behind one exec, the MCP research_new
		// that succeeded.
		"code-mode": {calls: 6, edits: 1, registered: true},
		// The spawn, and the child's command and edit; wait is not a call.
		"subagent-classic": {calls: 3, edits: 1},
		// The child's rollout starts with a copy of the parent's history.
		"subagent-code": {calls: 5, edits: 1},
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) { checkCodexTurn(t, codexFixture(t, name), want) })
	}
}

// Synthetic rollouts, for what no recording has.
const cxMain, cxChild, cxGrand = "00000000-0000-7000-8000-0000000000a1", "00000000-0000-7000-8000-0000000000a2", "00000000-0000-7000-8000-0000000000a3"

func cxItem(thread, turn, item string) string {
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"item_completed","thread_id":%q,"turn_id":%q,"item":%s}}`, thread, turn, item)
}

func cxStart(turn, root string) string {
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"task_started","turn_id":%q,"root_turn_id":%q}}`, turn, root)
}

func cxCmd(status, source, cmd string) string {
	return fmt.Sprintf(`{"type":"CommandExecution","command":["/bin/zsh","-lc",%q],"status":%q,"source":%q}`, cmd, status, source)
}

const cxPrompt = `{"type":"UserMessage"}`

// cxRollouts writes the rollouts (thread id to lines) under one sessions dir
// and returns the main one's path.
func cxRollouts(t *testing.T, files map[string][]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "sessions", "2026", "12", "22")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for id, lines := range files {
		p := filepath.Join(dir, "rollout-2026-12-22T10-00-00-"+id+".jsonl")
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "rollout-2026-12-22T10-00-00-"+cxMain+".jsonl")
}

// F-0707 crit. 2, 4, 5
func TestScanCodexTurnSynthetic(t *testing.T) {
	record := cxCmd("completed", "unified_exec_startup", `cerne research new "Q" --file r.md`)
	m := func(item string) string { return cxItem(cxMain, "t1", item) }
	cases := map[string]struct {
		lines []string
		want  codexWant
	}{
		"research by shell":        {[]string{m(cxPrompt), m(record)}, codexWant{calls: 1, registered: true}},
		"failed research by shell": {[]string{m(cxPrompt), m(cxCmd("failed", "unified_exec_startup", "cerne research new Q"))}, codexWant{calls: 1}},
		"failed research by MCP":   {[]string{m(cxPrompt), m(`{"type":"McpToolCall","tool":"research_new","status":"failed"}`)}, codexWant{calls: 1}},
		"the person's own command and write_stdin": {[]string{m(cxPrompt),
			m(cxCmd("completed", "user_shell", "cerne research new Q")), m(cxCmd("completed", "unified_exec_interaction", "ls"))}, codexWant{}},
		"unknown item types": {[]string{m(cxPrompt), m(`{"type":"AgentMessage"}`), m(`{"type":"Reasoning"}`), m(`{"type":"Sleep"}`), m(`{"type":"DynamicToolCall"}`)}, codexWant{}},
		"only search and open_page are web calls": {[]string{m(cxPrompt),
			m(`{"type":"WebSearch","action":{"type":"search"}}`), m(`{"type":"WebSearch","action":{"type":"open_page"}}`),
			m(`{"type":"WebSearch","action":{"type":"find_in_page"}}`)}, codexWant{web: 2, calls: 3}},
		"a message of the person in mid-turn": {[]string{m(cxPrompt), m(record), m(cxPrompt), m(cxCmd("completed", "agent", "ls"))}, codexWant{calls: 1}},
		"a later turn nobody typed":           {[]string{m(cxPrompt), cxStart("t2", "t2"), cxItem(cxMain, "t2", cxCmd("completed", "agent", "ls"))}, codexWant{calls: 1}},
		"an item of an earlier turn":          {[]string{m(cxPrompt), cxStart("t2", "t2"), cxItem(cxMain, "t2", cxPrompt), m(record)}, codexWant{}},
		"legacy user_message event": {[]string{cxStart("t1", "t1"), m(cxPrompt), m(record),
			`{"type":"event_msg","payload":{"type":"user_message","message":"x"}}`, m(cxCmd("completed", "agent", "ls"))}, codexWant{calls: 1}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) { checkCodexTurn(t, cxRollouts(t, map[string][]string{cxMain: c.lines}), c.want) })
	}
}

// F-0707 crit. 5: a subagent's calls count when its turn hangs from a turn of
// the person's current one, grandchildren included; the parent's items in the
// child's copied history, and a child that points back at the parent, are
// never counted twice.
func TestScanCodexTurnSubagents(t *testing.T) {
	cmd := cxCmd("completed", "agent", "ls")
	spawn := func(id string) string {
		return fmt.Sprintf(`{"type":"SubAgentActivity","kind":"started","agent_thread_id":%q}`, id)
	}
	send := fmt.Sprintf(`{"type":"CollabAgentToolCall","tool":"send_input","receiver_thread_ids":[%q]}`, cxChild)
	main := []string{
		cxStart("t1", "t1"), cxItem(cxMain, "t1", cxPrompt), cxItem(cxMain, "t1", spawn(cxChild)), cxItem(cxMain, "t1", cmd),
	}
	child := []string{
		// The copied history of the parent.
		cxStart("t1", "t1"), cxItem(cxMain, "t1", cxPrompt), cxItem(cxMain, "t1", spawn(cxChild)), cxItem(cxMain, "t1", cmd),
		cxStart("c1", "t1"), cxItem(cxChild, "c1", cmd), cxItem(cxChild, "c1", spawn(cxGrand)),
		cxItem(cxChild, "c1", fmt.Sprintf(`{"type":"CollabAgentToolCall","tool":"send_message","receiver_thread_ids":[%q]}`, cxMain)),
	}
	grand := []string{cxStart("g1", "t1"), cxItem(cxGrand, "g1", cmd)}
	files := map[string][]string{cxMain: main, cxChild: child, cxGrand: grand}
	// Main: spawn + command; child: command + spawn; grandchild: command.
	checkCodexTurn(t, cxRollouts(t, files), codexWant{calls: 5})

	// A second prompt: the first turn's subagent calls are gone; a re-tasked
	// child counts only what it did under the new turn.
	files[cxMain] = append(main, cxStart("t2", "t2"), cxItem(cxMain, "t2", cxPrompt), cxItem(cxMain, "t2", send))
	files[cxChild] = append(child, cxStart("c2", "t2"), cxItem(cxChild, "c2", cmd))
	checkCodexTurn(t, cxRollouts(t, files), codexWant{calls: 1})

	// A turn-1 item that completes late does not bring turn 1's subagents back.
	files[cxMain] = append(main, cxStart("t2", "t2"), cxItem(cxMain, "t2", cxPrompt), cxItem(cxMain, "t1", spawn(cxChild)))
	files[cxChild] = child
	checkCodexTurn(t, cxRollouts(t, files), codexWant{})

	// A child that is not on disk adds nothing.
	checkCodexTurn(t, cxRollouts(t, map[string][]string{cxMain: main}), codexWant{calls: 2})
}

// F-0707 crit. 6
func TestScanCodexTurnUnreadable(t *testing.T) {
	whole := []string{cxItem(cxMain, "t1", cxPrompt), cxItem(cxMain, "t1", cxCmd("completed", "agent", "ls"))}
	for name, body := range map[string]string{
		"empty":     "",
		"truncated": strings.Join(whole, "\n") + "\n" + whole[1][:40],
		"foreign":   `{"type":"user","message":{"content":"hi"}}` + "\n" + `{"foo":1}` + "\n",
		"no prompt": whole[1] + "\n",
		"garbage":   "not json\n\x00\x01\n",
	} {
		p := filepath.Join(t.TempDir(), "rollout-x.jsonl")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := scanTurn(p); err == nil {
			t.Errorf("%s: want an error, the caller stays silent", name)
		}
	}
	if _, err := scanTurn(filepath.Join(t.TempDir(), "rollout-none.jsonl")); err == nil {
		t.Error("missing file: want an error")
	}
}

// F-0707 crit. 2, 3: the reminders' questions share one pass of the rollout,
// and the tool log (F-0684) still takes no Codex calls.
func TestScanCodexTurnOnePass(t *testing.T) {
	p := cxRollouts(t, map[string][]string{cxMain: {cxItem(cxMain, "t1", cxPrompt), cxItem(cxMain, "t1", cxCmd("completed", "agent", "ls"))}})
	before := turnReads
	list, err := TurnToolList(p)
	if err != nil || len(list) != 0 || turnReads != before {
		t.Errorf("TurnToolList = %v, %v, %d reads; want nothing, nil, no read", list, err, turnReads-before)
	}
	if _, _, err := TurnCalls(p); err != nil {
		t.Fatal(err)
	}
	if _, _, err := TurnWebResearch(p); err != nil {
		t.Fatal(err)
	}
	if _, err := TurnToolCalls(p); err != nil {
		t.Fatal(err)
	}
	if n := turnReads - before; n != 1 {
		t.Errorf("%d reads; want 1", n)
	}
}
