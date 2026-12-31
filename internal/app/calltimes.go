package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/stats"
	"github.com/henriquesakata/cerne/internal/store"
)

// CallRow is one command or hook over the period (F-0805): the calls whose
// duration was kept, so a sum covers every call beside it. A time is nil when
// no line measured it, never zero.
type CallRow struct {
	Name  string `json:"name"` // "" for a command cerne does not have
	Calls int    `json:"calls"`
	// Wall time.
	Median int64 `json:"median_ms"`
	P90    int64 `json:"p90_ms"`
	Sum    int64 `json:"sum_ms"`
	// Own is the median of the wall time less the time in other programs; Git,
	// Net, Lock and Index are sums. All over the Measured lines.
	Measured int    `json:"measured"`
	Own      *int64 `json:"own_median_ms,omitempty"`
	Git      *int64 `json:"git_ms,omitempty"`
	Net      *int64 `json:"net_ms,omitempty"`
	Lock     *int64 `json:"lock_ms,omitempty"`
	Index    *int64 `json:"index_ms,omitempty"`
	// Target is "off", "ok" or "few" (too few to tell).
	Target string `json:"target"`
	// Judged, JudgedOwn and Over are what Target was decided on: the measured
	// calls but the first of each version, their median own time and how many
	// took over 1 s of it.
	Judged    int   `json:"judged,omitempty"`
	JudgedOwn int64 `json:"judged_own_ms,omitempty"`
	Over      int   `json:"over,omitempty"`
	// Compare is "worse", "same" or "few" (cannot be compared yet) against the
	// earlier release; empty for a hook.
	Compare string `json:"compare,omitempty"`
}

// CallChange is a command that got worse from one release to the one in use:
// the medians before and after, and the part of its own time that grew most.
type CallChange struct {
	Command    string `json:"cmd"`
	Before     string `json:"before_version"`
	OwnBefore  int64  `json:"own_before_ms"`
	OwnAfter   int64  `json:"own_after_ms"`
	CPUBefore  int64  `json:"cpu_before_ms"`
	CPUAfter   int64  `json:"cpu_after_ms"`
	Part       string `json:"part"` // "lock", "index" or "other"
	PartBefore int64  `json:"part_before_ms"`
	PartAfter  int64  `json:"part_after_ms"`
}

// WeekWait is the agents' wait on cerne in the week that starts on Week (a
// Monday), over the cards completed in it.
type WeekWait struct {
	Week    string `json:"week"`
	WaitMs  int64  `json:"wait_ms"`
	Cards   int    `json:"cards"`
	PerCard *int64 `json:"per_card_ms,omitempty"` // nil with no card
	Open    bool   `json:"open,omitempty"`        // the week is not over
}

// CallTimes is where the agents' wait on cerne was (F-0805). The lists are
// never nil.
type CallTimes struct {
	Version  string       `json:"version,omitempty"` // the release in use
	Commands []CallRow    `json:"commands"`
	Hooks    []CallRow    `json:"hooks"`
	Worse    []CallChange `json:"worse"`
	// NoEffect and ReadsInARow are the calls that were not needed: the ones
	// that changed nothing, and the reads one call would have done.
	NoEffect    []CallCount `json:"no_effect"`
	ReadsInARow int         `json:"reads_in_a_row"`
	Weeks       []WeekWait  `json:"weeks"`
	// Unmeasured is how many calls and hook runs an older cerne logged, with a
	// duration and nothing on where it went: Own, Git, Net, Lock and Index leave
	// them out.
	Unmeasured int        `json:"unmeasured"`
	LogSince   *time.Time `json:"log_since"` // the first call with a duration
	// Queue is what the write queue did in the period (F-0806); nil with nothing.
	Queue *QueueTimes `json:"queue,omitempty"`
}

// Thresholds of the target (F-0805 crit. 1) and of the comparison (crit. 5).
const (
	slowOwnMs      = 1000
	judgedCalls    = 20
	comparedCalls  = 50
	inARowGap      = 500 * time.Millisecond
	targetOff      = "off"
	targetOK       = "ok"
	targetFew      = "few"
	compareWorse   = "worse"
	compareSame    = "same"
	compareFew     = "few"
	worseByPercent = 30
)

var releaseVersion = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// newerRelease tells whether release a comes after b, "" before any other.
func newerRelease(a, b string) bool {
	parts := func(v string) []int {
		var n [3]int
		_, _ = fmt.Sscanf(v, "%d.%d.%d", &n[0], &n[1], &n[2])
		return n[:]
	}
	return slices.Compare(parts(a), parts(b)) > 0
}

// releases tells whether a version is a release, X.Y.Z, each one matched once:
// a log repeats a handful of them.
func releases() func(string) bool {
	seen := map[string]bool{}
	return func(version string) bool {
		is, ok := seen[version]
		if !ok {
			is = releaseVersion.MatchString(version)
			seen[version] = is
		}
		return is
	}
}

// CallSpeed reads this machine's call and hook logs from since on; now gives
// the zone of the weeks. A torn line is skipped and a missing log reads empty.
func CallSpeed(cacheDir, repoDir string, since, now time.Time) (CallTimes, error) {
	return callSpeed(cacheDir, repoDir, readCallLog(cacheDir), since, now)
}

// callSpeed is CallSpeed over the call log already read.
func callSpeed(cacheDir, repoDir string, log []CallRecord, since, now time.Time) (CallTimes, error) {
	// The agents' own calls with a duration, which older lines lack, of the whole
	// log and of the period: by pointer, as a log has tens of thousands.
	own := make([]*CallRecord, 0, len(log))
	for i := range log {
		if c := &log[i]; c.Actor == "agent" && c.Millis > 0 && !c.Background && !ranUntilStopped(*c) {
			own = append(own, c)
		}
	}
	runs := hookCalls(cacheDir)
	hooks := make([]*CallRecord, len(runs))
	for i := range runs {
		hooks[i] = &runs[i]
	}
	period, hooks := callsFrom(own, since), callsFrom(hooks, since)
	st := CallTimes{Commands: rowsOf(period), Hooks: rowsOf(hooks),
		NoEffect: noEffectCalls(period), ReadsInARow: readsInARow(period)}
	if len(own) > 0 {
		st.LogSince = &own[0].TS
	}
	judgeTarget(st.Commands, period, firstOfVersion(log))
	judgeTarget(st.Hooks, hooks, firstOfVersion(runs))
	for _, r := range slices.Concat(st.Commands, st.Hooks) {
		st.Unmeasured += r.Calls - r.Measured
	}
	st.Queue = queueTimes(cacheDir, since)
	st.Version = releaseInUse(log)
	st.Worse = compareReleases(st.Commands, own, st.Version)
	var err error
	st.Weeks, err = weekWaits(cacheDir, repoDir, own, since, now)
	return st, err
}

// callsFrom is the calls from since on.
func callsFrom(calls []*CallRecord, since time.Time) []*CallRecord {
	out := make([]*CallRecord, 0, len(calls))
	for _, c := range calls {
		if !c.TS.Before(since) {
			out = append(out, c)
		}
	}
	return out
}

// ownMs is a measured call's wall time less its time in other programs.
func ownMs(c *CallRecord) int64 { return max(c.Millis-c.Measures.WaitMs, 0) }

// timed tells whether c says where its time went.
func timed(c *CallRecord) bool { return c.Measures != nil }

// times gathers one row's numbers.
type times struct {
	wall, own                 []float64
	git, net, lock, indexWork int64
}

func (t *times) add(c *CallRecord) {
	t.wall = append(t.wall, float64(c.Millis))
	if !timed(c) {
		return
	}
	t.own = append(t.own, float64(ownMs(c)))
	t.git += c.Measures.GitMs
	t.net += c.Measures.NetMs
	t.lock += c.Measures.LockMs
	if c.Measures.Index != nil {
		t.indexWork += c.Measures.Index.Ms
	}
}

func (t *times) row(name string) CallRow {
	r := CallRow{Name: name, Calls: len(t.wall), Measured: len(t.own),
		Median: medianMs(t.wall), P90: int64(stats.Quantile(t.wall, 0.9))}
	for _, v := range t.wall {
		r.Sum += int64(v)
	}
	if len(t.own) > 0 {
		own := medianMs(t.own)
		r.Own, r.Git, r.Net, r.Lock, r.Index = &own, &t.git, &t.net, &t.lock, &t.indexWork
	}
	return r
}

func medianMs(v []float64) int64 { return int64(math.Round(stats.Median(v))) }

// rowsOf is one row per command, the ones the agents waited on longest first.
func rowsOf(calls []*CallRecord) []CallRow {
	m := map[string]*times{}
	for _, c := range calls {
		if m[c.Command] == nil {
			m[c.Command] = &times{}
		}
		m[c.Command].add(c)
	}
	out := make([]CallRow, 0, len(m))
	for name, t := range m {
		out = append(out, t.row(name))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Sum != out[j].Sum {
			return out[i].Sum > out[j].Sum
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// hookCalls is the logged hook runs with a duration, each as a call of its hook.
// ponytail: a run under 1 s that handed over nothing is not logged, so it is
// not a call here.
func hookCalls(cacheDir string) []CallRecord {
	raw, _ := os.ReadFile(filepath.Join(cacheDir, hookLogFile))
	var out []CallRecord
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var h HookRecord
		if json.Unmarshal(l, &h) == nil && h.Hook != "" && h.Millis > 0 && !h.TS.IsZero() {
			out = append(out, CallRecord{TS: h.TS, Command: h.Hook, Version: h.Version, Millis: int64(h.Millis), Measures: h.Measures})
		}
	}
	return out
}

// commandVersion keys a command in one cerne version.
type commandVersion struct{ command, version string }

// firstOfVersion is the instant of the first logged call of each command in
// each version: the first time after a clone or a version change.
func firstOfVersion(log []CallRecord) map[commandVersion]time.Time {
	first := map[commandVersion]time.Time{}
	for _, c := range log {
		k := commandVersion{c.Command, c.Version}
		if at, ok := first[k]; !ok || c.TS.Before(at) {
			first[k] = c.TS
		}
	}
	return first
}

// judgeTarget says which commands are off the target (F-0805 crit. 1).
func judgeTarget(rows []CallRow, period []*CallRecord, first map[commandVersion]time.Time) {
	judged := map[string][]float64{}
	for _, c := range period {
		if timed(c) && !c.TS.Equal(first[commandVersion{c.Command, c.Version}]) {
			judged[c.Command] = append(judged[c.Command], float64(ownMs(c)))
		}
	}
	for i := range rows {
		r, v := &rows[i], judged[rows[i].Name]
		r.Target, r.Judged = targetFew, len(v)
		if len(v) == 0 {
			continue
		}
		r.JudgedOwn = medianMs(v)
		for _, own := range v {
			if own > slowOwnMs {
				r.Over++
			}
		}
		switch {
		case len(v) < judgedCalls:
		case r.JudgedOwn >= slowOwnMs || r.Over*20 > len(v): // more than 5%
			r.Target = targetOff
		default:
			r.Target = targetOK
		}
	}
}

func noEffectCalls(period []*CallRecord) []CallCount {
	n := map[string]int{}
	for _, c := range period {
		if c.Measures != nil && c.Measures.NoEffect != nil && *c.Measures.NoEffect {
			n[c.Command]++
		}
	}
	out := make([]CallCount, 0, len(n))
	for command, count := range n {
		out = append(out, CallCount{command, count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Command < out[j].Command
	})
	return out
}

// readsInARow counts the show and note show calls of a session that started
// under 0.5 s after the previous one ended: one call would have done them
// (Q-0040's method). Calls side by side are no wait one after the other. TS is
// a call's end.
func readsInARow(period []*CallRecord) int {
	ends := map[string][]*CallRecord{}
	for _, c := range period {
		if c.Session != "" && (c.Command == "show" || c.Command == "note show") {
			ends[c.Session] = append(ends[c.Session], c)
		}
	}
	saved := 0
	for _, calls := range ends {
		sort.Slice(calls, func(i, j int) bool { return calls[i].TS.Before(calls[j].TS) })
		for i := 1; i < len(calls); i++ {
			start := calls[i].TS.Add(-time.Duration(calls[i].Millis) * time.Millisecond)
			if gap := start.Sub(calls[i-1].TS); gap >= 0 && gap < inARowGap {
				saved++
			}
		}
	}
	return saved
}

// releaseInUse is the version of the newest release line of the log.
func releaseInUse(log []CallRecord) string {
	var version string
	var at time.Time
	release := releases()
	for _, c := range log {
		if release(c.Version) && !c.TS.Before(at) {
			version, at = c.Version, c.TS
		}
	}
	return version
}

// sample is the measured calls of one command in one release.
type sample struct{ own, cpu, lock, index, other []float64 }

func (s *sample) add(c *CallRecord) {
	m := c.Measures
	var index int64
	if m.Index != nil {
		index = m.Index.Ms
	}
	s.own = append(s.own, float64(ownMs(c)))
	s.cpu = append(s.cpu, float64(*m.CPUMs))
	s.lock = append(s.lock, float64(m.LockMs))
	s.index = append(s.index, float64(index))
	s.other = append(s.other, float64(max(ownMs(c)-m.LockMs-index, 0)))
}

// compareReleases marks each row against the earlier release and returns the
// commands that got worse, the whole log read (F-0805 crit. 5).
func compareReleases(rows []CallRow, log []*CallRecord, inUse string) []CallChange {
	samples := map[string]map[string]*sample{} // command, version
	release := releases()
	for _, c := range log {
		if !timed(c) || c.Measures.CPUMs == nil || !release(c.Version) {
			continue
		}
		if samples[c.Command] == nil {
			samples[c.Command] = map[string]*sample{}
		}
		if samples[c.Command][c.Version] == nil {
			samples[c.Command][c.Version] = &sample{}
		}
		samples[c.Command][c.Version].add(c)
	}
	worse, verdict := []CallChange{}, map[string]string{}
	for command, byVersion := range samples {
		now, before := byVersion[inUse], earlierRelease(byVersion, inUse)
		if now == nil || len(now.own) < comparedCalls || before == "" {
			continue
		}
		change, got := compareSamples(byVersion[before], now)
		verdict[command] = compareSame
		if got {
			change.Command, change.Before = command, before
			verdict[command], worse = compareWorse, append(worse, change)
		}
	}
	for i := range rows {
		rows[i].Compare = compareFew
		if v := verdict[rows[i].Name]; v != "" {
			rows[i].Compare = v
		}
	}
	sort.Slice(worse, func(i, j int) bool { return worse[i].Command < worse[j].Command })
	return worse
}

// earlierRelease is the highest version before inUse, by version order, with
// enough calls; "" when none.
func earlierRelease(byVersion map[string]*sample, inUse string) string {
	best := ""
	for v, s := range byVersion {
		if len(s.own) >= comparedCalls && newerRelease(inUse, v) && newerRelease(v, best) {
			best = v
		}
	}
	return best
}

// compareSamples tells whether the median own time and the median CPU both
// rose 30% or more, and by which part.
func compareSamples(before, now *sample) (CallChange, bool) {
	c := CallChange{OwnBefore: medianMs(before.own), OwnAfter: medianMs(now.own),
		CPUBefore: medianMs(before.cpu), CPUAfter: medianMs(now.cpu)}
	rose := func(a, b int64) bool { return b > a && b*100 >= a*(100+worseByPercent) }
	grew := int64(math.MinInt64)
	for _, p := range []struct {
		name   string
		before []float64
		after  []float64
	}{{"lock", before.lock, now.lock}, {"index", before.index, now.index}, {"other", before.other, now.other}} {
		if a, b := medianMs(p.before), medianMs(p.after); b-a > grew {
			grew, c.Part, c.PartBefore, c.PartAfter = b-a, p.name, a, b
		}
	}
	return c, rose(c.OwnBefore, c.OwnAfter) && rose(c.CPUBefore, c.CPUAfter)
}

// weekStart is the Monday of t's week, at midnight in loc.
func weekStart(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	y, m, d := t.Date()
	return time.Date(y, m, d-(int(t.Weekday())+6)%7, 0, 0, 0, 0, loc)
}

// weekWaits is the agents' wait and the cards completed, for every week the
// period touches, each counted whole, from the first call with a duration on:
// a card completed before it had its wait on no line.
func weekWaits(cacheDir, repoDir string, log []*CallRecord, since, now time.Time) ([]WeekWait, error) {
	out := []WeekWait{}
	if len(log) == 0 {
		return out, nil
	}
	loc := now.Location()
	first := log[0].TS
	for _, c := range log {
		if c.TS.Before(first) {
			first = c.TS
		}
	}
	from := first
	if since.After(from) {
		from = since
	}
	at := map[string]int{}
	for w := weekStart(from, loc); !w.After(now); w = w.AddDate(0, 0, 7) {
		at[w.Format(time.DateOnly)] = len(out)
		out = append(out, WeekWait{Week: w.Format(time.DateOnly), Open: w.AddDate(0, 0, 7).After(now)})
	}
	week := func(t time.Time) (int, bool) {
		i, ok := at[weekStart(t, loc).Format(time.DateOnly)]
		return i, ok
	}
	for _, c := range log {
		if i, ok := week(c.TS); ok {
			out[i].WaitMs += c.Millis
		}
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	binder, err := cost.NewBinder(cacheDir, repoDir)
	if err != nil {
		return nil, err
	}
	ids, done := completions(events)
	for _, id := range ids {
		if i, ok := week(done[id]); ok && !done[id].Before(first) && len(binder.Sessions(id)) > 0 {
			out[i].Cards++
		}
	}
	for i := range out {
		if out[i].Cards > 0 {
			per := out[i].WaitMs / int64(out[i].Cards)
			out[i].PerCard = &per
		}
	}
	return out, nil
}
