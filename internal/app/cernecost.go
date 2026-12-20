package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/cost"
)

// CerneUseOf sums the cerne commands and the hook text of id's sessions from
// the call and hook logs of this machine (F-0689): a line counts on the card
// its session was bound to at the line's instant, the same rule the tokens
// follow. Only the command name, the error class, the hook name and counts
// are kept (N-0191). nil when no line of the card's sessions was found: not
// measured, never zero.
func CerneUseOf(cacheDir, repoDir, id string) (*cost.CerneUse, error) {
	b, err := cost.NewBinder(cacheDir, repoDir)
	if err != nil {
		return nil, err
	}
	out := &cost.CerneUse{FailedByClass: map[string]int{}, FailedByCommand: map[string]int{}, HookBytes: map[string]int{}, Source: cost.CerneUseLocal}
	seen := map[string]bool{} // sessions with a line in either log, wherever it counts
	counted := false
	for _, l := range logLines(filepath.Join(cacheDir, callLogFile)) {
		var c CallRecord
		if json.Unmarshal(l, &c) != nil || c.TS.IsZero() || c.Session == "" {
			continue
		}
		seen[c.Session] = true
		if b.EntityAt(c.Session, c.TS) != id {
			continue
		}
		counted = true
		out.Calls++
		if c.failed() {
			out.Failed++
			out.FailedByClass[c.Class]++
			out.FailedByCommand[c.Command]++
		}
	}
	for _, l := range logLines(filepath.Join(cacheDir, hookLogFile)) {
		var h HookRecord
		if json.Unmarshal(l, &h) != nil || h.TS.IsZero() || h.Session == "" {
			continue
		}
		seen[h.Session] = true
		if b.EntityAt(h.Session, h.TS) != id {
			continue
		}
		counted = true
		out.HookBytes[h.Hook] += h.Bytes
	}
	if !counted {
		return nil, nil
	}
	for _, s := range b.Sessions(id) {
		if !seen[s] {
			out.SessionsWithoutLog++
		}
	}
	for _, m := range []*map[string]int{&out.FailedByClass, &out.FailedByCommand, &out.HookBytes} {
		if len(*m) == 0 {
			*m = nil
		}
	}
	return out, nil
}

// logLines are the lines of an ndjson log; a missing log reads as empty.
func logLines(path string) [][]byte {
	raw, _ := os.ReadFile(path)
	return bytes.Split(raw, []byte("\n"))
}
