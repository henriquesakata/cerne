package app

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// speedZone is a fixed zone three hours behind UTC, so a week boundary differs
// from the UTC one.
var speedZone = time.FixedZone("test", -3*60*60)

// speedNow is a Wednesday noon: its week started on Monday 2026-12-28.
var speedNow = time.Date(2026, 12, 30, 12, 0, 0, 0, speedZone)

type speedLog struct {
	t           *testing.T
	cache, repo string
}

func newSpeedLog(t *testing.T) speedLog {
	t.Helper()
	repo := t.TempDir()
	if err := store.InitLayout(repo, store.Project{Name: "s"}); err != nil {
		t.Fatal(err)
	}
	return speedLog{t, t.TempDir(), repo}
}

// call logs n agent calls of cmd by version, at, each with ms of wall time, of
// which wait is in other programs, and cpu.
func (l speedLog) calls(n int, cmd, version string, at time.Time, ms, wait, cpu int64) {
	for i := range n {
		l.call(CallRecord{TS: at.Add(time.Duration(i) * time.Minute), Command: cmd, Version: version, Millis: ms,
			Measures: &telemetry.Measures{WaitMs: wait, CPUMs: &cpu}})
	}
}

func (l speedLog) call(c CallRecord) {
	if c.Actor == "" {
		c.Actor = "agent"
	}
	c.OK = true
	RecordCall(l.cache, c)
}

func (l speedLog) read(since time.Time) CallTimes {
	l.t.Helper()
	got, err := CallSpeed(l.cache, l.repo, since, speedNow)
	if err != nil {
		l.t.Fatal(err)
	}
	return got
}

func row(t *testing.T, rows []CallRow, name string) CallRow {
	t.Helper()
	for _, r := range rows {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no row %q in %+v", name, rows)
	return CallRow{}
}

// line is its operands separated by one space.
func line(v ...any) string { return strings.TrimSpace(fmt.Sprintln(v...)) }

func ms(p *int64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprint(*p)
}

// F-0805 crit. 4: per command and per hook, calls, median, p90 and sum of the
// wall time, median own time and the sums of git, network, lock and index; what
// was not measured is absent, and only the agents' own calls enter.
func TestCallSpeedRows(t *testing.T) {
	l := newSpeedLog(t)
	at := speedNow.Add(-24 * time.Hour)
	for i, c := range []CallRecord{
		{Millis: 100, Measures: &telemetry.Measures{WaitMs: 40, GitMs: 30, NetMs: 10, LockMs: 5, Index: &telemetry.IndexMeasure{Ms: 7}}},
		{Millis: 300, Measures: &telemetry.Measures{WaitMs: 100, GitMs: 100, LockMs: 1}},
		{Millis: 900}, // no measures: a call and a wall time, nothing else
		{},            // before the time was kept: not in the report
	} {
		c.TS, c.Command = at.Add(time.Duration(i)*time.Minute), "push"
		l.call(c)
	}
	l.call(CallRecord{TS: at, Command: "show"})
	l.call(CallRecord{TS: at, Command: "push", Actor: "human", Millis: 5000})
	l.call(CallRecord{TS: at, Command: "push", Background: true, Millis: 5000})
	l.call(CallRecord{TS: at, Command: "feature wait", Millis: 90000})
	l.call(CallRecord{TS: at.Add(-30 * 24 * time.Hour), Command: "push", Millis: 5000}) // out of the period
	for _, h := range []HookRecord{
		{Hook: HookSubagent, Bytes: 10, Millis: 200, TS: at, Measures: &telemetry.Measures{WaitMs: 50, GitMs: 50, LockMs: 2}},
		{Hook: HookSubagent, Millis: 1500, TS: at}, // a slow empty run
		{Hook: HookSubagent, Bytes: 10, TS: at},    // before the measure
	} {
		RecordHook(l.cache, h)
	}

	got := l.read(speedNow.Add(-7 * 24 * time.Hour))
	if len(got.Commands) != 1 { // show has no timed call
		t.Fatalf("commands = %+v", got.Commands)
	}
	p := row(t, got.Commands, "push")
	if got, want := line(p.Calls, p.Measured, p.Median, p.P90, p.Sum, ms(p.Own), ms(p.Git), ms(p.Net), ms(p.Lock), ms(p.Index)),
		"3 2 300 900 1300 130 130 10 6 7"; got != want {
		t.Errorf("push = %s, want %s", got, want)
	}
	h := row(t, got.Hooks, HookSubagent)
	if got, want := line(h.Calls, h.Measured, h.Median, h.P90, h.Sum, ms(h.Own), ms(h.Git), ms(h.Net), ms(h.Lock), ms(h.Index), h.Target, h.Compare),
		"2 1 850 1500 1700 150 50 0 2 0 few"; got != want {
		t.Errorf("hook = %q, want %q", got, want)
	}
	if got.Unmeasured != 2 { // the push and the hook run with no measures
		t.Errorf("unmeasured = %d, want 2", got.Unmeasured)
	}
}

// F-0805 crit. 1, 4: off target is a median own time of 1 s or more, or more than
// 5% of the calls over 1 s, judged with 20 measured calls or more, the first
// call of each command in each version left out.
func TestCallSpeedTarget(t *testing.T) {
	l := newSpeedLog(t)
	at := speedNow.Add(-24 * time.Hour)
	l.calls(1, "median", "0.25.0", at, 9000, 0, 1) // the first one, left out
	l.calls(20, "median", "0.25.0", at.Add(time.Hour), 1000, 0, 1)
	l.calls(1, "tail", "0.25.0", at, 10, 0, 1)
	l.calls(18, "tail", "0.25.0", at.Add(time.Hour), 10, 0, 1)
	l.calls(2, "tail", "0.25.0", at.Add(2*time.Hour), 1001, 0, 1) // 2 of 20 over 1 s
	l.calls(1, "fine", "0.25.0", at, 9000, 0, 1)
	l.calls(19, "fine", "0.25.0", at.Add(time.Hour), 3000, 2500, 1) // own 500
	l.calls(1, "fine", "0.25.0", at.Add(2*time.Hour), 1001, 0, 1)   // 1 of 20: 5%, not more
	l.calls(20, "few", "0.25.0", at, 5000, 0, 1)                    // 19 once the first is out

	got := l.read(time.Time{})
	for name, want := range map[string]string{"median": "off 20 1000 0", "tail": "off 20 10 2", "fine": "ok 20 500 1", "few": "few 19 5000 19"} {
		r := row(t, got.Commands, name)
		if got := line(r.Target, r.Judged, r.JudgedOwn, r.Over); got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
}

// F-0805 crit. 4: a hook is judged as a command is, its first run of each
// version left out.
func TestCallSpeedHookTarget(t *testing.T) {
	l := newSpeedLog(t)
	at := speedNow.Add(-24 * time.Hour)
	for i := range 21 {
		own := 1200
		if i == 0 {
			own = 9000
		}
		RecordHook(l.cache, HookRecord{Hook: HookSubagent, Bytes: 10, Version: "0.25.0", TS: at.Add(time.Duration(i) * time.Minute),
			Millis: own + 300, Measures: &telemetry.Measures{WaitMs: 300}})
	}
	r := row(t, l.read(time.Time{}).Hooks, HookSubagent)
	if got, want := line(r.Target, r.Judged, r.JudgedOwn, r.Over), "off 20 1200 20"; got != want {
		t.Errorf("hook = %s, want %s", got, want)
	}
}

// F-0805 crit. 4: the calls that were not needed are the ones with no effect,
// and the reads of one session that start under 0.5 s after the previous one
// ended: a group of n saves n-1. Reads side by side are not in a row.
func TestCallSpeedNotNeeded(t *testing.T) {
	l := newSpeedLog(t)
	at := speedNow.Add(-24 * time.Hour)
	read := func(cmd, sess string, end, took time.Duration) {
		l.call(CallRecord{TS: at.Add(end), Command: cmd, Session: sess, Millis: took.Milliseconds()})
	}
	const s, m = time.Second, time.Millisecond
	read("show", "a", 10*s, 200*m)
	read("note show", "a", 10*s+700*m, 300*m) // starts 0.4 s after: same group
	read("show", "a", 11*s+300*m, 300*m)      // 0.3 s: same group
	read("show", "a", 12*s+100*m, 300*m)      // 0.5 s: a new group
	read("show", "a", 12*s+200*m, 300*m)      // started while the one before ran
	read("show", "b", 12*s+200*m, 300*m)      // another session
	read("show", "", 12*s+300*m, 300*m)       // no session: not grouped
	read("show", "", 12*s+400*m, 300*m)
	yes, no := true, false
	for _, v := range []*bool{&yes, &yes, &no, nil} {
		l.call(CallRecord{TS: at, Command: "pull", Millis: 10, Measures: &telemetry.Measures{NoEffect: v}})
	}
	got := l.read(time.Time{})
	if got.ReadsInARow != 2 || fmt.Sprint(got.NoEffect) != "[{pull 2}]" {
		t.Errorf("in a row = %d, no effect = %v", got.ReadsInARow, got.NoEffect)
	}
}

// F-0805 crit. 4: the wait per delivered card, week by week from Monday in the
// local zone; a week with no card shows the wait and no division, and the week
// that is not over is marked. Only a card with a session here counts.
func TestCallSpeedWeeks(t *testing.T) {
	l := newSpeedLog(t)
	// Sunday 22:00 local is Monday UTC: it belongs to the week of 12-14.
	sunday := time.Date(2026, 12, 20, 22, 0, 0, 0, speedZone)
	l.call(CallRecord{TS: sunday, Command: "show", Millis: 4000})
	l.call(CallRecord{TS: sunday.Add(3 * time.Hour), Command: "show", Millis: 3000}) // week of 12-21
	l.call(CallRecord{TS: sunday.Add(4 * time.Hour), Command: "show", Millis: 3000, Actor: "human"})
	l.call(CallRecord{TS: speedNow.Add(-time.Hour), Command: "show", Millis: 500})
	for i, ev := range []domain.Event{
		{EntityID: "F-0001", At: sunday.Add(24 * time.Hour)},
		{EntityID: "F-0002", At: sunday.Add(25 * time.Hour)},
		{EntityID: "F-0002", At: speedNow},                   // completed again: counted once
		{EntityID: "F-0003", At: sunday.Add(26 * time.Hour)}, // no session here
	} {
		ev.ID, ev.Type, ev.Actor = fmt.Sprint(i), "feature.completed", "agent"
		if err := store.AppendEvent(l.repo, ev); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"F-0001", "F-0002"} {
		if err := cost.AppendBind(l.cache, cost.Bind{Session: "s-" + id, Entity: id, Harness: "claude", TS: sunday}); err != nil {
			t.Fatal(err)
		}
	}
	// The period starts in the middle of the second week: that week is whole.
	got := l.read(speedNow.Add(-7 * 24 * time.Hour))
	var s []string
	for _, w := range got.Weeks {
		s = append(s, fmt.Sprint(w.Week, " ", w.WaitMs, " ", w.Cards, " ", ms(w.PerCard), " ", w.Open))
	}
	want := "[2026-12-21 3000 2 1500 false 2026-12-28 500 0 - true]"
	if fmt.Sprint(s) != want {
		t.Errorf("weeks = %v, want %s", s, want)
	}
	if all := l.read(time.Time{}); len(all.Weeks) != 3 || all.Weeks[0].Week != "2026-12-14" || all.Weeks[0].WaitMs != 4000 {
		t.Errorf("all weeks = %+v", all.Weeks)
	}
}

// F-0805 crit. 4: a log older than its times says nothing of the weeks before
// the first one, never a wait of zero, and a card completed before it is not
// divided by.
func TestCallSpeedWeeksStartWithTheTimes(t *testing.T) {
	l := newSpeedLog(t)
	first := speedNow.Add(-24 * time.Hour)
	l.call(CallRecord{TS: speedNow.Add(-14 * 24 * time.Hour), Command: "show"}) // no time kept yet
	l.call(CallRecord{TS: first, Command: "show", Millis: 600})
	for i, at := range []time.Time{first.Add(-time.Hour), first.Add(time.Hour)} { // the same week
		id := fmt.Sprintf("F-000%d", i+1)
		ev := domain.Event{ID: id, EntityID: id, At: at, Type: "feature.completed", Actor: "agent"}
		if err := store.AppendEvent(l.repo, ev); err != nil {
			t.Fatal(err)
		}
		if err := cost.AppendBind(l.cache, cost.Bind{Session: "s-" + id, Entity: id, Harness: "claude", TS: at}); err != nil {
			t.Fatal(err)
		}
	}
	got := l.read(time.Time{})
	if len(got.Weeks) != 1 || got.Weeks[0].Cards != 1 || ms(got.Weeks[0].PerCard) != "600" {
		t.Errorf("weeks = %+v, want only the one with a time, over the card completed after it", got.Weeks)
	}
	if got.LogSince == nil || !got.LogSince.Equal(first) {
		t.Errorf("since = %v, want the first call with a time, %v", got.LogSince, first)
	}
}

// F-0805 crit. 5: worse is the median own time and the median CPU both 30% or
// more over the highest earlier release with 50 measured calls; the whole log
// is read, and fewer calls on either side cannot be compared.
func TestCallSpeedWorse(t *testing.T) {
	old, recent := speedNow.Add(-60*24*time.Hour), speedNow.Add(-24*time.Hour)
	week := speedNow.Add(-7 * 24 * time.Hour)
	cases := []struct {
		name            string
		before, after   [2]int64 // own, cpu
		nBefore, nAfter int
		want            string
	}{
		{"same distribution", [2]int64{100, 50}, [2]int64{100, 50}, 50, 50, "same"},
		{"time only", [2]int64{100, 50}, [2]int64{200, 64}, 50, 50, "same"},
		{"cpu only", [2]int64{100, 50}, [2]int64{129, 100}, 50, 50, "same"},
		{"both", [2]int64{100, 50}, [2]int64{130, 65}, 50, 50, "worse"},
		{"49 before", [2]int64{100, 50}, [2]int64{300, 200}, 49, 50, "few"},
		{"49 in use", [2]int64{100, 50}, [2]int64{300, 200}, 50, 49, "few"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := newSpeedLog(t)
			l.calls(c.nBefore, "show", "0.24.1", old, c.before[0], 0, c.before[1]) // out of the period
			l.calls(c.nAfter, "show", "0.25.0", recent, c.after[0], 0, c.after[1])
			got := l.read(week)
			if r := row(t, got.Commands, "show"); r.Compare != c.want || got.Version != "0.25.0" {
				t.Errorf("compare = %q (version %q), want %q", r.Compare, got.Version, c.want)
			}
			if (len(got.Worse) == 1) != (c.want == "worse") {
				t.Errorf("worse = %+v", got.Worse)
			}
		})
	}
}

// F-0805 crit. 5: the earlier side is chosen by version order, not by date;
// dev and two-part builds stay out; and the part of the own time that grew most
// is named, with its before and after.
func TestCallSpeedWorseSides(t *testing.T) {
	l := newSpeedLog(t)
	at := speedNow.Add(-72 * time.Hour)
	run := func(version string, at time.Time, own, cpu, lock, index int64) {
		for i := range 50 {
			l.call(CallRecord{TS: at.Add(time.Duration(i) * time.Second), Command: "push", Version: version, Millis: own,
				Measures: &telemetry.Measures{CPUMs: &cpu, LockMs: lock, Index: &telemetry.IndexMeasure{Ms: index}}})
		}
	}
	run("0.9.0", at.Add(3*time.Hour), 10, 10, 0, 0) // later in time, lower in order
	run("0.24.1", at, 100, 50, 10, 20)
	run("0.24", at.Add(4*time.Hour), 1, 1, 0, 0) // a describe build
	run("dev", at.Add(5*time.Hour), 9000, 9000, 0, 0)
	run("0.25.0", at.Add(6*time.Hour), 200, 100, 15, 90)
	run("0.26.0-rc.1", at.Add(7*time.Hour), 1, 1, 0, 0) // a prerelease stays out

	got := l.read(time.Time{})
	want := "[{push 0.24.1 100 200 50 100 index 20 90}]"
	if got.Version != "0.25.0" || fmt.Sprint(got.Worse) != want {
		t.Errorf("version %q, worse = %v, want %s", got.Version, got.Worse, want)
	}
}

// F-0805 crit. 4: the usage report carries the same numbers as CallSpeed, over
// the same period.
func TestUsageReportCallTimes(t *testing.T) {
	l := newSpeedLog(t)
	l.calls(2, "show", "0.25.0", speedNow.Add(-24*time.Hour), 300, 100, 1)
	l.calls(1, "show", "0.25.0", speedNow.Add(-30*24*time.Hour), 300, 100, 1) // out of the 7 days
	rep, err := Usage(l.repo, l.cache, speedNow, 7)
	if err != nil {
		t.Fatal(err)
	}
	want := l.read(rep.Since)
	if !reflect.DeepEqual(rep.CallTimes, want) || row(t, rep.CallTimes.Commands, "show").Calls != 2 {
		t.Errorf("report = %+v, want %+v", rep.CallTimes, want)
	}
}
