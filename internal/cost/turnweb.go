package cost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// turnLine is the part of a transcript line TurnWebResearch reads.
type turnLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	// The user lines nobody typed: a skill's expansion (isMeta), a compaction
	// summary, a sidechain prompt and what the harness injects (origin: a task
	// notification, a system reminder).
	IsMeta           bool            `json:"isMeta"`
	IsSidechain      bool            `json:"isSidechain"`
	IsCompactSummary bool            `json:"isCompactSummary"`
	Origin           json.RawMessage `json:"origin"`
	Message          struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type turnBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
}

var (
	userMark    = []byte(`"type":"user"`)
	toolUseMark = []byte(`"tool_use"`)
	errorMark   = []byte(`"is_error":true`)
)

// researchNewRe matches a `cerne` invocation of research new, flags allowed
// between the two (cerne --dir X research new).
// ponytail: a grep or an echo that merely contains the phrase still matches
// and suppresses the reminder; parse the shell command if that ever shows up.
var researchNewRe = regexp.MustCompile(`(?:^|[\s;&|(])(?:\S*/)?cerne(?:\s+--?[\w-]+(?:=\S+|\s+[^\s-]\S*)?)*\s+research\s+new\b`)

// TurnWebResearch reads the Claude Code transcript at transcriptPath and, for
// the turn it ends in (everything after the last user message the person
// typed: not a tool_result, not a skill expansion, a compaction summary, a
// sidechain prompt or a harness notification), counts the WebSearch and
// WebFetch calls, the ones in the session's subagents included, and reports
// whether a research was recorded in it: a Bash running `cerne research new`,
// or a research_new MCP tool call, whose result was not an error (F-0548).
// Lines are pre-filtered by substring, so only the user lines and the tool
// calls are parsed; a transcript that cannot be read is an error and the
// caller stays silent (a hook never blocks, N-0021).
func TurnWebResearch(transcriptPath string) (webCalls int, registered bool, err error) {
	t, err := scanTurn(transcriptPath)
	return t.web, t.registered, err
}

// TurnToolCalls is how many tool calls the turn the transcript ends in made,
// its subagents' included (F-0614): the work reminder's threshold.
func TurnToolCalls(transcriptPath string) (int, error) {
	t, err := scanTurn(transcriptPath)
	return t.calls, err
}

// editTools are the tools that edit a file; Bash is never one (F-0646).
var editTools = map[string]bool{"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true}

// TurnCalls is how many tool calls the turn made and how many of them edit a
// file (Edit, Write, MultiEdit, NotebookEdit), subagents' included (F-0646).
func TurnCalls(transcriptPath string) (calls, edits int, err error) {
	t, err := scanTurn(transcriptPath)
	return t.calls, t.edits, err
}

// ToolCall is one tool call of a turn: who made it (main, or the subagent's
// agentType, "subagent" when unknown), the tool's name and when. Never the
// call's input or output (N-0191).
type ToolCall struct {
	Agent, Tool string
	At          time.Time
	Failed      bool
}

// TurnToolList lists the tool calls of the turn the transcript ends in, the
// subagents' included, each tool_use once (F-0684). It shares the one pass of
// the other Turn* functions. A Copilot events.jsonl yields none, and neither
// does a Codex rollout, which is not even read for it (F-0707).
func TurnToolList(transcriptPath string) ([]ToolCall, error) {
	if isCodexRollout(transcriptPath) {
		return nil, nil
	}
	t, err := scanTurn(transcriptPath)
	return slices.Clone(t.list), err
}

// turnScan is what one pass over a turn finds.
type turnScan struct {
	web, calls, edits int
	registered        bool
	list              []ToolCall
}

// scanClaudeTurn is the one pass over the turn: its web calls, all its tool
// calls, its edits, whether a research was recorded and the calls listed.
func scanClaudeTurn(transcriptPath string) (ts turnScan, err error) {
	webCalls, toolCalls, edits, registered := 0, 0, 0, false
	var list []ToolCall
	var ids []string    // the tool_use id of each list entry
	var start time.Time // the turn's first instant; zero while no user line was seen
	seen := map[string]bool{}
	records := map[string]bool{} // tool_use ids of research records
	failed := map[string]bool{}  // tool_use ids whose result was an error
	count := func(line []byte, notBefore time.Time, agent string) {
		sub := agent != ""
		var l turnLine
		if json.Unmarshal(line, &l) != nil || l.Type != "assistant" {
			return
		}
		at, atErr := time.Parse(time.RFC3339Nano, l.Timestamp)
		if sub {
			// Without a turn start no subagent call can be placed in the turn.
			if notBefore.IsZero() || atErr != nil || at.Before(notBefore) {
				return
			}
		} else if l.IsSidechain {
			agent = "subagent"
		} else {
			agent = "main"
		}
		var blocks []turnBlock
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			return
		}
		for _, b := range blocks {
			if b.Type != "tool_use" || (b.ID != "" && seen[b.ID]) {
				continue
			}
			seen[b.ID] = true
			toolCalls++
			list = append(list, ToolCall{Agent: agent, Tool: b.Name, At: at})
			ids = append(ids, b.ID)
			switch {
			case editTools[b.Name]:
				edits++
			case b.Name == "WebSearch" || b.Name == "WebFetch":
				webCalls++
			case strings.HasSuffix(b.Name, "research_new"):
				records[b.ID] = true
			case b.Name == "Bash":
				var in struct {
					Command string `json:"command"`
				}
				if json.Unmarshal(b.Input, &in) == nil && researchNewRe.MatchString(in.Command) {
					records[b.ID] = true
				}
			}
		}
	}
	markErrors := func(line []byte) {
		var l turnLine
		var blocks []turnBlock
		if json.Unmarshal(line, &l) == nil && l.Type == "user" && json.Unmarshal(l.Message.Content, &blocks) == nil {
			for _, b := range blocks {
				if b.Type == "tool_result" && b.IsError {
					failed[b.ToolUseID] = true
				}
			}
		}
	}
	err = eachLine(transcriptPath, func(line []byte) {
		if bytes.Contains(line, userMark) {
			var l turnLine
			if json.Unmarshal(line, &l) == nil && l.Type == "user" && typedByPerson(l) {
				webCalls, toolCalls, edits, seen, records, failed = 0, 0, 0, map[string]bool{}, map[string]bool{}, map[string]bool{}
				list, ids = nil, nil
				start, _ = time.Parse(time.RFC3339Nano, l.Timestamp)
				return
			}
			if bytes.Contains(line, errorMark) {
				markErrors(line)
			}
			return
		}
		if bytes.Contains(line, toolUseMark) {
			count(line, time.Time{}, "")
		}
	})
	if err != nil {
		return turnScan{}, err
	}
	dir := filepath.Dir(transcriptPath)
	sess := strings.TrimSuffix(filepath.Base(transcriptPath), ".jsonl")
	subs, _ := subagentFiles(dir, "", sess) // a subagent file that cannot be read adds nothing
	for _, f := range subs {
		agent := agentType(f.abs)
		if agent == "" {
			agent = "subagent"
		}
		_ = eachLine(f.abs, func(line []byte) {
			switch {
			case bytes.Contains(line, userMark) && bytes.Contains(line, errorMark):
				markErrors(line)
			case bytes.Contains(line, toolUseMark):
				count(line, start, agent)
			}
		})
	}
	for id := range records {
		if !failed[id] {
			registered = true
		}
	}
	for i, id := range ids {
		list[i].Failed = id != "" && failed[id]
	}
	return turnScan{webCalls, toolCalls, edits, registered, list}, nil
}

// typedByPerson reports whether a user line is a message the person typed: its
// content is a string, or a block that is not a tool_result, and nothing marks
// it as written by the harness. The desktop app marks a typed prompt with
// origin {"kind":"human"} (B-0127); any other origin is the harness's.
func typedByPerson(l turnLine) bool {
	if l.IsMeta || l.IsSidechain || l.IsCompactSummary || harnessOrigin(l.Origin) {
		return false
	}
	var s string
	if json.Unmarshal(l.Message.Content, &s) == nil {
		return true
	}
	var blocks []turnBlock
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		return false
	}
	for _, b := range blocks {
		if b.Type != "tool_result" {
			return true
		}
	}
	return false
}

// harnessOrigin reports whether a line's origin marks it as injected by the
// harness: present, not null and not the person's own.
func harnessOrigin(raw json.RawMessage) bool {
	if len(raw) == 0 || string(raw) == "null" {
		return false
	}
	var o struct {
		Kind string `json:"kind"`
	}
	return json.Unmarshal(raw, &o) != nil || o.Kind != "human"
}

// turnReads counts the transcript passes, for the test that proves one pass
// serves every Turn* call.
var turnReads int

// turnMemo is the last scan, kept while the main transcript and the subagents'
// do not change size or date: the Stop hook asks several Turn* questions of
// one transcript and they share one pass (F-0684).
var turnMemo struct {
	sync.Mutex
	path, sig string
	scan      turnScan
}

// turnSig fingerprints the files a scan reads.
func turnSig(path string) string {
	var b strings.Builder
	add := func(p string) {
		if fi, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "%s|%d|%d;", p, fi.Size(), fi.ModTime().UnixNano())
		}
	}
	add(path)
	subs, _ := subagentFiles(filepath.Dir(path), "", strings.TrimSuffix(filepath.Base(path), ".jsonl"))
	for _, f := range subs {
		add(f.abs)
		add(strings.TrimSuffix(f.abs, ".jsonl") + ".meta.json")
	}
	return b.String()
}

// scanTurn picks the reader by the file: a Copilot session's events.jsonl has
// its own format (F-0648), and so does a Codex rollout (F-0707); anything else
// is a Claude Code transcript.
func scanTurn(transcriptPath string) (turnScan, error) {
	if strings.HasSuffix(transcriptPath, "events.jsonl") {
		w, c, e, r, err := scanCopilotTurn(transcriptPath)
		return turnScan{web: w, calls: c, edits: e, registered: r}, err
	}
	sig := turnSig(transcriptPath)
	turnMemo.Lock()
	defer turnMemo.Unlock()
	if turnMemo.path == transcriptPath && turnMemo.sig == sig {
		return turnMemo.scan, nil
	}
	turnReads++
	scan := scanClaudeTurn
	if isCodexRollout(transcriptPath) {
		scan = scanCodexTurn
	}
	t, err := scan(transcriptPath)
	if err == nil {
		turnMemo.path, turnMemo.sig, turnMemo.scan = transcriptPath, sig, t
	}
	return t, err
}
