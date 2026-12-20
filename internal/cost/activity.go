package cost

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// The activities a transcript action is classified into (F-0528 crit. 3).
const (
	actResearch = "pesquisa"
	actSpec     = "escrita de spec"
	actPlan     = "escrita de plano"
	actResult   = "escrita de result"
	actCode     = "código"
	actTest     = "teste/build"
	actDelegate = "delegação"
	actReply    = "resposta"
	actOther    = "outros"
	// actWait marks a call whose result is the person's answer: the pause up
	// to it is waiting, never an activity (F-0528 crit. 8).
	actWait = "espera"
)

// tickType says what a transcript line is for the gap engine (F-0528): the
// pause up to an assistant line is the model generating, up to a tool result
// the tool running, up to a human prompt the person.
type tickType int

const (
	tickAssistant tickType = iota
	tickResult
	tickPrompt
	// tickCompact is a compact-summary line (F-0687): it marks that the context
	// was compacted. It carries no time of its own and is left out of the gaps.
	tickCompact
)

// tick is one timed line of a session: an assistant message (once, at its
// earliest line), a tool result or a human prompt. m carries only what
// attribution needs (ts, session, agent, file, sidechain, kind).
type tick struct {
	m        msg
	typ      tickType
	activity string // assistant: its first tool_use's; result: the answered call's
	tool     string // result: the tool_use_id it answers
	human    bool   // prompt: a person wrote it — what a Turn bind's claim reaches back to (crit. 9)
	// interrupt marks a prompt that is the harness's note of an interruption
	// (F-0687); typed says a person typed it: a human prompt that is neither an
	// interruption nor a local command's output. human itself is unchanged.
	interrupt, typed bool
	// F-0685: the calls an assistant tick made (each tool_use id once) and the
	// results a result tick carries. Names, ids and sizes only (N-0191).
	calls   []toolCall
	results []toolRes
}

// What Claude Code writes as a user line when the person interrupts a turn
// (F-0687), read off real transcripts: a text block holding exactly one of
// these. If a release changes them, interruptions stop counting and nothing
// else breaks.
const (
	interruptedByUser     = "[Request interrupted by user]"
	interruptedForToolUse = "[Request interrupted by user for tool use]"
)

// toolCall is one tool_use of an assistant message.
type toolCall struct {
	id, name string
	// path is a Read's file (F-0687): used only during the pass, to count reads
	// and rereads. The anchor never carries an absolute path.
	path string
}

// toolRes is what one tool_result tells: whether it failed and how much it
// returned to the context — bytes of text, and images apart.
type toolRes struct {
	id     string
	failed bool
	bytes  int64
	images int
}

var (
	docPathRe = regexp.MustCompile(`features/[A-Z]+-\d+[^/]*/(spec|plan|result)\.md$`)
	docFlagRe = regexp.MustCompile(`--doc[ =](spec|plan|result)\b`)
	prefixRe  = regexp.MustCompile(`^(?:[A-Za-z_][A-Za-z0-9_]*=(?:"[^"]*"|'[^']*'|\S*)|cd\s+\S+\s*&&|rtk\s+proxy)\s*`)
	testCmdRe = regexp.MustCompile(`(?:^|[\s;&|("'])(?:go (?:test|vet|build)|npm (?:run|test|ci)|npx vitest|vitest)\b`) // anywhere in the line: `cd x && …`, `sh -c "npm ci && …"`
	readCmdRe = regexp.MustCompile(`^(?:grep|rg|cat|sed -n|head|tail|ls|find|wc|git (?:log|show|diff|status|blame)|(?:\./bin/)?cerne (?:search|ask|context|next|status|brief|show|tags|guide|lint|cost|note list))\b`)
	// A heredoc's first line names the file it writes: `cat > f <<EOF`,
	// `cat <<EOF > f`, `tee [-a] f <<EOF`. A shell path may hold a variable,
	// so only its base name tells a feature document.
	redirectRe  = regexp.MustCompile(`(?:^|\s)>>?\s*["']?([^\s<>|;&'"]+)`)
	teeRe       = regexp.MustCompile(`\btee\s+(?:-a\s+)?["']?([^\s<>|;&'"]+)`)
	docTargetRe = regexp.MustCompile(`(?:^|/)(spec|plan|result)\.md$`)
	cerneDocRe  = regexp.MustCompile(`^(?:\./bin/)?cerne feature (new\b.*--file|spec\b|amend\b)`)
)

var docActivity = map[string]string{"spec": actSpec, "plan": actPlan, "result": actResult}

// classify names the activity of one tool call. Only file_path, command and
// subagent_type of input are decoded: a Write's content is never read.
func classify(name string, input json.RawMessage) string {
	var in struct {
		FilePath     string `json:"file_path"`
		Command      string `json:"command"`
		SubagentType string `json:"subagent_type"`
	}
	_ = json.Unmarshal(input, &in)
	switch name {
	case "Read", "Grep", "Glob", "WebSearch", "WebFetch", "ToolSearch":
		return actResearch
	case "Agent", "Task":
		if in.SubagentType == "Explore" {
			return actResearch
		}
		return actDelegate
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		if m := docPathRe.FindStringSubmatch(in.FilePath); m != nil {
			return docActivity[m[1]]
		}
		return actCode
	case "Bash":
		return classifyBash(in.Command)
	case "AskUserQuestion", "ExitPlanMode":
		return actWait
	}
	return actOther
}

func classifyBash(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	for {
		loc := prefixRe.FindStringIndex(cmd)
		if loc == nil {
			break
		}
		cmd = cmd[loc[1]:]
	}
	if act, ok := heredocWrite(cmd); ok {
		return act
	}
	switch {
	case cerneDocRe.MatchString(cmd):
		if m := cerneDocRe.FindStringSubmatch(cmd); strings.HasPrefix(m[1], "amend") {
			if d := docFlagRe.FindStringSubmatch(cmd); d != nil {
				return docActivity[d[1]]
			}
			return actOther
		}
		return actSpec
	case testCmdRe.MatchString(cmd):
		return actTest
	case readCmdRe.MatchString(cmd):
		return actResearch
	}
	return actOther
}

// heredocWrite classifies a command that writes a heredoc into a file, by the
// first line opening one (`set -e` may come before): a feature document by its
// base name, any other file as code; ok is false when no line opens one.
func heredocWrite(cmd string) (string, bool) {
	var first string
	for _, line := range strings.Split(cmd, "\n") {
		if strings.Contains(line, "<<") {
			first = line
			break
		}
	}
	if first == "" {
		return "", false
	}
	m := teeRe.FindStringSubmatch(first)
	if m == nil {
		m = redirectRe.FindStringSubmatch(first)
	}
	if m == nil {
		return "", false
	}
	if d := docTargetRe.FindStringSubmatch(m[1]); d != nil {
		return docActivity[d[1]], true
	}
	return actCode, true
}

// toolUse is the part of an assistant content block the time reader needs.
type toolUse struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// firstActivity classifies the content's first tool_use, recording each call's
// own activity in acts; "" when the content has none. It also returns the
// calls the content holds (F-0685), in the same pass.
func firstActivity(content json.RawMessage, acts map[string]string) (string, []toolCall) {
	if len(content) == 0 || content[0] != '[' {
		return "", nil
	}
	var blocks []toolUse
	if json.Unmarshal(content, &blocks) != nil {
		return "", nil
	}
	first := ""
	var calls []toolCall
	for _, b := range blocks {
		if b.Type != "tool_use" {
			continue
		}
		a := classify(b.Name, b.Input)
		acts[b.ID] = a
		c := toolCall{id: b.ID, name: b.Name}
		if b.Name == "Read" {
			var in struct {
				FilePath string `json:"file_path"`
			}
			_ = json.Unmarshal(b.Input, &in)
			c.path = in.FilePath
		}
		calls = append(calls, c)
		if first == "" {
			first = a
		}
	}
	return first, calls
}

// readResults lists the tool_results the user content carries; none when the
// content is a human prompt. Only is_error and the size of the returned text
// are read (F-0685): the text itself is dropped at once.
func readResults(content json.RawMessage) []toolRes {
	if len(content) == 0 || content[0] != '[' {
		return nil
	}
	var blocks []struct {
		Type    string          `json:"type"`
		ID      string          `json:"tool_use_id"`
		IsError bool            `json:"is_error"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return nil
	}
	var out []toolRes
	for _, b := range blocks {
		if b.Type != "tool_result" {
			continue
		}
		r := toolRes{id: b.ID, failed: b.IsError}
		switch {
		case len(b.Content) > 0 && b.Content[0] == '"':
			var s string
			_ = json.Unmarshal(b.Content, &s)
			r.bytes = int64(len(s))
		case len(b.Content) > 0 && b.Content[0] == '[':
			var parts []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			_ = json.Unmarshal(b.Content, &parts)
			for _, p := range parts {
				switch p.Type {
				case "text":
					r.bytes += int64(len(p.Text))
				case "image":
					r.images++
				}
			}
		}
		out = append(out, r)
	}
	return out
}

// localOutput says whether a user line's content is a local command's output
// (`<local-command-stdout>`): Claude Code writes it as a user line that is not
// meta, but no person typed it (F-0687).
func localOutput(content json.RawMessage) bool {
	out := func(s string) bool {
		return strings.HasPrefix(s, "<local-command-stdout>") || strings.HasPrefix(s, "<local-command-stderr>")
	}
	if len(content) > 0 && content[0] == '"' {
		var s string
		return json.Unmarshal(content, &s) == nil && out(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if len(content) == 0 || content[0] != '[' || json.Unmarshal(content, &blocks) != nil {
		return false
	}
	return len(blocks) > 0 && blocks[0].Type == "text" && out(blocks[0].Text)
}

// isInterruption says whether a user line's content is the harness's note of
// an interruption: a text block holding exactly one of the two texts. The text
// is compared, never kept (N-0191).
func isInterruption(content json.RawMessage) bool {
	if len(content) > 0 && content[0] == '"' {
		var s string
		return json.Unmarshal(content, &s) == nil && (s == interruptedByUser || s == interruptedForToolUse)
	}
	if len(content) == 0 || content[0] != '[' {
		return false
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return false
	}
	for _, b := range blocks {
		if b.Type == "text" && (b.Text == interruptedByUser || b.Text == interruptedForToolUse) {
			return true
		}
	}
	return false
}

// appendUserTick adds the tick of one user line: a tool result or a prompt.
// A meta line is a prompt too: another session's message or a task
// notification wakes the session as a person does, and dropping it would count
// the idle pause before it as work. A compact-summary line becomes a tickCompact; the lines a tool
// call produced (a skill's body, mid-turn), other sessions' copies and lines
// without a readable timestamp add nothing.
func appendUserTick(ticks []tick, line []byte, sess, file, kind string) []tick {
	var l rawLine
	if json.Unmarshal(line, &l) != nil || l.Type != "user" || (l.SessionID != "" && l.SessionID != sess) {
		return ticks
	}
	ts, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil {
		return ticks
	}
	agent := l.AgentID
	if agent == "" && strings.Contains(file, "/subagents/agent-") {
		agent = strings.TrimSuffix(strings.TrimPrefix(file[strings.LastIndex(file, "/")+1:], "agent-"), ".jsonl")
	}
	if l.IsCompact { // a compaction marks the context, not time: a tick of its own (F-0687)
		return append(ticks, tick{typ: tickCompact, m: msg{ts: ts, session: sess, agent: agent, file: file, sidechain: l.IsSidechain, kind: kind}})
	}
	results := readResults(l.Message.Content)
	isResult := len(results) > 0
	if !isResult && (l.SourceToolUseID != "" || l.SourceToolAssistantUUID != "") {
		return ticks // a skill's body: produced by a call, mid-turn — no prompt
	}
	intr := !isResult && isInterruption(l.Message.Content)
	tk := tick{typ: tickPrompt, interrupt: intr, human: !l.IsMeta && l.PromptSource != "system", m: msg{ts: ts, session: sess, agent: agent, file: file, sidechain: l.IsSidechain, kind: kind}}
	tk.typed = tk.human && !intr && !localOutput(l.Message.Content)
	if isResult {
		tk.typ, tk.tool, tk.results = tickResult, results[0].id, results
	}
	return append(ticks, tk)
}
