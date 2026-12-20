package app

import (
	"encoding/json"
	"os"
	"path/filepath"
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
