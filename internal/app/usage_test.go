package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0590 crit. 3: knowledge created by kind and actor in the period, the
// corrections and checks, the queries, the most delivered notes and the
// active notes that never reached an agent.
func TestUsageReport(t *testing.T) {
	repoDir := t.TempDir()
	if err := store.InitLayout(repoDir, store.Project{Name: "u"}); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	lintNow = func() time.Time { return now }
	t.Cleanup(func() { lintNow = time.Now })
	in, out := now.Add(-2*24*time.Hour), now.Add(-20*24*time.Hour)
	for _, ev := range []domain.Event{
		{ID: "1", At: in, EntityID: "N-0001", Type: "note.created", Actor: "agent:m-1"},
		{ID: "2", At: in, EntityID: "N-0002", Type: "note.created", Actor: "agent"},
		{ID: "3", At: in, EntityID: "R-0001", Type: "reference.created", Actor: "local"},
		{ID: "4", At: in, EntityID: "RB-0001", Type: "runbook.created", Actor: "agent:m-1"},
		{ID: "5", At: in, EntityID: "D-0001", Type: "decision.created", Actor: "local"},
		{ID: "6", At: in, EntityID: "Q-0001", Type: "research.created", Actor: "agent:m-1"},
		{ID: "7", At: in, EntityID: "N-0001", Type: "note.superseded", Actor: "agent:m-1"},
		{ID: "8", At: in, EntityID: "N-0002", Type: "note.kept", Actor: "local"},
		{ID: "9", At: in, EntityID: "F-0001", Type: "feature.created", Actor: "local"},
		{ID: "10", At: in, EntityID: "F-0001", Type: "feature.superseded", Actor: "local"},
		{ID: "11", At: out, EntityID: "N-0003", Type: "note.created", Actor: "agent:m-1"},
	} {
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	old := now.Add(-60 * 24 * time.Hour)
	for _, n := range []store.Note{
		{ID: "N-0001", Title: "Deploy", State: domain.NoteActive, CreatedAt: old},
		{ID: "N-0002", Title: "Build", State: domain.NoteActive, CreatedAt: old},
		{ID: "N-0003", Title: "Never read", State: domain.NoteActive, CreatedAt: old},
	} {
		if err := store.SaveNote(repoDir, n); err != nil {
			t.Fatal(err)
		}
	}
	RecordNoteDeliveries(cache, old, DeliveryEdit, "a", "", []string{"N-0002"})
	RecordNoteDeliveries(cache, in, DeliveryEdit, "a", "", []string{"N-0001", "N-0002"})
	RecordNoteDeliveries(cache, in, DeliveryBash, "b", "", []string{"N-0002"})
	RecordQuery(cache, in, "search", "mcp", "agent", "deploy", 0, nil)

	got, err := Usage(repoDir, cache, now, 7)
	if err != nil {
		t.Fatal(err)
	}
	if got.Days != 7 || !got.Since.Equal(time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("period = %d %v", got.Days, got.Since)
	}
	k := got.Knowledge
	want := map[string]ActorCount{"note": {2, 0}, "reference": {0, 1}, "runbook": {1, 0}, "decision": {0, 1}, "research": {1, 0}}
	for kind, w := range want {
		if k.Created[kind] != w {
			t.Fatalf("created[%s] = %+v, want %+v (all %+v)", kind, k.Created[kind], w, k.Created)
		}
	}
	if len(k.Created) != 5 || k.Superseded != 1 || k.Kept != 1 || k.Total != 7 {
		t.Fatalf("knowledge = %+v", k)
	}
	if got.Queries.Total != 1 || got.Queries.NoResult != 1 {
		t.Fatalf("queries = %+v", got.Queries)
	}
	td := got.Notes.TopDelivered
	if len(td) != 2 || td[0] != (NoteCount{"N-0002", "Build", 2, 0}) || td[1] != (NoteCount{"N-0001", "Deploy", 1, 0}) {
		t.Fatalf("top delivered = %+v", td)
	}
	if got.Notes.Undelivered != 1 {
		t.Fatalf("undelivered = %d, want 1 (N-0003)", got.Notes.Undelivered)
	}
}

// F-0590 crit. 9: an empty project with no logs answers with empty blocks.
func TestUsageEmpty(t *testing.T) {
	repoDir := t.TempDir()
	if err := store.InitLayout(repoDir, store.Project{Name: "u"}); err != nil {
		t.Fatal(err)
	}
	got, err := Usage(repoDir, t.TempDir(), time.Now(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if got.Days != 30 || len(got.Knowledge.Created) != 5 || got.Notes.TopDelivered == nil || got.Queries.Top == nil {
		t.Fatalf("empty = %+v", got)
	}
}

// F-0692 crit. 4: each note carries its uses, the period carries the totals
// measured since the first use line, and an old log has no start date, so no
// delivery before it reads as ignored.
func TestUsageReportCountsNoteUse(t *testing.T) {
	repoDir := t.TempDir()
	if err := store.InitLayout(repoDir, store.Project{Name: "u"}); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	day := func(n int) time.Time { return now.Add(-time.Duration(n) * 24 * time.Hour) }
	RecordNoteDeliveries(cache, day(5), DeliveryEdit, "a", "s0", []string{"N-0001"}) // before the measure
	got, err := Usage(repoDir, cache, now, 7)
	if err != nil {
		t.Fatal(err)
	}
	if got.Notes.UseSince != nil || got.Notes.MeasuredDeliveries != 0 || got.Notes.MeasuredUsed != 0 {
		t.Fatalf("old log: %+v", got.Notes)
	}
	RecordNoteDeliveries(cache, day(3), DeliveryEdit, "a", "s1", []string{"N-0001", "N-0002"})
	RecordNoteUse(cache, "N-0001", "s1", day(3).Add(time.Minute))
	RecordNoteDeliveries(cache, day(2), DeliveryBash, "b", "s2", []string{"N-0001"})
	RecordNoteUse(cache, "N-0009", "s9", day(1)) // spontaneous: in no total
	got, err = Usage(repoDir, cache, now, 7)
	if err != nil {
		t.Fatal(err)
	}
	n := got.Notes
	if n.UseSince == nil || !n.UseSince.Equal(day(3).Add(time.Minute)) {
		t.Fatalf("use since = %v", n.UseSince)
	}
	// The deliveries before the first use line count only when used: N-0001's
	// of day 3 does, N-0002's and the day 5 one do not; day 2's counts.
	if n.MeasuredDeliveries != 2 || n.MeasuredUsed != 1 {
		t.Fatalf("totals = %d delivered, %d used", n.MeasuredDeliveries, n.MeasuredUsed)
	}
	if len(n.TopDelivered) != 2 || n.TopDelivered[0].ID != "N-0001" || n.TopDelivered[0].Count != 3 || n.TopDelivered[0].Used != 1 {
		t.Fatalf("top = %+v", n.TopDelivered)
	}
}

// F-0702 crit. 3, 5: the period is N calendar days in the zone of now, today
// included; each day has its agent calls and errors, a day before the log is
// not measured, and the days add up to the totals.
func TestUsageDailyCalls(t *testing.T) {
	repoDir := t.TempDir()
	if err := store.InitLayout(repoDir, store.Project{Name: "u"}); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	zone := time.FixedZone("BRT", -3*60*60)
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, zone)
	call := func(day, hour, min int, actor string, ok bool, class string) {
		RecordCall(cache, CallRecord{TS: time.Date(2026, 12, day, hour, min, 0, 0, zone), Command: "show", Actor: actor, OK: ok, Class: class})
	}
	call(16, 23, 59, "agent", false, CallNotFound) // before the period
	call(17, 0, 1, "agent", true, "")              // 03:01 UTC, still the 17th here
	call(18, 23, 30, "agent", false, CallNotFound) // the 19th in UTC, the 18th here
	call(18, 23, 40, "agent", false, CallHumanGate)
	call(18, 23, 50, "agent", false, CallFindings)
	call(18, 23, 55, "human", false, CallOther)
	call(21, 9, 0, "agent", true, "")

	got, err := Usage(repoDir, cache, now, 5)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 17, 0, 0, 0, 0, zone); !got.Since.Equal(want) {
		t.Fatalf("since = %v, want %v", got.Since, want)
	}
	want := []DayCalls{
		{"2026-12-17", 1, 0, true},
		{"2026-12-18", 3, 2, true},
		{"2026-12-19", 0, 0, true},
		{"2026-12-20", 0, 0, true},
		{"2026-12-21", 1, 0, true},
	}
	if !slices.Equal(got.Calls.Daily, want) {
		t.Fatalf("daily = %+v, want %+v", got.Calls.Daily, want)
	}
	calls, errs := 0, 0
	for _, d := range got.Calls.Daily {
		calls, errs = calls+d.Calls, errs+d.Errors
	}
	if calls != got.Calls.ByActor.Agent || errs != got.Calls.AgentErrors {
		t.Fatalf("sums = %d/%d, totals = %d/%d", calls, errs, got.Calls.ByActor.Agent, got.Calls.AgentErrors)
	}

	// The log starts on the 16th: the days before it are not measured.
	got, err = Usage(repoDir, cache, now, 7)
	if err != nil {
		t.Fatal(err)
	}
	if d := got.Calls.Daily; len(d) != 7 || d[0] != (DayCalls{Day: "2026-12-15"}) || d[1] != (DayCalls{"2026-12-16", 1, 1, true}) {
		t.Fatalf("daily of 7 = %+v", d)
	}
	// No log: every day is there, none measured.
	got, err = Usage(repoDir, t.TempDir(), now, 7)
	if err != nil {
		t.Fatal(err)
	}
	if d := got.Calls.Daily; len(d) != 7 || d[6] != (DayCalls{Day: "2026-12-21"}) {
		t.Fatalf("daily without a log = %+v", d)
	}
}

// F-0702 crit. 6: every agent error summed per command, uncut, most first.
func TestCallUsageErrorsByCommand(t *testing.T) {
	cache := t.TempDir()
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	call := func(min int, cmd, class, word string) {
		RecordCall(cache, CallRecord{TS: base.Add(time.Duration(min) * time.Minute), Command: cmd, Actor: "agent", Class: class, Word: word})
	}
	call(1, "lint", CallOther, "")
	call(2, "lint", CallBadArgs, "")
	call(3, "lint", CallUnknownFlag, "--x")
	call(4, "feature approve", CallHumanGate, "") // a human gate is an agent error too
	call(5, "show", CallNotFound, "")
	call(6, "push", CallFindings, "") // findings are not
	for i := range topCallErrors + 2 {
		call(7, fmt.Sprintf("c%02d", i), CallOther, "")
	}
	RecordCall(cache, CallRecord{TS: base, Command: "lint", Actor: "human", Class: CallOther})

	got := CallUsage(cache, base)
	by := got.ErrorsByCommand
	if len(by) != 15 || by[0] != (CommandErrors{"lint", 3, base.Add(3 * time.Minute)}) {
		t.Fatalf("by command = %d %+v", len(by), by)
	}
	// Equal counts: the most recent first, then by command.
	if by[1].Command != "c00" || by[13].Command != "show" || by[14].Command != "feature approve" {
		t.Fatalf("order = %+v", by)
	}
	sum := 0
	for _, e := range by {
		sum += e.Count
	}
	if sum != got.AgentErrors {
		t.Fatalf("sum = %d, agent errors = %d", sum, got.AgentErrors)
	}
	if empty := CallUsage(t.TempDir(), base).ErrorsByCommand; empty == nil || len(empty) != 0 {
		t.Fatalf("empty = %#v", empty)
	}
}

// F-0702 crit. 7: each search of the period ends in one of five outcomes, and
// they add up to the searches; ask and guide stay out.
func TestUsageSearchOutcomes(t *testing.T) {
	repoDir := t.TempDir()
	if err := store.InitLayout(repoDir, store.Project{Name: "u"}); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	old, fresh := now.Add(-time.Hour), now.Add(-time.Minute)
	search := func(ts time.Time, session, text string, n int) {
		RecordSessionQuery(cache, ts, session, "search", "mcp", "agent", text, n, []string{"N-0001"}[:min(n, 1)])
	}
	search(old, "s1", "read one", 1)
	search(old, "s2", "unread one", 1)
	search(old, "s2", "nothing", 0)
	search(old, "", "nothing, no session", 0)
	search(old, "", "no session", 1)
	search(fresh, "s3", "still open", 1)
	search(fresh, "s1", "open but read", 1)
	RecordSessionQuery(cache, old, "s1", "ask", "cli", "agent", "an ask", 1, nil)
	RecordSessionQuery(cache, old, "s1", "guide", "cli", "agent", "a guide", 0, nil)
	RecordRead(cache, old.Add(time.Minute), "N-0001", "cli", "agent", "s1")
	RecordRead(cache, fresh.Add(time.Second), "N-0001", "cli", "agent", "s1")

	got, err := Usage(repoDir, cache, now, 7)
	if err != nil {
		t.Fatal(err)
	}
	q := got.Queries
	want := SearchOutcomes{Total: 7, Read: 2, Unread: 1, NoResult: 2, NoSession: 1, Pending: 1}
	if q.Searches != want {
		t.Fatalf("searches = %+v, want %+v", q.Searches, want)
	}
	if q.Searches.Total != q.ByCommand["search"] {
		t.Fatalf("total = %d, search = %d", q.Searches.Total, q.ByCommand["search"])
	}
	if q.Unread != 1 || q.UnreadOutside != 1 || len(q.TopUnread) != 1 {
		t.Fatalf("unread = %d/%d %+v", q.Unread, q.UnreadOutside, q.TopUnread)
	}
}
