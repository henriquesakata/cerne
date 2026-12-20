package cost

import (
	"reflect"
	"testing"
)

// toolResultLine is a user line answering one call with the given result content.
func toolResultLine(min int, id string, isErr bool, content any) string {
	return userLine("s", at(min), []any{map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": isErr, "content": content}}, nil)
}

// TestReadSessionToolCalls (F-0685 crit. 1, 2): each tool_use counts once by
// id (streaming repeats lines), a failure is the result's is_error, the
// returned bytes are the text blocks' length and images count apart.
func TestReadSessionToolCalls(t *testing.T) { // F-0685 crit. 1, 2
	root := t.TempDir()
	bash1 := ttool{id: "t1", name: "Bash", input: map[string]any{"command": "go test"}}
	bash2 := ttool{id: "t2", name: "Bash", input: map[string]any{"command": "ls"}}
	read := ttool{id: "t3", name: "Read", input: map[string]any{"file_path": "a.go"}}
	mcp := ttool{id: "t4", name: "mcp__browser__browser_batch", input: map[string]any{}}
	p := writeLines(t, root, "-tmp-p/s.jsonl",
		tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 0, 0, 1), tools: []ttool{bash1}}.line("s"),
		tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 0, 0, 1), tools: []ttool{bash1, bash2}}.line("s"), // repeats t1
		tmsg{ts: at(2), id: "m1", req: "r1", c: cc(1, 0, 0, 1), tools: []ttool{read}}.line("s"),
		tmsg{ts: at(3), id: "m2", req: "r2", c: cc(1, 0, 0, 1), tools: []ttool{mcp}}.line("s"),
		toolResultLine(4, "t1", true, "boom"),
		toolResultLine(5, "t2", false, "ok"),
		toolResultLine(6, "t3", false, "12345"),
		toolResultLine(7, "t4", false, []any{
			map[string]any{"type": "text", "text": "abc"},
			map[string]any{"type": "image", "source": map[string]any{"data": "AAAA"}},
			map[string]any{"type": "image", "source": map[string]any{"data": "BBBB"}},
		}),
	)
	_, ticks, err := readSession("s", []tfile{{rel: "-tmp-p/s.jsonl", abs: p}})
	if err != nil {
		t.Fatal(err)
	}
	var calls []toolCall
	var results []toolRes
	for _, k := range ticks {
		calls = append(calls, k.calls...)
		results = append(results, k.results...)
	}
	wantCalls := []toolCall{{"t1", "Bash"}, {"t2", "Bash"}, {"t3", "Read"}, {"t4", "mcp__browser__browser_batch"}}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", calls, wantCalls)
	}
	wantRes := []toolRes{{"t1", true, 4, 0}, {"t2", false, 2, 0}, {"t3", false, 5, 0}, {"t4", false, 3, 2}}
	if !reflect.DeepEqual(results, wantRes) {
		t.Fatalf("results = %v, want %v", results, wantRes)
	}
}
