package cli

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// fileProject is a project whose notes declare the files given, ids N-0001 on.
func fileProject(t *testing.T, notes ...[]string) (projDir, cacheDir, repoDir string) {
	t.Helper()
	projDir, repoDir = toolNotesProject(t, notes...)
	noSSH(t)
	return projDir, filepath.Dir(repoDir), repoDir
}

// toolCall runs the tool-notes hook on payload and returns its context, "" when
// it says nothing. It never decides on the call nor changes it.
func toolCall(t *testing.T, payload string, args ...string) string {
	t.Helper()
	out, err := execCerneStdin(t, payload, append([]string{"hook", "tool-notes"}, args...)...)
	if err != nil {
		t.Fatalf("hook: %v\n%s", err, out)
	}
	if strings.Contains(out, "permissionDecision") || strings.Contains(out, "updatedInput") {
		t.Fatalf("the hook decided on the call:\n%s", out)
	}
	if out == "" {
		return ""
	}
	return contextEnvelope(t, out).HookSpecificOutput.AdditionalContext
}

// subagent is payload as it arrives from inside subagent agent.
func subagent(t *testing.T, payload, agent string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		t.Fatal(err)
	}
	m["agent_id"] = agent
	return payloadString(t, m)
}

func appendRC(t *testing.T, projDir, text string) {
	t.Helper()
	rc := filepath.Join(projDir, ".cernerc")
	if err := os.WriteFile(rc, append(mustRead(t, rc), []byte(text)...), 0o644); err != nil {
		t.Fatal(err)
	}
}

func deliveryText(t *testing.T, cacheDir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(cacheDir, "notedelivery.ndjson"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(raw)
}

// A command that writes a file gets the notes that declare it, on the edit
// channel with the path; a note that only cites the path stays out.
//
// F-0823 crit. 1
func TestShellWriteShowsTheFileNotes(t *testing.T) {
	projDir, cacheDir, repoDir := fileProject(t, []string{"Keep a short", "edit:src/a.go"})
	seedEditNotes(t, repoDir, map[string][2]string{"N-0009": {"cites", "see src/a.go"}})
	got := toolCall(t, bashJSON(t, "s", projDir, "echo x > src/a.go"))
	if got != "cerne notes on src/a.go:\n- N-0001 — Keep a short" {
		t.Fatalf("context:\n%s", got)
	}
	if log := deliveryText(t, cacheDir); !strings.Contains(log, `"channel":"edit","target":"src/a.go","session":"s"`) || strings.Contains(log, "N-0009") {
		t.Fatalf("log:\n%s", log)
	}
	for _, command := range []string{"cat src/a.go", "echo x > src/b.go", "echo x > /tmp/a.go"} {
		if got := toolCall(t, bashJSON(t, "s2", projDir, command)); got != "" {
			t.Errorf("%q: %s", command, got)
		}
	}
}

// Three file notes per command besides the command's own, a block per file, the
// rest counted with the command that lists them, and no note twice.
//
// F-0823 crit. 5
func TestShellWriteCapsAtThreeNotes(t *testing.T) {
	projDir, _, _ := fileProject(t,
		[]string{"Alpha rule", "edit:src/a.go"},
		[]string{"Bravo habit", "edit:src/a.go"},
		[]string{"Charlie limit", "edit:src/a.go"},
		[]string{"Delta warning", "edit:src/a.go"},
		[]string{"Echo advice", "edit:src/b.go"},
		[]string{"Both sides of tee", "edit:src/a.go", "bash:tee"},
	)
	command := bashJSON(t, "s", projDir, "ls | tee src/a.go src/b.go")
	first := toolCall(t, command)
	if strings.Count(first, "N-0006") != 1 || !strings.HasPrefix(first, "cerne notes on `tee`:\n- N-0006") {
		t.Fatalf("the command's note repeats or is missing:\n%s", first)
	}
	at := strings.Index(first, "cerne notes on src/a.go:")
	if at < 0 {
		t.Fatalf("no file block:\n%s", first)
	}
	files := first[at:]
	if n := strings.Count(files, "\n- N-"); n != 3 || strings.Contains(files, "src/b.go:") {
		t.Fatalf("file block:\n%s", files)
	}
	if !strings.HasSuffix(files, "\n(+1: cerne note list --when edit:src/a.go)") {
		t.Fatalf("rest line:\n%s", files)
	}
	second := toolCall(t, command)
	if strings.Count(second, "\n- N-") != 2 || !strings.Contains(second, "cerne notes on src/a.go:") ||
		!strings.Contains(second, "cerne notes on src/b.go:\n- N-0005 — Echo advice") || strings.Contains(second, "(+") {
		t.Fatalf("second write:\n%s", second)
	}
	if third := toolCall(t, command); third != "" {
		t.Fatalf("third write:\n%s", third)
	}
}

// The file reminder has one list per agent: a subagent gets the note another
// agent or a command reminder showed, each agent once; the command reminder
// does not repeat to an agent what this one showed it.
//
// F-0823 crit. 6
func TestShellWriteListsPerAgent(t *testing.T) {
	projDir, _, _ := fileProject(t, []string{"Keep a short", "edit:src/a.go", "bash:make"})
	write := bashJSON(t, "s", projDir, "echo x > src/a.go")
	if got := toolCall(t, subagent(t, bashJSON(t, "s", projDir, "make"), "a1")); !strings.Contains(got, "N-0001") {
		t.Fatalf("command reminder: %q", got)
	}
	for _, payload := range []string{subagent(t, write, "a1"), write, subagent(t, write, "a2")} {
		if got := toolCall(t, payload); !strings.Contains(got, "cerne notes on src/a.go:\n- N-0001") {
			t.Fatalf("first write of an agent: %q", got)
		}
		if got := toolCall(t, payload); got != "" {
			t.Fatalf("second write: %q", got)
		}
	}
	// The edit tool is the same reminder, with the same list.
	edit := editJSON(t, "s", projDir, "src/a.go")
	if out, _ := execCerneStdin(t, subagent(t, edit, "a3"), "hook", "work-gate"); !strings.Contains(out, "N-0001") {
		t.Fatalf("edit tool, new agent: %q", out)
	}
	if got := toolCall(t, subagent(t, write, "a3")); got != "" {
		t.Fatalf("a3 had it by the edit tool: %q", got)
	}

	projDir, _, _ = fileProject(t, []string{"Keep a short", "edit:src/a.go", "bash:make"})
	toolCall(t, bashJSON(t, "t", projDir, "echo x > src/a.go"))
	if got := toolCall(t, bashJSON(t, "t", projDir, "make")); got != "" {
		t.Fatalf("the command reminder repeats it: %q", got)
	}
	if got := toolCall(t, subagent(t, bashJSON(t, "t", projDir, "make"), "a1")); !strings.Contains(got, "N-0001") {
		t.Fatalf("a subagent that never had it: %q", got)
	}
}

// The delivery keeps the subagent, by the file and by the command reminder.
//
// F-0823 crit. 7
func TestHookDeliveriesKeepTheSubagent(t *testing.T) {
	projDir, cacheDir, _ := fileProject(t, []string{"File rule", "edit:src/a.go"}, []string{"Make rule", "bash:make"})
	toolCall(t, subagent(t, bashJSON(t, "s", projDir, "make > src/a.go"), "a1"))
	for _, l := range strings.Split(strings.TrimSpace(deliveryText(t, cacheDir)), "\n") {
		if !strings.Contains(l, `"agent":"a1"`) {
			t.Errorf("no agent: %s", l)
		}
	}
	if n := strings.Count(deliveryText(t, cacheDir), "\n"); n != 2 {
		t.Errorf("%d lines", n)
	}
}

// The filters of a reminder follow the subagent's own card.
//
// F-0823 crit. 7
func TestSessionCardsOfASubagent(t *testing.T) {
	projDir, cacheDir, repoDir := fileProject(t)
	work := func(title, ref, agent string) {
		id := startBoundWork(t, projDir, repoDir, "other-"+agent, title, "--ref", ref)
		if err := app.BindSessionAgent(cacheDir, "s", agent, "claude-code", id); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"First card", "Second card"} {
		if out, err := execCerne(t, "feature", "new", f, "--context", "Why it matters.", "--dir", projDir); err != nil {
			t.Fatalf("feature new: %v\n%s", err, out)
		}
	}
	work("Main thread work", "F-0001", "")
	work("Subagent work", "F-0002", "a1")
	for agent, want := range map[string]string{"": "F-0001", "a1": "F-0002", "a2": "F-0001", "a.b": "F-0001"} {
		if got := sessionCards(cacheDir, repoDir, "s", agent); len(got) != 1 || got[0] != want {
			t.Errorf("agent %q: %v, want %s", agent, got, want)
		}
	}
}

// A caveat on the file comes before the notes, outside their cap, once per
// agent, whatever the switch of the notes says.
//
// F-0823 crit. 8
func TestShellWriteShowsTheCaveat(t *testing.T) {
	projDir, _, _ := fileProject(t,
		[]string{"Alpha rule", "edit:src/a.go"},
		[]string{"Bravo habit", "edit:src/a.go"},
		[]string{"Charlie limit", "edit:src/a.go"},
	)
	caveatNew(t, projDir, "Freeze", "--gist", "Hold the file.", "--until", inDays(7), "--when", "edit:src/a.go")
	write := bashJSON(t, "s", projDir, "echo x > src/a.go")
	got := toolCall(t, write)
	if !strings.HasPrefix(got, "cerne caveats:\n- CV-0001") || strings.Count(got, "\n- N-") != 3 {
		t.Fatalf("context:\n%s", got)
	}
	if got := toolCall(t, write); got != "" {
		t.Fatalf("again: %q", got)
	}
	appendRC(t, projDir, "\n[hooks]\nnotes_on_edit = false\n")
	got = toolCall(t, subagent(t, write, "a1"))
	if !strings.HasPrefix(got, "cerne caveats:\n- CV-0001") || strings.Contains(got, "N-000") {
		t.Fatalf("switch off, subagent:\n%s", got)
	}
}

// F-0823 crit. 9
func TestShellWriteSettings(t *testing.T) {
	said := slices.ContainsFunc(project.ResolveSettings(t.TempDir()).Settings, func(s project.ResolvedSetting) bool {
		return s.ID == "hooks.notes_on_edit" && strings.Contains(s.Description, "When a shell command writes the file, only the notes that declare it are shown, and this option, not Notes on shell commands, turns them off.")
	})
	if !said {
		t.Error("the option does not say it holds for a shell write")
	}
	for setting, want := range map[string]bool{"notes_on_edit": false, "notes_on_bash": true} {
		projDir, cacheDir, _ := fileProject(t, []string{"Keep a short", "edit:src/a.go"})
		appendRC(t, projDir, "\n[hooks]\n"+setting+" = false\n")
		got := toolCall(t, bashJSON(t, "s", projDir, "echo x > src/a.go"))
		if strings.Contains(got, "N-0001") != want {
			t.Errorf("%s = false: %q", setting, got)
		}
		if !want && len(app.SeenFileNotes(cacheDir, "s", "")) != 0 {
			t.Errorf("%s = false marked it seen", setting)
		}
	}
}

// Any doubt shows no file note and marks none: an unreadable cd, no index, the
// deadline over.
//
// F-0823 crit. 10
func TestShellWriteDoubtIsSilent(t *testing.T) {
	projDir, cacheDir, _ := fileProject(t, []string{"Keep a short", "edit:src/a.go"})
	quiet := func(name, command string) {
		t.Helper()
		if got := toolCall(t, bashJSON(t, "s", projDir, command)); got != "" {
			t.Errorf("%s: %q", name, got)
		}
		if len(app.SeenFileNotes(cacheDir, "s", "")) != 0 {
			t.Errorf("%s marked it seen", name)
		}
	}
	write := "echo x > src/a.go"
	quiet("unreadable cd", `cd "$D" && `+write)
	budget := notesBudget
	notesBudget = 0 // over before it starts
	quiet("deadline", write)
	notesBudget = budget
	if err := os.Rename(filepath.Join(cacheDir, "index.db"), filepath.Join(cacheDir, "index.away")); err != nil {
		t.Fatal(err)
	}
	quiet("no index", write)
}

// The same reminder reaches the six harnesses, beside the command on Claude
// Code and Codex and after it on the others.
//
// F-0823 crit. 11
func TestShellWriteOnEveryHarness(t *testing.T) {
	projDir, _, _ := fileProject(t, []string{"Keep a short", "edit:src/a.go"})
	const head = "cerne notes on src/a.go"
	for i, c := range []struct {
		format, tool string
		after        bool
	}{
		{"claude", "Bash", false}, {"codex", "Bash", false}, {"gemini", "run_shell_command", true},
		{"copilot", "bash", true}, {"droid", "Execute", true},
	} {
		sess := "h" + string(rune('0'+i))
		in := hookJSON(t, sess, projDir, c.tool, map[string]any{"command": "echo x > src/a.go"}, nil)
		args := []string{"hook", "tool-notes", "--format", c.format}
		want := head + ":\n- N-0001"
		if c.after {
			args = append(args, "--after")
			want = head + " (the command already ran):\n- N-0001"
		}
		out, err := execCerneStdin(t, in, args...)
		if err != nil || !strings.Contains(strings.ReplaceAll(out, `\n`, "\n"), want) {
			t.Errorf("%s: %v %q", c.format, err, out)
		}
	}
	cur := cursorFixture(t, "post-tool-use-terminals-cwd.json", projDir)
	cur["tool_input"] = map[string]any{"command": "echo x > src/a.go", "cwd": projDir}
	out, err := execCerneStdin(t, payloadString(t, cur), "hook", "tool-notes", "--after")
	if err != nil || !strings.Contains(strings.ReplaceAll(out, `\n`, "\n"), head+" (the command already ran):\n- N-0001") {
		t.Errorf("cursor: %v %q", err, out)
	}
}

// A file in another checkout of the project counts by its path inside it, by
// the shell and by the edit tool; another project's does not.
//
// F-0823 crit. 4
func TestWriteInAnotherCheckout(t *testing.T) {
	projDir, _, _ := fileProject(t, []string{"Keep a short", "edit:src/a.go"})
	rc := string(mustRead(t, filepath.Join(projDir, ".cernerc")))
	checkout := func(dir, cernerc string) string {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	nested := checkout(filepath.Join(projDir, ".claude", "worktrees", "w1"), rc)
	beside := checkout(filepath.Join(t.TempDir(), "w2"), rc)
	for i, dir := range []string{nested, beside} {
		sess := "sh" + string(rune('0'+i))
		if got := toolCall(t, bashJSON(t, sess, projDir, "cd "+dir+" && echo x > src/a.go")); !strings.HasPrefix(got, "cerne notes on src/a.go:") {
			t.Errorf("%s by the shell: %q", dir, got)
		}
		out, _ := execCerneStdin(t, editJSON(t, "ed"+sess, projDir, mustRel(t, projDir, filepath.Join(dir, "src", "a.go"))), "hook", "work-gate")
		if !strings.Contains(out, "cerne notes on src/a.go:") {
			t.Errorf("%s by the edit tool: %q", dir, out)
		}
	}
	other := checkout(filepath.Join(t.TempDir(), "other"), strings.Replace(rc, "project_id", "project_id = \"someone-else\"\n# was", 1))
	if got := toolCall(t, bashJSON(t, "o", projDir, "echo x > "+filepath.Join(other, "src", "a.go"))); got != "" {
		t.Errorf("another project: %q", got)
	}
}

func mustRel(t *testing.T, base, p string) string {
	t.Helper()
	rel, err := filepath.Rel(base, p)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}

// The question after a complete says on its line that a note reached only
// subagents, so who answers knows it may not have seen it.
//
// F-0823 crit. 7
func TestCompleteQuestionMarksSubagentOnlyNotes(t *testing.T) {
	var out strings.Builder
	printCompleteNotes(&out, "F-0001", []app.ShownNote{
		{ID: "N-0001", Title: "Below", Shown: 2, SubagentsOnly: true},
		{ID: "N-0002", Title: "Above", Shown: 1, Read: true},
		{ID: "N-0003", Title: "Opened", Shown: 1, Read: true, SubagentsOnly: true},
	}, nil, false)
	for _, want := range []string{
		"N-0001  Below  (shown 2 times, not read, to subagents only)\n",
		"N-0002  Above  (read)\n",
		"N-0003  Opened  (read, to subagents only)\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
}

// expiring is a context whose deadline passes after allowed looks at it, so the
// test needs no clock.
type expiring struct {
	context.Context
	allowed, asked int
}

func (e *expiring) Err() error {
	if e.asked++; e.asked > e.allowed {
		return context.DeadlineExceeded
	}
	return nil
}

// Wherever the deadline passes, from the reading of the command to the last
// file, no file note is shown and none is marked.
//
// F-0823 crit. 10
func TestShellWriteDeadlineAtAnyPoint(t *testing.T) {
	projDir, cacheDir, _ := fileProject(t, []string{"Alpha rule", "edit:src/a.go"}, []string{"Bravo habit", "edit:src/b.go"})
	real := fileNotesContext
	t.Cleanup(func() { fileNotesContext = real })
	run := func(sess string, allowed int) (string, int) {
		ctx := &expiring{Context: context.Background(), allowed: allowed}
		fileNotesContext = func() (context.Context, context.CancelFunc) { return ctx, func() {} }
		return toolCall(t, bashJSON(t, sess, projDir, "echo > src/a.go; echo > src/b.go")), ctx.asked
	}
	whole, checks := run("whole", 1<<30)
	if strings.Count(whole, "\n- N-") != 2 || checks < 3 {
		t.Fatalf("%d checks, context:\n%s", checks, whole)
	}
	for allowed := range checks {
		sess := "k" + strconv.Itoa(allowed)
		got, asked := run(sess, allowed)
		if got != "" || len(app.SeenFileNotes(cacheDir, sess, "")) != 0 {
			t.Errorf("deadline after %d of %d checks: %q", allowed, checks, got)
		}
		if asked > allowed+8 {
			t.Errorf("deadline after %d checks: %d more followed", allowed, asked-allowed)
		}
	}
}

// A file the walk to .cernerc does not reach from its own folder still counts
// when it is inside the session's project and no other project claims it: a
// nested repository or submodule, and a link from outside into a folder of the
// project. A file of another project never does.
//
// F-0823 crit. 4
func TestWriteBehindAGitBoundaryOrALink(t *testing.T) {
	projDir, _, _ := fileProject(t, []string{"Vendored rule", "edit:vendor/lib/x.go"}, []string{"Keep a short", "edit:src/a.go"},
		[]string{"Claimed rule", "edit:vendor/claimed/x.go"})
	mkdir := func(dir string) string {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	for _, dir := range []string{projDir, mkdir(filepath.Join(projDir, "vendor", "lib")), mkdir(filepath.Join(projDir, "vendor", "claimed"))} {
		if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
	}
	rc := string(mustRead(t, filepath.Join(projDir, ".cernerc")))
	other := strings.Replace(rc, "project_id", "project_id = \"someone-else\"\n# was", 1)
	if err := os.WriteFile(filepath.Join(projDir, "vendor", "claimed", ".cernerc"), []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	mkdir(filepath.Join(projDir, "src"))
	link := filepath.Join(t.TempDir(), "shortcut")
	if err := os.Symlink(filepath.Join(projDir, "src"), link); err != nil {
		t.Skip("no symlinks here")
	}
	// Links to one file, from outside: to one of the project and to another's.
	fileLink, otherLink := filepath.Join(t.TempDir(), "filelink.go"), filepath.Join(t.TempDir(), "otherlink.go")
	for from, to := range map[string]string{fileLink: filepath.Join(projDir, "src", "a.go"), otherLink: filepath.Join(projDir, "vendor", "claimed", "x.go")} {
		if err := os.WriteFile(to, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, from); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range []struct{ file, want string }{
		{filepath.Join(projDir, "vendor", "lib", "x.go"), "cerne notes on vendor/lib/x.go:"},
		{filepath.Join(link, "a.go"), "cerne notes on src/a.go:"},
		{filepath.Join(projDir, "vendor", "claimed", "x.go"), ""},
		{fileLink, "cerne notes on src/a.go:"},
		{otherLink, ""},
	} {
		sess := "g" + strconv.Itoa(i)
		got := toolCall(t, bashJSON(t, sess, projDir, "echo x > "+c.file))
		if !strings.HasPrefix(got, c.want) || c.want == "" && got != "" {
			t.Errorf("%s by the shell: %q", c.file, got)
		}
		out, _ := execCerneStdin(t, editJSON(t, "e"+sess, projDir, mustRel(t, projDir, c.file)), "hook", "work-gate")
		if !strings.Contains(out, c.want) || c.want == "" && strings.Contains(out, "cerne notes") {
			t.Errorf("%s by the edit tool: %q", c.file, out)
		}
	}
}

// A note the table holds at the file is not counted among the rest.
//
// F-0823 crit. 5
func TestShellWriteRestLeavesHeldNotesOut(t *testing.T) {
	projDir, _, repoDir := fileProject(t,
		[]string{"Alpha rule", "edit:src/a.go"},
		[]string{"Bravo habit", "edit:src/a.go"},
		[]string{"Charlie limit", "edit:src/a.go"},
		[]string{"Delta warning", "edit:src/a.go"},
		[]string{"Echo advice", "edit:src/a.go", "about:xylophone"},
	)
	// A card in hand that does not deal with xylophones holds the last one.
	if out, err := execCerne(t, "feature", "new", "First card", "--context", "Why it matters.", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	startBoundWork(t, projDir, repoDir, "s", "Work on the first card", "--ref", "F-0001")
	if got := toolCall(t, bashJSON(t, "s", projDir, "echo > src/a.go")); !strings.Contains(got, "\n(+1: ") || strings.Contains(got, "N-0005") {
		t.Fatalf("context:\n%s", got)
	}
}

// What the file reminder showed an agent, the prompt reminder does not repeat.
//
// F-0823 crit. 6
func TestPromptReminderDoesNotRepeatTheFileNote(t *testing.T) {
	projDir, _, _ := fileProject(t, []string{"Webhook do cliente dando timeout", "edit:src/a.go"})
	prompt := func(sess string) string {
		out, _ := execCerneStdin(t, promptJSON(t, sess, projDir, promptSymptom), "hook", "prompt-notes")
		return out
	}
	if got := toolCall(t, bashJSON(t, "s", projDir, "echo > src/a.go")); !strings.Contains(got, "N-0001") {
		t.Fatalf("the file:\n%s", got)
	}
	if got := prompt("other"); !strings.Contains(got, "N-0001") {
		t.Fatalf("the prompt brings it to who has not had it:\n%s", got)
	}
	if got := prompt("s"); strings.Contains(got, "N-0001") {
		t.Errorf("repeated at the prompt:\n%s", got)
	}
}

// A note another agent of the session marks while this call is answered is not
// taken for one this answer carries: the file still shows it.
//
// F-0823 crit. 6
func TestShellWriteIgnoresAParallelMark(t *testing.T) {
	projDir, _, _ := fileProject(t, []string{"Keep a short", "edit:src/a.go"})
	real := commandBlock
	t.Cleanup(func() { commandBlock = real })
	commandBlock = func(cacheDir, repoDir, projDir, sess, agent, command, suffix string) (string, []string, []string) {
		block, notes, caveats := real(cacheDir, repoDir, projDir, sess, agent, command, suffix)
		if err := app.MarkNotesSeen(cacheDir, sess, []string{"N-0001"}); err != nil { // the other agent
			t.Error(err)
		}
		return block, notes, caveats
	}
	got := toolCall(t, subagent(t, bashJSON(t, "s", projDir, "echo > src/a.go"), "sub1"))
	if !strings.Contains(got, "N-0001") {
		t.Errorf("taken for shown by this answer: %q", got)
	}
}
