package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/models"
	"github.com/henriquesakata/cerne/internal/stats"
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
	const named, rest = "flat weights for model-a: no weights in the model catalog", "flat weights for every record: one has tokens no model is named for"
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

// F-0776 crit. 6: one record not covered by its split puts every row of the
// table in the flat sum, and a record with tokens left over is flat whole.
func TestUsageRowsHoldOneSum(t *testing.T) {
	write := func(body string) string {
		p := filepath.Join(t.TempDir(), "u.json")
		if err := os.WriteFile(p, []byte(body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const usage = `{"type":"result","usage":{"input_tokens":1000,"output_tokens":1000}`
	sonnet := write(usage + `,"modelUsage":{"claude-sonnet-5-5":{"inputTokens":1000,"outputTokens":1000}}}`)
	unnamed := write(usage + `}`)
	smaller := write(usage + `,"modelUsage":{"claude-sonnet-5-5":{"inputTokens":500},"claude-haiku-5-5":{"outputTokens":10}}}`)
	for _, paths := range [][]string{{sonnet, unnamed}, {sonnet, smaller}} {
		out, err := execCerne(t, append([]string{"gauntlet", "usage"}, paths...)...)
		if err != nil || strings.Count(out, "weighted=6000 ") != 2 {
			t.Errorf("usage: %v\n%s", err, out)
		}
	}
	out, err := execCerne(t, "gauntlet", "usage", smaller)
	if err != nil || !strings.Contains(out, "weighted=6000 ") {
		t.Errorf("one record: %v\n%s", err, out)
	}
	fixDraw(t, "A")
	projDir, _, _, _ := judgeFixture(t, judgeSpecPT)
	files, _, _ := judgeFiles(t, 1)
	dir := filepath.Join(t.TempDir(), "judge")
	if out, err := execCerne(t, append([]string{"gauntlet", "judge-pack", "F-0001", "--out", dir, "--dir", projDir,
		"--ours-usage", sonnet, "--bar-usage", unnamed}, files...)...); err != nil {
		t.Fatalf("judge-pack: %v\n%s", err, out)
	}
	req, _ := os.ReadFile(filepath.Join(dir, "request.md"))
	if strings.Count(string(req), "| 6000 |") != 2 || strings.Contains(string(req), "0,5") {
		t.Errorf("request:\n%s", req)
	}
}

// F-0776 crit. 9: the header speaks for the weekly series; a marker summed by
// the models' weights has them listed whatever the series did.
func TestProcessHeaderSpeaksForTheSeries(t *testing.T) {
	var out strings.Builder
	renderProcessFormula(&out, stats.ProcessReport{OldSum: true, Markers: []stats.MarkerReport{{}},
		Weights: []models.ModelWeights{{Model: "claude-sonnet-5-5"}}})
	for _, want := range []string{"weekly series", "claude-sonnet-5-5"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("header lacks %q:\n%s", want, out.String())
		}
	}
}

// F-0776 crit. 6: 'cerne cost <id>' says when its total is in the old sum.
func TestCostSaysTheOldTotal(t *testing.T) {
	var out strings.Builder
	renderWeighted(&out, cost.Report{Weighted: 5000, OldSum: true})
	if !strings.Contains(out.String(), "flat weights: not every token is split by model") {
		t.Errorf("output:\n%s", out.String())
	}
}
