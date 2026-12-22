package cost

import (
	"os"
	"path/filepath"
	"strings"
)

// CodexSession is the session the Codex thread id belongs to (B-0150): the
// session_id of its rollout's session_meta, which a subagent's carries from the
// root of its tree. A main thread's is its own. With no rollout under roots (an
// ephemeral session, an unreadable home) or no usable session_id, the id stands
// for itself. id is only compared with names the listing returned, never turned
// into a path.
func CodexSession(roots []string, id string) string {
	for _, root := range roots {
		p := findCodexRollout(filepath.Join(root, "sessions"), "-"+id+".jsonl")
		if p == "" {
			continue
		}
		var h struct {
			Payload struct {
				SessionID string `json:"session_id"`
			} `json:"payload"`
		}
		if firstLine(p, &h) {
			if s := h.Payload.SessionID; s != "" && !strings.ContainsAny(s, `/\.`) {
				return s
			}
		}
		break
	}
	return id
}

// findCodexRollout finds the rollout under dir whose name ends in suffix, newest
// folder first: the running thread's is in today's, so the lookup does not grow
// with the history. Only names are listed; no file is opened.
func findCodexRollout(dir, suffix string) string {
	entries, _ := os.ReadDir(dir) // sorted by name: years, months, days, timestamps
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		p := filepath.Join(dir, e.Name())
		if e.IsDir() {
			if found := findCodexRollout(p, suffix); found != "" {
				return found
			}
		} else if n := e.Name(); e.Type().IsRegular() && strings.HasPrefix(n, "rollout-") && strings.HasSuffix(n, suffix) {
			return p
		}
	}
	return ""
}
