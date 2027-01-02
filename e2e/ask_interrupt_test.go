package e2e_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// F-0828 crit. 4: Ctrl-C while the model is answering leaves the query logged,
// writes no answer record and ends the built binary by the signal.
func TestAskInterruptedWritesNoAnswerRecord(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGINT to send on Windows")
	}
	bin := filepath.Join(t.TempDir(), "cerne")
	if out, err := exec.Command("go", "build", "-o", bin, "../cmd/cerne").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	proj := compileOnPushProject(t, "")
	started := filepath.Join(t.TempDir(), "started")
	fake := filepath.Join(t.TempDir(), "claude")
	script := fmt.Sprintf("#!/bin/sh\necho $$ > %s.tmp && mv %s.tmp %s\nexec sleep 60\n", started, started, started)
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	appendToFile(t, filepath.Join(proj, ".cernerc"), fmt.Sprintf("\n[llm]\nmode = \"claude-cli\"\nclaude_bin = %q\n", fake))

	cmd := exec.Command(bin, "ask", "o que faz o motor?", "--dir", proj)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Wait for the fake to be running: a condition, not a time assertion.
	var pid []byte
	for i := 0; i < 1200 && len(pid) == 0; i++ {
		pid, _ = os.ReadFile(started)
		time.Sleep(50 * time.Millisecond)
	}
	t.Cleanup(func() {
		if n, err := strconv.Atoi(strings.TrimSpace(string(pid))); err == nil {
			_ = syscall.Kill(n, syscall.SIGKILL)
		}
	})
	if len(pid) == 0 {
		_ = cmd.Process.Kill()
		t.Fatal("the fake CLI never started")
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGINT {
		t.Errorf("ended with %v, want the SIGINT signal", err)
	}
	logs := func(name string) string {
		paths, _ := filepath.Glob(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "*", name))
		var s string
		for _, p := range paths {
			raw, _ := os.ReadFile(p)
			s += string(raw)
		}
		return s
	}
	if q := logs("querylog.ndjson"); !strings.Contains(q, "o que faz o motor?") {
		t.Errorf("query log = %q, want the question", q)
	}
	if a := logs("answerlog.ndjson"); a != "" {
		t.Errorf("answer log = %q, want none", a)
	}
}
