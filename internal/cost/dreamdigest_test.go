package cost

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// dreamLine is one synthetic transcript line.
func dreamWrite(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func dreamAge(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// F-0618 crit. 1
func TestProjectSessions_MainAndWorktreeFoldersWithinTheWindow(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	recent, old := now.Add(-24*time.Hour), now.Add(-30*24*time.Hour)
	const slug = "-w-proj"
	main := filepath.Join(root, "projects", slug, "aaaa.jsonl")
	wt := filepath.Join(root, "projects", slug+"--claude-worktrees-feat-x", "bbbb.jsonl")
	stale := filepath.Join(root, "projects", slug, "cccc.jsonl")
	other := filepath.Join(root, "projects", "-w-proj-other", "dddd.jsonl")
	lookalike := filepath.Join(root, "projects", slug+"-sibling", "eeee.jsonl")
	for _, p := range []string{main, wt, stale, other, lookalike} {
		dreamWrite(t, p, `{"type":"user"}`)
		dreamAge(t, p, recent)
	}
	dreamAge(t, stale, old)

	got := ProjectSessions([]string{root, filepath.Join(root, "missing")}, slug, now.AddDate(0, 0, -7))
	var ids []string
	for _, s := range got {
		ids = append(ids, s.ID)
	}
	if want := []string{"aaaa", "bbbb"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("sessions = %v, want %v (main + worktree folders, in the window, no other project)", ids, want)
	}
	if got[0].Path != main {
		t.Fatalf("path = %q, want %q", got[0].Path, main)
	}
}

// F-0618 crit. 1
func TestDigestSession_TypedSpeechAndFailedToolCalls(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	longErr := strings.Repeat("e", 400)
	dreamWrite(t, path,
		`{"type":"user","timestamp":"2026-12-10T10:00:00Z","message":{"content":"run the tests please"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"make test"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"`+longErr+`"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"ls"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":"file.txt"}]}}`,
		`{"type":"user","isMeta":true,"message":{"content":"skill expansion nobody typed"}}`,
		`{"type":"user","message":{"content":[{"type":"text","text":"use go test instead"}]}}`,
		`{"type":"user","isSidechain":true,"message":{"content":"a subagent prompt"}}`,
	)
	d, err := DigestSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"run the tests please", "use go test instead"}; !reflect.DeepEqual(d.Typed, want) {
		t.Fatalf("typed = %q, want %q (tool output and harness text are not speech)", d.Typed, want)
	}
	if len(d.Failures) != 1 || d.Failures[0].Command != "make test" || d.Failures[0].Error != longErr[:200] {
		t.Fatalf("failures = %+v, want the one failed Bash call with its first 200 error characters", d.Failures)
	}
}

// F-0618 crit. 1: the agent's last text reply of each turn enters the digest,
// whole (the pass cuts it after redacting it): the agent can conclude something
// (a document that does not exist) with no tool call failing.
func TestDigestSession_LastAgentReplyOfEachTurn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	long := "I couldn't read docs/ARCHITECTURE.md because it doesn't exist. " + strings.Repeat("x", 500)
	dreamWrite(t, path,
		`{"type":"user","message":{"content":"read docs/ARCHITECTURE.md and add Peek"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Looking for the doc first."}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls docs"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":""}]}}`,
		`{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"a subagent's report"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"`+long+`"}]}}`,
		`{"type":"user","message":{"content":"keep the change small"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Understood."}]}}`,
		`{"type":"user","message":{"content":"thanks"}}`,
	)
	d, err := DigestSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{long, "Understood."}; !reflect.DeepEqual(d.Replies, want) {
		t.Fatalf("replies = %q, want %q (the last reply of each turn, whole; a subagent's text and a turn with no reply are left out)", d.Replies, want)
	}
}

// F-0618 crit. 1: a user line is read as the person's or a tool's even when a
// nested field of it holds the bytes of an assistant line.
func TestDigestSession_UserLineWithNestedAssistantType(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	dreamWrite(t, path,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"make itest"}}]}}`,
		`{"type":"user","toolUseResult":{"type":"assistant"},"message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"schema not migrated"}]}}`,
		`{"type":"user","toolUseResult":{"type":"assistant"},"message":{"content":"run make migrate first"}}`,
	)
	d, err := DigestSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Failures) != 1 || d.Failures[0].Error != "schema not migrated" {
		t.Fatalf("failures = %+v, want the failed make itest", d.Failures)
	}
	if want := []string{"run make migrate first"}; !reflect.DeepEqual(d.Typed, want) {
		t.Fatalf("typed = %q, want %q", d.Typed, want)
	}
}
