package cost

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"
)

// WebCallsSince counts the web calls (WebSearch and WebFetch in Claude Code,
// web_search and web_fetch in Copilot) a session's transcript made at or after
// since, each tool id once, the subagents' of a Claude Code session included.
// A zero since counts the whole session; a call whose timestamp cannot be read
// counts too, so a doubt never hides a call (F-0655). A transcript that cannot
// be read is an error: the caller stays on the side of reminding (N-0021).
func WebCallsSince(transcriptPath string, since time.Time) (int, error) {
	if transcriptPath == "" {
		return 0, errors.New("no transcript path")
	}
	if strings.HasSuffix(transcriptPath, "events.jsonl") {
		return copilotWebCallsSince(transcriptPath, since)
	}
	n := 0
	seen := map[string]bool{}
	count := func(line []byte) {
		if !bytes.Contains(line, toolUseMark) {
			return
		}
		var l turnLine
		if json.Unmarshal(line, &l) != nil || l.Type != "assistant" || !notBefore(l.Timestamp, since) {
			return
		}
		var blocks []turnBlock
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			return
		}
		for _, b := range blocks {
			if b.Type == "tool_use" && (b.Name == "WebSearch" || b.Name == "WebFetch") && !(b.ID != "" && seen[b.ID]) {
				seen[b.ID] = true
				n++
			}
		}
	}
	if err := eachLine(transcriptPath, count); err != nil {
		return 0, err
	}
	subs, _ := subagentFiles(filepath.Dir(transcriptPath), "", strings.TrimSuffix(filepath.Base(transcriptPath), ".jsonl"))
	for _, f := range subs {
		_ = eachLine(f.abs, count) // a subagent file that cannot be read adds nothing
	}
	return n, nil
}

func copilotWebCallsSince(path string, since time.Time) (int, error) {
	n, known := 0, false
	seen := map[string]bool{}
	err := eachLine(path, func(line []byte) {
		if !bytes.Contains(line, []byte(`"user.message"`)) && !bytes.Contains(line, []byte(`"assistant.message"`)) &&
			!bytes.Contains(line, []byte(`"tool.execution_complete"`)) && !bytes.Contains(line, []byte(`"hook.end"`)) {
			return
		}
		var e copilotEvent
		if json.Unmarshal(line, &e) != nil {
			return
		}
		switch e.Type {
		case "user.message", "hook.end", "tool.execution_complete":
			known = true
		case "assistant.message":
			known = true
			if !notBefore(e.Timestamp, since) {
				return
			}
			for _, r := range e.Data.ToolRequests {
				if (r.Name == "web_search" || r.Name == "web_fetch") && !(r.ID != "" && seen[r.ID]) {
					seen[r.ID] = true
					n++
				}
			}
		}
	})
	if err != nil {
		return 0, err
	}
	if !known {
		return 0, ErrCopilotNoEvents
	}
	return n, nil
}

// notBefore reports whether the RFC 3339 instant ts is not before since; a zero
// since or an unreadable ts is.
func notBefore(ts string, since time.Time) bool {
	if since.IsZero() {
		return true
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	return err != nil || !t.Before(since)
}
