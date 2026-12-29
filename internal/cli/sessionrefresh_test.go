package cli

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

type refreshCall struct{ projDir, repoDir string }

// stubSessionRefresh records each spawn instead of forking, answering err.
func stubSessionRefresh(t *testing.T, err error) *[]refreshCall {
	t.Helper()
	var calls []refreshCall
	old := startSessionRefresh
	startSessionRefresh = func(projDir, repoDir string) error {
		calls = append(calls, refreshCall{projDir, repoDir})
		return err
	}
	t.Cleanup(func() { startSessionRefresh = old })
	return &calls
}

// blockSessionRefresh keeps a real cerne from starting the detached refresh of
// projDir: with a directory where its log goes, the spawn gives up (fail-open).
// Nobody waits on that process, so it would still be writing in the cache when
// the test's TempDir is removed (B-0180).
func blockSessionRefresh(t *testing.T, projDir string) {
	t.Helper()
	cacheDir, err := project.CacheDirAt(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(sessionRefreshLogPath(filepath.Join(cacheDir, "repo")), 0o755); err != nil {
		t.Fatal(err)
	}
}

// F-0575 crit. 1 and 7: both session-start points fire the detached refresh
// once, for this project and its clone; the subagent point never does.
func TestSessionRefreshFiresOnSessionStart(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	calls := stubSessionRefresh(t, nil)

	if out, err := execCerneStdin(t, sessionStartJSON(t, "sess-a", projDir), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatalf("session-start: %v\n%s", err, out)
	}
	if len(*calls) != 1 {
		t.Fatalf("session-start spawned %d refreshes, want 1", len(*calls))
	}
	got := (*calls)[0]
	if realPath(got.projDir) != realPath(projDir) || realPath(got.repoDir) != realPath(repoDir) {
		t.Fatalf("refresh of %+v, want project %s and clone %s", got, projDir, repoDir)
	}

	// A session that never consumed a session start: the point is the gate,
	// not "first call of this session" (critic C3).
	if out, err := execCerneStdin(t, sessionStartJSON(t, "sess-sub", projDir), "hook", "channel", "--point", "subagent"); err != nil {
		t.Fatalf("subagent: %v\n%s", err, out)
	}
	if len(*calls) != 1 {
		t.Fatalf("the subagent point spawned a refresh (%d calls)", len(*calls))
	}

	if out, err := execCerneStdin(t, hookJSON(t, "sess-b", projDir, "", nil, nil), "hook", "session-context", "--format", "codex"); err != nil {
		t.Fatalf("session-context: %v\n%s", err, out)
	}
	if len(*calls) != 2 {
		t.Fatalf("session-context spawned %d refreshes in all, want 2", len(*calls))
	}
}

// F-0575 crit. 2: a spawn that fails changes neither the hook's output nor
// its exit status.
func TestSessionRefreshSpawnFailureFailsOpen(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	run := func() string {
		out, err := execCerneStdin(t, sessionStartJSON(t, "sess-a", projDir), "hook", "channel", "--point", "session-start")
		if err != nil {
			t.Fatalf("session-start: %v\n%s", err, out)
		}
		return out
	}
	stubSessionRefresh(t, nil)
	ok := run()
	stubSessionRefresh(t, errors.New("fork failed"))
	if failed := run(); failed != ok {
		t.Fatalf("a failed spawn changed the output\nok:\n%q\nfailed:\n%q", ok, failed)
	}
}

// F-0575 crit. 1: the child never holds the hook's streams — no stdin, and
// stdout and stderr go to the log beside the clone — so the harness reading
// the hook's output is not kept waiting on the child.
func TestSessionRefreshCmdDetachesStreams(t *testing.T) {
	dir := t.TempDir()
	log, err := os.Create(filepath.Join(dir, "repo.refresh.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	c := sessionRefreshCmd("/usr/local/bin/cerne", "/proj", log)
	if c.Stdin != nil || c.Stdout != log || c.Stderr != log {
		t.Fatalf("streams: stdin %v stdout %v stderr %v; want nil and the log twice", c.Stdin, c.Stdout, c.Stderr)
	}
	if want := []string{"/usr/local/bin/cerne", "hook", "refresh-clone", "--dir", "/proj"}; !slices.Equal(c.Args, want) {
		t.Fatalf("args = %q, want %q", c.Args, want)
	}
	if got := sessionRefreshLogPath("/cache/demo/repo"); got != "/cache/demo/repo.refresh.log" {
		t.Fatalf("log path = %q", got)
	}
}

// checkoutFiles is every file of the project checkout that a refresh must not
// write: the .docs projection, the docs.lock pin and the installed skills.
func checkoutFiles(t *testing.T, projDir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, root := range []string{".docs", "docs.lock", filepath.Join(".claude", "skills")} {
		_ = filepath.WalkDir(filepath.Join(projDir, root), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				t.Fatal(rerr)
			}
			files[p] = string(b)
			return nil
		})
	}
	return files
}

// F-0575 crit. 4 and 6: two machines on one backend. A teammate pushes a note;
// on machine B, after the refresh its session start runs (here run in the
// foreground, as the detached child would), the first prompt on the subject
// already shows the note — no cerne command in between — and the project
// checkout is byte for byte what it was.
func TestSessionRefreshTwoMachines(t *testing.T) {
	projDir, origin, _ := setupProject(t)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir()) // machine B: its own clone and index
	if out, err := execCerne(t, "search", "qualquer", "--dir", projDir); err != nil {
		t.Fatalf("machine B search (clones and indexes): %v\n%s", err, out)
	}
	pushTeammateNote(t, origin, "N-0001", "Rotação da chave zebrafinch do gateway")
	gitback.ResetSyncMarks() // B last synced more than 60 s ago
	prompt := promptJSON(t, "sess-b", projDir, "como faço a rotação da chave zebrafinch?")
	if out, _ := execCerneStdin(t, prompt, "hook", "prompt-notes"); strings.Contains(out, "N-0001") {
		t.Fatalf("fixture: the note reached B before any refresh:\n%s", out)
	}
	before := checkoutFiles(t, projDir)
	if len(before) == 0 {
		t.Fatal("fixture: empty checkout, nothing to compare")
	}

	if out, err := execCerne(t, "hook", "refresh-clone", "--dir", projDir); err != nil || out != "" {
		t.Fatalf("refresh-clone: %v %q, want silent exit 0", err, out)
	}

	out, err := execCerneStdin(t, promptJSON(t, "sess-b2", projDir, "como faço a rotação da chave zebrafinch?"), "hook", "prompt-notes")
	if err != nil || !strings.Contains(out, "N-0001") || !strings.Contains(out, "zebrafinch") {
		t.Fatalf("first prompt after the session-start refresh misses the teammate's note: %v\n%s", err, out)
	}
	if after := checkoutFiles(t, projDir); !maps.Equal(after, before) {
		t.Fatalf("the refresh wrote to the project checkout:\nbefore %d files, after %d", len(before), len(after))
	}
}

// F-0575 crit. 1 and 2 (critic C2): the real spawn returns while the child is
// still running — a Run() or a Wait() would hold the session start for the
// whole fetch. The child here sleeps 5 s; the hook must be back long before.
func TestSessionRefreshDoesNotWaitForChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the slow child is a shell script")
	}
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	marker := filepath.Join(t.TempDir(), "child-done")
	slow := filepath.Join(t.TempDir(), "slow-cerne")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nsleep 5\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := sessionRefreshExe
	sessionRefreshExe = func() (string, error) { return slow, nil }
	t.Cleanup(func() { sessionRefreshExe = old })

	start := time.Now()
	if out, err := execCerneStdin(t, sessionStartJSON(t, "sess-a", projDir), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatalf("session-start: %v\n%s", err, out)
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("session start took %v: it waited for the 5 s child", d)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the child had already finished: the hook waited for it")
	}
	if _, err := os.Stat(sessionRefreshLogPath(repoDir)); err != nil {
		t.Fatalf("the spawn left no log beside the clone: %v", err)
	}
}
