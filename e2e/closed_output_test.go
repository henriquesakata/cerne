//go:build !windows

package e2e_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
)

// cerneClosedOutput runs cerne as a process whose stdout and stderr are a pipe
// nobody reads, as after `cerne … 2>&1 | head -1`, and returns how it ended.
func cerneClosedOutput(t *testing.T, limit time.Duration, args ...string) (err error, timedOut bool) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	defer w.Close()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	c := exec.CommandContext(ctx, self, args...)
	c.Env = append(os.Environ(), "CERNE_TEST_RUN_CLI=1")
	c.Stdout, c.Stderr = w, w
	err = c.Run()
	return err, ctx.Err() != nil
}

// B-0161: a command that writes finishes the write when nobody reads its
// output; the progress lines come before the commit and used to kill it.
func TestWriteSurvivesAClosedOutput(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	origin := filepath.Join(t.TempDir(), "origin.git")
	if err := gitback.InitBare(origin); err != nil {
		t.Fatal(err)
	}
	proj := t.TempDir()
	mustCerne(t, "init", "--docs-language", "pt-BR", "--name", "Demo", "--backend", origin, "--dir", proj)
	mustCerne(t, "note", "new", "Nota", "--dir", proj)
	mustCerne(t, "pull", "--dir", proj)
	const edited = "---\ncerne_id: N-0001\n---\n\n# Nota\n\nEditada.\n"
	if err := os.WriteFile(filepath.Join(proj, ".docs", "current", "notes", "N-0001-nota.md"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	if err, _ := cerneClosedOutput(t, time.Minute, "push", "--dir", proj); err != nil {
		t.Errorf("push with a closed output: %v", err)
	}
	verify := filepath.Join(t.TempDir(), "verify")
	if err := gitback.Clone(origin, verify); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(verify, "content", "notes", "N-0001.md")); got != edited {
		t.Errorf("the edit did not reach the backend: %q", got)
	}
}

// B-0161: a command that runs until it is stopped still ends when its reader
// leaves. The raised --interval is what makes this wait print.
func TestEndlessCommandEndsWithItsReader(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	origin := filepath.Join(t.TempDir(), "origin.git")
	if err := gitback.InitBare(origin); err != nil {
		t.Fatal(err)
	}
	proj := t.TempDir()
	mustCerne(t, "init", "--docs-language", "pt-BR", "--name", "Demo", "--backend", origin, "--dir", proj)
	mustCerne(t, "feature", "new", "Feature A", "--context", "ctx de teste", "--dir", proj)
	err, timedOut := cerneClosedOutput(t, 20*time.Second, "feature", "wait", "F-0001", "--for", "done", "--interval", "1s", "--dir", proj)
	if timedOut || err == nil {
		t.Errorf("feature wait outlived its reader: %v", err)
	}
}
