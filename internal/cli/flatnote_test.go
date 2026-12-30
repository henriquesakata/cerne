package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0776 crit. 3: backfill-roles names a model with no weights.
func TestBackfillRolesNamesModelWithNoWeights(t *testing.T) {
	projDir, _ := backfillProject(t, domain.StateImplemented)
	root := os.Getenv("CLAUDE_CONFIG_DIR")
	writeTranscript(t, root, "sess-1/subagents/agent-z.jsonl",
		`{"type":"user","timestamp":"2026-11-01T10:03:30Z","sessionId":"sess-1","isSidechain":true,"agentId":"z","message":{"role":"user","content":"Leia /tmp/a.md"}}`,
		costLine("2026-11-01T10:04:00Z", "m9", "model-a", "z", 1, 1, 1, 1),
		`{"type":"assistant","timestamp":"2026-11-01T10:04:01Z","sessionId":"sess-1","isSidechain":true,"agentId":"z","message":{"id":"m9","role":"assistant","content":[{"type":"text","text":"Ok.\n\nVEREDITO: A"}]}}`)
	out, err := execCerne(t, "cost", "backfill-roles", "--dir", projDir)
	if err != nil || !strings.Contains(out, "flat weights for model-a: no weights in the model catalog") {
		t.Errorf("%v\n%s", err, out)
	}
}

// F-0776 crit. 3: what a `claude -p` result leaves unnamed is said, by usage
// and by judge-pack, and judge-pack names the models with no weights outside
// the judge's folder.
func TestUsageAndJudgePackSayWhatIsFlat(t *testing.T) {
	transcript := filepath.Join(t.TempDir(), "u.json")
	body := `{"type":"result","usage":{"output_tokens":20},"modelUsage":{"model-a":{"outputTokens":10},"claude-sonnet-5-5":{"outputTokens":5}}}`
	if err := os.WriteFile(transcript, []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const named, rest = "flat weights for model-a: no weights in the model catalog", "flat weights for the tokens no model is named for"
	out, err := execCerne(t, "gauntlet", "usage", transcript)
	if err != nil || !strings.Contains(out, named) || !strings.Contains(out, rest) {
		t.Errorf("usage: %v\n%s", err, out)
	}
	fixDraw(t, "A")
	projDir, _, _, _ := judgeFixture(t, judgeSpecPT)
	files, _, _ := judgeFiles(t, 1)
	dir := filepath.Join(t.TempDir(), "judge")
	out, err = execCerne(t, append([]string{"gauntlet", "judge-pack", "F-0001", "--out", dir, "--dir", projDir,
		"--ours-usage", transcript, "--bar-usage", transcript}, files...)...)
	if err != nil || !strings.Contains(out, named) || !strings.Contains(out, rest) {
		t.Errorf("judge-pack: %v\n%s", err, out)
	}
	if req, _ := os.ReadFile(filepath.Join(dir, "request.md")); strings.Contains(string(req), "model-a") {
		t.Errorf("the request names a model:\n%s", req)
	}
}

// F-0776 crit. 3: the knowledge stats name a model with no weights.
func TestStatsKnowledgeNamesModelWithNoWeights(t *testing.T) {
	projDir := knowledgeFixture(t)
	ctx, err := resolveProject(projDir)
	if err != nil {
		t.Fatal(err)
	}
	stampWith(t, ctx.repoDir, "F-0002", "model-a")
	out := mustCerne(t, "stats", "--knowledge", "--dir", projDir)
	if !strings.Contains(out, "flat weights for model-a: no weights in the model catalog") {
		t.Errorf("text:\n%s", out)
	}
}

// stampWith stamps id's result with one token spent by model.
func stampWith(t *testing.T, repoDir, id, model string) {
	t.Helper()
	c := cost.Counters{Output: 1}
	body, err := cost.Stamp("# "+id+"\n\n## Resultado\n\nOk.\n", cost.Report{ID: id, Counters: c, Messages: 1, Sessions: 1,
		ByModel: map[string]cost.Counters{model: c}})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repoDir, "content", "features", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
