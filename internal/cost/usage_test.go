package cost

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/gauntlet"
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

	pretty := "{\n  \"type\": \"result\",\n  \"usage\": {\n    \"input_tokens\": 14,\n    \"cache_creation_input_tokens\": 32652,\n    \"cache_read_input_tokens\": 191744,\n    \"output_tokens\": 4830\n  }\n}\n"
	os.WriteFile(filepath.Join(dir, "pretty.json"), []byte(pretty), 0o644)
	// claude -p --output-format json --verbose: an array of events, the result last
	array := `[{"type":"system"},` + asstA1 + `,` + resultLine + `]`
	os.WriteFile(filepath.Join(dir, "array.json"), []byte(array), 0o644)
	os.WriteFile(filepath.Join(dir, "array-pretty.json"), []byte("[\n"+`{"type":"system"},`+"\n"+resultLine+"\n]\n"), 0o644)

	session := Counters{Input: 15, CacheCreation: 100, CacheRead: 3000, Output: 10}
	for _, tc := range []struct {
		name, path string
		want       Counters
	}{
		{"stream-json result line", "stream.jsonl", want},
		{"json object", "one.json", want},
		{"pretty-printed json object", "pretty.json", want},
		{"json array of events", "array.json", want},
		{"pretty-printed json array", "array-pretty.json", want},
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

// TestReadUsageMatchesTheCostReport: F-0683 crit. 3 — the cerne cost session
// reader and ReadUsage give the same counters for one fixture: a message
// repeated in chunks, a line with no id, and a second message.
func TestReadUsageMatchesTheCostReport(t *testing.T) {
	noID := `{"type":"assistant","message":{"model":"claude-x","usage":{"input_tokens":3,"cache_creation_input_tokens":4,"cache_read_input_tokens":5,"output_tokens":6}}}`
	synthetic := `{"type":"assistant","requestId":"r9","message":{"id":"m9","model":"<synthetic>","usage":{"input_tokens":99,"output_tokens":99}}}`
	p := filepath.Join(t.TempDir(), "s.jsonl")
	writeUsageFile(t, p, `{"type":"user"}`, asstA1, asstA2, noID, noID, asstB, synthetic)
	msgs, _, err := readSession("", []tfile{{rel: "s.jsonl", abs: p}})
	if err != nil {
		t.Fatal(err)
	}
	var want Counters
	for _, m := range msgs {
		want = want.add(m.c)
	}
	got, err := ReadUsage(p)
	if err != nil || got != want {
		t.Fatalf("ReadUsage = %+v, %v; the cost report reads %+v", got, err, want)
	}
}

// TestReadUsageFolderDedupsAcrossFiles: F-0683 crit. 3 — the same message in two
// files of a folder (a resume copy) counts once.
func TestReadUsageFolderDedupsAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	writeUsageFile(t, filepath.Join(dir, "a.jsonl"), asstA1, asstB)
	writeUsageFile(t, filepath.Join(dir, "sub", "b.jsonl"), asstA2)
	got, err := ReadUsage(dir)
	want := Counters{Input: 15, CacheCreation: 100, CacheRead: 3000, Output: 10}
	if err != nil || got != want {
		t.Fatalf("ReadUsage = %+v, %v; want %+v", got, err, want)
	}
}

// TestRequestWeightsSentenceMatchesWeighted: F-0683 crit. 2 — the weights the
// judge reads in request.md are the ones cost.Weighted applies.
func TestRequestWeightsSentenceMatchesWeighted(t *testing.T) {
	re := regexp.MustCompile(`([\d.,]+) × `)
	for _, l := range []doclang.Lang{doclang.EN, doclang.PT} {
		req := requestWithOneRow(l)
		var sentence string
		for _, line := range strings.Split(req, "\n") {
			if strings.HasPrefix(line, "Weighted = ") || strings.HasPrefix(line, "Ponderado = ") {
				sentence = line
			}
		}
		m := re.FindAllStringSubmatch(sentence, -1)
		if len(m) != 3 {
			t.Fatalf("%v: weights in %q: %v", l, sentence, m)
		}
		var got [3]float64
		for i := range m {
			v, err := strconv.ParseFloat(strings.Replace(m[i][1], ",", ".", 1), 64)
			if err != nil {
				t.Fatal(err)
			}
			got[i] = v
		}
		want := [3]float64{Weighted(Counters{CacheCreation: 1}), Weighted(Counters{CacheRead: 1}), Weighted(Counters{Output: 1})}
		if got != want || Weighted(Counters{Input: 1}) != 1 {
			t.Errorf("%v: sentence weights %v, cost.Weighted gives %v (input %v)", l, got, want, Weighted(Counters{Input: 1}))
		}
	}
}

func requestWithOneRow(l doclang.Lang) string {
	return gauntlet.Request("q?", [][2]string{{"A-1", "B-1"}}, l, []gauntlet.UsageRow{{Label: "A-1"}})
}
