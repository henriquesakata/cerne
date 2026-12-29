package cost

import (
	"bytes"
	"encoding/json"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// LastProjectEdit is when an editing tool last changed a file of the project at
// projDir, documents under a .docs/ aside, in the whole session of the
// transcript, subagents included; zero when none did (F-0771). A failed edit
// does not count, and a shell command's edit is not seen. Only the time leaves
// it: no path or content of the transcript (N-0191).
func LastProjectEdit(transcriptPath, projDir string) (time.Time, error) {
	edits := &projectEdits{root: realPath(projDir)}
	var err error
	switch {
	case strings.HasSuffix(transcriptPath, "events.jsonl"):
		err = edits.copilot(transcriptPath)
	case isCodexRollout(transcriptPath):
		err = edits.codex(transcriptPath)
	default:
		err = edits.claude(transcriptPath)
	}
	return edits.last, err
}

// projectEdits keeps the latest edit of a file of the project at root.
type projectEdits struct {
	root string
	last time.Time
}

// see takes an edit made at at of paths, relative ones being of the project.
func (e *projectEdits) see(at time.Time, paths []string) {
	if at.After(e.last) && slices.ContainsFunc(paths, e.inProject) {
		e.last = at
	}
}

func (e *projectEdits) inProject(path string) bool {
	if !filepath.IsAbs(path) {
		path = filepath.Join(e.root, path)
	}
	rel, err := filepath.Rel(e.root, realPath(path))
	rel = filepath.ToSlash(rel)
	// A .docs/ at any depth: a worktree inside the project has its own.
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../") && !slices.Contains(strings.Split(rel, "/"), ".docs")
}

// realPath resolves the symlinks of the part of path that exists (macOS /var),
// so an edited file since removed still compares.
func realPath(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	if dir := filepath.Dir(path); dir != path {
		return filepath.Join(realPath(dir), filepath.Base(path))
	}
	return path
}

// pendingEdit is an edit call whose result may still say it failed.
type pendingEdit struct {
	at    time.Time
	paths []string
}

func (e *projectEdits) settle(calls map[string]pendingEdit, failed map[string]bool) {
	maps.DeleteFunc(calls, func(id string, _ pendingEdit) bool { return failed[id] })
	for _, c := range calls {
		e.see(c.at, c.paths)
	}
}

var (
	filePathMark     = []byte(`"file_path"`)
	notebookPathMark = []byte(`"notebook_path"`)
)

func (e *projectEdits) claude(path string) error {
	calls, failed := map[string]pendingEdit{}, map[string]bool{}
	read := func(line []byte) {
		isError := bytes.Contains(line, errorMark)
		if !isError && !bytes.Contains(line, filePathMark) && !bytes.Contains(line, notebookPathMark) {
			return
		}
		var l turnLine
		var blocks []turnBlock
		if json.Unmarshal(line, &l) != nil || json.Unmarshal(l.Message.Content, &blocks) != nil {
			return
		}
		for _, b := range blocks {
			switch {
			case b.Type == "tool_result" && b.IsError:
				failed[b.ToolUseID] = true
			case b.Type == "tool_use" && editTools[b.Name]:
				var in struct {
					File     string `json:"file_path"`
					Notebook string `json:"notebook_path"`
				}
				at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
				if err == nil && json.Unmarshal(b.Input, &in) == nil && in.File+in.Notebook != "" {
					calls[b.ID] = pendingEdit{at, []string{in.File + in.Notebook}}
				}
			}
		}
	}
	if err := eachLine(path, read); err != nil {
		return err
	}
	subs, _ := subagentFiles(filepath.Dir(path), "", strings.TrimSuffix(filepath.Base(path), ".jsonl"))
	for _, f := range subs {
		_ = eachLine(f.abs, read) // a subagent file that cannot be read adds nothing
	}
	e.settle(calls, failed)
	return nil
}

// codex reads the rollout and those of the threads it reached, each thread for
// its own items only: a child's rollout may start with a copy of its parent's.
func (e *projectEdits) codex(path string) error {
	children, err := e.rollout(path, "")
	if err != nil {
		return err
	}
	// <home>/sessions/YYYY/MM/DD/rollout-*.jsonl
	sessions := filepath.Join(filepath.Dir(path), "..", "..", "..")
	if filepath.Base(sessions) != "sessions" {
		return nil
	}
	seen := map[string]bool{"": true}
	for i := 0; i < len(children); i++ { // grows with the grandchildren
		id := children[i]
		if seen[id] {
			continue
		}
		seen[id] = true
		if p := findCodexRollout(sessions, "-"+id+".jsonl"); p != "" {
			more, _ := e.rollout(p, id)
			children = append(children, more...)
		}
	}
	return nil
}

// rollout sees the completed file changes of one rollout, of thread only when
// given, and returns the threads it spawned or wrote to.
func (e *projectEdits) rollout(path, thread string) (children []string, err error) {
	err = eachLine(path, func(line []byte) {
		if !bytes.Contains(line, codexItemMark) {
			return
		}
		var l struct {
			Timestamp time.Time `json:"timestamp"`
			Payload   struct {
				ThreadID string `json:"thread_id"`
				Item     struct {
					codexItem
					Changes map[string]json.RawMessage `json:"changes"` // keyed by file path
				} `json:"item"`
			} `json:"payload"`
		}
		if json.Unmarshal(line, &l) != nil || thread != "" && l.Payload.ThreadID != thread {
			return
		}
		it := l.Payload.Item
		children = append(append(children, it.ReceiverThreadIDs...), it.AgentThreadID)
		if it.Type == "FileChange" && it.Status == "completed" {
			e.see(l.Timestamp, slices.Collect(maps.Keys(it.Changes)))
		}
	})
	return children, err
}

// patchFileRe matches the lines of an apply_patch body that name a file.
var patchFileRe = regexp.MustCompile(`(?m)^\*\*\* (?:Add File|Update File|Delete File|Move to): (.+?)\r?$`)

// copilotPaths are the files a Copilot edit call names: create and edit take
// {path}, apply_patch the patch text itself.
func copilotPaths(arguments json.RawMessage) []string {
	var patch string
	if json.Unmarshal(arguments, &patch) == nil {
		var paths []string
		for _, m := range patchFileRe.FindAllStringSubmatch(patch, -1) {
			paths = append(paths, m[1])
		}
		return paths
	}
	var args struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(arguments, &args) != nil || args.Path == "" {
		return nil
	}
	return []string{args.Path}
}

// copilotEditMarks prefilter the lines the edit reader decodes.
var copilotEditMarks = [][]byte{
	[]byte(`"session.start"`), []byte(`"user.message"`), []byte(`"hook.end"`),
	[]byte(`"assistant.message"`), []byte(`"tool.execution_complete"`),
}

// copilot reads a session's events.jsonl, its subagents' calls in it.
func (e *projectEdits) copilot(path string) error {
	calls, failed := map[string]pendingEdit{}, map[string]bool{}
	known := false
	err := eachLine(path, func(line []byte) {
		if !slices.ContainsFunc(copilotEditMarks, func(m []byte) bool { return bytes.Contains(line, m) }) {
			return
		}
		var l struct {
			Type      string    `json:"type"`
			Timestamp time.Time `json:"timestamp"`
			Data      struct {
				ToolCallID   string `json:"toolCallId"`
				Success      *bool  `json:"success"`
				ToolRequests []struct {
					ID        string          `json:"toolCallId"`
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				} `json:"toolRequests"`
			} `json:"data"`
		}
		if json.Unmarshal(line, &l) != nil {
			return
		}
		switch l.Type {
		case "session.start", "user.message", "hook.end":
			known = true
		case "tool.execution_complete":
			known = true
			if l.Data.Success != nil && !*l.Data.Success {
				failed[l.Data.ToolCallID] = true
			}
		case "assistant.message":
			known = true
			for _, r := range l.Data.ToolRequests {
				if copilotEditTools[r.Name] {
					calls[r.ID] = pendingEdit{l.Timestamp, copilotPaths(r.Arguments)}
				}
			}
		}
	})
	if err != nil {
		return err
	}
	if !known {
		return ErrCopilotNoEvents
	}
	e.settle(calls, failed)
	return nil
}
