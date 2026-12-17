package hooks

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// F-0640 crit. 2 and 4: the Node tests of the extension run with a fake
// joinSession. CI has node; a laptop without it skips.
func TestCopilotWakeExtensionNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not installed on CI: criteria 2 and 4 would go unproven")
		}
		t.Skip("node not installed")
	}
	ext, err := filepath.Abs("assets/copilot-wake.mjs")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--test", "testdata/copilot_wake_test.mjs")
	cmd.Env = append(os.Environ(), "CERNE_WAKE_TEST=1", "CERNE_WAKE_EXT="+ext)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("node --test failed: %v\n%s", err, out.String())
	}
}

// F-0640 crit. 2: the registry name ties the Node file to the Go reader.
func TestCopilotWakeExtensionNamesTheRegistry(t *testing.T) {
	if !strings.Contains(string(copilotWakeExtension), `"`+CopilotWakeRegistry+`"`) {
		t.Fatalf("the embedded extension does not name %q", CopilotWakeRegistry)
	}
}
