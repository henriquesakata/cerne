package verbs_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0781 crit. 4: a chat tool's cerne is not one the card's agent waited for.
func TestRunMarksItsChildBackground(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the child is a script")
	}
	env := newProject(t)
	seen := filepath.Join(t.TempDir(), "seen")
	env.Bin = filepath.Join(t.TempDir(), "cerne")
	script := "#!/bin/sh\nprintf %s \"$" + project.BackgroundEnv + "\" > '" + seen + "'\n"
	if err := os.WriteFile(env.Bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	res := run(t, env, "status", "")
	if got, err := os.ReadFile(seen); err != nil || string(got) != "1" {
		t.Fatalf("child mark = %q, %v (run = %+v), want 1", got, err, res)
	}
}
