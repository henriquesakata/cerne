package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// scriptStart is the Claude Code session start of projDir as it happens: the
// real script run against a real binary.
func scriptStart(t *testing.T, bin, projDir string) string {
	t.Helper()
	script := exec.Command("bash", filepath.Join("..", "hooks", "assets", "cerne-register-reminder.sh"))
	script.Stdin = strings.NewReader(`{"cwd":"` + projDir + `","session_id":"s1","source":"startup"}`)
	script.Env = append(os.Environ(), "PATH="+filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"), "CLAUDE_PROJECT_DIR="+projDir, "HOME="+t.TempDir())
	out, err := script.Output()
	if err != nil {
		t.Fatalf("script: %v\n%s", err, out)
	}
	return string(out)
}

// B-0190: the Claude Code session start names the commands exactly once, in
// whatever mode the project is.
func TestSessionStartScriptNamesCommandsOnce(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	bin := filepath.Join(t.TempDir(), "cerne")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/cerne").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for name, change := range map[string]func(t *testing.T, projDir string){
		"feature flow off": func(t *testing.T, projDir string) {
			if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
				t.Fatal(err)
			}
		},
		"broken .cernerc": func(t *testing.T, projDir string) {
			if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte("[[["), 0o644); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, _ := setupProject(t)
			blockSessionRefresh(t, projDir)
			change(t, projDir)
			if out := scriptStart(t, bin, projDir); strings.Count(out, "(names only)") != 1 {
				t.Errorf("the names are printed %d times:\n%s", strings.Count(out, "(names only)"), out)
			}
		})
	}
}
