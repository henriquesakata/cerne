package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// waitCases is the table of F-0805 crit. 7, the same as in
// ui/src/waitFormat.test.ts: keep the two alike.
var waitCases = []struct {
	ms   int64
	want string
}{
	{0, "0ms"}, {999, "999ms"}, {1000, "1.0s"}, {1449, "1.4s"}, {9949, "9.9s"}, {9960, "10s"},
	{10_000, "10s"}, {12_500, "13s"}, {59_000, "59s"}, {59_949, "1m0s"}, {59_950, "1m0s"}, {60_000, "1m0s"},
	{3_599_000, "59m59s"}, {3_600_000, "1h0m0s"}, {86_399_000, "23h59m59s"}, {86_400_000, "1d0h0m0s"},
	{259_199_000, "2d23h59m59s"},
}

// F-0805 crit. 7
func TestFmtWait(t *testing.T) {
	for _, c := range waitCases {
		if got := fmtWait(c.ms); got != c.want {
			t.Errorf("fmtWait(%d) = %q, want %q", c.ms, got, c.want)
		}
	}
}

// F-0805 crit. 4, 5: the command says what got worse, what is off target, what
// has too few calls to tell, the calls not needed, each command and hook and
// the weeks.
func TestStatsCalls(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cache := filepath.Dir(repoDir)
	now := time.Now()
	log := func(n int, cmd, version string, age time.Duration, ms, cpu int64, noEffect *bool) {
		for i := range n {
			app.RecordCall(cache, app.CallRecord{TS: now.Add(-age + time.Duration(i)*time.Second), Command: cmd, Actor: "agent", OK: true,
				Version: version, Millis: ms, Measures: &telemetry.Measures{CPUMs: &cpu, NoEffect: noEffect}})
		}
	}
	yes := true
	log(50, "push", "0.24.1", 60*24*time.Hour, 400, 50, nil)
	log(50, "push", "0.25.0", 24*time.Hour, 600, 90, nil)
	log(21, "pull", "0.25.0", 24*time.Hour, 1400, 200, &yes)
	log(2, "status", "0.25.0", 24*time.Hour, 90, 10, nil)
	log(1, "", "0.25.0", 24*time.Hour, 1, 1, nil) // a command cerne does not have
	for i := range 21 {
		app.RecordHook(cache, app.HookRecord{TS: now.Add(time.Duration(i-30) * time.Second), Hook: app.HookSubagent, Bytes: 10, Version: "0.25.0",
			Millis: 2500, Measures: &telemetry.Measures{WaitMs: 100}})
	}
	app.RecordHook(cache, app.HookRecord{TS: now, Hook: app.HookGate, Bytes: 10, Millis: 80}) // an older cerne wrote it

	out := mustCerne(t, "stats", "--calls", "--dir", projDir)
	for _, want := range []string{
		"Got worse", "push: median own 400ms -> 600ms, CPU 50ms -> 90ms (since 0.24.1); grew most: other 400ms -> 600ms",
		"Off target", "pull: median own 1.4s, 20 of 20 calls over 1.0s",
		"hook subagent: median own 2.4s, 20 of 20 calls over 1.0s", "3 commands or hooks with too few calls to tell",
		"1 call(s) logged by an older cerne", "(unknown command)  1 ", "21 calls that changed nothing: pull 21",
		"COMMAND", "can't yet", "HOOK", "subagent", "2.5s", "WEEK OF", "not over",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("text lacks %q:\n%s", want, out)
		}
	}
	var got app.CallTimes
	if err := json.Unmarshal([]byte(stdoutOf(t, "stats", "--calls", "--json", "--since", "7d", "--dir", projDir)), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Commands) != 4 || len(got.Worse) != 1 || got.Commands[0].Calls != 50 {
		t.Errorf("json = %+v", got)
	}
	for _, other := range []string{"--process", "--knowledge"} {
		if _, err := execCerne(t, "stats", "--calls", other, "--dir", projDir); err == nil {
			t.Errorf("--calls and %s went together", other)
		}
	}
}

// F-0805 crit. 5: what got worse is read from the whole log, so a period with
// no call still shows it.
func TestStatsCallsWorseOutsideThePeriod(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	// In order: the release in use is the one of the latest call.
	for _, r := range []struct {
		version string
		own     int64
	}{{"0.24.1", 400}, {"0.25.0", 600}} {
		for i := range 50 {
			cpu := r.own / 4
			app.RecordCall(filepath.Dir(repoDir), app.CallRecord{TS: time.Now().Add(-30*24*time.Hour + time.Duration(i)*time.Second), Command: "push",
				Actor: "agent", OK: true, Version: r.version, Millis: r.own, Measures: &telemetry.Measures{CPUMs: &cpu}})
		}
	}
	out := mustCerne(t, "stats", "--calls", "--since", "7d", "--dir", projDir)
	for _, want := range []string{"push: median own 400ms -> 600ms", "No agent calls logged in this period"} {
		if !strings.Contains(out, want) {
			t.Errorf("text lacks %q:\n%s", want, out)
		}
	}
}

// F-0805 crit. 4: an empty log says so and prints no table.
func TestStatsCallsNoLog(t *testing.T) {
	projDir, _, _ := setupProject(t)
	out := mustCerne(t, "stats", "--calls", "--dir", projDir)
	if !strings.Contains(out, "No agent calls logged") || strings.Contains(out, "COMMAND") {
		t.Errorf("output:\n%s", out)
	}
}
