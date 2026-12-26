package app

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0602 crit. 2: one line with the time, the id, the channel, the actor and
// the session, in a file private to the user.
func TestRecordReadWritesOneLine(t *testing.T) {
	dir := t.TempDir()
	RecordRead(dir, qlT0, "N-0007", "mcp", "agent", "sess-1")
	RecordRead(dir, qlT0, "F-0001", "cli", "human", "")
	got := readReads(dir)
	if len(got) != 2 || !got[0].TS.Equal(qlT0) || got[0] != (readRecord{got[0].TS, "N-0007", "mcp", "agent", "sess-1"}) ||
		got[1].ID != "F-0001" || got[1].Session != "" {
		t.Fatalf("lines = %+v", got)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if fi, err := os.Stat(filepath.Join(dir, "readlog.ndjson")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v %v", fi, err)
	}
}

// F-0602 crit. 3: a torn last line is skipped on reading and does not swallow
// the next read; a log that cannot be written returns nothing and does not
// panic.
func TestReadLogTornLineAndFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "readlog.ndjson"), []byte(`{"ts":"2026-12-01T00:00:00Z","id":"N-1"}`+"\n"+`{"ts":"2026-12-01T00:00:00Z","id":"N-`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readReads(dir); len(got) != 1 || got[0].ID != "N-1" {
		t.Fatalf("torn: lines = %+v", got)
	}
	RecordRead(dir, qlT0, "N-2", "cli", "agent", "s")
	if got := readReads(dir); len(got) != 2 || got[1].ID != "N-2" {
		t.Fatalf("after torn: lines = %+v", got)
	}
	RecordRead(filepath.Join(dir, "missing", "dir"), qlT0, "N-3", "cli", "agent", "s")
	if got := readReads(filepath.Join(dir, "missing")); got != nil {
		t.Fatalf("missing log = %+v", got)
	}
}

// usageRepo is an empty backend for the usage report.
func usageRepo(t *testing.T) string {
	t.Helper()
	repoDir := t.TempDir()
	if err := store.InitLayout(repoDir, store.Project{Name: "u"}); err != nil {
		t.Fatal(err)
	}
	return repoDir
}

// F-0602 crit. 4: a search with results, by a session, counts as unread when
// that session opened none of the ids it returned within the next 10
// minutes; one with no session is left out and counted apart; no result, an
// ask, a search out of the period or whose 10 minutes are not over yet is
// neither.
func TestUsageUnreadSearches(t *testing.T) {
	repoDir, cache := usageRepo(t), t.TempDir()
	now := qlT0.Add(time.Hour)
	at := func(m int) time.Time { return qlT0.Add(time.Duration(m) * time.Minute) }
	search := func(ts time.Time, sess, q string, top ...string) {
		RecordSessionQuery(cache, ts, sess, "search", "cli", "agent", q, len(top), top)
	}
	search(at(0), "s1", "read in 9 minutes", "N-1", "N-2")
	RecordRead(cache, at(9), "N-2", "cli", "agent", "s1")
	search(at(0), "s1", "read in 11 minutes", "N-3")
	RecordRead(cache, at(11), "N-3", "cli", "agent", "s1")
	search(at(0), "s2", "read by another session", "N-4")
	RecordRead(cache, at(1), "N-4", "mcp", "agent", "s1")
	search(at(0), "s2", "read another id", "N-5")
	RecordRead(cache, at(1), "N-9", "mcp", "agent", "s2")
	search(at(5), "s2", "read before the search", "N-6")
	RecordRead(cache, at(4), "N-6", "mcp", "agent", "s2")
	search(at(0), "", "no session", "N-7")
	search(at(0), "", "no session, no result")
	search(at(0), "s1", "no result")
	RecordSessionQuery(cache, at(0), "s1", "ask", "cli", "agent", "an ask", 1, []string{"N-8"})
	search(now.Add(-5*time.Minute), "s1", "window still open", "N-1")
	search(now.Add(-8*24*time.Hour), "s1", "out of the period", "N-1")
	search(now.Add(-8*24*time.Hour), "", "out of the period, no session", "N-1")

	got, err := Usage(repoDir, cache, now, 7)
	if err != nil {
		t.Fatal(err)
	}
	q := got.Queries
	if q.Unread != 4 || q.UnreadOutside != 1 {
		t.Fatalf("unread = %d, outside = %d, want 4 and 1 (top %+v)", q.Unread, q.UnreadOutside, q.TopUnread)
	}
}

// F-0602 crit. 5: the unread searches grouped by the normalization of the
// other lists, most repeated first, each with the times, the last time and
// the ids it returned that last time; never nil.
func TestUsageTopUnread(t *testing.T) {
	repoDir, cache := usageRepo(t), t.TempDir()
	now := qlT0.Add(time.Hour)
	got, err := Usage(repoDir, cache, now, 7)
	if err != nil {
		t.Fatal(err)
	}
	if got.Queries.TopUnread == nil {
		t.Fatal("top unread is nil with no log")
	}
	RecordSessionQuery(cache, qlT0, "s1", "search", "mcp", "agent", "Deploy  no Gitea", 1, []string{"N-1"})
	RecordSessionQuery(cache, qlT0.Add(time.Minute), "s2", "search", "cli", "agent", " deploy no gitea", 2, []string{"R-2", "N-1"})
	RecordSessionQuery(cache, qlT0.Add(2*time.Minute), "s1", "search", "cli", "agent", "kpack", 1, []string{"N-3"})
	if got, err = Usage(repoDir, cache, now, 7); err != nil {
		t.Fatal(err)
	}
	want := []UnreadCount{
		{QueryCount{"deploy no gitea", 2, qlT0.Add(time.Minute)}, []string{"R-2", "N-1"}},
		{QueryCount{"kpack", 1, qlT0.Add(2 * time.Minute)}, []string{"N-3"}},
	}
	if !reflect.DeepEqual(got.Queries.TopUnread, want) || got.Queries.Unread != 3 {
		t.Fatalf("top unread = %+v (unread %d), want %+v", got.Queries.TopUnread, got.Queries.Unread, want)
	}
}

// F-0756 crit. 9: the first lines of an answer may be five of the list; a read
// of any of them counts, though the log's top keeps three.
func TestUsageReadOfAnyShownLine(t *testing.T) {
	repoDir, cache := usageRepo(t), t.TempDir()
	RecordSearch(cache, qlT0, "s1", "cli", "agent", "fifth line", 5, []string{"F-1", "F-2", "F-3", "F-4", "F-5"}, nil, false)
	RecordRead(cache, qlT0.Add(time.Minute), "F-5", "cli", "agent", "s1")
	got, err := Usage(repoDir, cache, qlT0.Add(time.Hour), 7)
	if err != nil {
		t.Fatal(err)
	}
	if got.Queries.Unread != 0 || got.Queries.Searches.Read != 1 {
		t.Fatalf("unread %d, read %d; want 0 and 1", got.Queries.Unread, got.Queries.Searches.Read)
	}
}

// F-0720 crit. 10: a read of an id of the group in force, or the same search
// repeated with --details, counts the first search as read; a read of one of
// the list still counts, and the lines written before stay valid.
func TestUsageUnreadGroupAndDetails(t *testing.T) {
	repoDir, cache := usageRepo(t), t.TempDir()
	now := qlT0.Add(time.Hour)
	at := func(m int) time.Time { return qlT0.Add(time.Duration(m) * time.Minute) }
	search := func(m int, sess, q string, details bool, top, current []string) {
		RecordSearch(cache, at(m), sess, "cli", "agent", q, 5, top, current, details)
	}
	search(0, "s1", "group read", false, []string{"F-1"}, []string{"N-1", "N-2", "N-3", "N-4", "N-5"})
	RecordRead(cache, at(1), "N-5", "cli", "agent", "s1")
	search(0, "s2", "list read", false, []string{"F-2"}, []string{"N-6"})
	RecordRead(cache, at(1), "F-2", "cli", "agent", "s2")
	search(0, "s3", "Then  Details", false, []string{"F-3"}, nil)
	search(2, "s3", "then details", true, []string{"F-30"}, nil)
	RecordRead(cache, at(3), "F-30", "cli", "agent", "s3") // of the second search only: --details alone counts the first
	// Unread: details by another session, of another query, or too late; and
	// a plain repetition is no second step.
	search(0, "s4", "other session", false, []string{"F-4"}, []string{"N-7"})
	search(1, "s5", "other session", true, []string{"F-4"}, nil)
	RecordRead(cache, at(2), "F-4", "cli", "agent", "s5")
	search(0, "s6", "other query", false, []string{"F-6"}, nil)
	search(1, "s6", "another one", true, []string{"F-7"}, nil)
	RecordRead(cache, at(2), "F-7", "cli", "agent", "s6")
	search(0, "s7", "too late", false, []string{"F-8"}, nil)
	search(11, "s7", "too late", true, []string{"F-8"}, nil)
	RecordRead(cache, at(12), "F-8", "cli", "agent", "s7")
	search(0, "s8", "plain again", false, nil, []string{"N-9"})
	search(1, "s8", "plain again", false, []string{"N-9"}, []string{"N-9"}) // --json: the list has the group too
	// A line written before F-0720.
	RecordSessionQuery(cache, qlT0, "s9", "search", "cli", "agent", "old line", 1, []string{"N-10"})
	RecordRead(cache, at(1), "N-10", "cli", "agent", "s9")

	got, err := Usage(repoDir, cache, now, 7)
	if err != nil {
		t.Fatal(err)
	}
	unread := map[string][]string{}
	for _, u := range got.Queries.TopUnread {
		unread[u.Query] = u.Top
	}
	want := map[string][]string{
		"other session": {"N-7", "F-4"},
		"other query":   {"F-6"},
		"too late":      {"F-8"},
		"plain again":   {"N-9"},
	}
	if !reflect.DeepEqual(unread, want) {
		t.Fatalf("unread = %v, want %v", unread, want)
	}
}
