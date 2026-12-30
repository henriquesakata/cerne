package cost

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/models"
)

// F-0776 crit. 2: a transcript's usage comes split by the model that spent it,
// in every form ReadUsage takes, so each part is weighed by its own weights.
func TestReadUsageSplitsByModel(t *testing.T) {
	msg := func(id, model string, in int64) string {
		return tmsg{ts: at(1), id: id, req: "r" + id, model: model, c: cc(in, 0, 0, 0)}.line("s")
	}
	const result = `{"type":"result","usage":{"input_tokens":30},"modelUsage":{` +
		`"claude-opus-5-5":{"inputTokens":30},"claude-haiku-5-5":{"inputTokens":2}}}`
	for name, tc := range map[string]struct {
		lines string
		want  map[string]Counters
	}{
		"session messages": {msg("1", "claude-opus-5-5", 10) + "\n" + msg("2", "claude-sonnet-5-5", 20),
			map[string]Counters{"claude-opus-5-5": cc(10, 0, 0, 0), "claude-sonnet-5-5": cc(20, 0, 0, 0)}},
		"stream-json of one model": {msg("1", "claude-opus-5-5", 30) + "\n" + `{"type":"result","usage":{"input_tokens":30}}`,
			map[string]Counters{"claude-opus-5-5": cc(30, 0, 0, 0)}},
		"json result naming the model whose usage it is": {result, map[string]Counters{"claude-opus-5-5": cc(30, 0, 0, 0)}},
		"json result naming no model":                    {`{"type":"result","usage":{"input_tokens":30}}`, map[string]Counters{}},
	} {
		p := filepath.Join(t.TempDir(), "u.jsonl")
		if err := os.WriteFile(p, []byte(tc.lines+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := ReadUsage(p)
		if err != nil || got.Counters != cc(30, 0, 0, 0) || !maps.Equal(got.ByModel, tc.want) {
			t.Errorf("%s: %+v, %v, want %v", name, got, err, tc.want)
		}
	}
}

// F-0776 crit. 2, 6: a `claude -p` result of two models is split by its
// modelUsage when that fits the usage; a split that leaves tokens over is
// summed flat, all of it.
func TestReadUsageSplitsByModelUsage(t *testing.T) {
	const haiku, sonnet = "claude-haiku-4-5-20251001", "claude-sonnet-5-5"
	line := func(usage, s, h int) string {
		return fmt.Sprintf(`{"type":"result","usage":{"output_tokens":%d},"modelUsage":{%q:{"outputTokens":%d},%q:{"outputTokens":%d}}}`, usage, sonnet, s, haiku, h)
	}
	for name, tc := range map[string]struct {
		line     string
		weighted float64
	}{
		"the two add up to the usage": {line(2000, 1800, 200), 4750},
		"one hundred left over":       {line(2100, 1800, 200), 10500}, // tokens with no model: all flat
		"more than the usage":         {line(1000, 1800, 200), 5000},
	} {
		p := filepath.Join(t.TempDir(), "u.json")
		if err := os.WriteFile(p, []byte(tc.line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := ReadUsage(p)
		if err != nil {
			t.Fatal(err)
		}
		if v := NewPricer(models.Baseline()).Sum(got.Counters, got.ByModel); v != tc.weighted {
			t.Errorf("%s: weighted %v (%v), want %v", name, v, got.ByModel, tc.weighted)
		}
	}
}

// F-0776 crit. 4: modelUsage does not say the one-hour cache write, so the
// usage's is shared by each model's cache write and none is lost.
func TestReadUsageSharesTheOneHourWrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "u.json")
	line := `{"type":"result","usage":{"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_1h_input_tokens":41}},` +
		`"modelUsage":{"a":{"cacheCreationInputTokens":30},"b":{"cacheCreationInputTokens":70}}}`
	if err := os.WriteFile(p, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ReadUsage(p)
	if err != nil || got.ByModel["a"].CacheCreation1h != 12 || got.ByModel["b"].CacheCreation1h != 29 {
		t.Errorf("%+v, %v", got.ByModel, err)
	}
}
