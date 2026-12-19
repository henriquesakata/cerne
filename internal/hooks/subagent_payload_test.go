package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// F-0668 crit. 1: the SubagentStart script hands `hook envelope` the payload it
// received, by environment (the envelope does not read stdin for it), so the
// size of the block is logged against its session.
func TestSubagentScriptPassesPayload(t *testing.T) {
	dir := t.TempDir()
	rec := filepath.Join(dir, "payload")
	stub := "#!/bin/sh\nif [ \"$2\" = envelope ]; then printf '%s' \"$CERNE_HOOK_PAYLOAD\" > '" + rec + "'; fi\n" +
		"if [ \"$2\" = list ]; then echo '- none'; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "cerne"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := `{"session_id":"s-1","cwd":"/x"}`
	cmd := exec.Command("bash", "assets/cerne-subagent-context.sh")
	cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "HOME=" + t.TempDir()}
	cmd.Stdin = strings.NewReader(payload)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("script: %v\n%s", err, out)
	}
	got, err := os.ReadFile(rec)
	if err != nil {
		t.Fatalf("hook envelope was not called: %v", err)
	}
	if string(got) != payload {
		t.Fatalf("CERNE_HOOK_PAYLOAD = %q, want %q", got, payload)
	}
}
