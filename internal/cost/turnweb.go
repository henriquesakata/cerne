package cost

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
)

// turnLine is the part of a transcript line TurnWebResearch reads.
type turnLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type turnBlock struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

var (
	userMark    = []byte(`"type":"user"`)
	toolUseMark = []byte(`"tool_use"`)
)

// TurnWebResearch reads the Claude Code transcript at transcriptPath and, for
// the turn it ends in (everything after the last real user message, not a
// tool_result), counts the WebSearch and WebFetch calls, the ones in the
// session's subagents included, and reports whether a research was recorded
// in it: a Bash running `cerne research new`, or a research_new MCP tool call
// (F-0548). Lines are pre-filtered by substring, so only the user lines and the
// tool calls are parsed; a transcript that cannot be read is an error and the
// caller stays silent (a hook never blocks, N-0021).
func TurnWebResearch(transcriptPath string) (webCalls int, registered bool, err error) {
	var start time.Time // the turn's first instant; zero while no user line was seen
	seen := map[string]bool{}
	count := func(line []byte, notBefore time.Time) {
		var l turnLine
		if json.Unmarshal(line, &l) != nil || l.Type != "assistant" {
			return
		}
		if !notBefore.IsZero() {
			if ts, err := time.Parse(time.RFC3339Nano, l.Timestamp); err != nil || ts.Before(notBefore) {
				return
			}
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
			switch {
			case b.Name == "WebSearch" || b.Name == "WebFetch":
				webCalls++
			case strings.HasSuffix(b.Name, "research_new"):
				registered = true
			case b.Name == "Bash":
				var in struct {
					Command string `json:"command"`
				}
				if json.Unmarshal(b.Input, &in) == nil && strings.Contains(in.Command, "cerne research new") {
					registered = true
				}
			}
		}
	}
	err = eachLine(transcriptPath, func(line []byte) {
		if bytes.Contains(line, userMark) {
			var l turnLine
			if json.Unmarshal(line, &l) == nil && l.Type == "user" && realUserMessage(l.Message.Content) {
				webCalls, registered, seen = 0, false, map[string]bool{}
				start, _ = time.Parse(time.RFC3339Nano, l.Timestamp)
				return
			}
		}
		if bytes.Contains(line, toolUseMark) {
			count(line, time.Time{})
		}
	})
	if err != nil {
		return 0, false, err
	}
	dir := filepath.Dir(transcriptPath)
	sess := strings.TrimSuffix(filepath.Base(transcriptPath), ".jsonl")
	subs, _ := subagentFiles(dir, "", sess) // a subagent file that cannot be read adds nothing
	for _, f := range subs {
		_ = eachLine(f.abs, func(line []byte) {
			if bytes.Contains(line, toolUseMark) {
				count(line, start)
			}
		})
	}
	return webCalls, registered, nil
}

// realUserMessage reports whether a user line's content is something the
// person typed (a string, or a block that is not a tool_result), not the
// result of a tool call, which Claude Code also writes as a user line.
func realUserMessage(content json.RawMessage) bool {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return true
	}
	var blocks []turnBlock
	if json.Unmarshal(content, &blocks) != nil {
		return false
	}
	for _, b := range blocks {
		if b.Type != "tool_result" {
			return true
		}
	}
	return false
}
