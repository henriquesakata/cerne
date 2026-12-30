package cost

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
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
