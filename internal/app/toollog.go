package app

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
)

// toolLogFile is an append-only ndjson at the cache root, like skilllog.ndjson
// (F-0684): per machine, never in the backend, only tool names (N-0191).
const toolLogFile = "toollog.ndjson"

// maxToolName bounds a name at write: a longer one is not a tool's name.
const maxToolName = 200

// toolRecord is one line: the calls and failures of one (agent, tool) pair
// that one Stop hook saw; TS is the hook's time.
type toolRecord struct {
	TS      time.Time `json:"ts"`
	Session string    `json:"session"`
	Agent   string    `json:"agent"`
	Tool    string    `json:"tool"`
	Calls   int       `json:"calls"`
	Failed  int       `json:"failed"`
}

// RecordToolCalls appends one line per (agent, tool) pair for the calls made
// after the session's cursor (tools/<session>, the time of the last call
// recorded), then moves the cursor, so a turn the harness continues by itself
// never counts a call twice. A call without a time is dropped: it could not
// pass the cursor. Every error is swallowed (N-0021).
// ponytail: the file grows without bound, like skilllog.ndjson; rotate if it ever matters.
func RecordToolCalls(cacheDir string, now time.Time, session string, calls []cost.ToolCall) {
	if safeSessionID(session) != nil {
		return
	}
	cursorPath := filepath.Join(cacheDir, "tools", session)
	var cursor time.Time
	if raw, err := os.ReadFile(cursorPath); err == nil {
		cursor, _ = time.Parse(time.RFC3339Nano, strings.TrimSpace(string(raw)))
	}
	type key struct{ agent, tool string }
	sums := map[key]*toolRecord{}
	var keys []key
	newest := cursor
	for _, c := range calls {
		if c.At.IsZero() || !c.At.After(cursor) || c.Tool == "" || len(c.Tool) > maxToolName || c.Agent == "" || len(c.Agent) > maxToolName {
			continue
		}
		k := key{c.Agent, c.Tool}
		if sums[k] == nil {
			sums[k] = &toolRecord{TS: now.UTC(), Session: session, Agent: c.Agent, Tool: c.Tool}
			keys = append(keys, k)
		}
		sums[k].Calls++
		if c.Failed {
			sums[k].Failed++
		}
		if c.At.After(newest) {
			newest = c.At
		}
	}
	if len(keys) == 0 {
		return
	}
	slices.SortFunc(keys, func(a, b key) int {
		if a.agent != b.agent {
			return strings.Compare(a.agent, b.agent)
		}
		return strings.Compare(a.tool, b.tool)
	})
	var buf bytes.Buffer
	for _, k := range keys {
		line, err := json.Marshal(sums[k])
		if err != nil {
			return
		}
		buf.Write(append(line, '\n'))
	}
	if appendNDJSON(filepath.Join(cacheDir, toolLogFile), buf.Bytes()) != nil {
		return // the cursor stays, so the next Stop records these calls
	}
	if os.MkdirAll(filepath.Dir(cursorPath), 0o700) == nil {
		_ = os.WriteFile(cursorPath, []byte(newest.UTC().Format(time.RFC3339Nano)), 0o600)
	}
}

// readToolLog is every valid line from since on in file order, plus the time
// of the first valid line of the log; a torn line is skipped and a missing or
// unreadable log reads as empty.
func readToolLog(cacheDir string, since time.Time) (first *time.Time, out []toolRecord) {
	raw, err := os.ReadFile(filepath.Join(cacheDir, toolLogFile))
	if err != nil {
		return nil, nil
	}
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var r toolRecord
		if json.Unmarshal(l, &r) != nil || r.TS.IsZero() || r.Agent == "" || r.Tool == "" {
			continue
		}
		if first == nil {
			ts := r.TS
			first = &ts
		}
		if !r.TS.Before(since) {
			out = append(out, r)
		}
	}
	return first, out
}

// ToolCount is one tool of an agent in the usage report.
type ToolCount struct {
	Name   string `json:"name"`
	Calls  int    `json:"calls"`
	Failed int    `json:"failed"`
}

// AgentTools is one agent's row: main, or a subagent's type.
type AgentTools struct {
	Agent    string      `json:"agent"`
	Calls    int         `json:"calls"`
	Failed   int         `json:"failed"`
	Sessions int         `json:"sessions"`
	Tools    []ToolCount `json:"tools"`
	// OtherTools is how many more tools there are past the first ten; their
	// calls and failures are summed.
	OtherTools  int `json:"other_tools"`
	OtherCalls  int `json:"other_calls"`
	OtherFailed int `json:"other_failed"`
}

// ToolStats is the Tools block of the usage report.
type ToolStats struct {
	Agents []AgentTools `json:"agents"`
	// LogSince is the first line of the log on this machine; nil without one.
	LogSince *time.Time `json:"log_since"`
}

// maxToolsPerAgent is how many tools an agent's row lists before the rest is summed.
const maxToolsPerAgent = 10

// ToolUsage aggregates the tool log from since on, per agent: agents by calls
// (ties by name), and each agent's tools the same way.
func ToolUsage(cacheDir string, since time.Time) ToolStats {
	st := ToolStats{Agents: []AgentTools{}}
	first, recs := readToolLog(cacheDir, since)
	st.LogSince = first
	type agent struct {
		row      AgentTools
		sessions map[string]bool
		tools    map[string]*ToolCount
	}
	by := map[string]*agent{}
	for _, r := range recs {
		a := by[r.Agent]
		if a == nil {
			a = &agent{row: AgentTools{Agent: r.Agent, Tools: []ToolCount{}}, sessions: map[string]bool{}, tools: map[string]*ToolCount{}}
			by[r.Agent] = a
		}
		a.row.Calls += r.Calls
		a.row.Failed += r.Failed
		a.sessions[r.Session] = true
		if a.tools[r.Tool] == nil {
			a.tools[r.Tool] = &ToolCount{Name: r.Tool}
		}
		a.tools[r.Tool].Calls += r.Calls
		a.tools[r.Tool].Failed += r.Failed
	}
	for _, a := range by {
		a.row.Sessions = len(a.sessions)
		var tools []ToolCount
		for _, c := range a.tools {
			tools = append(tools, *c)
		}
		slices.SortFunc(tools, func(x, y ToolCount) int {
			return cmp.Or(y.Calls-x.Calls, strings.Compare(x.Name, y.Name))
		})
		if len(tools) > maxToolsPerAgent {
			for _, c := range tools[maxToolsPerAgent:] {
				a.row.OtherTools++
				a.row.OtherCalls += c.Calls
				a.row.OtherFailed += c.Failed
			}
			tools = tools[:maxToolsPerAgent]
		}
		a.row.Tools = append(a.row.Tools, tools...)
		st.Agents = append(st.Agents, a.row)
	}
	slices.SortFunc(st.Agents, func(x, y AgentTools) int {
		return cmp.Or(y.Calls-x.Calls, strings.Compare(x.Agent, y.Agent))
	})
	return st
}
