package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
)

var toolT0 = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func tc(agent, tool string, sec int, failed bool) cost.ToolCall {
	return cost.ToolCall{Agent: agent, Tool: tool, At: toolT0.Add(time.Duration(sec) * time.Second), Failed: failed}
}

func readToolRecs(t *testing.T, dir string) []toolRecord {
	t.Helper()
	_, recs := readToolLog(dir, time.Time{})
	return recs
}

// F-0684 crit. 1
func TestRecordToolCallsAggregatesPerAgentAndTool(t *testing.T) {
	dir := t.TempDir()
	RecordToolCalls(dir, toolT0.Add(time.Minute), "s1", []cost.ToolCall{
		tc("main", "Bash", 1, false), tc("main", "Bash", 2, true), tc("main", "Bash", 3, false), tc("Explore", "Grep", 4, false),
	})
	recs := readToolRecs(t, dir)
	if len(recs) != 2 {
		t.Fatalf("records = %+v; want 2", recs)
	}
	got := map[string]toolRecord{}
	for _, r := range recs {
		got[r.Agent+"/"+r.Tool] = r
	}
	if b := got["main/Bash"]; b.Calls != 3 || b.Failed != 1 || b.Session != "s1" || !b.TS.Equal(toolT0.Add(time.Minute)) {
		t.Errorf("main/Bash = %+v", b)
	}
	if g := got["Explore/Grep"]; g.Calls != 1 || g.Failed != 0 {
		t.Errorf("Explore/Grep = %+v", g)
	}
}

// F-0684 crit. 1
func TestRecordToolCallsCountsEachCallOnce(t *testing.T) {
	dir := t.TempDir()
	first := []cost.ToolCall{tc("main", "Bash", 1, false), tc("main", "Read", 2, false)}
	RecordToolCalls(dir, toolT0, "s1", first)
	RecordToolCalls(dir, toolT0, "s1", append(first, tc("main", "Edit", 3, false), cost.ToolCall{Agent: "main", Tool: "NoTime"}))
	RecordToolCalls(dir, toolT0, "s2", first) // another session has its own cursor
	var n = map[string]int{}
	for _, r := range readToolRecs(t, dir) {
		n[r.Session+"/"+r.Tool] += r.Calls
	}
	want := map[string]int{"s1/Bash": 1, "s1/Read": 1, "s1/Edit": 1, "s2/Bash": 1, "s2/Read": 1}
	if len(n) != len(want) {
		t.Fatalf("counts = %v; want %v", n, want)
	}
	for k, v := range want {
		if n[k] != v {
			t.Errorf("%s = %d; want %d", k, n[k], v)
		}
	}
}

// F-0684 crit. 6
func TestToolLogPrivateAndFailOpen(t *testing.T) {
	dir := t.TempDir()
	RecordToolCalls(dir, toolT0, "s1", []cost.ToolCall{tc("main", "Bash", 1, false)})
	path := filepath.Join(dir, toolLogFile)
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("log: %v, %v", fi, err)
	}
	raw, _ := os.ReadFile(path)
	var keys map[string]any
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 6 {
		t.Errorf("keys = %v; want exactly ts, session, agent, tool, calls, failed", keys)
	}
	for _, k := range []string{"ts", "session", "agent", "tool", "calls", "failed"} {
		if _, ok := keys[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
	if fi, err := os.Stat(filepath.Join(dir, "tools", "s1")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("cursor: %v, %v", fi, err)
	}

	// No panic and no write: a cache that does not exist, a log that is a
	// directory, an unsafe session.
	one := []cost.ToolCall{tc("main", "Bash", 1, false)}
	RecordToolCalls(filepath.Join(dir, "missing", "deeper"), toolT0, "s1", one)
	asDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(asDir, toolLogFile), 0o755); err != nil {
		t.Fatal(err)
	}
	RecordToolCalls(asDir, toolT0, "s1", one)
	RecordToolCalls(dir, toolT0, "../evil", one)
	if _, err := os.Stat(filepath.Join(dir, "evil")); err == nil {
		t.Error("an unsafe session wrote")
	}
	if got := len(readToolRecs(t, dir)); got != 1 {
		t.Errorf("records = %d; want still 1", got)
	}

	// A torn last line is skipped on read and does not swallow the next line.
	torn := t.TempDir()
	if err := os.WriteFile(filepath.Join(torn, toolLogFile), []byte(`{"ts":"2026-12-20T12:00:00Z","session":"a","agent":"main","tool":"X","calls":1,"failed":0}`+"\n"+`{"ts":"2026-12`), 0o600); err != nil {
		t.Fatal(err)
	}
	RecordToolCalls(torn, toolT0, "s9", one)
	recs := readToolRecs(t, torn)
	if len(recs) != 2 || recs[1].Session != "s9" {
		t.Errorf("records = %+v", recs)
	}
}

func writeToolRecs(t *testing.T, dir string, recs ...toolRecord) {
	t.Helper()
	var b []byte
	for _, r := range recs {
		l, _ := json.Marshal(r)
		b = append(b, append(l, '\n')...)
	}
	if err := os.WriteFile(filepath.Join(dir, toolLogFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// F-0684 crit. 4
func TestToolUsageByAgentAndPeriod(t *testing.T) {
	dir := t.TempDir()
	day := 24 * time.Hour
	now := toolT0
	rec := func(ago time.Duration, sess, agent, tool string, calls, failed int) toolRecord {
		return toolRecord{TS: now.Add(-ago), Session: sess, Agent: agent, Tool: tool, Calls: calls, Failed: failed}
	}
	recs := []toolRecord{
		rec(20*day, "old", "main", "Bash", 99, 99), // outside the period
		rec(time.Hour, "s1", "main", "Bash", 3, 1),
		rec(time.Hour, "s2", "main", "Bash", 2, 0),
		rec(time.Hour, "s1", "main", "mcp__srv__tool", 1, 0),
		rec(time.Hour, "s1", "Explore", "Grep", 5, 2),
		rec(time.Hour, "s2", "Explore", "Read", 5, 0),
		rec(time.Hour, "s1", "dev", "Edit", 1, 0),
	}
	for i := 0; i < 12; i++ { // 12 tools in one agent: ten kept, two summed
		recs = append(recs, rec(time.Hour, "s1", "wide", fmt.Sprintf("T%02d", i), 12-i, i%2))
	}
	writeToolRecs(t, dir, recs...)
	st := ToolUsage(dir, now.Add(-7*day))
	var names []string
	by := map[string]AgentTools{}
	for _, a := range st.Agents {
		names = append(names, a.Agent)
		by[a.Agent] = a
		if a.Tools == nil {
			t.Errorf("%s: tools is nil", a.Agent)
		}
	}
	// wide: 78 calls; main 6; Explore 10; dev 1 -> Explore ties nothing; order by calls
	if strings.Join(names, ",") != "wide,Explore,main,dev" {
		t.Fatalf("agents = %v", names)
	}
	m := by["main"]
	if m.Calls != 6 || m.Failed != 1 || m.Sessions != 2 || len(m.Tools) != 2 || m.Tools[0].Name != "Bash" || m.Tools[0].Calls != 5 || m.Tools[1].Name != "mcp__srv__tool" {
		t.Errorf("main = %+v", m)
	}
	e := by["Explore"]
	if e.Tools[0].Name != "Grep" || e.Tools[1].Name != "Read" { // 5 and 5: tie by name
		t.Errorf("Explore tools = %+v", e.Tools)
	}
	w := by["wide"]
	if len(w.Tools) != 10 || w.OtherTools != 2 || w.OtherCalls != 3 || w.OtherFailed != 1 || w.Calls != 78 {
		t.Errorf("wide = %+v", w)
	}
	if by["dev"].OtherTools != 0 {
		t.Errorf("dev = %+v", by["dev"])
	}
	if got := ToolUsage(t.TempDir(), now.Add(-7*day)); got.Agents == nil || len(got.Agents) != 0 {
		t.Errorf("empty = %+v; want a non-nil empty list", got)
	}
}

// F-0684 crit. 5
func TestToolUsageLogSince(t *testing.T) {
	dir := t.TempDir()
	if ToolUsage(dir, toolT0).LogSince != nil {
		t.Error("no log: LogSince must be nil")
	}
	first := toolT0.Add(-40 * 24 * time.Hour)
	writeToolRecs(t, dir,
		toolRecord{TS: first, Session: "a", Agent: "main", Tool: "Bash", Calls: 1},
		toolRecord{TS: toolT0, Session: "b", Agent: "main", Tool: "Bash", Calls: 1})
	st := ToolUsage(dir, toolT0.Add(-7*24*time.Hour))
	if st.LogSince == nil || !st.LogSince.Equal(first) {
		t.Errorf("LogSince = %v; want %v", st.LogSince, first)
	}
	if len(st.Agents) != 1 || st.Agents[0].Calls != 1 {
		t.Errorf("agents = %+v", st.Agents)
	}
}

// F-0684 crit. 1: a write that fails leaves the cursor where it was, so the
// next Stop still records the calls the failed one lost.
func TestRecordToolCallsKeepsCursorOnFailedWrite(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, toolLogFile)
	if err := os.Mkdir(logPath, 0o755); err != nil {
		t.Fatal(err)
	}
	calls := []cost.ToolCall{tc("main", "Bash", 1, false), tc("Explore", "Grep", 2, true)}
	RecordToolCalls(dir, toolT0, "s1", calls)
	if _, err := os.Stat(filepath.Join(dir, "tools", "s1")); err == nil {
		t.Fatal("the cursor moved although nothing was written")
	}
	if err := os.Remove(logPath); err != nil {
		t.Fatal(err)
	}
	RecordToolCalls(dir, toolT0, "s1", calls)
	if got := len(readToolRecs(t, dir)); got != 2 {
		t.Errorf("records = %d; want the 2 the failed write lost", got)
	}
}
