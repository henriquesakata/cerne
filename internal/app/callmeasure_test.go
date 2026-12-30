package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/telemetry"
)

// F-0805 crit. 2: a command that runs until someone stops it has no measures:
// its operations are other people's requests.
func TestRecordCallLeavesEndlessUnmeasured(t *testing.T) {
	dir := t.TempDir()
	RecordCall(dir, CallRecord{Command: "ui", Measures: &telemetry.Measures{}})
	RecordCall(dir, CallRecord{Command: "show", Measures: &telemetry.Measures{}})
	raw, err := os.ReadFile(filepath.Join(dir, callLogFile))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 || strings.Contains(lines[0], `"measures"`) || !strings.Contains(lines[1], `"measures"`) {
		t.Errorf("lines = %q", lines)
	}
}
