package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/henriquesakata/cerne/internal/telemetry"
)

// callLogFile is an append-only ndjson at the cache root, like
// querylog.ndjson (F-0591): it stays on this machine, never in the backend.
const callLogFile = "calllog.ndjson"

// The classes of a failed call (F-0591): each is decided by errors.Is or by
// cobra's own error, never by the message text.
const (
	CallUnknownCommand = "unknown-command"
	CallUnknownFlag    = "unknown-flag"
	CallBadArgs        = "bad-args"
	CallHumanGate      = "human-gate"
	CallGateDocument   = "gate-document"
	CallFindings       = "findings"
	CallDuplicate      = "duplicate"
	CallConflict       = "conflict"
	CallNotFound       = "not-found"
	CallStaleApproval  = "stale-approval"
	CallOther          = "other"
)

// ErrFindings is the exit of a command that ran and found problems; the exit
// code stays, the call log does not count it as an agent error (F-0665).
var ErrFindings = errors.New("the command found problems")

// CallRecord is one cerne command as the call log keeps it: the path cerne
// recognized (feature new), never an argument or flag value. Word and
// Suggestion are set only for an unknown command or flag.
type CallRecord struct {
	TS         time.Time `json:"ts"`
	Command    string    `json:"cmd"`
	Channel    string    `json:"channel"`
	Actor      string    `json:"actor"`
	OK         bool      `json:"ok"`
	Class      string    `json:"class,omitempty"`
	Flags      []string  `json:"flags,omitempty"`
	Word       string    `json:"word,omitempty"`
	Suggestion string    `json:"suggestion,omitempty"`
	// Session is the Claude Code session the call ran in (F-0664); absent when none.
	Session string `json:"session,omitempty"`
	// Millis and Bytes are how long the command took and what it wrote to its
	// output and error streams (F-0781). A measured call has at least 1 ms, so
	// Millis zero is a line written before the measure.
	Millis int64 `json:"ms,omitempty"`
	Bytes  int64 `json:"bytes,omitempty"`
	// Background is a call of a process nobody waited on as their own work
	// (project.BackgroundEnv): it is in no card's time or size.
	Background bool `json:"bg,omitempty"`
	// Version is the cerne that ran the call; Measures where its time went
	// (F-0805), absent when nothing was measured.
	Version  string              `json:"version,omitempty"`
	Measures *telemetry.Measures `json:"measures,omitempty"`
}

// failed is a call that went wrong: a findings exit ran and answered, so it is
// not one (F-0665).
func (c CallRecord) failed() bool { return !c.OK && c.Class != CallFindings }

// RecordCall appends one line for a command that ended. It swallows every
// error: the log never changes the command's output nor its exit code.
// ponytail: the file grows without bound, like querylog.ndjson; rotate if it ever matters.
func RecordCall(cacheDir string, rec CallRecord) {
	rec.TS = rec.TS.UTC()
	if ranUntilStopped(rec) { // its waits are other people's requests (F-0805)
		rec.Measures = nil
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(cacheDir, callLogFile), append(line, '\n'))
}

// CallError is one failed agent call in the usage report: what the agent ran,
// why it failed, how many times in the period and when it last did.
type CallError struct {
	Command    string    `json:"cmd"`
	Class      string    `json:"class"`
	Word       string    `json:"word,omitempty"`
	Suggestion string    `json:"suggestion,omitempty"`
	Count      int       `json:"count"`
	Last       time.Time `json:"last"`
}

// DayCalls is one calendar day of the period: the agent calls and the failed
// ones (F-0702). Measured is false for a day before the log's first line.
type DayCalls struct {
	Day      string `json:"day"`
	Calls    int    `json:"calls"`
	Errors   int    `json:"errors"`
	Measured bool   `json:"measured"`
}

// CommandErrors is the failed agent calls of one command and when it last
// failed (F-0702).
type CommandErrors struct {
	Command string    `json:"cmd"`
	Count   int       `json:"count"`
	Last    time.Time `json:"last"`
}

// CallStats is the call log over a period (F-0591).
type CallStats struct {
	// Daily is the agent calls per day, oldest first (F-0702): Usage returns
	// every day of the period.
	Daily     []DayCalls            `json:"daily"`
	Total     int                   `json:"total"`
	ByCommand map[string]ActorCount `json:"by_command"`
	ByActor   ActorCount            `json:"by_actor"`
	// AgentErrors over ByActor.Agent is AgentErrorRate (0 with no agent call).
	AgentErrors    int     `json:"agent_errors"`
	AgentErrorRate float64 `json:"agent_error_rate"`
	// AgentFindings is the agent calls that found problems (F-0665): out of
	// AgentErrors, the rate and the lists.
	AgentFindings int `json:"agent_findings"`
	// ErrorsByCommand is every agent error summed per command, most first,
	// uncut: it adds up to AgentErrors (F-0702).
	ErrorsByCommand []CommandErrors `json:"errors_by_command"`
	// TopAgentErrors is the most repeated agent errors, a human gate apart.
	TopAgentErrors []CallError `json:"top_agent_errors"`
	HumanGateHits  int         `json:"human_gate_hits"`
	HumanGate      []CallError `json:"human_gate"`
	// LogSince is the first line of the log on this machine; nil without one.
	LogSince *time.Time `json:"log_since"`
	// Sessions is what the order of the agent calls shows (F-0664).
	Sessions CallSessions `json:"sessions"`
	// GuideUnhelpful is the guide questions followed by a failed call of
	// their session (F-0666).
	GuideUnhelpful []GuideMiss `json:"guide_unhelpful"`
}

// topCallErrors is how many agent errors the report keeps.
const topCallErrors = 10

// readCallLog is the lines of the call log. A torn line is skipped and a
// missing or unreadable log reads as empty.
func readCallLog(cacheDir string) []CallRecord {
	raw, _ := os.ReadFile(filepath.Join(cacheDir, callLogFile))
	lines := bytes.Split(raw, []byte("\n"))
	out := make([]CallRecord, 0, len(lines))
	for _, l := range lines {
		var c CallRecord
		if json.Unmarshal(l, &c) == nil && !c.TS.IsZero() {
			out = append(out, c)
		}
	}
	return out
}

// CallUsage aggregates the calls from since on.
func CallUsage(cacheDir string, since time.Time) CallStats {
	return callUsage(cacheDir, readCallLog(cacheDir), since)
}

// callUsage is CallUsage over the call log already read.
func callUsage(cacheDir string, log []CallRecord, since time.Time) CallStats {
	st := CallStats{ByCommand: map[string]ActorCount{}}
	errs, gate := map[CallError]*CallError{}, map[CallError]*CallError{}
	var all []CallRecord // agent lines before the cut too: a session may begin before the period
	byDay := map[string]DayCalls{}
	byCmd := map[string]CommandErrors{}
	for _, c := range log {
		if st.LogSince == nil {
			ts := c.TS
			st.LogSince = &ts
		}
		if c.Actor == "agent" {
			all = append(all, c)
		}
		if c.TS.Before(since) {
			continue
		}
		st.Total++
		n := st.ByCommand[c.Command]
		agent := c.Actor == "agent"
		if agent {
			n.Agent++
			st.ByActor.Agent++
		} else {
			n.Human++
			st.ByActor.Human++
		}
		st.ByCommand[c.Command] = n
		if !agent {
			continue
		}
		day := c.TS.In(since.Location()).Format(time.DateOnly)
		d := byDay[day]
		d.Day, d.Measured = day, true
		d.Calls++
		if c.failed() {
			d.Errors++
		}
		byDay[day] = d
		if c.OK {
			continue
		}
		if c.Class == CallFindings {
			st.AgentFindings++
			continue
		}
		st.AgentErrors++
		ce := byCmd[c.Command]
		ce.Command, ce.Count = c.Command, ce.Count+1
		if c.TS.After(ce.Last) {
			ce.Last = c.TS
		}
		byCmd[c.Command] = ce
		m := errs
		if c.Class == CallHumanGate {
			st.HumanGateHits++
			m = gate
		}
		key := CallError{Command: c.Command, Class: c.Class, Word: c.Word, Suggestion: c.Suggestion}
		e := m[key]
		if e == nil {
			e = &key
			m[key] = e
		}
		e.Count++
		if c.TS.After(e.Last) {
			e.Last = c.TS
		}
	}
	if st.ByActor.Agent > 0 {
		st.AgentErrorRate = float64(st.AgentErrors) / float64(st.ByActor.Agent)
	}
	for _, d := range byDay {
		st.Daily = append(st.Daily, d)
	}
	st.ErrorsByCommand = rankCommandErrors(byCmd)
	st.TopAgentErrors, st.HumanGate = rankCallErrors(errs), rankCallErrors(gate)
	st.Sessions = callSessions(all, since)
	st.GuideUnhelpful = guideUnhelpful(readQueries(cacheDir), all, since)
	return st
}

// periodDays is the days calendar days from since on, oldest first, with what
// counted has for each (F-0702). A day is measured from the log's first line.
// Days advance by date, never by 24 h: a clock change makes a day of 23 or 25.
func periodDays(counted []DayCalls, logSince *time.Time, since time.Time, days int) []DayCalls {
	byDay := map[string]DayCalls{}
	for _, d := range counted {
		byDay[d.Day] = d
	}
	y, m, first := since.Date()
	out := make([]DayCalls, days)
	for i := range out {
		day := time.Date(y, m, first+i, 12, 0, 0, 0, since.Location()).Format(time.DateOnly)
		d, ok := byDay[day]
		if !ok {
			d = DayCalls{Day: day, Measured: logSince != nil && day >= logSince.In(since.Location()).Format(time.DateOnly)}
		}
		out[i] = d
	}
	return out
}

// rankCommandErrors orders like rankCallErrors, with no cut; never nil.
func rankCommandErrors(m map[string]CommandErrors) []CommandErrors {
	out := make([]CommandErrors, 0, len(m))
	for _, e := range m {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if !a.Last.Equal(b.Last) {
			return a.Last.After(b.Last)
		}
		return a.Command < b.Command
	})
	return out
}

// rankCallErrors is the most repeated first, then the most recent, then by
// command and word; at most topCallErrors, never nil.
func rankCallErrors(m map[CallError]*CallError) []CallError {
	out := make([]CallError, 0, len(m))
	for _, e := range m {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if !a.Last.Equal(b.Last) {
			return a.Last.After(b.Last)
		}
		return a.Command+" "+a.Word < b.Command+" "+b.Word
	})
	if len(out) > topCallErrors {
		out = out[:topCallErrors]
	}
	return out
}
