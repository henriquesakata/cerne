package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0682 crit. 4
func TestContextCmdJSONHasNoFiles(t *testing.T) {
	projDir := contextProject(t)
	deliveredNeighbour(t, projDir, filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo"))
	raw := mustCerne(t, "context", "F-0001", "--json", "--dir", projDir)
	if strings.Contains(raw, `"files"`) || strings.Contains(raw, "omitted_files") {
		t.Fatalf("--json still carries the files keys:\n%s", raw)
	}
}
