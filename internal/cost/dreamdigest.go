package cost

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ProjectSession is one Claude Code session of a project: its id and the
// transcript, with the time of the file's last write.
type ProjectSession struct {
	ID   string
	Path string
	Mod  time.Time
}

// ToolFailure is a tool call whose result was an error: the command (or the
// tool and its input) and the start of the error text.
type ToolFailure struct {
	Command string
	Error   string
}

// SessionDigest is what a session's transcript says that a pass over many
// sessions needs: what the person typed, the agent's last reply of each turn
// and what failed (F-0618).
type SessionDigest struct {
	Typed    []string
	Replies  []string
	Failures []ToolFailure
}

// ProjectSessions lists the sessions of the project whose folder name under
// each root's projects/ is slug, or slug followed by --claude-worktrees-: the
// main checkout's and its worktrees'. Only sessions written since since, the
// oldest first; a session found under two roots counts once.
func ProjectSessions(roots []string, slug string, since time.Time) []ProjectSession {
	var out []ProjectSession
	seen := map[string]bool{}
	for _, root := range roots {
		projects := filepath.Join(root, "projects")
		dirs, _ := os.ReadDir(projects) // a missing root has no sessions
		for _, d := range dirs {
			if !d.IsDir() || (d.Name() != slug && !strings.HasPrefix(d.Name(), slug+"--claude-worktrees-")) {
				continue
			}
			files, _ := os.ReadDir(filepath.Join(projects, d.Name()))
			for _, f := range files {
				id := strings.TrimSuffix(f.Name(), ".jsonl")
				info, err := f.Info()
				if f.IsDir() || id == f.Name() || err != nil || seen[id] || info.ModTime().Before(since) {
					continue
				}
				seen[id] = true
				out = append(out, ProjectSession{ID: id, Path: filepath.Join(projects, d.Name(), f.Name()), Mod: info.ModTime()})
			}
		}
	}
	slices.SortFunc(out, func(a, b ProjectSession) int {
		if c := a.Mod.Compare(b.Mod); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// dreamErrorChars is how much of a failed call's error the digest keeps.
const dreamErrorChars = 200

// dreamTypedChars caps one typed message in the digest: a pasted log is not
// what the person said.
const dreamTypedChars = 600

// dreamReplyChars caps the agent's reply kept per turn: its start, where the
// agent usually says what it found (a document that does not exist, say).
const dreamReplyChars = 400

var assistantMark = []byte(`"type":"assistant"`)

type dreamBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

// DigestSession reads one transcript, line by line: what the person typed
// (not tool output, not what the harness injected: typedByPerson), the
// agent's last text reply before the person typed again (a subagent's text
// left out) and each tool call whose result was an error.
func DigestSession(path string) (SessionDigest, error) {
	var d SessionDigest
	calls := map[string]string{} // tool_use id → the command shown
	reply := ""                  // the agent's last text in the current turn
	endTurn := func() {
		if reply != "" {
			d.Replies = append(d.Replies, truncateRunes(reply, dreamReplyChars))
			reply = ""
		}
	}
	err := eachLine(path, func(line []byte) {
		switch {
		case bytes.Contains(line, assistantMark):
			var l turnLine
			var blocks []dreamBlock
			if json.Unmarshal(line, &l) != nil || l.Type != "assistant" || json.Unmarshal(l.Message.Content, &blocks) != nil {
				return
			}
			for _, b := range blocks {
				switch {
				case b.Type == "tool_use":
					calls[b.ID] = dreamCommand(b)
				case b.Type == "text" && !l.IsSidechain && strings.TrimSpace(b.Text) != "":
					reply = strings.TrimSpace(b.Text)
				}
			}
		case bytes.Contains(line, userMark):
			var l turnLine
			if json.Unmarshal(line, &l) != nil || l.Type != "user" {
				return
			}
			if typedByPerson(l) {
				endTurn()
				if text := strings.TrimSpace(dreamText(l.Message.Content)); text != "" {
					d.Typed = append(d.Typed, truncateRunes(text, dreamTypedChars))
				}
				return
			}
			var blocks []dreamBlock
			if bytes.Contains(line, errorMark) && json.Unmarshal(l.Message.Content, &blocks) == nil {
				for _, b := range blocks {
					if b.Type == "tool_result" && b.IsError {
						d.Failures = append(d.Failures, ToolFailure{Command: calls[b.ToolUseID], Error: truncateRunes(strings.TrimSpace(dreamText(b.Content)), dreamErrorChars)})
					}
				}
			}
		}
	})
	endTurn()
	return d, err
}

// dreamText is a message's text: the string itself, or its text blocks joined.
func dreamText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []dreamBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// dreamCommand is what a tool call shows: a Bash call's command, else the
// tool's name and its input.
func dreamCommand(b dreamBlock) string {
	var in struct {
		Command string `json:"command"`
	}
	if b.Name == "Bash" && json.Unmarshal(b.Input, &in) == nil && in.Command != "" {
		return in.Command
	}
	return truncateRunes(b.Name+" "+string(b.Input), dreamErrorChars)
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
