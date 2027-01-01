package cost

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"slices"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

// Edit is a file a tool wrote, as the transcript names it, with the folder the
// session was in.
type Edit struct{ Path, Cwd string }

// Actions is what the sessions of one card ran and edited. It stays in memory:
// a command may carry a token.
type Actions struct {
	Commands []string
	Edits    []Edit
}

// CardActions reads, once, the transcripts of the sessions that worked on
// cards. A tool call counts on the card its session, or its subagent, was bound to at that line.
// A card with no tool call read has no entry: nothing is known of it.
func CardActions(cacheDir, repoDir string, roots, cards []string) (map[string]Actions, error) {
	b, err := NewBinder(cacheDir, repoDir)
	if err != nil {
		return nil, err
	}
	var sessions []string
	for _, c := range cards {
		sessions = append(sessions, b.Sessions(c)...)
	}
	slices.Sort(sessions)
	files, err := sessionFiles(roots, slices.Compact(sessions))
	if err != nil {
		return nil, err
	}
	out := map[string]Actions{}
	home, _ := os.UserHomeDir()
	for sess, fs := range files {
		for _, f := range fs {
			spawned := map[string]time.Time{}
			err := eachLine(f.abs, func(line []byte) {
				if !bytes.Contains(line, assistantMark) || !bytes.Contains(line, toolUseMark) {
					return
				}
				var l struct {
					Type      string    `json:"type"`
					Timestamp time.Time `json:"timestamp"`
					Cwd       string    `json:"cwd"`
					AgentID   string    `json:"agentId"`
					Message   struct {
						Content []dreamBlock `json:"content"`
					} `json:"message"`
				}
				if json.Unmarshal(line, &l) != nil || l.Type != "assistant" {
					return
				}
				if _, ok := spawned[l.AgentID]; !ok {
					spawned[l.AgentID] = l.Timestamp
				}
				card := b.entityOfCall(sess, l.AgentID, spawned[l.AgentID], l.Timestamp)
				if !slices.Contains(cards, card) {
					return
				}
				for _, block := range l.Message.Content {
					if block.Type == "tool_use" {
						out[card] = addCall(out[card], block, l.Cwd, home)
					}
				}
			})
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// addCall is a with the tool call block of a session in cwd: the command and
// the files it writes (F-0823), or the file an edit tool changes.
func addCall(a Actions, block dreamBlock, cwd, home string) Actions {
	var in struct {
		Command      string `json:"command"`
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	}
	_ = json.Unmarshal(block.Input, &in) // another shape: the call still counts
	switch block.Name {
	case "Bash":
		a.Commands = append(a.Commands, in.Command)
		for _, p := range domain.WrittenPaths(context.Background(), in.Command, cwd, home, statPath) {
			a.Edits = append(a.Edits, Edit{p, cwd})
		}
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		if p := in.FilePath + in.NotebookPath; p != "" {
			a.Edits = append(a.Edits, Edit{p, cwd})
		}
	}
	return a
}

// statPath answers domain.WrittenPaths about the disk as it is now.
func statPath(p string) (isDir, exists bool) {
	info, err := os.Stat(p)
	return err == nil && info.IsDir(), err == nil
}
