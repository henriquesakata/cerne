package cli

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0806 crit. 8: both forms of import apply what waits before their first
// write, and write nothing when they cannot.
func TestImportAppliesTheQueueFirst(t *testing.T) {
	forms := map[string]func(t *testing.T, projDir string) []string{
		"scan": func(t *testing.T, projDir string) []string {
			writeTree(t, projDir, importFixtureFiles())
			return []string{"import", "--yes", "--dir", projDir}
		},
		"agent": func(t *testing.T, projDir string) []string {
			writeTree(t, projDir, frigateTree())
			writeAgentPlan(t, projDir, gabaritoPlan)
			return []string{"import", "--agent", "--ingest", "--yes", "--dir", projDir}
		},
	}
	for name, setup := range forms {
		t.Run(name, func(t *testing.T) {
			projDir, origin, repoDir := setupProject(t)
			if out, err := execCerne(t, "work", "start", "Trabalho", "--dir", projDir); err != nil {
				t.Fatalf("work start: %v\n%s", err, out)
			}
			args := setup(t, projDir)
			if _, err := app.EnqueueWorkLog(repoDir, projDir, "W-0001", "", "waiting entry", time.Now()); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(origin, origin+".away"); err != nil {
				t.Fatal(err)
			}
			out, err := execCerne(t, args...)
			if err == nil || !strings.Contains(err.Error(), "queued") {
				t.Fatalf("import with the queue held = %v\n%s", err, out)
			}
			if fs, _ := store.LoadAllFeatures(repoDir); len(fs) != 0 {
				t.Fatalf("import wrote %d feature(s) with the queue held", len(fs))
			}
			if err := os.Rename(origin+".away", origin); err != nil {
				t.Fatal(err)
			}
			if out, err := execCerne(t, args...); err != nil {
				t.Fatalf("import: %v\n%s", err, out)
			}
			log, err := exec.Command("git", "-C", origin, "log", "--reverse", "--format=%s", "main").Output()
			if err != nil {
				t.Fatal(err)
			}
			entry, imported := strings.Index(string(log), "cerne: log #1"), strings.Index(string(log), "cerne: import")
			if entry < 0 || imported < entry {
				t.Fatalf("want the queued entry committed before the import:\n%s", log)
			}
		})
	}
}
