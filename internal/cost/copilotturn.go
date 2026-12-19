package cost

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// ErrCopilotNoEvents is a events.jsonl none of whose lines has a type the turn
// reader knows: another format, or nothing readable (F-0648). The caller of a
// reminder stays silent on it (N-0021).
var ErrCopilotNoEvents = errors.New("no Copilot event of a known type")

type copilotEvent struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	AgentID   string `json:"agentId"`
	Data      struct {
		Content      string `json:"content"`
		Source       string `json:"source"`
		HookType     string `json:"hookType"`
		ToolCallID   string `json:"toolCallId"`
		Success      *bool  `json:"success"`
		ToolRequests []struct {
			ID        string `json:"toolCallId"`
			Name      string `json:"name"`
			Arguments struct {
				Command string `json:"command"`
			} `json:"arguments"`
		} `json:"toolRequests"`
		Output struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		} `json:"output"`
	} `json:"data"`
}

// copilotEditTools are the Copilot tools that edit a file.
var copilotEditTools = map[string]bool{"create": true, "edit": true, "apply_patch": true}

// scanCopilotTurn is scanTurn for a Copilot session's events.jsonl (F-0648):
// the turn starts at the last user.message nobody but the person wrote, so not
// a memory injection, a subagent's prompt (agentId) nor the reason an agentStop
// blocked with, which comes back as a user.message with no mark. Subagent calls
// inside the turn count; a research record whose tool.execution_complete
// failed does not. Lines are filtered by substring, then read by named fields.
func scanCopilotTurn(path string) (webCalls, toolCalls, edits int, registered bool, err error) {
	var reason string // the reason of the last agentStop that blocked
	var known bool
	seen, records, failed := map[string]bool{}, map[string]bool{}, map[string]bool{}
	err = eachLine(path, func(line []byte) {
		if !bytes.Contains(line, []byte(`"user.message"`)) && !bytes.Contains(line, []byte(`"assistant.message"`)) &&
			!bytes.Contains(line, []byte(`"tool.execution_complete"`)) && !bytes.Contains(line, []byte(`"hook.end"`)) {
			return
		}
		var e copilotEvent
		if json.Unmarshal(line, &e) != nil {
			return
		}
		switch e.Type {
		case "user.message":
			known = true
			if e.AgentID == "" && e.Data.Content != "" && e.Data.Source != "memory" && e.Data.Content != reason {
				webCalls, toolCalls, edits = 0, 0, 0
				seen, records, failed = map[string]bool{}, map[string]bool{}, map[string]bool{}
			}
		case "hook.end":
			known = true
			if e.Data.HookType == "agentStop" && e.Data.Output.Decision == "block" {
				reason = e.Data.Output.Reason
			}
		case "tool.execution_complete":
			known = true
			if e.Data.Success != nil && !*e.Data.Success {
				failed[e.Data.ToolCallID] = true
			}
		case "assistant.message":
			known = true
			for _, r := range e.Data.ToolRequests {
				if r.ID != "" && seen[r.ID] {
					continue
				}
				seen[r.ID] = true
				toolCalls++
				switch {
				case copilotEditTools[r.Name]:
					edits++
				case r.Name == "web_search" || r.Name == "web_fetch":
					webCalls++
				case strings.HasSuffix(r.Name, "research_new"),
					r.Name == "bash" && researchNewRe.MatchString(r.Arguments.Command):
					records[r.ID] = true
				}
			}
		}
	})
	if err != nil {
		return 0, 0, 0, false, err
	}
	if !known {
		return 0, 0, 0, false, ErrCopilotNoEvents
	}
	for id := range records {
		if !failed[id] {
			registered = true
		}
	}
	return webCalls, toolCalls, edits, registered, nil
}
