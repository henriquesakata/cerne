package compile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// F-0795 crit. 7: cerne's line is not what the delivery says it ships.
func TestResultExcerptSkipsTheMarkedLine(t *testing.T) {
	repo := t.TempDir()
	dir := filepath.Join(repo, "content", "features", "F-0001")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "## Resultado\n\nEntregue.\n\n" + doclang.MarkedTestLine([]int{1, 2}, doclang.PT) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "result.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resultSection(repo, "F-0001"); strings.TrimSpace(got) != "Entregue." {
		t.Errorf("excerpt = %q", got)
	}
}
