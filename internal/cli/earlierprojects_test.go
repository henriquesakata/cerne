package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// sharedSession is one Claude Code session that works in two projects of one
// cache root, as a machine has them.
type sharedSession struct {
	t          *testing.T
	transcript string
}

// say appends a prompt and one reply of tokens input tokens, dated now.
func (s sharedSession) say(tokens int) {
	s.t.Helper()
	now := func() string { return time.Now().UTC().Format(time.RFC3339Nano) }
	f, err := os.OpenFile(s.transcript, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		s.t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintf(f, `{"type":"user","timestamp":%q,"sessionId":"both","message":{"role":"user","content":"go"}}`+"\n", now())
	fmt.Fprintf(f, `{"type":"assistant","timestamp":%q,"sessionId":"both","requestId":"r%d","message":{"id":"m%d","model":"claude-opus-5-5","usage":{"input_tokens":%d}}}`+"\n", now(), tokens, tokens, tokens)
}

// open runs `work start` in projDir and the bind hook over it; it returns what
// the hook told the agent.
func (s sharedSession) open(projDir, title, flag string) (id, told string) {
	s.t.Helper()
	out := stdoutOf(s.t, "work", "start", title, "--dir", projDir)
	stdin := hookJSON(s.t, "both", projDir, "Bash",
		map[string]any{"command": fmt.Sprintf("cerne work start %q %s", title, flag)}, map[string]any{"stdout": out})
	told, err := execCerneStdin(s.t, stdin, "hook", "bind-work")
	if err != nil {
		s.t.Fatalf("bind-work: %v\n%s", err, told)
	}
	return strings.Fields(out)[0], told
}

// done closes id and returns the input tokens `work done` recorded on it.
func (s sharedSession) done(projDir, repoDir, id string) int64 {
	s.t.Helper()
	mustCerne(s.t, "work", "done", id, "--dir", projDir)
	w, err := store.LoadWork(repoDir, id)
	if err != nil || w.Cost == nil {
		s.t.Fatalf("work %s: %+v, %v", id, w, err)
	}
	return w.Cost.Input
}

// secondProject inits another project in the cache root of the first.
func secondProject(t *testing.T, firstRepo string) (projDir, repoDir string) {
	t.Helper()
	projDir = t.TempDir()
	if out, err := execInit(t, "--name", "other", "--backend", newOrigin(t), "--dir", projDir); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if err := project.SetSetting(projDir, "git.local_backend_ok", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	return projDir, filepath.Join(filepath.Dir(filepath.Dir(firstRepo)), "other", "repo")
}

// The ledger is per project: a second project cannot tell which earlier turns
// the first one holds, so it does not take them, and says so.
func TestEarlierTurnsNotTakenAcrossProjects(t *testing.T) { // B-0191
	for _, flagFirst := range []bool{false, true} {
		t.Run(fmt.Sprint("flag first ", flagFirst), func(t *testing.T) {
			dirA, _, repoA := setupProject(t)
			dirB, repoB := secondProject(t, repoA)
			root := filepath.Join(t.TempDir(), "claude")
			t.Setenv("CLAUDE_CONFIG_DIR", root)
			t.Setenv("CLAUDECODE", "1")
			t.Setenv("CLAUDE_CODE_SESSION_ID", "both")
			t.Setenv("CERNE_SESSION", "both")
			if err := os.MkdirAll(filepath.Join(root, "projects", "-p"), 0o755); err != nil {
				t.Fatal(err)
			}
			s := sharedSession{t, filepath.Join(root, "projects", "-p", "both.jsonl")}
			first, second, firstRepo, secondRepo := dirA, dirB, repoA, repoB
			firstFlag, secondFlag := "", "--earlier-turns"
			if flagFirst {
				first, second, firstRepo, secondRepo = dirB, dirA, repoB, repoA
				firstFlag, secondFlag = "--earlier-turns", ""
			}
			s.say(1000)
			s.say(100)
			id1, told1 := s.open(first, "Investigate the first thing", firstFlag)
			s.say(10)
			got1 := s.done(first, firstRepo, id1)
			s.say(1)
			id2, told2 := s.open(second, "Review another unrelated subject", secondFlag)
			got2 := s.done(second, secondRepo, id2)

			// The first one opened takes what came before it only when asked.
			want1 := int64(110)
			if flagFirst {
				want1 = 1110
			}
			if got1 != want1 || got2 != 1 {
				t.Fatalf("first = %d, second = %d, want %d and 1 (transcript: 1111)", got1, got2, want1)
			}
			const note = "the earlier turns were not included"
			if strings.Contains(told2, note) == flagFirst || strings.Contains(told1, note) {
				t.Fatalf("note: first hook %q, second hook %q", told1, told2)
			}
		})
	}
}
