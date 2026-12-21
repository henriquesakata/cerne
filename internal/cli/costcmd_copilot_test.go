package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// copilotCall is one synthetic session.usage_record line (no real text).
func copilotCall(ts, model, initiator, usageID string, in, out int, cost string) string {
	return fmt.Sprintf(`{"type":"session.usage_record","timestamp":"%s","data":{"usage":{"model":"%s","initiator":"%s","inputTokens":%d,"outputTokens":%d,"cacheReadTokens":0,"cacheWriteTokens":0,"reasoningTokens":0,"cost":%s,"accounting":{"usageId":"%s"}}}}`,
		ts, model, initiator, in, out, cost, usageID)
}

// copilotSession writes lines as the Copilot session folder under a fresh
// COPILOT_HOME (the first call sets it) and binds it to entity at ts.
func copilotSession(t *testing.T, repoDir, folder, entity, ts string, lines ...string) {
	t.Helper()
	home := os.Getenv("COPILOT_HOME")
	if !strings.HasSuffix(home, "copilot-home") {
		home = filepath.Join(t.TempDir(), "copilot-home")
		t.Setenv("COPILOT_HOME", home)
	}
	dir := filepath.Join(home, "session-state", folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		t.Fatal(err)
	}
	if err := cost.AppendBind(filepath.Dir(repoDir), cost.Bind{Session: folder, Entity: entity, Harness: cost.HarnessCopilot, TS: at}); err != nil {
		t.Fatal(err)
	}
}

// copilotBoth is costProject plus a Copilot session of F-0001 with a premium
// call before and after its bind, a total that disagrees, another session that
// holds only metrics, and a session left out under another harness.
func copilotBoth(t *testing.T) string {
	t.Helper()
	projDir, repoDir := costProject(t, domain.StateInDevelopment)
	copilotSession(t, repoDir, "cp-1", "F-0001", "2026-11-01T10:01:00Z",
		copilotCall("2026-11-01T10:00:40Z", "model-a", "user", "u-0", 10, 1, "0.5"),
		copilotCall("2026-11-01T10:02:30Z", "model-a", "user", "u-1", 100, 10, "3"),
		copilotCall("2026-11-01T10:02:40Z", "model-b", "agent", "u-2", 50, 5, "3"),
		`{"type":"session.usage_checkpoint","timestamp":"2026-11-01T10:03:00Z","data":{"totalPremiumRequests":9}}`)
	copilotSession(t, repoDir, "cp-2", "F-0001", "2026-11-01T10:01:00Z",
		`{"type":"session.shutdown","timestamp":"2026-11-01T10:04:00Z","data":{"totalPremiumRequests":1,"modelMetrics":{"model-a":{"usage":{"inputTokens":1,"outputTokens":1,"cacheReadTokens":0,"cacheWriteTokens":0}}}}}`)
	if err := cost.AppendBind(filepath.Dir(repoDir), cost.Bind{Session: "elsewhere", Entity: "F-0001", Harness: "other", TS: time.Date(2026, 11, 1, 10, 1, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	return projDir
}

func TestCostTextCopilotBlock(t *testing.T) { // F-0629 crit. 11
	projDir := copilotBoth(t)
	// The entity scope refuses the session left out; the project view names it.
	out, err := execCerne(t, "cost", "--dir", projDir)
	if err != nil {
		t.Fatalf("cost: %v\n%s", err, out)
	}
	for _, want := range []string{
		"tokens from the Claude Code transcripts and the Copilot CLI session logs (events.jsonl) of the sessions recorded in the ledger",
		"Premium requests (GitHub Copilot: a request multiplier, not tokens, not money): 3\n",
		"  by model: model-a 3\n",
		"  unattributed: 0.5\n",
		"  CLI versions without a fixture, read the same way: unknown\n",
		"  totals that disagree with the calls read: cp-1\n",
		"  sessions with metrics but no usage record, nothing counted: cp-2\n",
		"  not measured: the Copilot sessions (time is measured from Claude Code transcripts)\n",
		"Left out (bound under another harness; cost reads Claude Code transcripts, Copilot CLI session logs and Codex rollouts only): elsewhere",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("project text lacks %q:\n%s", want, out)
		}
	}
	for _, banned := range []string{"$", "USD", "price", "cost_usd"} {
		if strings.Contains(out, banned) {
			t.Errorf("output contains %q:\n%s", banned, out)
		}
	}
	if !strings.Contains(out, "Time (agent's active time") {
		t.Errorf("the Claude Code time is gone:\n%s", out)
	}

	// --json: the copilot key, apart from the counters.
	raw, err := execCerne(t, "cost", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var r map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &r); err != nil || r["copilot"] == nil {
		t.Fatalf("no copilot key: %v\n%s", err, raw)
	}
	plain, _ := costProject(t, domain.StateInDevelopment)
	raw, err = execCerne(t, "cost", "--json", "--dir", plain)
	if err != nil || strings.Contains(raw, `"copilot"`) {
		t.Fatalf("Claude-only JSON has a copilot key: %v\n%s", err, raw)
	}
}

func TestCostTextCopilotOnly(t *testing.T) { // F-0629 crit. 11
	projDir, _, repoDir := setupProject(t)
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "Feature F-0001", State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	copilotSession(t, repoDir, "cp-1", "F-0001", "2026-11-01T10:01:00Z",
		`{"type":"session.start","timestamp":"2026-11-01T10:00:00Z","data":{"copilotVersion":"1.0.128"}}`,
		copilotCall("2026-11-01T10:02:30Z", "model-a", "user", "u-1", 100, 10, "0.1"),
		copilotCall("2026-11-01T10:02:40Z", "model-a", "user", "u-2", 100, 10, "0.2"))
	out, err := execCerne(t, "cost", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("cost: %v\n%s", err, out)
	}
	for _, want := range []string{
		"F-0001: tokens from the Copilot CLI session logs (events.jsonl) of the sessions recorded in the ledger",
		"Premium requests (GitHub Copilot: a request multiplier, not tokens, not money): 0.3\n", // never 0.30000000000000004
		"Time: not measured (time is measured from Claude Code transcripts; the Copilot sessions are not timed)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("text lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "CLI versions without") || strings.Contains(out, "Claude Code transcripts and") {
		t.Errorf("text names what it did not read:\n%s", out)
	}
}

func TestRenderRollupShowsCopilotPremiumOnlyWhenPositive(t *testing.T) { // F-0629 crit. 12
	total := cost.Counters{Input: 1}
	r := cost.Report{Children: &cost.Rollup{Stamped: []string{"F-0002"}, CopilotPremium: 2.5}, Total: &total}
	var b strings.Builder
	renderRollup(&b, r)
	if !strings.Contains(b.String(), "Copilot premium requests (a request multiplier, not tokens, not money): 2.5") {
		t.Errorf("rollup lacks the premium:\n%s", b.String())
	}
	r.Children.CopilotPremium = 0
	b.Reset()
	renderRollup(&b, r)
	if strings.Contains(b.String(), "premium") {
		t.Errorf("premium shown at zero:\n%s", b.String())
	}
}

func TestCostTextsNameBothHarnesses(t *testing.T) { // F-0629 crit. 14
	cmd := newCostCmd()
	line := completeStampLine("F-0001", stampOutcome{}, errors.Join(cost.ErrUnsupportedHarness, errors.New("codex")), false)
	var left strings.Builder
	renderCost(&left, cost.Report{ID: "F-0001", Sessions: 1, OtherHarness: []string{"s"}, ByModel: map[string]cost.Counters{}})
	for name, text := range map[string]string{
		"ErrUnsupportedHarness": cost.ErrUnsupportedHarness.Error(),
		"Short":                 cmd.Short,
		"Long":                  cmd.Long,
		"Left out":              left.String(),
		"complete warning":      line,
	} {
		if !strings.Contains(text, "Claude Code") || !strings.Contains(text, "Copilot") || !strings.Contains(text, "Codex") { // F-0669 crit. 4
			t.Errorf("%s does not name every harness: %q", name, text)
		}
		if strings.Contains(text, "Claude Code transcripts"+" only") {
			t.Errorf("%s still reads only Claude Code: %q", name, text)
		}
	}
	if !strings.Contains(cmd.Long, "Copilot premium requests are shown apart: a request multiplier, never tokens or money") {
		t.Errorf("Long does not say the premium is apart: %q", cmd.Long)
	}
	if got := cost.ErrTranscriptsUnreadable.Error(); got != "cannot read the session transcripts" {
		t.Errorf("ErrTranscriptsUnreadable = %q", got)
	}
}
