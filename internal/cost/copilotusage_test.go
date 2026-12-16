package cost

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// cpCall is one session.usage_record line of a synthetic events.jsonl.
func cpCall(ts, agent, model, initiator, usageID string, in, out, cr, cw, reasoning int, cost string) string {
	a := ""
	if agent != "" {
		a = `"agentId":"` + agent + `",`
	}
	acc := ""
	if usageID != "" {
		acc = `,"accounting":{"usageId":"` + usageID + `","sequence":1}`
	}
	return fmt.Sprintf(`{"type":"session.usage_record",%s"timestamp":"%s","data":{"usage":{"model":"%s","initiator":"%s","inputTokens":%d,"outputTokens":%d,"cacheReadTokens":%d,"cacheWriteTokens":%d,"reasoningTokens":%d,"cost":%s%s}}}`,
		a, ts, model, initiator, in, out, cr, cw, reasoning, cost, acc)
}

// readCP writes lines as the Copilot session cpFolder and reads it back through
// the same listing Compute uses.
func readCP(t *testing.T, content string) ([]msg, []tick, copilotCheck) {
	t.Helper()
	root := copilotHome(t, cpFolder, []byte(content), time.Minute)
	files, err := copilotSessionFiles([]string{root}, []string{cpFolder})
	if err != nil {
		t.Fatal(err)
	}
	msgs, ticks, check, err := readCopilotSession(cpFolder, files[cpFolder])
	if err != nil {
		t.Fatal(err)
	}
	return msgs, ticks, check
}

const cpT = "2026-03-01T10:00:0"

func TestCopilotSessionFiles(t *testing.T) { // F-0629 crit. 2
	root := copilotHome(t, cpFolder, copilotFixture(t, "1.0.112"), time.Minute)
	if err := os.MkdirAll(filepath.Join(root, "session-state", "no-events"), 0o755); err != nil {
		t.Fatal(err)
	}
	files, err := copilotSessionFiles([]string{root}, []string{cpFolder, "../" + cpFolder, "no-events", "absent", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || len(files[cpFolder]) != 1 {
		t.Fatalf("files = %+v", files)
	}
	f := files[cpFolder][0]
	if f.rel != "copilot/"+cpFolder+"/events.jsonl" || f.abs != filepath.Join(root, "session-state", cpFolder, "events.jsonl") {
		t.Fatalf("file = %+v", f)
	}

	// The first root wins.
	other := copilotHome(t, cpFolder, []byte("{}\n"), time.Minute)
	files, err = copilotSessionFiles([]string{root, other}, []string{cpFolder})
	if err != nil || len(files[cpFolder]) != 1 || !strings.HasPrefix(files[cpFolder][0].abs, root) {
		t.Fatalf("roots: %+v, %v", files, err)
	}

	// A missing session-state is empty; an unreadable one is an error.
	if files, err = copilotSessionFiles([]string{t.TempDir()}, []string{cpFolder}); err != nil || len(files) != 0 {
		t.Fatalf("missing: %+v, %v", files, err)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	dir := filepath.Join(root, "session-state")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	if _, err := copilotSessionFiles([]string{root}, []string{cpFolder}); !errors.Is(err, ErrTranscriptsUnreadable) {
		t.Fatalf("unreadable: %v", err)
	}
}

func TestCopilotUsageDedup(t *testing.T) { // F-0629 crit. 3
	msgs, _, _ := readCP(t, strings.Join([]string{
		cpCall(cpT+"1.000Z", "", "model-main", "user", "u-1", 10, 1, 0, 0, 0, "1"),
		cpCall(cpT+"2.000Z", "", "model-main", "user", "u-1", 10, 1, 0, 0, 0, "1"), // rewritten
		cpCall(cpT+"3.000Z", "", "model-main", "user", "", 20, 2, 0, 0, 0, "1"),
		cpCall(cpT+"4.000Z", "", "model-main", "user", "", 20, 2, 0, 0, 0, "1"), // no id: never dedups
		cpCall("not a time", "", "model-main", "user", "u-2", 30, 3, 0, 0, 0, "1"),
	}, "\n")+"\n")
	if len(msgs) != 4 {
		t.Fatalf("%d messages, want 4: %+v", len(msgs), msgs)
	}
	for i, k := range []string{"copilot:u-1", "", "", "copilot:u-2"} {
		if msgs[i].key != k {
			t.Errorf("msg %d key %q, want %q", i, msgs[i].key, k)
		}
	}
	if !msgs[3].ts.IsZero() || msgs[0].ts.IsZero() || msgs[0].session != cpFolder || msgs[0].file != "copilot/"+cpFolder+"/events.jsonl" {
		t.Errorf("ts/session/file: %+v / %+v", msgs[0], msgs[3])
	}
}

func TestCopilotUsageCounters(t *testing.T) { // F-0629 crit. 4
	msgs, _, _ := readCP(t, strings.Join([]string{
		cpCall(cpT+"1.000Z", "", "model-main", "user", "u-1", 1000, 100, 600, 200, 40, "1"),
		cpCall(cpT+"2.000Z", "", "model-main", "user", "u-2", 100, 10, 500, 100, 5, "1"),
	}, "\n")+"\n")
	want := []Counters{
		{Input: 200, CacheCreation: 200, CacheRead: 600, Output: 100},
		{Input: 0, CacheCreation: 100, CacheRead: 500, Output: 10},
	}
	if len(msgs) != 2 || msgs[0].c != want[0] || msgs[1].c != want[1] {
		t.Fatalf("counters = %+v, want %+v", msgs, want)
	}
}

func TestCopilotUsageSubagent(t *testing.T) { // F-0629 crit. 5
	const dev, rev = "aaaaaaaa-0000-4000-8000-000000000001", "aaaaaaaa-0000-4000-8000-000000000002"
	line := func(typ, agent, data string) string {
		return `{"type":"` + typ + `","agentId":"` + agent + `","timestamp":"` + cpT + `1.000Z","data":` + data + `}`
	}
	msgs, _, _ := readCP(t, strings.Join([]string{
		`{"type":"session.start","timestamp":"` + cpT + `0.000Z","data":{"copilotVersion":"1.0.112"}}`,
		cpCall(cpT+"1.100Z", "", "model-main", "user", "u-0", 1, 1, 0, 0, 0, "1"), // before any effort
		`{"type":"session.model_change","timestamp":"` + cpT + `1.200Z","data":{"newModel":"model-main","reasoningEffort":"low"}}`,
		cpCall(cpT+"1.300Z", "", "model-main", "user", "u-1", 1, 1, 0, 0, 0, "1"),
		line("subagent.started", dev, `{"agentName":"dev","agentType":"x"}`),
		line("subagent.started", rev, `{"agentType":"code-reviewer"}`),
		line("tool.execution_start", dev, `{"toolName":"bash","arguments":{"command":"git add a && git commit -m m"}}`),
		line("tool.execution_start", rev, `{"toolName":"bash","arguments":{"command":"git log"}}`),
		cpCall(cpT+"2.000Z", dev, "model-sub", "sub-agent", "u-2", 1, 1, 0, 0, 0, "1"),
		cpCall(cpT+"2.100Z", rev, "model-sub", "sub-agent", "u-3", 1, 1, 0, 0, 0, "1"),
		`{"type":"session.model_change","timestamp":"` + cpT + `3.000Z","data":{"newModel":"model-main","reasoningEffort":"high"}}`,
		cpCall(cpT+"3.100Z", "", "model-main", "user", "u-4", 1, 1, 0, 0, 0, "1"),
		cpCall(cpT+"3.200Z", dev, "model-sub", "sub-agent", "u-5", 1, 1, 0, 0, 0, "1"),
	}, "\n")+"\n")
	type got struct {
		agent, kind, effort string
		sidechain, commit   bool
	}
	want := []got{
		{"", "", "", false, false},
		{"", "", "low", false, false},
		{dev, "dev", "", true, true},
		{rev, "code-reviewer", "", true, false},
		{"", "", "high", false, false},
		{dev, "dev", "", true, true},
	}
	if len(msgs) != len(want) {
		t.Fatalf("%d messages: %+v", len(msgs), msgs)
	}
	for i, w := range want {
		m := msgs[i]
		if g := (got{m.agent, m.kind, m.effort, m.sidechain, m.committed}); g != w {
			t.Errorf("msg %d = %+v, want %+v", i, g, w)
		}
	}
	// The roles come from the same roleOf as Claude Code's.
	if roleOf(Bind{}, msgs[2]) != "builder" || roleOf(Bind{}, msgs[3]) != "critic" || roleOf(Bind{}, msgs[1]) != "main" {
		t.Errorf("roles: %s %s %s", roleOf(Bind{}, msgs[2]), roleOf(Bind{}, msgs[3]), roleOf(Bind{}, msgs[1]))
	}
}

func TestCopilotUsagePremiumPerCall(t *testing.T) { // F-0629 crit. 7
	msgs, _, _ := readCP(t, strings.Join([]string{
		cpCall(cpT+"1.000Z", "", "model-main", "user", "u-1", 1, 1, 0, 0, 0, "15"),
		cpCall(cpT+"2.000Z", "", "model-main", "agent", "u-2", 1, 1, 0, 0, 0, "15"),
		cpCall(cpT+"3.000Z", "x", "model-main", "sub-agent", "u-3", 1, 1, 0, 0, 0, "15"),
		cpCall(cpT+"4.000Z", "", "model-main", "mcp-sampling", "u-4", 1, 1, 0, 0, 0, "15"),
		cpCall(cpT+"5.000Z", "", "model-main", "user", "u-5", 1, 1, 0, 0, 0, "0.33"),
	}, "\n")+"\n")
	var got []float64
	for _, m := range msgs {
		got = append(got, m.premium)
	}
	if !reflect.DeepEqual(got, []float64{15, 0, 0, 0, 0.33}) {
		t.Fatalf("premium = %v", got)
	}
}

func TestCopilotUsageCheck(t *testing.T) { // F-0629 crit. 8
	clean := string(copilotFixture(t, "1.0.112"))
	base, _, check := readCP(t, clean)
	if check.mismatch || check.unread {
		t.Fatalf("clean fixture: %+v", check)
	}
	// A checkpoint that lags (more user calls follow it) is not a divergence.
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(clean, "\n"), "\n") {
		if !strings.Contains(l, `"session.shutdown"`) {
			lines = append(lines, l)
		}
	}
	if _, _, c := readCP(t, strings.Join(lines, "\n")+"\n"); c.mismatch {
		t.Errorf("late checkpoint accused: %+v", c)
	}
	if _, _, c := readCP(t, string(copilotFixture(t, "1.0.126-4"))); c.mismatch {
		t.Errorf("1.0.126-4 accused: %+v", c)
	}
	for name, edit := range map[string][2]string{
		"shutdown premium": {`"totalPremiumRequests":6`, `"totalPremiumRequests":7`},
		"modelMetrics":     {`"outputTokens":160`, `"outputTokens":161`},
	} {
		if !strings.Contains(clean, edit[0]) {
			t.Fatalf("%s: fixture lacks %s", name, edit[0])
		}
		msgs, _, c := readCP(t, strings.Replace(clean, edit[0], edit[1], 1))
		if !c.mismatch || !reflect.DeepEqual(msgs, base) {
			t.Errorf("%s: mismatch=%v, same messages=%v", name, c.mismatch, reflect.DeepEqual(msgs, base))
		}
	}
	// A last checkpoint with a wrong total accuses too.
	if _, _, c := readCP(t, strings.Replace(strings.Join(lines, "\n"), `"totalPremiumRequests":3`, `"totalPremiumRequests":4`, 1)+"\n"); !c.mismatch {
		t.Errorf("wrong checkpoint not accused")
	}
}

func TestCopilotUsageTolerant(t *testing.T) { // F-0629 crit. 9
	// What each fixture yields; a fixture folder without a row fails.
	rows := map[string]struct {
		version  string
		messages int
		premium  float64
	}{
		"1.0.112":   {"1.0.112", 3, 6},
		"1.0.126-4": {"1.0.126-4", 3, 1},
		"1.0.128":   {"1.0.128", 2, 1},
	}
	junk := []string{
		"this is not json",
		`{"type":"weird.future.type","data":{"x":[1,2]}}`,
		`{"type":"session.usage_record","timestamp":"2026-03-01T10:00:01Z","data":{"usage":{"model":"m","inputTokens":9,"outputTokens":9,"cacheReadTokens":0,"cacheWriteTokens":0,"cost":"3","initiator":"user"}}}`,
		`{"type":"session.usage_record","timestamp":"2026-03-01T10:00:01Z","data":{"usage":{"model":"m","outputTokens":9,"cacheReadTokens":0,"cacheWriteTokens":0,"cost":3,"initiator":"user"}}}`,
		`{"type":"session.usage_record","timestamp":"2026-03-01T10:00:01Z","data":{"usage":{"model":42,"inputTokens":9,"outputTokens":9,"cacheReadTokens":0,"cacheWriteTokens":0,"cost":3,"initiator":"user"}}}`,
		`{"type":"session.usage_record","data":{}}`,
		`{"type":"session.usage_checkpoint","data":{"totalPremiumRequests":"99"}}`,
		`{"type":"session.shutdown","data":{"totalPremiumRequests":{"n":99}}}`,
		`{"type":"subagent.started","agentId":"zz","data":{"agentName":{"id":"x"}}}`,
		`{"type":"tool.execution_start","agentId":"zz","data":{"toolName":"bash","arguments":"git commit"}}`,
		`{}`,
		``,
	}
	dirs, err := os.ReadDir(filepath.Join("testdata", "copilot"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		t.Run(d.Name(), func(t *testing.T) {
			row, ok := rows[d.Name()]
			if !ok {
				t.Fatalf("fixture %s has no expectation", d.Name())
			}
			clean := copilotFixture(t, d.Name())
			var noisy strings.Builder
			for _, line := range strings.Split(strings.TrimRight(string(clean), "\n"), "\n") {
				for _, j := range junk {
					noisy.WriteString(j + "\n")
				}
				noisy.WriteString(line + "\n")
			}
			for _, j := range junk {
				noisy.WriteString(j + "\n")
			}
			cm, ct, cc := readCP(t, string(clean))
			nm, nt, nc := readCP(t, noisy.String())
			var premium float64
			for _, m := range cm {
				premium += m.premium
			}
			if len(cm) != row.messages || premium != row.premium || cc.version != row.version || cc.mismatch || cc.unread {
				t.Fatalf("clean: %d messages, premium %v, check %+v; want %+v", len(cm), premium, cc, row)
			}
			if !reflect.DeepEqual(cm, nm) || !reflect.DeepEqual(ct, nt) || cc != nc {
				t.Errorf("noisy file reads differently:\nclean %+v %+v %+v\nnoisy %+v %+v %+v", cm, ct, cc, nm, nt, nc)
			}
		})
	}
}

func TestCopilotUsageVersion(t *testing.T) { // F-0629 crit. 10
	start := func(v string) string {
		return `{"type":"session.start","timestamp":"` + cpT + `0.000Z","data":{"copilotVersion":"` + v + `"}}`
	}
	call := cpCall(cpT+"1.000Z", "", "model-main", "user", "u-1", 1, 1, 0, 0, 0, "1")
	for _, tc := range []struct {
		name, file, version string
		verified            bool
	}{
		{"unverified", start("9.9.9") + "\n" + call + "\n", "9.9.9", false},
		{"missing", call + "\n", "unknown", false},
		{"fixture", start("1.0.128") + "\n" + call + "\n", "1.0.128", true},
	} {
		_, _, c := readCP(t, tc.file)
		if c.version != tc.version || copilotVersionVerified(c.version) != tc.verified || c.unread {
			t.Errorf("%s: %+v", tc.name, c)
		}
	}
	// Only a shutdown with metrics: nothing to read, and it says so.
	msgs, _, c := readCP(t, `{"type":"session.shutdown","timestamp":"`+cpT+`9.000Z","data":{"totalPremiumRequests":3,"modelMetrics":{"model-main":{"usage":{"inputTokens":1,"outputTokens":1,"cacheReadTokens":0,"cacheWriteTokens":0}}}}}`+"\n")
	if len(msgs) != 0 || !c.unread || c.mismatch {
		t.Errorf("unread: %d messages, %+v", len(msgs), c)
	}
	// Empty metrics is not unread.
	if _, _, c := readCP(t, `{"type":"session.shutdown","data":{"totalPremiumRequests":0,"modelMetrics":{}}}`+"\n"); c.unread {
		t.Errorf("empty metrics read as unread")
	}
}

func TestCopilotFixtureVersionsMatchTestdata(t *testing.T) { // F-0629 crit. 9, 10
	dirs, err := os.ReadDir(filepath.Join("testdata", "copilot"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range dirs {
		names = append(names, d.Name())
	}
	got := slices.Clone(copilotFixtureVersions)
	slices.Sort(names)
	slices.Sort(got)
	if !slices.Equal(names, got) {
		t.Fatalf("copilotFixtureVersions %v, testdata %v", got, names)
	}
}
