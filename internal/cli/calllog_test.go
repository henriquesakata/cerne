package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// runC runs one command line in a fresh Root, output discarded, and returns
// the command cobra resolved with the error.
func runC(t *testing.T, args ...string) (*cobra.Command, error) {
	t.Helper()
	root := Root()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	return root.ExecuteC()
}

// F-0591 crit. 2: each cobra refusal gets its class from the error cobra or
// cerne returned, not from its text; crit. 3: the word is only the name cerne
// did not recognize and the suggestion carries no argument.
func TestClassifyCallCobraErrors(t *testing.T) {
	cases := []struct {
		args                    []string
		class, word, suggestion string
	}{
		{[]string{"statu"}, app.CallUnknownCommand, "statu", "cerne status"},
		{[]string{"stauts"}, app.CallUnknownCommand, "stauts", ""},
		{[]string{"feature", "show", "F-0001-SECRET"}, app.CallUnknownCommand, "show", "cerne show"},
		{[]string{"feature", "aprove"}, app.CallUnknownCommand, "aprove", "cerne feature approve"},
		{[]string{"feature", "help", "approve"}, app.CallUnknownCommand, "help", "cerne help feature"},
		{[]string{"work", "zzqqxx"}, app.CallUnknownCommand, "zzqqxx", ""},
		{[]string{"search", "--bogus=SECRET", "q"}, app.CallUnknownFlag, "--bogus", ""},
		{[]string{"search", "-zSECRET", "q"}, app.CallUnknownFlag, "-z", ""},
		{[]string{"feature", "approve"}, app.CallBadArgs, "", ""},
		{[]string{"search", "--limit", "abc", "q"}, app.CallBadArgs, "", ""},
		{[]string{"search"}, app.CallBadArgs, "", ""},
		{[]string{"settings", "set", "ui.theme", "dark"}, app.CallBadArgs, "", ""},
	}
	for _, c := range cases {
		cmd, err := runC(t, c.args...)
		if err == nil {
			t.Fatalf("%v: no error", c.args)
		}
		class, word, sug := classifyCall(cmd, err)
		if class != c.class || word != c.word || sug != c.suggestion {
			t.Errorf("%v: got (%q, %q, %q), want (%q, %q, %q); err = %v", c.args, class, word, sug, c.class, c.word, c.suggestion, err)
		}
	}
}

// F-0591 crit. 2: the gate refusals by errors.Is, wrapped as deep as the
// commands wrap them; anything else is other.
func TestClassifyCallSentinels(t *testing.T) {
	root := Root()
	cases := []struct {
		err   error
		class string
	}{
		{fmt.Errorf("approve F-1: %w", fmt.Errorf("%w: ask a human", app.ErrHumanGate)), app.CallHumanGate},
		{fmt.Errorf("%w: cerne feature approve", verbs.ErrLifecycleDenied), app.CallHumanGate},
		{fmt.Errorf("approve: %w", domain.ErrGateSpecRequired), app.CallGateDocument},
		{fmt.Errorf("start: %w", domain.ErrGatePlanRequired), app.CallGateDocument},
		{fmt.Errorf("complete: %w", domain.ErrGateResultRequired), app.CallGateDocument},
		{errors.New("unknown command \"x\" for \"cerne\""), app.CallOther}, // the text alone decides nothing
		{errors.New("F-9999 not found"), app.CallOther},
	}
	for _, c := range cases {
		if class, word, sug := classifyCall(root, c.err); class != c.class || word != "" || sug != "" {
			t.Errorf("%v: got (%q, %q, %q), want %q", c.err, class, word, sug, c.class)
		}
	}
}

// F-0591 crit. 2: the agent harness stamp refuses a lifecycle verb through the
// real root pre-run, and the call log reads it as a human gate.
func TestClassifyCallLifecycleDenied(t *testing.T) {
	t.Setenv(llm.DenyLifecycleEnv, "1")
	cmd, err := runC(t, "feature", "approve", "F-0001")
	if !errors.Is(err, verbs.ErrLifecycleDenied) {
		t.Fatalf("err = %v, want the lifecycle refusal", err)
	}
	if class, _, _ := classifyCall(cmd, err); class != app.CallHumanGate {
		t.Fatalf("class = %q, want human-gate", class)
	}
}

// callLog reads the call log in cacheDir; nil when there is none.
func callLog(t *testing.T, cacheDir string) []app.CallRecord {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(cacheDir, "calllog.ndjson"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []app.CallRecord
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var c app.CallRecord
		if err := json.Unmarshal([]byte(l), &c); err != nil {
			t.Fatalf("line %q: %v", l, err)
		}
		out = append(out, c)
	}
	return out
}

// execRecorded runs one command line through Execute, as the binary does.
func execRecorded(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := Root()
	o, e := &bytes.Buffer{}, &bytes.Buffer{}
	root.SetIn(strings.NewReader(""))
	root.SetOut(o)
	root.SetErr(e)
	err = Execute(root, args)
	return o.String(), e.String(), err
}

// F-0591 crit. 1: a terminal command that ends adds a line with its path, the
// cli channel, the actor, whether it worked and, failed, the class; from the
// project's directory without --dir too.
func TestExecuteRecordsCall(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cache := filepath.Dir(repoDir)
	if _, _, err := execRecorded(t, "brief", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_ACTOR", "agent")
	if _, _, err := execRecorded(t, "feature", "show", "F-0001", "--dir", projDir); err == nil {
		t.Fatal("feature show: no error")
	}
	t.Chdir(projDir)
	if _, _, err := execRecorded(t, "brief"); err != nil {
		t.Fatal(err)
	}
	got := callLog(t, cache)
	if len(got) != 3 {
		t.Fatalf("lines = %+v, want 3", got)
	}
	a, b, c := got[0], got[1], got[2]
	if a.Command != "brief" || a.Channel != "cli" || a.Actor != "human" || !a.OK || a.Class != "" ||
		strings.Join(a.Flags, ",") != "dir" || a.TS.IsZero() {
		t.Fatalf("first = %+v", a)
	}
	if b.Command != "feature" || b.Actor != "agent" || b.OK || b.Class != app.CallUnknownCommand ||
		b.Word != "show" || b.Suggestion != "cerne show" {
		t.Fatalf("second = %+v", b)
	}
	if c.Command != "brief" || !c.OK || len(c.Flags) != 0 {
		t.Fatalf("third = %+v", c)
	}
}

// F-0591 crit. 1: an MCP tool runs its command through jsonExec, recorded on
// the mcp channel.
func TestMCPRecordsCall(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CERNE_ACTOR", "agent") // what cerne mcp sets for its client
	exec := jsonExec(projDir, false)
	if _, err := exec([]string{"brief", "--json"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := exec([]string{"show", "F-9999", "--json"}, ""); err == nil {
		t.Fatal("show F-9999: no error")
	}
	// F-0665 crit. 2: an id that does not exist is not-found, not other.
	got := callLog(t, filepath.Dir(repoDir))
	if len(got) != 2 || got[0].Channel != "mcp" || got[1].Channel != "mcp" || got[0].Command != "brief" || !got[0].OK ||
		got[1].Command != "show" || got[1].OK || got[1].Class != app.CallNotFound || got[0].Actor != "agent" {
		t.Fatalf("lines = %+v", got)
	}
}

// F-0591 crit. 5: a read-only MCP server (the chat turn's) writes nothing, the
// cache included (F-0530 crit. 8): its calls go unrecorded.
func TestReadOnlyMCPRecordsNoCall(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	exec := jsonExec(projDir, true)
	if _, err := exec([]string{"brief", "--json"}, ""); err != nil {
		t.Fatal(err)
	}
	_, _ = exec([]string{"show", "F-9999", "--json"}, "")
	if got := callLog(t, filepath.Dir(repoDir)); len(got) != 0 {
		t.Fatalf("lines = %+v, want none", got)
	}
}

// F-0591 crit. 3: no argument or flag value reaches the line, only the path,
// the flag names and an unknown command or flag's own name.
func TestCallLogKeepsNoValues(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	for _, args := range [][]string{
		{"search", "tok_SECRET1", "--limit", "7", "--dir", projDir},
		{"search", "--bogus=SECRET2", "q", "--dir", projDir},
		{"feature", "show", "SECRET3", "--dir", projDir},
		{"feature", "approve", "--dir", projDir},
	} {
		_, _, _ = execRecorded(t, args...)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "calllog.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("SECRET")) || bytes.Contains(raw, []byte(projDir)) || bytes.Contains(raw, []byte(`"7"`)) {
		t.Fatalf("a value reached the log:\n%s", raw)
	}
	got := callLog(t, filepath.Dir(repoDir))
	if len(got) != 4 || strings.Join(got[0].Flags, ",") != "dir,limit" || got[1].Word != "--bogus" || got[2].Word != "show" ||
		got[3].Class != app.CallBadArgs {
		t.Fatalf("lines = %+v", got)
	}
}

// F-0591 crit. 4: the harness's calls (cerne hook …, shell completion) stay
// out of the log.
func TestCallLogSkipsHookAndCompletion(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Chdir(projDir)
	for _, args := range [][]string{
		{"hook"}, {"hook", "bogus"}, {"__complete", "feature", ""}, {"__completeNoDesc", "fea"}, {"completion", "bogus"},
	} {
		_, _, _ = execRecorded(t, args...)
	}
	if got := callLog(t, filepath.Dir(repoDir)); len(got) != 0 {
		t.Fatalf("lines = %+v, want none", got)
	}
	if _, _, err := execRecorded(t, "brief"); err != nil {
		t.Fatal(err)
	}
	if got := callLog(t, filepath.Dir(repoDir)); len(got) != 1 {
		t.Fatalf("lines = %+v, want the brief", got)
	}
}

// F-0664 crit. 1, 6: the line carries the Claude Code session when one is
// named, and has no session key otherwise; the file stays private, in the
// cache root and out of the backend.
func TestExecuteRecordsCallSession(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cache := filepath.Dir(repoDir)
	run := func() {
		t.Helper()
		if _, _, err := execRecorded(t, "brief", "--dir", projDir); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CERNE_SESSION", "sess-a")
	run()
	t.Setenv("CERNE_SESSION", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "sess-b")
	run()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	run()
	got := callLog(t, cache)
	if len(got) != 3 || got[0].Session != "sess-a" || got[1].Session != "sess-b" || got[2].Session != "" {
		t.Fatalf("sessions = %+v, want sess-a, sess-b, none", got)
	}
	raw, err := os.ReadFile(filepath.Join(cache, "calllog.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if strings.Contains(lines[2], `"session"`) {
		t.Fatalf("a line with no session carries the key: %s", lines[2])
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(filepath.Join(cache, "calllog.ndjson")); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %v, %v; want 0600", fi, err)
		}
	}
	if _, err := os.Stat(filepath.Join(repoDir, "calllog.ndjson")); err == nil {
		t.Fatal("the call log is inside the backend")
	}
}

// F-0591 crit. 5: recording, or failing to record, changes neither stdout,
// stderr, the error nor the exit code.
// F-0664 crit. 6: with a session on the line too.
func TestCallLogFailureKeepsOutputAndExit(t *testing.T) {
	t.Setenv("CERNE_SESSION", "sess-a")
	projDir, _, repoDir := setupProject(t)
	plain := func(args ...string) (string, string, error) {
		root := Root()
		o, e := &bytes.Buffer{}, &bytes.Buffer{}
		root.SetIn(strings.NewReader(""))
		root.SetOut(o)
		root.SetErr(e)
		root.SetArgs(args)
		err := root.Execute()
		return o.String(), e.String(), err
	}
	cmds := [][]string{
		{"brief", "--dir", projDir},
		{"show", "F-9999", "--dir", projDir},
		{"feature", "show", "F-1", "--dir", projDir},
		{"search", "--bogus", "--dir", projDir},
	}
	check := func(mode string) {
		for _, args := range cmds {
			wo, we, werr := plain(args...)
			o, e, err := execRecorded(t, args...)
			if o != wo || e != we || (err == nil) != (werr == nil) || (err != nil && err.Error() != werr.Error()) || ExitCode(err) != ExitCode(werr) {
				t.Errorf("%s %v:\nstdout %q vs %q\nstderr %q vs %q\nerr %v vs %v", mode, args, o, wo, e, we, err, werr)
			}
		}
	}
	check("log ok")
	lines := callLog(t, filepath.Dir(repoDir))
	if len(lines) != len(cmds) {
		t.Fatalf("lines = %d, want %d", len(lines), len(cmds))
	}
	for _, l := range lines {
		if l.Session != "sess-a" {
			t.Fatalf("line %+v without the session", l)
		}
	}
	logPath := filepath.Join(filepath.Dir(repoDir), "calllog.ndjson")
	if err := os.Remove(logPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(logPath, 0o755); err != nil { // a directory cannot be appended to
		t.Fatal(err)
	}
	check("log broken")
}

// F-0591 crit. 5: recordCall never throws, whatever it is handed.
func TestRecordCallNeverPanics(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir()) // the working dir is inside this repo's own project
	t.Chdir(t.TempDir())
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("recordCall panicked: %v", r)
		}
	}()
	recordCall(nil, errors.New("boom"), nil, 0, 0, nil)
	recordCall(&cobra.Command{Use: "orphan"}, nil, []string{"--dir"}, 0, 0, nil)
}

// F-0591 crit. 5: recording appends without reading the log, so a long log
// costs a command nothing it would notice.
func TestRecordCallIsCheap(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	logPath := filepath.Join(filepath.Dir(repoDir), "calllog.ndjson")
	line := `{"ts":"2026-12-11T12:00:00Z","cmd":"brief","channel":"cli","actor":"agent","ok":true}` + "\n"
	big := bytes.Repeat([]byte(line), 10<<20/len(line))
	if err := os.WriteFile(logPath, big, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd, err := runC(t, "brief", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for range 100 {
		recordCall(cmd, nil, nil, 0, 0, nil)
	}
	d := time.Since(start)
	t.Logf("100 records over a 10 MB log: %v", d)
	if d > 2*time.Second {
		t.Fatalf("100 records over a 10 MB log took %v", d)
	}
	if got := len(callLog(t, filepath.Dir(repoDir))); got != len(big)/len(line)+100 {
		t.Fatalf("lines = %d, want the 100 records appended", got)
	}
}

// F-0591 crit. 3 (review): an unknown word is kept only when it has the shape
// of a command or flag name; a pasted id, free text or token becomes <arg>.
func TestCallLogKeepsOnlyCommandShapedWords(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Chdir(projDir)
	for _, args := range [][]string{
		{"feature", "ghp_abc123SECRETtoken"}, {"feature", "F-0001"}, {"feature", "free text"},
		{"search", "--ghp_tok123SECRET", "q"}, {"stauts"},
	} {
		if _, _, err := execRecorded(t, args...); err == nil {
			t.Fatalf("%v: no error", args)
		}
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "calllog.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"ghp_", "SECRET", "F-0001", "free text"} {
		if bytes.Contains(raw, []byte(leak)) {
			t.Fatalf("%q reached the log:\n%s", leak, raw)
		}
	}
	got := callLog(t, filepath.Dir(repoDir))
	words := make([]string, len(got))
	for i, c := range got {
		words[i] = c.Word
	}
	if strings.Join(words, ",") != "<arg>,<arg>,<arg>,--<arg>,stauts" {
		t.Fatalf("words = %v", words)
	}
}

// F-0591 crit. 1 (review): reading the help is not a call: bare cerne, a
// --help, a group that printed its help and cerne help stay out of the log.
func TestCallLogSkipsHelp(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Chdir(projDir)
	for _, args := range [][]string{
		{}, {"--help"}, {"feature"}, {"feature", "--help"}, {"feature", "new", "--help"}, {"help"}, {"help", "feature", "approve"},
	} {
		if _, _, err := execRecorded(t, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if got := callLog(t, filepath.Dir(repoDir)); len(got) != 0 {
		t.Fatalf("lines = %+v, want none", got)
	}
	if _, _, err := execRecorded(t, "brief"); err != nil {
		t.Fatal(err)
	}
	if got := callLog(t, filepath.Dir(repoDir)); len(got) != 1 || got[0].Command != "brief" {
		t.Fatalf("lines = %+v, want the brief", got)
	}
}

// F-0591 crit. 2 (Gauntlet prep): a required input the command checks itself
// (a title that may come from the body's heading, a body that may come from
// --file or stdin, a flag checked by hand) is bad-args, like cobra's own
// missing argument; the text the user reads is unchanged.
func TestCallLogMissingInputIsBadArgs(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Chdir(projDir)
	cases := []struct {
		args []string
		text string
	}{
		{[]string{"note", "new"}, "give a title or start the body with a `# ` heading"},
		{[]string{"note", "new", "   "}, "give a title or start the body"},
		{[]string{"decision", "new"}, "give a title or start the body"},
		{[]string{"reference", "new", "--url", "https://example.com/x"}, "give a title or start the body"},
		{[]string{"runbook", "new"}, "give a title or start the body"},
		{[]string{"feature", "new", "--origin", "agent"}, "give a title or start the body"},
		{[]string{"epic", "new", "  ", "--origin", "agent"}, "give a title or start the body"},
		{[]string{"task", "new", "  ", "--origin", "agent"}, "give a title or start the body"},
		{[]string{"bug", "new", "--origin", "agent"}, "give a title or start the body"},
		{[]string{"feature", "errata", "F-0001"}, "erratum with no text: pass the text as an argument or via --file/stdin"},
		{[]string{"feature", "spec", "F-0001"}, "empty spec body: pass the full spec via --file <spec.md> or on stdin"},
		{[]string{"spec", "check"}, "no spec body: pass --file or pipe it on stdin"},
		{[]string{"note", "merge", "N-0001", "N-0002", "--reason", "dup"}, "the new note's body is required"},
		{[]string{"note", "merge", "N-0001", "N-0002"}, "--reason is required"},
		{[]string{"note", "retire", "N-0001"}, "--reason is required"},
		{[]string{"note", "supersede", "N-0001", "--by", "N-0002"}, "--reason is required"},
		{[]string{"reference", "retire", "R-0001"}, "--reason is required"},
		{[]string{"runbook", "retire", "RB-0001"}, "--reason is required"},
		{[]string{"decision", "retire", "D-0001"}, "--reason is required"},
		{[]string{"retire", "old-thing"}, "--by is required (cerne ID or label of the successor)"},
		{[]string{"retire", "old-thing", "--by", "F-0001"}, "--reason is required"},
		{[]string{"feature", "accept", "--all-implemented"}, "--reason is required with --all-implemented"},
		{[]string{"classify", "F-0001"}, "--module is required for manual assignment"},
		{[]string{"room", "join", "r1"}, "--nick is required"},
		{[]string{"room", "propose", "r1"}, "--title is required"},
	}
	t.Setenv("CERNE_ACTOR", "agent")
	for _, c := range cases {
		_, _, err := execRecorded(t, c.args...)
		if err == nil || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%v: err = %v, want %q", c.args, err, c.text)
			continue
		}
		got := callLog(t, filepath.Dir(repoDir))
		if last := got[len(got)-1]; last.Class != app.CallBadArgs {
			t.Errorf("%v: class = %q, want bad-args", c.args, last.Class)
		}
	}
}
