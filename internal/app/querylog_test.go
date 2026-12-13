package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var qlT0 = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func readQueryLines(t *testing.T, dir string) []QueryRecord {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "querylog.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	var out []QueryRecord
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var q QueryRecord
		if json.Unmarshal([]byte(l), &q) == nil {
			out = append(out, q)
		}
	}
	return out
}

// F-0590 crit. 1: one line with the time, command, channel, actor, text, the
// number of results and at most the first three ids.
func TestRecordQueryWritesOneLine(t *testing.T) {
	dir := t.TempDir()
	RecordQuery(dir, qlT0, "search", "mcp", "agent", "deploy no gitea", 5, []string{"N-1", "N-2", "R-3", "D-4"})
	got := readQueryLines(t, dir)
	if len(got) != 1 {
		t.Fatalf("lines = %d, want 1", len(got))
	}
	q := got[0]
	if !q.TS.Equal(qlT0) || q.Command != "search" || q.Channel != "mcp" || q.Actor != "agent" ||
		q.Query != "deploy no gitea" || q.Results != 5 || strings.Join(q.Top, ",") != "N-1,N-2,R-3" {
		t.Fatalf("line = %+v", q)
	}
}

// F-0590 crit. 2: private to the user, like notedelivery.ndjson.
func TestRecordQueryFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	dir := t.TempDir()
	RecordQuery(dir, qlT0, "ask", "cli", "human", "q", 0, nil)
	if fi, err := os.Stat(filepath.Join(dir, "querylog.ndjson")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v %v", fi, err)
	}
}

// F-0590 crit. 2: a torn last line does not swallow the next query, and a
// write that cannot happen returns nothing and does not panic.
func TestRecordQueryTornLineAndFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "querylog.ndjson"), []byte(`{"ts":"2026-12-01T00:00:00Z","cmd":"se`), 0o600); err != nil {
		t.Fatal(err)
	}
	RecordQuery(dir, qlT0, "search", "cli", "human", "after torn", 1, nil)
	if got := readQueryLines(t, dir); len(got) != 1 || got[0].Query != "after torn" {
		t.Fatalf("lines = %+v", got)
	}
	RecordQuery(filepath.Join(dir, "missing", "dir"), qlT0, "search", "cli", "human", "q", 0, nil)
}

// F-0590 crit. 3, 4: counts by command, channel and actor in the period; the
// ten most repeated queries and the ten most repeated without results, case,
// edge spaces and repeated spaces ignored.
func TestQueryUsageAggregates(t *testing.T) {
	dir := t.TempDir()
	old := qlT0.Add(-10 * 24 * time.Hour)
	RecordQuery(dir, old, "search", "cli", "agent", "outside the period", 0, nil)
	RecordQuery(dir, qlT0, "search", "cli", "agent", "Deploy  no Gitea", 0, nil)
	RecordQuery(dir, qlT0.Add(time.Hour), "ask", "mcp", "agent", " deploy no gitea", 0, nil)
	RecordQuery(dir, qlT0.Add(2*time.Hour), "search", "ui", "human", "deploy no gitea", 2, []string{"N-1"})
	RecordQuery(dir, qlT0.Add(3*time.Hour), "search", "mcp", "agent", "kpack", 1, []string{"N-2"})
	got := QueryUsage(dir, qlT0.Add(-time.Minute))
	if got.Total != 4 || got.NoResult != 2 {
		t.Fatalf("total %d no_result %d", got.Total, got.NoResult)
	}
	if got.ByCommand["search"] != 3 || got.ByCommand["ask"] != 1 ||
		got.ByChannel["cli"] != 1 || got.ByChannel["mcp"] != 2 || got.ByChannel["ui"] != 1 ||
		got.ByActor["agent"] != 3 || got.ByActor["human"] != 1 {
		t.Fatalf("splits = %+v %+v %+v", got.ByCommand, got.ByChannel, got.ByActor)
	}
	if len(got.Top) != 2 || got.Top[0].Query != "deploy no gitea" || got.Top[0].Count != 3 ||
		!got.Top[0].Last.Equal(qlT0.Add(2*time.Hour)) || got.Top[1].Query != "kpack" {
		t.Fatalf("top = %+v", got.Top)
	}
	if len(got.TopNoResult) != 1 || got.TopNoResult[0].Count != 2 || !got.TopNoResult[0].Last.Equal(qlT0.Add(time.Hour)) {
		t.Fatalf("top_no_result = %+v", got.TopNoResult)
	}
	if got.LogSince == nil || !got.LogSince.Equal(old) {
		t.Fatalf("log_since = %v, want %v", got.LogSince, old)
	}
	if got.AgentLast == nil || !got.AgentLast.Equal(qlT0.Add(3*time.Hour)) {
		t.Fatalf("agent_last = %v", got.AgentLast)
	}
}

// F-0590 crit. 3: at most ten per list, most repeated first.
func TestQueryUsageKeepsTen(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 12; i++ {
		for j := 0; j <= i; j++ {
			RecordQuery(dir, qlT0, "search", "cli", "agent", "q"+strings.Repeat("x", i), 0, nil)
		}
	}
	got := QueryUsage(dir, qlT0.Add(-time.Minute))
	if len(got.Top) != 10 || len(got.TopNoResult) != 10 || got.Top[0].Count != 12 || got.Top[9].Count != 3 {
		t.Fatalf("top = %+v", got.Top)
	}
}

// F-0590 crit. 9: no log yet reads as an empty period with no start.
func TestQueryUsageWithoutLog(t *testing.T) {
	got := QueryUsage(t.TempDir(), qlT0)
	if got.Total != 0 || got.LogSince != nil || got.AgentLast != nil || got.Top == nil || got.TopNoResult == nil || got.ByActor == nil {
		t.Fatalf("empty = %+v", got)
	}
}

// F-0590 crit. 13: the newest twenty, newest first, torn lines skipped.
func TestRecentQueries(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 25; i++ {
		RecordQuery(dir, qlT0.Add(time.Duration(i)*time.Minute), "search", "cli", "agent", strings.Repeat("q", i+1), i, nil)
	}
	got := RecentQueries(dir, 20)
	if len(got) != 20 || got[0].Results != 24 || got[19].Results != 5 {
		t.Fatalf("recent = %+v", got)
	}
	if RecentQueries(t.TempDir(), 20) == nil {
		t.Fatal("missing log must read as an empty list, not nil")
	}
}

// F-0602 crit. 1: the line keeps the session of who searched; without one the
// field is left out, and a line written before the field reads with none.
func TestRecordQueryKeepsSession(t *testing.T) {
	dir := t.TempDir()
	old := `{"ts":"2026-12-01T00:00:00Z","cmd":"search","channel":"cli","actor":"agent","query":"before","results":1,"top":["N-1"]}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "querylog.ndjson"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	RecordSessionQuery(dir, qlT0, "sess-1", "search", "cli", "agent", "with session", 2, []string{"N-1"})
	RecordQuery(dir, qlT0, "search", "ui", "human", "without", 0, nil)
	got := readQueries(dir)
	if len(got) != 3 || got[0].Session != "" || got[0].Query != "before" || got[1].Session != "sess-1" || got[2].Session != "" {
		t.Fatalf("lines = %+v", got)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "querylog.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if last := strings.TrimSpace(string(raw))[strings.LastIndex(strings.TrimSpace(string(raw)), "\n")+1:]; strings.Contains(last, "session") {
		t.Fatalf("a line with no session carries the field: %s", last)
	}
}

// F-0603 crit. 1: the grouping folds accents as well as case and spaces, and
// the line shows the variant typed most often.
func TestQueryUsageFoldsAccents(t *testing.T) {
	dir := t.TempDir()
	RecordQuery(dir, qlT0, "search", "cli", "agent", "Cambio  PTAX", 0, nil)
	RecordQuery(dir, qlT0.Add(time.Minute), "search", "cli", "agent", "câmbio ptax", 0, nil)
	RecordQuery(dir, qlT0.Add(2*time.Minute), "search", "mcp", "agent", " Câmbio ptax", 0, nil)
	got := QueryUsage(dir, qlT0.Add(-time.Minute))
	if len(got.Top) != 1 || got.Top[0].Count != 3 || got.Top[0].Query != "câmbio ptax" {
		t.Fatalf("top = %+v, want one line of 3 shown as \"câmbio ptax\"", got.Top)
	}
	if len(got.TopNoResult) != 1 || got.TopNoResult[0].Query != "câmbio ptax" {
		t.Fatalf("top_no_result = %+v", got.TopNoResult)
	}
	if g := Gaps(dir, qlT0.Add(time.Hour), 7); len(g.Gaps) != 1 || g.Gaps[0].Count != 3 || g.Gaps[0].Query != "câmbio ptax" ||
		!g.Gaps[0].First.Equal(qlT0) || !g.Gaps[0].Last.Equal(qlT0.Add(2*time.Minute)) {
		t.Fatalf("gaps = %+v, want one gap of 3 shown as the most typed variant", g.Gaps)
	}
}
