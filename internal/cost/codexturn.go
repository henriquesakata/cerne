package cost

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
)

// errCodexNoTurn is a rollout the turn reader cannot place a turn in: no
// message of the person in a form it knows, or a last line cut short (F-0707).
// The caller of a reminder stays silent on it (N-0021).
var errCodexNoTurn = errors.New("no Codex turn of a known form")

// isCodexRollout reports whether the file is a Codex rollout, by its name: a
// Claude Code transcript is <uuid>.jsonl.
func isCodexRollout(path string) bool {
	name := filepath.Base(path)
	return strings.HasPrefix(name, "rollout-") && strings.HasSuffix(name, ".jsonl")
}

// codexTurnLine is the part of a rollout line the turn reader decodes, never
// the conversation's text.
type codexTurnLine struct {
	Type    string `json:"type"`
	Payload struct {
		Type       string    `json:"type"`
		TurnID     string    `json:"turn_id"`
		RootTurnID string    `json:"root_turn_id"`
		ThreadID   string    `json:"thread_id"`
		Item       codexItem `json:"item"`
	} `json:"payload"`
}

// codexItem is what an item_completed event says about one thing done.
type codexItem struct {
	Type              string   `json:"type"`
	Status            string   `json:"status"`
	Source            string   `json:"source"`
	Command           []string `json:"command"`
	Tool              string   `json:"tool"`
	Kind              string   `json:"kind"`
	AgentThreadID     string   `json:"agent_thread_id"`
	ReceiverThreadIDs []string `json:"receiver_thread_ids"`
	Action            struct {
		Type string `json:"type"`
	} `json:"action"`
}

var (
	codexItemMark    = []byte(`"item_completed"`)
	codexMessageMark = []byte(`"user_message"`)
	codexStartMark   = []byte(`"task_started"`)
)

// codexScan accumulates the current turn.
type codexScan struct {
	turnScan
	children []string // the threads this turn spawned or wrote to
}

// count counts one completed item. Items, not response_item calls: in code
// mode one `exec` call hides every command, edit and MCP call.
func (s *codexScan) count(it codexItem) {
	done := it.Status == "completed"
	switch it.Type {
	case "CommandExecution":
		// The person's own command is not the model's call; neither is the
		// follow-up of one still running (write_stdin).
		if it.Source == "user_shell" || it.Source == "unified_exec_interaction" {
			return
		}
		s.calls++
		s.registered = s.registered || done && researchNewRe.MatchString(strings.Join(it.Command, " "))
	case "FileChange":
		s.calls++
		s.edits++
	case "McpToolCall":
		s.calls++
		s.registered = s.registered || done && strings.HasSuffix(it.Tool, "research_new")
	case "WebSearch":
		s.calls++
		// The equivalents of WebSearch and WebFetch; find_in_page looks inside
		// a page already opened.
		if a := it.Action.Type; a == "search" || a == "open_page" {
			s.web++
		}
	case "CollabAgentToolCall": // classic mode
		if it.Tool == "spawn_agent" {
			s.calls++
		}
		s.children = append(s.children, it.ReceiverThreadIDs...)
	case "SubAgentActivity": // code mode
		if it.Kind == "started" {
			s.calls++
		}
		s.children = append(s.children, it.AgentThreadID)
	}
}

// scanCodexTurn is scanTurn for a Codex rollout (F-0707): the turn starts at
// the last message the person sent, so not the reason a blocked Stop returned
// (a HookPrompt item), an injected context nor a mid-turn compaction. An item
// counts when its turn is that message's or one started after it, never by its
// place in the file: a command an earlier turn left running completes later,
// with that turn's id. The calls of the subagents it reached count; their
// rollouts are found by file name only, and no other session's is opened.
func scanCodexTurn(path string) (turnScan, error) {
	var s codexScan
	turns := map[string]bool{} // the person's turn and the ones started after it
	var thread, latest string  // the own thread; the last turn started
	started, cut := false, false
	err := eachLine(path, func(line []byte) {
		cut = !bytes.HasSuffix(line, []byte("\n"))
		if !bytes.Contains(line, codexItemMark) && !bytes.Contains(line, codexMessageMark) && !bytes.Contains(line, codexStartMark) {
			return
		}
		var l codexTurnLine
		if json.Unmarshal(line, &l) != nil || l.Type != "event_msg" {
			return
		}
		p := l.Payload
		switch {
		case p.Type == "task_started":
			latest = p.TurnID
			if started {
				turns[latest] = true
			}
		case p.Type == "user_message": // carries no turn id
			s, turns, started = codexScan{}, map[string]bool{latest: true}, true
		case p.Type == "item_completed":
			thread = p.ThreadID
			if p.Item.Type == "UserMessage" {
				s, turns, started = codexScan{}, map[string]bool{p.TurnID: true}, true
			}
			if turns[p.TurnID] {
				s.count(p.Item)
			}
		}
	})
	if err != nil {
		return turnScan{}, err
	}
	if !started || cut {
		return turnScan{}, errCodexNoTurn
	}
	// <home>/sessions/YYYY/MM/DD/rollout-*.jsonl
	sessions := filepath.Join(filepath.Dir(path), "..", "..", "..")
	if filepath.Base(sessions) != "sessions" {
		return s.turnScan, nil
	}
	// The own thread is seeded: a child that writes back to its parent must not
	// have the parent read again.
	seen := map[string]bool{"": true, thread: true}
	for i := 0; i < len(s.children); i++ { // grows with the grandchildren
		id := s.children[i]
		if seen[id] {
			continue
		}
		seen[id] = true
		p := findCodexRollout(sessions, "-"+id+".jsonl")
		if p == "" {
			continue
		}
		s.countChild(p, id, turns)
	}
	return s.turnScan, nil
}

// countChild counts the items the thread id completed, in the turns of its
// rollout that hang from one of turns. Its rollout may start with a copy of the
// parent's history, so the thread is checked on every item. A rollout that
// cannot be read adds nothing.
func (s *codexScan) countChild(path, id string, turns map[string]bool) {
	current := map[string]bool{}
	_ = eachLine(path, func(line []byte) {
		if !bytes.Contains(line, codexItemMark) && !bytes.Contains(line, codexStartMark) {
			return
		}
		var l codexTurnLine
		if json.Unmarshal(line, &l) != nil || l.Type != "event_msg" {
			return
		}
		p := l.Payload
		switch {
		case p.Type == "task_started" && turns[p.RootTurnID]:
			current[p.TurnID] = true
		case p.Type == "item_completed" && p.ThreadID == id && current[p.TurnID]:
			s.count(p.Item)
		}
	})
}
