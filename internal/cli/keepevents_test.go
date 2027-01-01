package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// garbleKeepingStamp overwrites every event file with text that does not
// decode, keeping its size and time: a read of the files after this fails.
func garbleKeepingStamp(t *testing.T, repoDir string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(repoDir, "events", "*.ndjson"))
	if err != nil || len(files) == 0 {
		t.Fatalf("event files: %v, %v", files, err)
	}
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, bytes.Repeat([]byte("x"), int(info.Size())), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
	}
}

// F-0822 crit. 7: cerne show reads the event log several times and decodes it
// once: from the second read on the files on disk no longer decode.
func TestOneShotCommandDecodesTheEventLogOnce(t *testing.T) {
	projDir, _, repoDir := setupGitProject(t)
	if out, err := execCerne(t, "feature", "new", "one", "--context", "why it is here", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	reads := 0
	count := lockCount
	t.Cleanup(func() { lockCount = count })
	lockCount = func() uint64 { // asked before each read of the log
		if reads++; reads == 2 {
			garbleKeepingStamp(t, repoDir)
		}
		return 0
	}
	root := Root()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	if err := Execute(root, []string{"show", "F-0001", "--dir", projDir}); err != nil {
		t.Fatalf("show: %v\n%s", err, out.String())
	}
	if reads < 2 {
		t.Fatalf("the log was read %d times:\n%s", reads, out.String())
	}
}

// F-0822 crit. 7: the commands that stay up beside other writers keep nothing;
// one that runs and ends does.
func TestLongRunningCommandsDoNotKeepTheEventLog(t *testing.T) {
	dir, asked := t.TempDir(), false
	count := lockCount
	t.Cleanup(func() { lockCount = count })
	lockCount = func() uint64 { asked = true; return 0 } // asked only by a kept read
	for _, c := range []struct {
		args []string
		keep bool
	}{
		{[]string{"mcp"}, false},
		{[]string{"--verbose", "mcp", "--read-only"}, false},
		{[]string{"ui", "--port", "1"}, false},
		{[]string{"serve"}, false},
		{[]string{"next", "F-0001"}, true},
		{[]string{"feature", "complete", "F-0001"}, true},
	} {
		asked = false
		release := keepEvents(Root(), c.args)
		_, err := store.ReadEvents(dir)
		release()
		if err != nil || asked != c.keep {
			t.Errorf("%v: keeps %v, want %v (%v)", c.args, asked, c.keep, err)
		}
	}
}

// F-0822 crit. 7: a backend lock taken between two reads makes the second one
// read the log again, even when its files kept their size and time.
func TestALockTakenMakesAKeptCommandReadTheLogAgain(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	if err := store.AppendEvent(dir, domain.Event{EntityID: "N-0001", Type: "note.added", At: at}); err != nil {
		t.Fatal(err)
	}
	defer keepEvents(Root(), []string{"next"})()
	read := func() string {
		t.Helper()
		events, err := store.ReadEvents(dir)
		if err != nil || len(events) != 1 {
			t.Fatalf("%v, %v", events, err)
		}
		return events[0].Type
	}
	read()
	file := filepath.Join(dir, "events", "2026-01.ndjson")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, bytes.Replace(data, []byte("note.added"), []byte("note.edits"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if typ := read(); typ != "note.added" {
		t.Fatalf("read again with nothing moved: %s", typ)
	}
	if err := gitback.WithLock(filepath.Join(t.TempDir(), "repo.lock"), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if typ := read(); typ != "note.edits" {
		t.Fatalf("after a lock: %s", typ)
	}
}

// F-0822 crit. 7: an event of another clone that reaches this one in the middle
// of a feature complete counts in its decision.
func TestCompleteCountsAnEventThatArrivesMeanwhile(t *testing.T) {
	for name, arrives := range map[string]bool{"no event": false, "the critic's pass": true} {
		t.Run(name, func(t *testing.T) {
			projDir, _, repoDir, args := completeFixture(t, false)
			// this bar owes one recorded pass of the critic, and nobody here recorded it
			writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "## Verificação\n\nBarra: só o crítico (sem referência)\nMétodo: m\nSaída: s\n"))
			writeDoc(t, repoDir, "F-0001", "result.md", realDoc("F-0001", "## Gauntlet\n\nBarra: só o crítico (sem referência)\nAchados do crítico: passada 1, nenhum major.\n"))
			commitBackend(t, repoDir)
			if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
				t.Fatalf("pull: %v\n%s", err, out)
			}
			reads := 0
			count := lockCount
			t.Cleanup(func() { lockCount = count })
			lockCount = func() uint64 { // asked before each read of the log
				if reads++; reads == 2 && arrives {
					if err := app.AppendCriticPass(repoDir, "F-0001", gauntlet.CriticPass{N: 1}); err != nil {
						t.Error(err)
					}
					commitBackend(t, repoDir) // as a pull lands it: the reset under the lock drops what has no commit
				}
				return count()
			}
			root := Root()
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			err := Execute(root, args)
			if (err == nil) != arrives || reads < 2 {
				t.Errorf("after %d reads: %v\n%s", reads, err, out.String())
			}
		})
	}
}
