package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// F-0775 crit. 4, 5: in a project with two or more modules the creation
// commands of the session-start rules name them, through Claude Code's script
// run against a real binary and through the binary's own session-context; with
// fewer the rules stay as they are.
func TestSessionStartRulesNameModules(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "cerne")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/cerne").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, tc := range []struct {
		name    string
		modules []string
		flag    string
	}{
		{"none", nil, ""},
		{"one", []string{"core"}, ""},
		{"three", []string{"core", "web", "api"}, " --module <core|web|api>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _, _ := setupProject(t, tc.modules...)
			script := exec.Command("bash", filepath.Join("..", "hooks", "assets", "cerne-register-reminder.sh"))
			script.Stdin = strings.NewReader(`{"cwd":"` + projDir + `"}`)
			script.Env = append(os.Environ(), "PATH="+filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"), "CLAUDE_PROJECT_DIR="+projDir, "HOME="+t.TempDir())
			fromScript, err := script.Output()
			if err != nil {
				t.Fatalf("script: %v\n%s", err, fromScript)
			}
			fromBinary, err := execCerneStdin(t, `{"cwd":"`+projDir+`"}`, "hook", "session-context", "--format", "cursor")
			if err != nil {
				t.Fatalf("session-context: %v", err)
			}
			// The cursor envelope is JSON: unescape what the commands quote.
			fromBinary = strings.NewReplacer(`\"`, `"`, `\u003c`, "<", `\u003e`, ">").Replace(fromBinary)
			for path, out := range map[string]string{"script": string(fromScript), "binary": fromBinary} {
				for _, want := range []string{`cerne feature new "<title>"` + tc.flag + ` --file spec.md`, `cerne bug new "<what breaks>"` + tc.flag + ` --context`} {
					if !strings.Contains(out, want) {
						t.Errorf("%s lacks %q:\n%s", path, want, out)
					}
				}
				if got := strings.Count(out, "--module"); tc.flag == "" && got != 0 {
					t.Errorf("%s names --module %d times, want none", path, got)
				}
			}
		})
	}
}
