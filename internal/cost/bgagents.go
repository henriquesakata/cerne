package cost

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

var (
	agentMark   = []byte(`"Agent"`)
	notifyMark  = []byte(`<task-notification>`)
	assistMark  = []byte(`"type":"assistant"`)
	asyncMark   = []byte(`Async agent launched successfully.`)
	notifyIDRe  = regexp.MustCompile(`<tool-use-id>([^<\\]+)</tool-use-id>`)
	asyncPrefix = "Async agent launched successfully."
)

// BackgroundAgentsPending reports whether the session's own transcript holds
// an Agent call run in the background that has no task-notification yet
// (F-0651). A call is background when its input says run_in_background (bool
// or string) or its tool_result starts "Async agent launched successfully.".
// It reads the whole file: the subagent may predate the turn. Sidechain lines
// (a subagent's own calls) do not count. A notification counts from any line
// but an assistant one: a user line, or the queued_command attachment and
// queue-operation lines written while the main thread was busy. It matches by
// tool_use id, whatever its status. A transcript that cannot be read is an
// error and the caller stays as it was (N-0021).
// ponytail: a SendMessage that resumes a finished agent notifies again, unseen;
// a "waiting on its own background work" notice also ends it; an agent that
// never notifies (killed, crashed) stays pending. Upgrade: read <status>.
func BackgroundAgentsPending(transcriptPath string) (bool, error) {
	launched := map[string]bool{}
	done := map[string]bool{}
	err := eachLine(transcriptPath, func(line []byte) {
		if bytes.Contains(line, notifyMark) && !bytes.Contains(line, assistMark) {
			for _, m := range notifyIDRe.FindAllSubmatch(line, -1) {
				done[string(m[1])] = true
			}
		}
		if bytes.Contains(line, agentMark) && bytes.Contains(line, toolUseMark) {
			var l turnLine
			var blocks []turnBlock
			if json.Unmarshal(line, &l) != nil || l.Type != "assistant" || l.IsSidechain || json.Unmarshal(l.Message.Content, &blocks) != nil {
				return
			}
			for _, b := range blocks {
				if b.Type != "tool_use" || b.Name != "Agent" {
					continue
				}
				var in struct {
					Background json.RawMessage `json:"run_in_background"`
				}
				if json.Unmarshal(b.Input, &in) == nil && (string(in.Background) == "true" || string(in.Background) == `"true"`) {
					launched[b.ID] = true
				}
			}
		}
		if bytes.Contains(line, asyncMark) && bytes.Contains(line, userMark) {
			var l turnLine
			var blocks []struct {
				Type      string          `json:"type"`
				ToolUseID string          `json:"tool_use_id"`
				Content   json.RawMessage `json:"content"`
			}
			if json.Unmarshal(line, &l) != nil || l.IsSidechain || json.Unmarshal(l.Message.Content, &blocks) != nil {
				return
			}
			for _, b := range blocks {
				if b.Type == "tool_result" && strings.HasPrefix(resultText(b.Content), asyncPrefix) {
					launched[b.ToolUseID] = true
				}
			}
		}
	})
	if err != nil {
		return false, err
	}
	for id := range launched {
		if !done[id] {
			return true, nil
		}
	}
	return false, nil
}

// resultText is a tool_result's content as text: a string, or the first text block.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil && len(blocks) > 0 {
		return blocks[0].Text
	}
	return ""
}
