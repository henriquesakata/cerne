package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

const leftOutOne = "Left out (they did not serve the delivered cards that got them in the same context): N-0001. All of them: cerne context F-0001 --all\n"

// F-0743 crit. 1, 3, 6: the package leaves the noise note out, says which, why
// and how to get all, in text and in a new JSON field; it is not logged as
// delivered, and --all is the package as it was.
func TestContextLeftOut(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	sharedComponent(t, repoDir, id, 4, "N-0001")

	out := mustCerne(t, "context", id, "--dir", projDir)
	if !strings.Contains(out, leftOutOne) || strings.Contains(out, "[c] N-0001") || strings.Count(out, "[c] ") != 3 {
		t.Fatalf("out:\n%s", out)
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	if strings.Contains(string(raw), `"note":"N-0001"`) || !strings.Contains(string(raw), `"note":"N-0002"`) {
		t.Fatalf("log:\n%s", raw)
	}

	var p struct {
		Items   []app.ContextItem `json:"items"`
		LeftOut []app.LeftOut     `json:"left_out"`
	}
	if err := json.Unmarshal([]byte(mustCerne(t, "context", id, "--json", "--dir", projDir)), &p); err != nil {
		t.Fatal(err)
	}
	want := app.LeftOut{ID: "N-0001", Title: "Rule 1", Why: "the delivered cards that got them in the same context"}
	if len(p.Items) != 3 || len(p.LeftOut) != 1 || p.LeftOut[0] != want {
		t.Fatalf("json: %+v", p)
	}

	all, err := app.TaskContext(repoDir, id, app.DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustCerne(t, "context", id, "--all", "--dir", projDir); got != all.Text() || !strings.Contains(got, "[c] N-0001") {
		t.Fatalf("--all:\n%s\nwant:\n%s", got, all.Text())
	}
	if got := mustCerne(t, "context", id, "--all", "--json", "--dir", projDir); strings.Contains(got, "left_out") {
		t.Fatalf("--all has left_out:\n%s", got)
	}
}

// F-0743 crit. 3: the line names ten ids and counts the rest, and a package
// emptied by the cut does not say that nothing informs the card.
func TestContextLeftOutNamesTenOfAnEmptiedPackage(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	sharedComponent(t, repoDir, id, 12, "N-0001", "N-0002", "N-0003", "N-0004", "N-0005", "N-0006",
		"N-0007", "N-0008", "N-0009", "N-0010", "N-0011", "N-0012")
	out := mustCerne(t, "context", id, "--dir", projDir)
	if !strings.Contains(out, "N-0009, N-0010 and 2 more. All of them: cerne context F-0001 --all\n") || strings.Contains(out, "(empty:") {
		t.Fatalf("out:\n%s", out)
	}
}

// F-0743 crit. 7: a delivery log that cannot be read cuts nothing.
func TestContextLeftOutUnreadableLog(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	sharedComponent(t, repoDir, id, 2, "N-0001")
	log := filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson")
	_ = os.Remove(log)
	if err := os.Mkdir(log, 0o755); err != nil {
		t.Fatal(err)
	}
	if out := mustCerne(t, "context", id, "--dir", projDir); !strings.Contains(out, "[c] N-0001") || strings.Contains(out, "Left out") {
		t.Fatalf("out:\n%s", out)
	}
}
