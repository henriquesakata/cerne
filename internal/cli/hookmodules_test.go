package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// F-0775 crit. 4, 5: in a project with two or more modules the creation
// commands of the session-start rules name them, through Claude Code's script
// run against a real binary and through the binary's own session-context; with
// fewer the rules stay as they are.
//
// B-0180: no process of the test outlives it (blockSessionRefresh).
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
			blockSessionRefresh(t, projDir)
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

// F-0775 crit. 4, 5: module-rules gives the rules back byte for byte, final
// newlines included, and on a pipe that never sends a byte it ends with no
// output, which the script reads as "keep your text" (F-0157).
func TestModuleRulesStdin(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("CLAUDE_PROJECT_DIR", projDir)
	const rules = "cerne project rules\n- one — two\n\n\n."
	if out, err := execCerneStdin(t, rules, "hook", "module-rules"); err != nil || out != rules {
		t.Fatalf("module-rules = %q, %v; want the input back", out, err)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	swapStdinBody(t, r)
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old })
	done := make(chan string, 1)
	go func() {
		out, _ := execCerne(t, "hook", "module-rules")
		done <- out
	}()
	select {
	case out := <-done:
		if out != "" {
			t.Fatalf("silent pipe printed %q", out)
		}
	case <-time.After(time.Minute): // a hang, not a speed budget
		t.Fatal("module-rules hung on a silent pipe")
	}
}
