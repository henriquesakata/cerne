package app

import (
	"encoding/json"
	"fmt"
	"github.com/henriquesakata/cerne/internal/domain"
	"os"
	"path/filepath"
	"slices"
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

// F-0614 crit. 5
func TestWorkCostsListsTheClosedWorksOfThePeriod(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 12, 0, 0, 0, time.UTC) }
	secs := int64(125)
	save := func(id string, state domain.WorkState, closed time.Time, refs []string, c *store.WorkCost) {
		t.Helper()
		if c != nil {
			c.MeasuredAt = closed
		}
		if err := store.SaveWork(repoDir, store.Work{ID: id, Title: "Work " + id, State: state, Actor: "agent:x", Refs: refs,
			CreatedAt: closed.Add(-time.Hour), UpdatedAt: closed, Cost: c}); err != nil {
			t.Fatal(err)
		}
	}
	save("W-0001", domain.WorkDone, day(3), nil, &store.WorkCost{Input: 1, Output: 9, Weighted: 100, ActiveSeconds: &secs})
	save("W-0002", domain.WorkAbandoned, day(5), []string{"F-0001", "F-0002"}, &store.WorkCost{Input: 2, Output: 8, Weighted: 50})
	save("W-0003", domain.WorkDone, day(4), nil, &store.WorkCost{Unmeasured: "no tokens found"})
	save("W-0004", domain.WorkDone, day(6), nil, nil)                                      // closed before the cost was recorded
	save("W-0005", domain.WorkDone, day(6), []string{"F-0001"}, nil)                       // counted on a feature
	save("W-0006", domain.WorkDone, day(20), nil, &store.WorkCost{Weighted: 7, Output: 1}) // outside the period
	save("W-0007", domain.WorkActive, day(6), nil, nil)                                    // still open
	rep, err := WorkCosts(repoDir, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, w := range rep.Works {
		ids = append(ids, w.ID)
	}
	if strings.Join(ids, ",") != "W-0002,W-0003,W-0001" {
		t.Fatalf("works = %v, want newest first W-0002,W-0003,W-0001", ids)
	}
	if rep.Closed != 4 || rep.Measured != 2 || rep.Weighted != 150 || rep.Tokens != 20 || rep.ActiveSeconds != 125 {
		t.Fatalf("totals = %+v", rep)
	}
	w := rep.Works[2]
	if w.Title != "Work W-0001" || w.Actor != "agent:x" || w.State != "done" || w.Tokens != 10 || *w.ActiveSeconds != 125 ||
		w.StartedAt != day(3).Add(-time.Hour).Format(time.RFC3339) || w.EndedAt != day(3).Format(time.RFC3339) {
		t.Fatalf("row = %+v", w)
	}
	if rep.Works[1].Unmeasured != "no tokens found" || rep.Works[0].State != "abandoned" || len(rep.Works[0].Refs) != 2 {
		t.Fatalf("rows = %+v", rep.Works[:2])
	}
}

// F-0614 crit. 1: the close of a handoff is an explicit close too — the origin
// work keeps the cost of the session that did its part.
func TestHandoffCloseRecordsTheOriginsCost(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	a, err := StartWork(repoDir, projDir, "Investigar falha do push", nil, "agent:x", false, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	workCostFixture(t, repoDir, a.ID, "sess-a")
	if _, err := HandoffWork(repoDir, projDir, a.ID, "brief", "rodar a suíte", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := StartWork(repoDir, projDir, "Investigar falha do push", nil, "agent:y", false, nil, a.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := store.LoadWork(repoDir, a.ID)
	if got.State != domain.WorkDone || got.Cost == nil || got.Cost.Unmeasured != "" || got.Cost.Output != 40 {
		t.Fatalf("origin = %s, cost %+v; want done with the session's 40 output tokens", got.State, got.Cost)
	}
}

// F-0614 crit. 5: a recorded cost dates its work — a later write to the closed
// work (its UpdatedAt) neither moves its end nor its place in the period.
func TestWorkCostsDatesAWorkByItsMeasuredAt(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 12, 0, 0, 0, time.UTC) }
	for id, w := range map[string]struct{ measured, updated time.Time }{
		"W-0001": {day(5), day(25)}, // touched after the period: still in it, ended day 5
		"W-0002": {day(25), day(5)}, // measured after the period: out
	} {
		if err := store.SaveWork(repoDir, store.Work{ID: id, Title: id, State: domain.WorkDone, CreatedAt: day(1), UpdatedAt: w.updated,
			Cost: &store.WorkCost{Output: 1, Weighted: 5, MeasuredAt: w.measured}}); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := WorkCosts(repoDir, day(1), day(10))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Works) != 1 || rep.Works[0].ID != "W-0001" || rep.Works[0].EndedAt != day(5).Format(time.RFC3339) {
		t.Fatalf("works = %+v, want only W-0001 ended at its MeasuredAt", rep.Works)
	}
}

// copilotCostFixture binds the Copilot session folder to entity with one user
// call (premium 3) under a throwaway Copilot home.
func copilotCostFixture(t *testing.T, repoDir, entity, folder string) {
	t.Helper()
	home := t.TempDir()
	old := CopilotCostRoots
	CopilotCostRoots = func() []string { return []string{home} }
	t.Cleanup(func() { CopilotCostRoots = old })
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	line := fmt.Sprintf(`{"type":"session.usage_record","timestamp":"%s","data":{"usage":{"model":"model-a","initiator":"user","inputTokens":100,"outputTokens":10,"cacheReadTokens":40,"cacheWriteTokens":20,"reasoningTokens":0,"cost":3,"accounting":{"usageId":"u-%s"}}}}`,
		t0.Format(time.RFC3339Nano), folder)
	dir := filepath.Join(home, "session-state", folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cost.AppendBind(filepath.Dir(repoDir), cost.Bind{Session: folder, Entity: entity, Harness: cost.HarnessCopilot, TS: t0.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
}

// F-0629 crit. 13
func TestMeasureWorkCostRecordsPremium(t *testing.T) { // F-0629 crit. 13
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar falha no Copilot", nil, "agent:x", false, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	copilotCostFixture(t, repoDir, w.ID, "cp-session")
	if _, err := FinishWork(repoDir, projDir, w.ID, "ok", false, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := store.LoadWork(repoDir, w.ID)
	c := got.Cost
	if c == nil || c.Unmeasured != "" || c.PremiumRequests == nil || *c.PremiumRequests != 3 {
		t.Fatalf("cost = %+v", c)
	}
	if c.Input != 40 || c.CacheCreation != 20 || c.CacheRead != 40 || c.Output != 10 {
		t.Fatalf("counters = %+v", c)
	}

	// A work with only Claude Code sessions has no premium key at all.
	w2, err := StartWork(repoDir, projDir, "Investigar outra falha", nil, "agent:x", false, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	workCostFixture(t, repoDir, w2.ID, "sess-1")
	if _, err := FinishWork(repoDir, projDir, w2.ID, "ok", false, ""); err != nil {
		t.Fatal(err)
	}
	got, _ = store.LoadWork(repoDir, w2.ID)
	raw, _ := json.Marshal(got.Cost)
	if got.Cost == nil || got.Cost.PremiumRequests != nil || strings.Contains(string(raw), "premium") {
		t.Fatalf("Claude-only cost carries a premium: %s", raw)
	}
}

// F-0629 crit. 13
func TestImplementedOwesStampsCopilotCard(t *testing.T) { // F-0629 crit. 13
	repoDir, _, _ := newFeatureBackend(t)
	old := CostRoots
	CostRoots = func() []string { return []string{t.TempDir()} }
	t.Cleanup(func() { CostRoots = old })
	now := time.Now().UTC()
	card := func(id string) store.Feature {
		f := store.Feature{ID: id, Title: id, State: domain.StateImplemented, CreatedAt: now, UpdatedAt: now}
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := card("F-0001")
	copilotCostFixture(t, repoDir, f.ID, "cp-session")
	cmds, problem := ImplementedOwes(repoDir, f, false)
	if problem != nil || len(cmds) == 0 || cmds[0] != "cerne cost F-0001 --stamp" {
		t.Fatalf("cmds = %v, problem %v", cmds, problem)
	}

	// A card bound under another harness still owes no stamp (B-0053).
	g := card("F-0002")
	if err := cost.AppendBind(filepath.Dir(repoDir), cost.Bind{Session: "o", Entity: g.ID, Harness: "other", TS: now.Add(-11 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if cmds, problem := ImplementedOwes(repoDir, g, false); problem != nil || slices.Contains(cmds, "cerne cost F-0002 --stamp") {
		t.Fatalf("other harness: cmds = %v, problem %v", cmds, problem)
	}
}

// codexCostFixture binds the Codex session to entity with one response under a
// throwaway Codex home.
func codexCostFixture(t *testing.T, repoDir, entity, session string) {
	t.Helper()
	home := t.TempDir()
	old := CodexCostRoots
	CodexCostRoots = func() []string { return []string{home} }
	t.Cleanup(func() { CodexCostRoots = old })
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	u := `{"input_tokens":100,"cached_input_tokens":40,"cache_write_input_tokens":0,"output_tokens":10,"reasoning_output_tokens":0,"total_tokens":110}`
	line := fmt.Sprintf(`{"timestamp":"%s","type":"token_usage_record","payload":{"turn_id":"t1","response_id":"resp-%s","usage":%s,"thread_token_usage":%s}}`, t0.Format(time.RFC3339Nano), session, u, u)
	dir := filepath.Join(home, "sessions", "2026", "12", "21")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-2026-12-21T10-00-00-"+session+".jsonl"), []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cost.AppendBind(filepath.Dir(repoDir), cost.Bind{Session: session, Entity: entity, Harness: cost.HarnessCodex, TS: t0.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
}

func TestMeasureWorkCostReadsCodex(t *testing.T) { // F-0669 crit. 4
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar falha no Codex", nil, "agent:x", false, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	codexCostFixture(t, repoDir, w.ID, "cx-session")
	if _, err := FinishWork(repoDir, projDir, w.ID, "ok", false, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := store.LoadWork(repoDir, w.ID)
	c := got.Cost
	if c == nil || c.Unmeasured != "" || c.Input != 60 || c.CacheRead != 40 || c.Output != 10 || c.PremiumRequests != nil {
		t.Fatalf("cost = %+v", c)
	}
}

func TestImplementedOwesStampsCodexCard(t *testing.T) { // F-0669 crit. 4
	repoDir, _, _ := newFeatureBackend(t)
	old := CostRoots
	CostRoots = func() []string { return []string{t.TempDir()} }
	t.Cleanup(func() { CostRoots = old })
	now := time.Now().UTC()
	f := store.Feature{ID: "F-0001", Title: "F-0001", State: domain.StateImplemented, CreatedAt: now, UpdatedAt: now}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	codexCostFixture(t, repoDir, f.ID, "cx-session")
	cmds, problem := ImplementedOwes(repoDir, f, false)
	if problem != nil || len(cmds) == 0 || cmds[0] != "cerne cost F-0001 --stamp" {
		t.Fatalf("cmds = %v, problem %v", cmds, problem)
	}
}

// F-0706 crit. 7: each row carries the weighted total by model, as recorded on
// the work; a work with no measure or no split carries none.
func TestWorkCostsCarriesTheWeightedByModel(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	at := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for id, c := range map[string]*store.WorkCost{
		"W-0001": {Weighted: 150, ByModel: map[string]float64{"claude-opus-5-5": 100, "claude-sonnet-5": 50}},
		"W-0002": {Weighted: 10},
		"W-0003": {Unmeasured: "no tokens found"},
	} {
		c.MeasuredAt = at
		if err := store.SaveWork(repoDir, store.Work{ID: id, Title: "Work " + id, State: domain.WorkDone, Actor: "agent:x", CreatedAt: at, UpdatedAt: at, Cost: c}); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := WorkCosts(repoDir, at.AddDate(0, 0, -1), at)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]float64{}
	for _, w := range rep.Works {
		got[w.ID] = w.WeightedByModel
	}
	if got["W-0001"]["claude-opus-5-5"] != 100 || got["W-0001"]["claude-sonnet-5"] != 50 || got["W-0002"] != nil || got["W-0003"] != nil {
		t.Fatalf("weighted by model = %v", got)
	}
}

// F-0706 crit. 6: the report names every model of the project's works, in the
// order each was first recorded, whatever the period, so a colour can follow it.
func TestWorkCostsNamesTheModelsInFirstUseOrder(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	at := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for i, by := range []map[string]float64{{"model-c": 1}, {"model-b": 1, "model-a": 1, "unknown": 1}, {"model-c": 1, "model-d": 1}} {
		id := fmt.Sprintf("W-%04d", i+1)
		end := at.AddDate(0, 0, i)
		if err := store.SaveWork(repoDir, store.Work{ID: id, Title: "Work " + id, State: domain.WorkDone, Actor: "agent:x", CreatedAt: end, UpdatedAt: end,
			Cost: &store.WorkCost{Weighted: 2, ByModel: by, MeasuredAt: end}}); err != nil {
			t.Fatal(err)
		}
	}
	// a work of one feature is that card's cost: its model takes no place here
	if err := store.SaveWork(repoDir, store.Work{ID: "W-0009", Title: "Of a card", State: domain.WorkDone, Actor: "agent:x", Refs: []string{"F-0001"}, CreatedAt: at, UpdatedAt: at,
		Cost: &store.WorkCost{Weighted: 1, ByModel: map[string]float64{"model-0": 1}, MeasuredAt: at}}); err != nil {
		t.Fatal(err)
	}
	rep, err := WorkCosts(repoDir, at.AddDate(0, 0, 2), at.AddDate(0, 0, 2))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"model-c", "model-a", "model-b", "model-d"}; !slices.Equal(rep.Models, want) || len(rep.Works) != 1 {
		t.Fatalf("models = %v, want %v (%d works)", rep.Models, want, len(rep.Works))
	}
}
