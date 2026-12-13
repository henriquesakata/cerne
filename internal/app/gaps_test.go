package app

import (
	"testing"
	"time"
)

func TestGaps(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	rec := func(ago time.Duration, q string, n int) {
		RecordQuery(dir, now.Add(-ago), "search", "mcp", "agent", q, n, nil)
	}
	h := time.Hour
	rec(30*24*h, "ancient", 0) // before the window; sets LogSince
	rec(5*h, "Kubernetes", 0)
	rec(4*h, " kubernetes  ", 0)
	rec(3*h, "redis", 0)
	rec(3*h, "redis", 0)
	rec(2*h, "REDIS", 0)
	rec(2*h, "postgres", 0)
	rec(1*h, "postgres", 4) // filled after its last miss
	rec(6*h, "mongo", 2)    // found first, missed later: still a gap
	rec(1*h, "mongo", 0)
	rec(3*h, "solo", 0)
	rec(7*24*h-time.Minute, "edgein", 0)  // just inside the window: kept
	rec(7*24*h+time.Minute, "edgeout", 0) // just outside: dropped

	r := Gaps(dir, now, 7)
	// F-0604 crit. 1: grouped by the usage screen's normalization, most times first, then most recent.
	var got []string
	for _, g := range r.Gaps {
		got = append(got, g.Query)
	}
	want := []string{"redis", "kubernetes", "mongo", "solo", "edgein"}
	if len(got) != len(want) {
		t.Fatalf("gaps = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("gaps = %v, want %v", got, want)
		}
	}
	redis := r.Gaps[0]
	if redis.Count != 3 || !redis.First.Equal(now.Add(-3*h)) || !redis.Last.Equal(now.Add(-2*h)) {
		t.Errorf("redis = %+v", redis)
	}
	// F-0604 crit. 2: a later hit drops the query and is counted.
	if r.Filled != 1 {
		t.Errorf("Filled = %d, want 1", r.Filled)
	}
	if r.Days != 7 {
		t.Errorf("window = %d", r.Days)
	}
	// F-0604 crit. 4/6: first line of the log, even outside the window.
	if r.LogSince == nil || !r.LogSince.Equal(now.Add(-30*24*h)) {
		t.Errorf("LogSince = %v", r.LogSince)
	}
}

// F-0604 crit. 4, 6: no log is an empty list and a nil LogSince, never nil Gaps.
func TestGapsNoLog(t *testing.T) {
	r := Gaps(t.TempDir(), time.Now(), 7)
	if r.LogSince != nil || r.Gaps == nil || len(r.Gaps) != 0 || r.Filled != 0 {
		t.Errorf("report = %+v", r)
	}
}
