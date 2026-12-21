package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
)

const codexSentinel = "F0669-SENTINEL-NAO-VAZAR"

// codexRecord is one synthetic token_usage_record line.
func codexRecord(ts, response string, in, cached, out int) string {
	u := fmt.Sprintf(`{"input_tokens":%d,"cached_input_tokens":%d,"cache_write_input_tokens":0,"output_tokens":%d,"reasoning_output_tokens":0,"total_tokens":%d}`, in, cached, out, in+out)
	return fmt.Sprintf(`{"timestamp":"%s","type":"token_usage_record","payload":{"turn_id":"t1","response_id":"%s","usage":%s,"thread_token_usage":%s}}`, ts, response, u, u)
}

// codexSession writes a rollout for session under a fresh CODEX_HOME (the
// first call sets it) and binds the session to entity at ts, as a Codex bind.
func codexSession(t *testing.T, repoDir, session, entity, ts string, lines ...string) {
	t.Helper()
	home := os.Getenv("CODEX_HOME")
	if !strings.HasSuffix(home, "codex-home") {
		home = filepath.Join(t.TempDir(), "codex-home")
		t.Setenv("CODEX_HOME", home)
	}
	dir := filepath.Join(home, "sessions", "2026", "11", "01")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	head := []string{
		`{"timestamp":"2026-11-01T10:00:00Z","type":"session_meta","payload":{"id":"` + session + `","session_id":"` + session + `","cli_version":"0.169.0","base_instructions":{"text":"` + codexSentinel + `"}}}`,
		`{"timestamp":"2026-11-01T10:00:01Z","type":"turn_context","payload":{"turn_id":"t1","model":"model-a","effort":"high"}}`,
		`{"timestamp":"2026-11-01T10:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"` + codexSentinel + `"}}`,
	}
	p := filepath.Join(dir, "rollout-2026-11-01T10-00-00-"+session+".jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(append(head, lines...), "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		t.Fatal(err)
	}
	if err := cost.AppendBind(filepath.Dir(repoDir), cost.Bind{Session: session, Entity: entity, Harness: cost.HarnessCodex, TS: at}); err != nil {
		t.Fatal(err)
	}
}

func TestCostTextCodexBlock(t *testing.T) { // F-0669 crit. 4
	projDir, repoDir := costProject(t, domain.StateInDevelopment)
	codexSession(t, repoDir, "019b0000-0000-7000-8000-0000000000a1", "F-0001", "2026-11-01T10:01:00Z",
		codexRecord("2026-11-01T10:00:40Z", "r0", 10, 0, 1),
		codexRecord("2026-11-01T10:02:30Z", "r1", 100, 40, 10),
		codexRecord("2026-11-01T10:02:40Z", "r2", 50, 10, 5))
	out, err := execCerne(t, "cost", "--dir", projDir)
	if err != nil {
		t.Fatalf("cost: %v\n%s", err, out)
	}
	for _, want := range []string{
		"tokens from the Claude Code transcripts and the Codex rollouts (rollout-*.jsonl) of the sessions recorded in the ledger",
		"Codex session tokens (observed counts, unit: tokens; Codex reports no money value and cerne infers none): 1 session(s)\n",
		"  rollouts: 2026/11/01/rollout-2026-11-01T10-00-00-019b0000-0000-7000-8000-0000000000a1.jsonl\n",
		"  totals that disagree with the responses read: 019b0000-0000-7000-8000-0000000000a1\n", // the synthetic totals are not cumulative
		"  not measured: the Codex sessions (time is measured from Claude Code transcripts)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("text lacks %q:\n%s", want, out)
		}
	}
	for _, banned := range []string{"$", "USD", "R$", "price", codexSentinel} {
		if strings.Contains(out, banned) {
			t.Errorf("output contains %q:\n%s", banned, out)
		}
	}
	raw, err := execCerne(t, "cost", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var r map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &r); err != nil || r["codex"] == nil || strings.Contains(raw, codexSentinel) || strings.Contains(raw, `"copilot"`) {
		t.Fatalf("json: %v\n%s", err, raw)
	}
	plain, _ := costProject(t, domain.StateInDevelopment)
	if raw, err = execCerne(t, "cost", "--json", "--dir", plain); err != nil || strings.Contains(raw, `"codex"`) {
		t.Fatalf("Claude-only JSON has a codex key: %v\n%s", err, raw)
	}
}
