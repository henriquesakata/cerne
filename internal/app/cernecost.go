package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
)

// CerneUseOf sums the cerne commands and the hook text of id's sessions from
// the call and hook logs of this machine (F-0689): a hook line counts on the
// card its session was bound to at the line's instant, else on the next one it
// binds (EntityAtOrNext); a command by
// Binder.EntityOfCall, which also gives it the binding it opened and the card
// it closed. Only the command name, the error class, the hook name and counts
// are kept (N-0191).
//
// nil, not measured, only when the card has no session or neither log exists.
// With a log, the card's sessions that have no line in either are counted
// apart: a measured zero with the partial notice, never "not measured".
// An unreadable log is an error.
func CerneUseOf(cacheDir, repoDir, id string) (*cost.CerneUse, error) {
	b, err := cost.NewBinder(cacheDir, repoDir)
	if err != nil {
		return nil, err
	}
	sessions := b.Sessions(id)
	if len(sessions) == 0 {
		return nil, nil
	}
	callLines, err := sessionLines(filepath.Join(cacheDir, callLogFile), sessions)
	if err != nil {
		return nil, err
	}
	hookLines, err := sessionLines(filepath.Join(cacheDir, hookLogFile), sessions)
	if err != nil {
		return nil, err
	}
	if callLines == nil && hookLines == nil {
		return nil, nil
	}
	var calls []CallRecord
	var hooks []HookRecord
	lines := map[string][]time.Time{} // every line of a card's session, to find a call's neighbours
	for _, l := range callLines {
		var c CallRecord
		if json.Unmarshal(l, &c) == nil && !c.TS.IsZero() && c.Session != "" {
			calls = append(calls, c)
			lines[c.Session] = append(lines[c.Session], c.TS)
		}
	}
	for _, l := range hookLines {
		var h HookRecord
		if json.Unmarshal(l, &h) == nil && !h.TS.IsZero() && h.Session != "" && h.Bytes > 0 { // an empty run is no delivery
			hooks = append(hooks, h)
			lines[h.Session] = append(lines[h.Session], h.TS)
		}
	}
	for _, ts := range lines {
		sort.Slice(ts, func(i, j int) bool { return ts[i].Before(ts[j]) })
	}
	out := &cost.CerneUse{FailedByClass: map[string]int{}, FailedByCommand: map[string]int{}, HookBytes: map[string]int{}, Source: cost.CerneUseLocal}
	for _, c := range calls {
		ts := lines[c.Session]
		var prev, next time.Time
		if i := sort.Search(len(ts), func(i int) bool { return !ts[i].Before(c.TS) }); i > 0 {
			prev = ts[i-1]
		}
		if i := sort.Search(len(ts), func(i int) bool { return ts[i].After(c.TS) }); i < len(ts) {
			next = ts[i]
		}
		if b.EntityOfCall(c.Session, c.TS, prev, next, c.OK) != id {
			continue
		}
		countCall(out, c)
	}
	for _, h := range hooks {
		if b.EntityAtOrNext(h.Session, h.TS) == id {
			out.HookBytes[h.Hook] += h.Bytes
		}
	}
	// A log with no delivery line (only use lines) measures nothing: nil, never zero.
	if deliveries, _ := attributeUses(sessionNoteLog(cacheDir, sessions)); !NoteDeliveriesSince(cacheDir).IsZero() {
		delivered, used := 0, 0
		for _, d := range deliveries {
			if d.Session != "" && b.EntityAtOrNext(d.Session, d.TS) == id {
				delivered++
			}
			if d.Used && b.EntityAtOrNext(d.Session, d.UseTS) == id {
				used++
			}
		}
		out.NotesDelivered = &delivered
		if !NoteUseSince(cacheDir).IsZero() {
			out.NotesUsed = &used
		}
	}
	for _, s := range sessions {
		if len(lines[s]) == 0 {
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

// countCall puts one of the card's calls in out.
func countCall(out *cost.CerneUse, c CallRecord) {
	out.Calls++
	if c.failed() {
		out.Failed++
		out.FailedByClass[c.Class]++
		out.FailedByCommand[c.Command]++
	}
	addSpent(out, c)
}

// EndlessCommands run until something stops them: their time is how long
// someone let them run, so it is in no card's time (F-0781), and they keep the
// default SIGPIPE (B-0161).
var EndlessCommands = map[string]bool{
	"cerne feature wait": true,
	"cerne mcp":          true,
	"cerne room read":    true,
	"cerne room watch":   true,
	"cerne serve":        true,
	"cerne ui":           true,
}

// ranUntilStopped tells whether c's time is how long someone let it run: an
// endless command, but room read only when a flag told it to wait for messages.
func ranUntilStopped(c CallRecord) bool {
	if c.Command == "room read" {
		return slices.Contains(c.Flags, "follow") || slices.Contains(c.Flags, "once")
	}
	return EndlessCommands["cerne "+c.Command]
}

// addSpent sums a call's time and bytes on its command and on the card. A call
// with no time was logged before the measure: it is counted as left out.
func addSpent(out *cost.CerneUse, c CallRecord) {
	if c.Background || ranUntilStopped(c) {
		return
	}
	if out.ByCommand == nil {
		out.ByCommand = map[string]cost.CerneCommand{}
	}
	cmd := out.ByCommand[c.Command]
	cmd.Calls++
	if c.Millis == 0 {
		out.Unmeasured++
	} else {
		cmd.CerneSpent = addCallSpent(cmd.CerneSpent, c)
		out.Total = addCallSpent(out.Total, c)
	}
	out.ByCommand[c.Command] = cmd
}

// addCallSpent adds c to s, which is nil before the first measured call.
func addCallSpent(s *cost.CerneSpent, c CallRecord) *cost.CerneSpent {
	if s == nil {
		s = &cost.CerneSpent{}
	}
	s.Millis += c.Millis
	s.Bytes += c.Bytes
	return s
}

// logLines are the lines of an ndjson log: nil for a log that does not exist,
// an error for one that exists and cannot be read.
func logLines(path string) ([][]byte, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return bytes.Split(raw, []byte("\n")), nil
}
