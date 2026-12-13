package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/store"
)

// workCostFixture binds session sess to work id with a two-message transcript
// (counters 10/20/30/40 in total, one model) under a throwaway Claude root.
func workCostFixture(t *testing.T, repoDir, id, sess string) {
	t.Helper()
	root := t.TempDir()
	old := CostRoots
	CostRoots = func() []string { return []string{root} }
	t.Cleanup(func() { CostRoots = old })
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	var lines []string
	for i, u := range [][4]int64{{4, 8, 12, 16}, {6, 12, 18, 24}} {
		raw, _ := json.Marshal(map[string]any{
			"type": "assistant", "timestamp": t0.Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano), "sessionId": sess,
			"requestId": fmt.Sprintf("r%d", i),
			"message": map[string]any{"id": fmt.Sprintf("m%d", i), "model": "claude-opus-5-5", "usage": map[string]any{
				"input_tokens": u[0], "cache_creation_input_tokens": u[1], "cache_read_input_tokens": u[2], "output_tokens": u[3]}},
		})
		lines = append(lines, string(raw))
	}
	p := filepath.Join(root, "projects", "-tmp-p", sess+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cost.AppendBind(filepath.Dir(repoDir), cost.Bind{Session: sess, Entity: id, Harness: cost.HarnessClaudeCode, TS: t0.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
}

// F-0614 crit. 1, 3
func TestFinishWorkRecordsCostOnTheWork(t *testing.T) {
	for _, abandon := range []bool{false, true} {
		repoDir, projDir, _ := newFeatureBackend(t)
		w, err := StartWork(repoDir, projDir, "Investigar falha do push", nil, "agent:x", false, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		workCostFixture(t, repoDir, w.ID, "sess-1")
		before := commitCount(t, repoDir)
		out, err := FinishWork(repoDir, projDir, w.ID, "ok", abandon, "no longer needed")
		if err != nil {
			t.Fatal(err)
		}
		if got := commitCount(t, repoDir); got != before+1 {
			t.Fatalf("abandon=%v: close made %d commits, want 1", abandon, got-before)
		}
		got, _ := store.LoadWork(repoDir, w.ID)
		c := got.Cost
		if c == nil || c.Unmeasured != "" {
			t.Fatalf("abandon=%v: cost = %+v, want measured", abandon, c)
		}
		if c.Input != 10 || c.CacheCreation != 20 || c.CacheRead != 30 || c.Output != 40 {
			t.Fatalf("counters = %+v", c)
		}
		if c.Weighted <= 0 || c.ByModel["claude-opus-5-5"] != c.Weighted || c.MeasuredAt.IsZero() || c.ActiveSeconds == nil {
			t.Fatalf("cost incomplete: %+v", c)
		}
		if !strings.HasPrefix(out.CostLine, "cost recorded: ") || !strings.Contains(out.CostLine, "tokens") || !strings.Contains(out.CostLine, "active") {
			t.Fatalf("CostLine = %q", out.CostLine)
		}
	}
}

// F-0614 crit. 1
func TestFinishWorkOfASingleFeatureWorkRecordsNoCost(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	f, err := CreateFeature(repoDir, projDir, "Feature base", "", "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	w, err := StartWork(repoDir, projDir, "Trabalhar na feature", []string{f.ID}, "agent:x", false, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	workCostFixture(t, repoDir, w.ID, "sess-1")
	out, err := FinishWork(repoDir, projDir, w.ID, "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := store.LoadWork(repoDir, w.ID)
	if got.Cost != nil || out.CostLine != "" {
		t.Fatalf("a work counted on a feature must not record cost: %+v / %q", got.Cost, out.CostLine)
	}
}

// F-0614 crit. 2, 3
func TestFinishWorkWithoutAMeasureRecordsUnmeasured(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	old := CostRoots
	CostRoots = func() []string { return []string{t.TempDir()} }
	t.Cleanup(func() { CostRoots = old })
	w, err := StartWork(repoDir, projDir, "Pesquisar alternativas", nil, "agent:x", false, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := FinishWork(repoDir, projDir, w.ID, "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := store.LoadWork(repoDir, w.ID)
	c := got.Cost
	if c == nil || c.Unmeasured == "" || c.Input+c.CacheCreation+c.CacheRead+c.Output != 0 || c.Weighted != 0 {
		t.Fatalf("cost = %+v, want an explicit unmeasured", c)
	}
	if !strings.HasPrefix(out.CostLine, "cost not measured: ") || !strings.Contains(out.CostLine, c.Unmeasured) {
		t.Fatalf("CostLine = %q", out.CostLine)
	}
}

// B-0057: the idempotent done neither measures nor writes again.
func TestFinishWorkTwiceKeepsTheFirstCost(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w, _ := StartWork(repoDir, projDir, "Pesquisar X", nil, "agent:x", false, nil, "")
	workCostFixture(t, repoDir, w.ID, "sess-1")
	if _, err := FinishWork(repoDir, projDir, w.ID, "", false, ""); err != nil {
		t.Fatal(err)
	}
	first, _ := store.LoadWork(repoDir, w.ID)
	out, err := FinishWork(repoDir, projDir, w.ID, "", false, "")
	if err != nil || !out.AlreadyDone || out.CostLine != "" {
		t.Fatalf("second done = %+v, %v", out, err)
	}
	again, _ := store.LoadWork(repoDir, w.ID)
	if again.Cost == nil || !again.Cost.MeasuredAt.Equal(first.Cost.MeasuredAt) {
		t.Fatalf("cost rewritten: %+v vs %+v", again.Cost, first.Cost)
	}
}
