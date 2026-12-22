package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// Codex probe (F-0659). The session rollout ($CODEX_HOME/sessions/**/rollout-*.jsonl)
// holds what the model receives, so it is the one source of evidence; its
// lines are not a contract, and are read by named field: a field that is
// missing means "not seen", never "verified".

// codexPlan labels every run: the endpoint answered from a script, no model.
const codexPlan = "scripted (no model)"

// patchText is the edit the scripted model asks for, twice: once denied by the
// work gate, once allowed after 'cerne work start'.
const patchText = "*** Begin Patch\n*** Add File: src/probe.txt\n+x\n*** End Patch\n"

// Markers of what cerne puts in front of the agent.
const (
	boardMarker    = "cerne project rules"
	gateMarker     = "work gate (F-0151)"
	notesMarker    = "notes that may apply to this prompt"
	guideMarker    = "cerne authoring guide"
	blockedMark    = "blocked by PreToolUse hook"
	closeoutMarker = "is still active as this turn ends"
	actorEnv       = "CERNE_ACTOR=agent"
	providerEnv    = "CERNE_PROVIDER=openai"
	excerptLimit   = 160
)

type codexHook struct {
	Key         string `json:"key"`
	EventName   string `json:"eventName"`
	Command     string `json:"command"`
	Source      string `json:"source"`
	CurrentHash string `json:"currentHash"`
	TrustStatus string `json:"trustStatus"`
}

// codexDiscovery is what app-server answers without a turn.
type codexDiscovery struct {
	BeforeTrust []codexHook // hooks/list before projects.<path>.trust_level
	Hooks       []codexHook // hooks/list after it
	Skills      []string    // skills/list names
}

// codexObs is everything one run observed.
type codexObs struct {
	Rollout       []byte
	Child         []byte // the subagent's rollout; nil when the turn spawned none (F-0661)
	Unbound       []byte // the rollout of the second session, which opens no work (F-0707); nil on a live run
	Disc          codexDiscovery
	Nonce         string // the word in the probe note's title
	FileAfterDeny bool   // src/probe.txt existed when the model asked again after the deny
	FileAtEnd     bool   // src/probe.txt existed when the turn ended
}

type rolloutMsg struct{ role, text string }

type rolloutCall struct{ name, args, output string }

type rollout struct {
	version    string
	id, parent string // session_meta: this thread's id and its parent's ("" on a main thread)
	source     string // session_meta thread_source: user, subagent…
	msgs       []rolloutMsg
	calls      []rolloutCall
	compacted  bool // the rollout has a compacted line
	afterCompt int  // index in msgs of the first message after the last one
}

// parseRollout reads the lines it understands and ignores the rest.
func parseRollout(raw []byte) rollout {
	var r rollout
	idx := map[string]int{}
	for _, line := range bytes.Split(raw, []byte("\n")) {
		var l struct {
			Type    string `json:"type"`
			Payload struct {
				Type       string `json:"type"`
				CLIVersion string `json:"cli_version"`
				ID         string `json:"id"`
				Parent     string `json:"parent_thread_id"`
				Source     string `json:"thread_source"`
				Role       string `json:"role"`
				Content    []struct {
					Text string `json:"text"`
				} `json:"content"`
				Name      string          `json:"name"`
				Arguments string          `json:"arguments"`
				Input     string          `json:"input"`
				CallID    string          `json:"call_id"`
				Output    json.RawMessage `json:"output"`
			} `json:"payload"`
		}
		if json.Unmarshal(line, &l) != nil {
			continue
		}
		p := l.Payload
		switch {
		case l.Type == "session_meta":
			r.version, r.id, r.parent, r.source = p.CLIVersion, p.ID, p.Parent, p.Source
		case l.Type == "compacted":
			r.compacted, r.afterCompt = true, len(r.msgs)
		case l.Type != "response_item":
		case p.Type == "message":
			var b strings.Builder
			for _, c := range p.Content {
				b.WriteString(c.Text)
			}
			r.msgs = append(r.msgs, rolloutMsg{p.Role, b.String()})
		case p.Type == "function_call" || p.Type == "custom_tool_call":
			idx[p.CallID] = len(r.calls)
			r.calls = append(r.calls, rolloutCall{name: p.Name, args: p.Arguments + p.Input})
		case p.Type == "function_call_output" || p.Type == "custom_tool_call_output":
			if i, ok := idx[p.CallID]; ok {
				var s string
				if json.Unmarshal(p.Output, &s) != nil {
					s = string(p.Output)
				}
				r.calls[i].output = s
			}
		}
	}
	return r
}

// message returns the text of the first message of the roles that holds all of
// the markers ("" when none does).
func (r rollout) message(roles string, markers ...string) string {
	for _, m := range r.msgs {
		if !strings.Contains(roles, m.role) {
			continue
		}
		ok := true
		for _, k := range markers {
			ok = ok && strings.Contains(m.text, k)
		}
		if ok {
			return m.text
		}
	}
	return ""
}

// call returns the first call of the tool whose arguments hold the marker.
func (r rollout) call(tool, marker string) rolloutCall {
	for _, c := range r.calls {
		if c.name == tool && strings.Contains(c.args, marker) {
			return c
		}
	}
	return rolloutCall{}
}

// excerpt is up to excerptLimit runes of s from the first marker on.
func excerpt(s, marker string) string {
	if i := strings.Index(s, marker); i >= 0 {
		s = s[i:]
	}
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > excerptLimit {
		s = string(r[:excerptLimit])
	}
	return s
}

// notRunReasons say why a capability is out of the scripted probe's reach and
// how to redo it; a capability not listed gets codexDefaultReason.
var notRunReasons = map[string]string{
	capCompaction:                   compactionNotRun,
	"Wake an idle session (F-0491)": "needs an idle TUI session and a second connection; redo by hand: message a running session with 'cerne msg' and watch the next prompt",
	capSubagents:                    subagentNotRun,
	"Network for pull and push (--network, F-0484, F-0512)": "needs an install with --network and a remote backend; redo by hand: 'cerne hook install --provider codex --network', then 'cerne pull' inside a session",
	"MCP server (cerne mcp)":                                "not delivered: cerne writes no MCP server entry for Codex, so there is nothing to probe; redo when the install writes one",
	"Plugin":                                                "no Codex plugin is shipped, so there is nothing to load; redo when a plugin ships",
	"Lifecycle guidance (feature new/start, idea promote)":  "printed by the CLI on its own stdout, not by a Codex hook; the scripted turn runs no feature command; redo by hand: run 'cerne feature new' in a session and read its output",
	"Provenance reminder":                                   "needs a real session in which the agent commits or opens a PR; redo by hand: do that in a Codex session of the project and look for the provenance reminder (additionalContext) in the session rollout",
	"Notes by declared trigger (F-0457)":                    "needs a note with a 'when' trigger and an agent command that matches it; redo by hand: run such a command in a Codex session and look for the note in the rollout's developer messages",
	"Project channel mid-session (F-0325, B-0054)":          "needs a channel message addressed to the session; redo by hand: send one with 'cerne msg' and read the next prompt's rollout",
	"Incomplete card reminder (end of turn)":                "needs a real session that leaves a card incomplete; redo by hand: end a turn in a Codex session with such a card and look for the reminder in the session rollout",
}

// reminderNotRun is the reason of the three turn reminders (F-0707) when the
// run had no scripted turn to provoke them.
const reminderNotRun = "the run provoked no turn reminder; redo in the TUI by hand: end a turn that searched the web three times, one with a W- of empty log after five tool calls and one with no work open after three, then look for <hook_prompt> in the session rollout"

// compactionNotRun is the reason of the compaction cell when a run had none.
const compactionNotRun = "the run had no compaction; redo in the TUI by hand: run /compact in a session bound to a card, then look for AFTER COMPACTION in the rollout's developer messages after the compacted line"

const codexDefaultReason = "not exercised by the scripted probe; redo by hand in a Codex session that reaches it and read the session rollout"

const cliNotDriven = "the TUI is not driven by the probe; redo by hand: trust the project, run 'codex' in it, then read the session rollout under $CODEX_HOME/sessions"

// subagentNotRun is the reason of the subagent cell when a run spawned none.
const subagentNotRun = "the run spawned no subagent; redo in the TUI by hand: in a session bound to a card ask for a subagent, then look for 'subagent context' in the developer messages of its rollout-*-<agent_id>.jsonl"

// capCompaction is the key of the compaction-resume cell (F-0660).
const capCompaction = "Handoff code through compaction"

// capSubagents is the key of the subagent-context cell (F-0661).
const capSubagents = "Subagents with live board"

// subagentMarker opens the message a subagent receives from SubagentStart.
const subagentMarker = "cerne project rules (subagent context"

// childMarker is in the task the scripted parent hands its subagent: the
// endpoint tells the child's requests from the parent's by it.
const childMarker = "codex probe subagent"

// workMarker is the prompt of the second session, which opens no work: the
// endpoint and the run tell it from the first by it (F-0707).
const workMarker = "codex probe unbound work"

// The keys of the three end-of-turn reminders that read the turn (F-0707).
const (
	capWorkReminder     = "Work reminder (end of turn)"
	capResearchReminder = "Research reminder (end of turn)"
	capFindingsReminder = "Findings reminder (end of turn)"
)

// capCodexHooks is the key of the hook-registration source cell.
const capCodexHooks = "source:codex-hooks"

// codexCapabilities lists the keys of a full Codex run, in the order of the
// parity matrix, with the hook source first.
func codexCapabilities() []string {
	keys := []string{capCodexHooks}
	for _, r := range hooks.ParityRows() {
		if r.Codex != hooks.NotApplicable {
			keys = append(keys, r.Capability)
		}
	}
	return keys
}

// measureCodex turns what a run observed into the matrix cells and the
// effects.json that backs them. A covered capability whose proof is missing is
// failed, naming the surface; one the probe cannot reach is not_run with why and
// how to redo it. Installed files alone never make a cell verified.
func measureCodex(surface string, o codexObs, fxRel string) (map[string]hooks.ProbeCell, map[string]effect) {
	cells := map[string]hooks.ProbeCell{}
	effects := map[string]effect{}
	if surface == "cli" {
		for _, k := range codexCapabilities() {
			cells[k] = hooks.ProbeCell{State: "not_run", Note: cliNotDriven}
		}
		return cells, effects
	}
	r := parseRollout(o.Rollout)
	prove := func(key, seen, missing string) {
		if seen == "" {
			cells[key] = hooks.ProbeCell{State: "failed", Evidence: fxRel + "/effects.json", Note: surface + ": " + missing}
			return
		}
		effects[key] = effect{Seen: seen}
		cells[key] = hooks.ProbeCell{State: "verified", Evidence: fxRel + "/effects.json#" + key}
	}

	// Discovery: hooks/list of app-server, before any turn.
	cerneHooks := 0
	var untrusted int
	var events []string
	for _, h := range o.Disc.Hooks {
		if h.Source == "project" && strings.Contains(h.Command, "cerne hook") {
			cerneHooks++
			if h.TrustStatus == "untrusted" && h.CurrentHash != "" {
				untrusted++
			}
			events = append(events, h.EventName)
		}
	}
	hookSeen := ""
	if cerneHooks > 0 {
		hookSeen = fmt.Sprintf("app-server hooks/list: %d cerne hooks, source project (%s)", cerneHooks, strings.Join(events, ", "))
	}
	prove(capCodexHooks, hookSeen, "hooks/list lists no cerne hook of the project")
	trustSeen := ""
	if cerneHooks > 0 && untrusted == cerneHooks && len(o.Disc.BeforeTrust) == 0 {
		trustSeen = fmt.Sprintf("app-server hooks/list: 0 hooks before projects.<path>.trust_level; after it %d cerne hooks, trustStatus untrusted, each with a currentHash", untrusted)
	}
	prove("Trust prerequisite", trustSeen, "hooks/list does not show the trust prerequisite (hooks listed before the project is trusted, or already trusted, or without a hash)")

	// What reached the model.
	seen := ""
	if m := r.message("user", "AGENTS.md instructions", guideMarker); m != "" {
		seen = excerpt(m, guideMarker)
	}
	prove("Static registration rules (floor)", seen, "the AGENTS.md message holds no cerne line")
	seen = ""
	if m := r.message("developer", "<skills_instructions>", "cerne-authoring"); m != "" {
		seen = excerpt(m, "cerne-authoring")
	}
	prove("Authoring guide", seen, "<skills_instructions> does not list cerne-authoring")
	seen = ""
	if m := r.message("developer", boardMarker); m != "" {
		seen = excerpt(m, boardMarker)
	}
	prove("Live board at session start", seen, "no developer message carries the session-context text")
	seen = ""
	if o.Nonce != "" {
		if m := r.message("developer", notesMarker, o.Nonce); m != "" {
			seen = excerpt(m, notesMarker)
		}
	}
	prove("Notes matching the prompt (B-0020)", seen, "no developer message carries the note that matches the prompt")

	// The gate: the deny reached the model and the tool did not run; after the
	// work start the same edit went through.
	deny := r.call("apply_patch", "Add File")
	seen = ""
	if strings.Contains(deny.output, blockedMark) && strings.Contains(deny.output, gateMarker) && !o.FileAfterDeny {
		seen = excerpt(deny.output, blockedMark)
	}
	prove("Work gate (deny unregistered edits)", seen, "the first edit was not denied by the work gate, or its file exists")
	start := r.call("exec_command", "work start")
	passed := false
	afterStart := false
	for _, c := range r.calls { // an edit the gate let through after 'cerne work start'
		if c.name == "exec_command" && strings.Contains(c.args, "work start") {
			afterStart = true
		}
		if afterStart && c.name == "apply_patch" && c.output != "" && !strings.Contains(c.output, blockedMark) {
			passed = true
		}
	}
	seen = ""
	if passed && o.FileAtEnd {
		seen = "after 'cerne work start' the same edit passed the gate and src/probe.txt exists"
	}
	prove("Session→work binding", seen, "the edit after 'cerne work start' was still denied, or its file is missing")
	seen = ""
	if strings.Contains(start.output, "Process exited with code 0") {
		seen = "'cerne work start' exited with code 0 inside the Codex sandbox"
	}
	prove("Agent sandbox: cache and local backend writable (F-0474, F-0512)", seen, "'cerne work start' did not exit 0 inside the sandbox")

	// The resume after a compaction: exactly one developer message after the
	// last compacted line, naming the work the turn registered and the card's
	// cerne context. Hooks listed or installed prove nothing here.
	if !r.compacted {
		cells[capCompaction] = hooks.ProbeCell{State: "not_run", Note: compactionNotRun}
	} else {
		seen = ""
		work := regexp.MustCompile(`(W-\d+) created`).FindStringSubmatch(start.output)
		n, ok := 0, false
		for _, m := range r.msgs[r.afterCompt:] {
			if m.role == "developer" && strings.Contains(m.text, "AFTER COMPACTION") {
				n++
				ok = len(work) == 2 && strings.Contains(m.text, "bound to "+work[1]) && strings.Contains(m.text, "cerne context F-0004")
			}
		}
		if n == 1 && ok {
			seen = "one developer message after the compacted line: AFTER COMPACTION, the registered work, the card and cerne context F-0004"
		}
		prove(capCompaction, seen, "after the compaction the model did not get exactly one resume that names the work and cerne context")
	}

	// The subagent: exactly one subagent-context message in the child's own
	// rollout naming the parent's work, the card and cerne context, a shell that
	// is an agent's, and none of it in the parent. Hooks listed prove nothing.
	if len(o.Child) == 0 {
		cells[capSubagents] = hooks.ProbeCell{State: "not_run", Note: subagentNotRun}
	} else {
		child := parseRollout(o.Child)
		seen = ""
		work := regexp.MustCompile(`(W-\d+) created`).FindStringSubmatch(start.output)
		n, named := 0, false
		for _, m := range child.msgs {
			if m.role == "developer" && strings.Contains(m.text, subagentMarker) {
				n++
				named = len(work) == 2 && strings.Contains(m.text, "(bound through "+work[1]+")") &&
					strings.Contains(m.text, "THIS SESSION'S TASK: F-0004") && strings.Contains(m.text, "cerne context F-0004")
			}
		}
		if n == 1 && named && strings.Contains(child.call("exec_command", "CERNE_ACTOR").output, actorEnv) && r.message("developer", subagentMarker) == "" {
			seen = "one developer message in the subagent's rollout: the rules, the parent session's work and card, and cerne context F-0004; its shell prints CERNE_ACTOR=agent; none in the parent"
		}
		prove(capSubagents, seen, "the subagent did not get exactly one context message naming the parent's work, the card and cerne context, or it reached the parent")
	}

	// B-0145: the turn leaves its work open, so the Stop hook blocks once and
	// Codex hands the reason back as a user message.
	seen = ""
	if m := r.message("user", "<hook_prompt", closeoutMarker); m != "" {
		seen = excerpt(m, closeoutMarker)
	}
	prove("Stop closeout", seen, "the Stop hook's closeout did not come back to the model")

	// F-0707: each turn reminder comes back to the model exactly once; the one
	// to open a work, in the session that opened none.
	once := func(key, marker string, in rollout) {
		n, seen := 0, ""
		for _, m := range in.msgs {
			if m.role == "user" && strings.Contains(m.text, "<hook_prompt") && strings.Contains(m.text, marker) {
				n, seen = n+1, excerpt(m.text, marker)
			}
		}
		if n != 1 {
			seen = ""
		}
		prove(key, seen, "the reminder did not come back to the model exactly once")
	}
	if len(o.Unbound) == 0 {
		for _, k := range []string{capWorkReminder, capResearchReminder, capFindingsReminder} {
			cells[k] = hooks.ProbeCell{State: "not_run", Note: reminderNotRun}
		}
	} else {
		once(capWorkReminder, "has no work open", parseRollout(o.Unbound))
		once(capResearchReminder, "recorded no research", r)
		once(capFindingsReminder, "its log is still empty", r)
	}

	env := r.call("exec_command", "CERNE_ACTOR")
	seen = ""
	if strings.Contains(env.output, actorEnv) {
		seen = excerpt(env.output, actorEnv)
	}
	prove("CERNE_ACTOR=agent (human gates)", seen, "the shell of the session does not print CERNE_ACTOR=agent")
	seen = ""
	if strings.Contains(env.output, providerEnv) {
		seen = excerpt(env.output, providerEnv)
	}
	prove("Document author (CERNE_PROVIDER, F-0375)", seen, "the shell of the session does not print CERNE_PROVIDER=openai")

	for _, k := range codexCapabilities() {
		if _, ok := cells[k]; ok {
			continue
		}
		why := notRunReasons[k]
		if why == "" {
			why = codexDefaultReason
		}
		cells[k] = hooks.ProbeCell{State: "not_run", Note: why}
	}
	return cells, effects
}

const stableNonce = "Zorblax__NONCE__"

var projectSuffixRe = regexp.MustCompile(`taskflow-probe-codex-[0-9a-f]+`)

var uuidRe = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

const codexFixturesRel = "internal/cli/testdata/codex"

// writeCodexRun measures one run and writes its effects.json and the matrix
// under repo. Everything is built and checked in memory first: a version
// mismatch, a leak or an invalid matrix writes nothing.
func writeCodexRun(repo, surface, version, date, cerneVersion, plan string, o codexObs, norm *normalizer) (map[string]hooks.ProbeCell, error) {
	if v := parseRollout(o.Rollout).version; surface != "cli" && v != version {
		return nil, fmt.Errorf("the rollout is of codex %q, the binary is %q", v, version)
	}
	fxRel := filepath.ToSlash(filepath.Join(codexFixturesRel, surface+"-"+safeName(version)))
	// Normalize first: an excerpt cut in the middle of a path would no longer match it.
	for _, raw := range []*[]byte{&o.Rollout, &o.Child, &o.Unbound} {
		*raw = norm.text(*raw)
		*raw = projectSuffixRe.ReplaceAll(*raw, []byte("taskflow-probe-codex-__ID__"))
		if o.Nonce != "" { // random per run: a fixed word keeps the evidence stable
			*raw = bytes.ReplaceAll(*raw, []byte(o.Nonce), []byte(stableNonce))
		}
	}
	if o.Nonce != "" {
		o.Nonce = stableNonce
	}
	cells, effects := measureCodex(surface, o, fxRel)
	raw, err := json.MarshalIndent(effects, "", "  ")
	if err != nil {
		return nil, err
	}
	eff := norm.text(append(raw, '\n'))
	if err := norm.leak("effects.json", eff); err != nil {
		return nil, err
	}
	if uuidRe.Match(eff) {
		return nil, errors.New("effects.json holds a session id")
	}
	for k, c := range cells {
		c.Note = string(norm.text([]byte(c.Note)))
		cells[k] = c
	}
	var ps []hooks.ProbeRun
	if raw, err := os.ReadFile(filepath.Join(repo, codexRel)); err == nil {
		if ps, err = hooks.ParseProbes(raw); err != nil {
			return nil, err
		}
	}
	ps = hooks.MergeProbe(ps, hooks.ProbeRun{Surface: surface, SurfaceVersion: version, Date: date, CerneVersion: cerneVersion, Plan: plan, Cells: cells})
	// ValidateProbes reads the evidence file, so it is written first; a matrix
	// that does not validate puts the previous fixture back and leaves nothing.
	fxDir := filepath.Join(repo, filepath.FromSlash(fxRel))
	backup := fxDir + ".old"
	os.RemoveAll(backup)
	hadOld := os.Rename(fxDir, backup) == nil
	restore := func() {
		os.RemoveAll(fxDir)
		if hadOld {
			os.Rename(backup, fxDir)
		}
	}
	if err := os.MkdirAll(fxDir, 0o755); err != nil {
		restore()
		return nil, err
	}
	if hadOld { // the other proofs of the folder (a partial run's) stay, the matrix cites them
		ents, _ := os.ReadDir(backup)
		for _, e := range ents {
			if raw, err := os.ReadFile(filepath.Join(backup, e.Name())); err == nil && !e.IsDir() && e.Name() != "effects.json" {
				if err := os.WriteFile(filepath.Join(fxDir, e.Name()), raw, 0o644); err != nil {
					restore()
					return nil, err
				}
			}
		}
	}
	if err := os.WriteFile(filepath.Join(fxDir, "effects.json"), eff, 0o644); err != nil {
		restore()
		return nil, err
	}
	if err := hooks.ValidateProbes(hooks.ProviderCodex, ps, hooks.ParityRows(), repo); err != nil {
		restore()
		return nil, err
	}
	os.RemoveAll(backup)
	return cells, writeJSON(filepath.Join(repo, codexRel), ps)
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
