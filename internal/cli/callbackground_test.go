package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0781 crit. 4: every cerne this cli leaves running, or runs for itself,
// carries the background mark.
func TestSpawnedCerneIsMarkedBackground(t *testing.T) {
	log, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	mark := project.BackgroundEnv + "=1"
	for name, c := range map[string]*exec.Cmd{
		"compile":       backgroundCompileCmd("/x/cerne", "/p", log),
		"refresh-clone": sessionRefreshCmd("/x/cerne", "/p", log),
		"refresh-base":  baseRefreshCmd("/x/cerne", "/p", "base", log),
	} {
		if !slices.Contains(c.Env, mark) {
			t.Errorf("%s is spawned without %s", name, mark)
		}
	}
	if runtime.GOOS == "windows" {
		return // the reexec needs a script
	}
	exe := filepath.Join(t.TempDir(), "cerne")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho \"bg=$"+project.BackgroundEnv+"\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	cmd := Root()
	cmd.SetOut(&out)
	if err := reexecFiles(cmd, exe, t.TempDir()); err != nil || !strings.Contains(out.String(), "bg=1") {
		t.Errorf("update --files-only child = %q, %v, want bg=1", out.String(), err)
	}
}

// F-0781 crit. 1: the line of a marked process says so.
func TestCallLogMarksBackgroundProcess(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Chdir(projDir)
	if _, _, err := execRecorded(t, "brief"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(project.BackgroundEnv, "1")
	if _, _, err := execRecorded(t, "brief"); err != nil {
		t.Fatal(err)
	}
	got := callLog(t, filepath.Dir(repoDir))
	if len(got) != 2 || got[0].Background || !got[1].Background {
		t.Fatalf("lines = %+v, want only the second marked", got)
	}
}
