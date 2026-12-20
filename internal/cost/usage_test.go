package cost

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeUsageFile(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := ""
	for _, l := range lines {
		body += l + "\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	resultLine = `{"type":"result","subtype":"success","usage":{"input_tokens":14,"cache_creation_input_tokens":32652,"cache_read_input_tokens":191744,"output_tokens":4830}}`
	// two chunks of the same message: counted once, the max per counter
	asstA1 = `{"type":"assistant","requestId":"r1","message":{"id":"m1","model":"claude-x","usage":{"input_tokens":10,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":1}}}`
	asstA2 = `{"type":"assistant","requestId":"r1","message":{"id":"m1","model":"claude-x","usage":{"input_tokens":10,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":7}}}`
	asstB  = `{"type":"assistant","requestId":"r2","message":{"id":"m2","model":"claude-x","usage":{"input_tokens":5,"cache_creation_input_tokens":0,"cache_read_input_tokens":2000,"output_tokens":3}}}`
)

// TestReadUsage: F-0683 crit. 2, 3 — the three forms of transcript, and the
// weighted number is cost.Weighted of the counters.
func TestReadUsage(t *testing.T) {
	dir := t.TempDir()
	want := Counters{Input: 14, CacheCreation: 32652, CacheRead: 191744, Output: 4830}
	writeUsageFile(t, filepath.Join(dir, "stream.jsonl"), `{"type":"system"}`, asstA1, resultLine)
	writeUsageFile(t, filepath.Join(dir, "one.json"), resultLine)
	writeUsageFile(t, filepath.Join(dir, "sess", "s.jsonl"), `{"type":"user"}`, asstA1, asstA2, asstB)
	writeUsageFile(t, filepath.Join(dir, "folder", "main.jsonl"), asstA1, asstA2)
	writeUsageFile(t, filepath.Join(dir, "folder", "subagents", "agent-1.jsonl"), asstB)

	session := Counters{Input: 15, CacheCreation: 100, CacheRead: 3000, Output: 10}
	for _, tc := range []struct {
		name, path string
		want       Counters
	}{
		{"stream-json result line", "stream.jsonl", want},
		{"json object", "one.json", want},
		{"session jsonl, a repeated message counts once", "sess/s.jsonl", session},
		{"folder sums the session and its subagents", "folder", session},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadUsage(filepath.Join(dir, tc.path))
			if err != nil || got != tc.want {
				t.Fatalf("ReadUsage = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
	got, _ := ReadUsage(filepath.Join(dir, "one.json"))
	if w := Weighted(got); w != 14+32652*1.25+191744*0.1+4830*5 {
		t.Fatalf("Weighted = %v", w)
	}
}

// TestReadUsageRefuses: F-0683 crit. 3 — no usage is an error naming the path, never zero.
func TestReadUsageRefuses(t *testing.T) {
	dir := t.TempDir()
	writeUsageFile(t, filepath.Join(dir, "none.jsonl"), `{"type":"user","message":{"content":"hi"}}`)
	writeUsageFile(t, filepath.Join(dir, "empty", "x.txt"), `nothing`)
	for _, p := range []string{"none.jsonl", "empty", "missing.jsonl"} {
		_, err := ReadUsage(filepath.Join(dir, p))
		if !errors.Is(err, ErrNoUsage) || !strings.Contains(err.Error(), p) {
			t.Errorf("%s: err = %v; want ErrNoUsage naming the path", p, err)
		}
	}
}
