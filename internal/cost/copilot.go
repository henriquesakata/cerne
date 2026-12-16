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

// Copilot sessions (F-0628): the CLI keeps each session's events as lines of
// <home>/session-state/<folder>/events.jsonl. The format is not a contract
// (R-0230): a line that does not parse, or lacks the field a rule reads, is
// skipped. Nothing here opens the home's config.json (it names the logged-in
// users) or writes under it.

// copilotRecent is how far back a session's file may have been written and
// still be searched for an id the folder listing does not show.
const copilotRecent = 12 * time.Hour

// CopilotPlace is where a Copilot shell's session lives (F-0628): the
// session's folder, the subagent's agentId ("" in the main thread) and the id
// the shell itself carries in COPILOT_AGENT_SESSION_ID.
type CopilotPlace struct{ Folder, Agent, Native string }

// CopilotRoots returns the Copilot home dirs whose session-state/ hold the
// sessions: $COPILOT_HOME when set (R-0229), else ~/.copilot.
func CopilotRoots() []string {
	if dir := strings.TrimSpace(os.Getenv("COPILOT_HOME")); dir != "" {
		return []string{filepath.Clean(dir)}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return []string{filepath.Join(home, ".copilot")}
	}
	return nil
}

// copilotLine is the part of an events.jsonl line this package reads. Never
// the conversation's content.
type copilotLine struct {
	Type    string `json:"type"`
	AgentID string `json:"agentId"`
	Data    struct {
		ToolCallID string          `json:"toolCallId"`
		Arguments  json.RawMessage `json:"arguments"`
		Model      string          `json:"model"`
		Owner      string          `json:"ownerNativeSessionId"`
		NewModel   string          `json:"newModel"`
		Selected   string          `json:"selectedModel"`
		Usage      struct {
			Accounting struct {
				Source string `json:"sourceSessionId"`
			} `json:"accounting"`
		} `json:"usage"`
	} `json:"data"`
}

// command is the shell command of a call's arguments, "" unless they are an
// object that carries one.
func (l copilotLine) command() string {
	var a struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(l.Data.Arguments, &a) != nil {
		return ""
	}
	return a.Command
}

// copilotFile is one session's events.jsonl, as a listing showed it.
type copilotFile struct {
	folder, path string
	mtime        time.Time
}

// copilotFiles lists the sessions under roots that have an events.jsonl. The
// folder names come from the listing, so an id never becomes a path unless a
// directory listing showed it (as in sessionFiles).
func copilotFiles(roots []string) []copilotFile {
	var out []copilotFile
	for _, root := range roots {
		dir := filepath.Join(root, "session-state")
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(dir, e.Name(), "events.jsonl")
			if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
				out = append(out, copilotFile{e.Name(), p, info.ModTime()})
			}
		}
	}
	return out
}

// CopilotLocate finds where the Copilot shell id lives. A folder the listing
// shows is the session itself. Else the tails of the events.jsonl written in
// the last 12 h, newest first, are searched for the first line whose agentId,
// data.ownerNativeSessionId or data.usage.accounting.sourceSessionId is id:
// a subagent's, whose id has no folder, found in its parent's file.
func CopilotLocate(roots []string, id string) (CopilotPlace, bool) {
	if id == "" {
		return CopilotPlace{}, false
	}
	files := copilotFiles(roots)
	for _, f := range files {
		if f.folder == id {
			return CopilotPlace{Folder: id, Native: id}, true
		}
	}
	slices.SortStableFunc(files, func(a, b copilotFile) int { return b.mtime.Compare(a.mtime) })
	key := []byte(id)
	for _, f := range files {
		if time.Since(f.mtime) > copilotRecent {
			break
		}
		tail, err := readTail(f.path, authorTail)
		if err != nil {
			continue
		}
		for line := range bytes.SplitSeq(tail, []byte("\n")) {
			var l copilotLine
			if !bytes.Contains(line, key) || json.Unmarshal(line, &l) != nil {
				continue
			}
			if l.AgentID == id || l.Data.Owner == id || l.Data.Usage.Accounting.Source == id {
				native := l.Data.Owner
				if native == "" {
					native = id
				}
				return CopilotPlace{Folder: f.folder, Agent: l.AgentID, Native: native}, true
			}
		}
	}
	return CopilotPlace{}, false
}

// CopilotAuthorModel returns the model of the Copilot agent running cerne with
// args (this process's os.Args[1:]) right now in the session p names (F-0628):
// the one whose pending tool.execution_start (no tool.execution_complete of
// its toolCallId yet) calls cerne with the same verb words (Runs). Only the
// owner's calls count: a subagent's shell (p.Native is not the folder) owns
// the calls with its ownerNativeSessionId, the main thread those with no
// owner and no agentId, so neither lends its model to the other. Pending
// calls with different models give "" (never a guess); with none pending, the
// owner's last tool.execution_start or assistant.message, then a subagent's
// subagent.started, or the main thread's last session.model_change and
// session.start. found is false when the session has no readable
// events.jsonl or no model for its owner.
func CopilotAuthorModel(roots []string, p CopilotPlace, args []string) (model string, found bool) {
	var path string
	for _, f := range copilotFiles(roots) {
		if f.folder == p.Folder {
			path = f.path
			break
		}
	}
	if path == "" {
		return "", false
	}
	tail, err := readTail(path, authorTail)
	if err != nil {
		return "", false
	}
	sub := p.Native != p.Folder
	owns := func(l copilotLine) bool {
		if sub {
			return l.Data.Owner == p.Native || (p.Agent != "" && l.AgentID == p.Agent)
		}
		return l.Data.Owner == "" && l.AgentID == ""
	}
	var last, started, changed, selected string
	pending := map[string]string{} // toolCallId → model, while unanswered
	for line := range bytes.SplitSeq(tail, []byte("\n")) {
		var l copilotLine
		if json.Unmarshal(line, &l) != nil {
			continue
		}
		d := l.Data
		switch l.Type {
		case "tool.execution_start":
			if !owns(l) || d.Model == "" {
				continue
			}
			last = d.Model
			// A subagent's pending call is its own only by ownerNativeSessionId.
			if d.ToolCallID != "" && (!sub || d.Owner == p.Native) && Runs(l.command(), args) {
				pending[d.ToolCallID] = d.Model
			}
		case "tool.execution_complete":
			delete(pending, d.ToolCallID)
		case "assistant.message":
			if owns(l) && d.Model != "" {
				last = d.Model
			}
		case "subagent.started":
			if sub && p.Agent != "" && l.AgentID == p.Agent && d.Model != "" {
				started = d.Model
			}
		case "session.model_change":
			if !sub && l.AgentID == "" && d.NewModel != "" {
				changed = d.NewModel
			}
		case "session.start":
			if !sub && d.Selected != "" {
				selected = d.Selected
			}
		}
	}
	models := map[string]bool{}
	for _, m := range pending {
		models[m] = true
	}
	switch len(models) {
	case 1:
		for m := range models {
			return m, true
		}
	case 0:
	default:
		return "", true
	}
	for _, m := range []string{last, started, changed, selected} {
		if m != "" {
			return m, true
		}
	}
	return "", false
}
