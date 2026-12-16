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
