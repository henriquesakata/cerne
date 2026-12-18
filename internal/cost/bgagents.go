package cost

import (
	"bytes"
	"encoding/json"
	"regexp"
)

var (
	agentMark  = []byte(`"Agent"`)
	notifyMark = []byte(`<tool-use-id>`)
	notifyIDRe = regexp.MustCompile(`<tool-use-id>([^<\\]+)</tool-use-id>`)
)

// BackgroundAgentsPending reports whether the session's own transcript holds
// an Agent call run in the background that has no task-notification yet
// (F-0651). It reads the whole file: the subagent may predate the turn.
// Sidechain lines (a subagent's own calls) do not count. Notifications match
// by tool_use id, whatever their status. A transcript that cannot be read is
// an error and the caller stays as it was (N-0021).
// ponytail: a SendMessage that resumes a finished agent notifies again, unseen.
func BackgroundAgentsPending(transcriptPath string) (bool, error) {
	launched := map[string]bool{}
	done := map[string]bool{}
	err := eachLine(transcriptPath, func(line []byte) {
		switch {
		case bytes.Contains(line, notifyMark) && bytes.Contains(line, userMark):
			for _, m := range notifyIDRe.FindAllSubmatch(line, -1) {
				done[string(m[1])] = true
			}
		case bytes.Contains(line, agentMark) && bytes.Contains(line, toolUseMark):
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
