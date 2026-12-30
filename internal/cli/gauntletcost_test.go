package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// measureCards saves n delivered features whose Gauntlet took 250 of 1000
// tokens.
func measureCards(t *testing.T, repoDir string, n int) {
	t.Helper()
	for i := range n {
		id := fmt.Sprintf("F-09%02d", i)
		if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Measured", State: domain.StateImplemented}); err != nil {
			t.Fatal(err)
		}
		total := cost.Counters{Input: 1000}
		doc, err := cost.Stamp("# t\n", cost.Report{ID: id, Counters: total, Messages: 1,
			ByModel: map[string]cost.Counters{"m": total}, ByRole: map[string]cost.Counters{"critic": {Input: 250}}})
		if err != nil {
			t.Fatal(err)
		}
		writeDoc(t, repoDir, id, "result.md", doc)
	}
	commitBackend(t, repoDir)
}

// gauntletLine is the text cerne settings and cerne init print with n measured
// features.
func gauntletLine(n int) string {
	if n < 3 {
		return fmt.Sprintf("%s(%d of 3 so far).\n", noSampleCost, n)
	}
	return "Gauntlet cost measured in this project (critic + judge): median 250 weighted tokens per feature, 25% of its cost, over 3 delivered features (flat weights: stamps with no split by model).\n"
}

// F-0772 crit. 5
func TestSettingsSayTheGauntletCost(t *testing.T) {
	for _, n := range []int{0, 2, 3} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			measureCards(t, repoDir, n)

			out, err := execCerne(t, "settings", "list", "--dir", projDir)
			if err != nil || !strings.Contains(out, "\n"+gauntletLine(n)) || strings.Index(out, "gates.gauntlet") > strings.Index(out, gauntletLine(n)) {
				t.Errorf("list: %v, want the cost after the table:\n%s", err, out)
			}

			stdout, stderr, err := execCerneSplit(t, "settings", "get", "gates.gauntlet", "--dir", projDir)
			if err != nil || stdout != "on\n" || !strings.Contains(stderr, gauntletLine(n)) {
				t.Errorf("get: %v, stdout %q, stderr %q", err, stdout, stderr)
			}
			if _, stderr, _ := execCerneSplit(t, "settings", "get", "gates.plan", "--dir", projDir); strings.Contains(stderr, "Gauntlet cost") {
				t.Errorf("another key printed the cost: %q", stderr)
			}

			out, err = execCerne(t, "settings", "list", "--json", "--dir", projDir)
			var got struct {
				Settings []any `json:"settings"`
				Cost     struct {
					Features   int            `json:"features"`
					Needed     int            `json:"needed"`
					Share      *float64       `json:"share"`
					CriticOnly map[string]int `json:"critic_only"`
				} `json:"gauntlet_cost"`
			}
			if err != nil || json.Unmarshal([]byte(out), &got) != nil {
				t.Fatalf("list --json: %v\n%s", err, out)
			}
			c := got.Cost
			if len(got.Settings) == 0 || c.Features != n || c.Needed != 3 || (c.Share != nil) != (n == 3) || c.CriticOnly["needed"] != 3 {
				t.Errorf("gauntlet_cost = %+v", c)
			}
		})
	}
}

// F-0772 crit. 5
func TestInitSaysTheGauntletCost(t *testing.T) {
	const off = "Gauntlet is off (light mode). Turn it on in the Settings screen of cerne ui, or run: cerne settings set gates.gauntlet on --scope project — "
	for _, n := range []int{0, 2, 3} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			// A new backend starts in light mode, with no sample yet.
			localBackendEnv(t)
			t.Setenv("CERNE_CACHE_DIR", t.TempDir())
			out, err := execInit(t, "--name", "fresh", "--dir", t.TempDir())
			if err != nil || !strings.Contains(out, off+gauntletLine(0)) {
				t.Fatalf("new project: %v\n%s", err, out)
			}

			// Who joins a backend with a sample reads it, with no off line.
			_, origin, repoDir := setupProject(t)
			measureCards(t, repoDir, n)
			t.Setenv("CERNE_CACHE_DIR", t.TempDir())
			out, err = execInit(t, "--name", "demo", "--backend", origin, "--dir", t.TempDir())
			if err != nil || !strings.Contains(out, gauntletLine(n)) || strings.Contains(out, "Gauntlet is off") {
				t.Fatalf("join: %v\n%s", err, out)
			}
		})
	}
}
