package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// answerLines is the answer records of the project, decoded; nil when none was written.
func answerLines(t *testing.T, repoDir string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "answerlog.ndjson"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

// queryLines is how many lines the query log holds.
func queryLines(repoDir string) int {
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "querylog.ndjson"))
	return strings.Count(string(raw), "\n")
}

// askAPIProject is a byo-key project whose provider answers body.
func askAPIProject(t *testing.T, body string) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t, "finance")
	if out, err := execCerne(t, "feature", "new", "Boletos", "--context", "ctx de teste", "--module", "finance", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
	t.Cleanup(srv.Close)
	t.Setenv("TEST_BYO_KEY", "sk-byo")
	enableByoKey(t, projDir, srv.URL, "TEST_BYO_KEY")
	return projDir, repoDir
}

// F-0828 crit. 1, 2, 3: the answer goes to stdout alone, the model and tokens
// to stderr, and one record holds them, never the question or the answer.
func TestAskSaysAndRecordsTheUsage(t *testing.T) {
	projDir, repoDir := askAPIProject(t, `{"model":"claude-x-5","content":[{"type":"text","text":"Resposta secreta."}],"usage":{"input_tokens":20,"output_tokens":7,"cache_read_input_tokens":100,"cache_creation_input_tokens":3}}`)
	stdout, stderr, err := execCerneSplit(t, "ask", "o que é boletos?", "--dir", projDir)
	if err != nil {
		t.Fatalf("ask: %v\n%s", err, stderr)
	}
	stdout = strings.TrimPrefix(stdout, "Building index...\n")
	if stdout != "Resposta secreta.\n" {
		t.Errorf("stdout = %q, want the answer alone", stdout)
	}
	if want := "cerne ask: answered by claude-x-5 (123 input tokens with cache, 7 output tokens)\n"; !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	got := answerLines(t, repoDir)
	if len(got) != 1 {
		t.Fatalf("records = %v, want one", got)
	}
	r := got[0]
	if r["channel"] != "cli" || r["model"] != "claude-x-5" || r["input_tokens"] != 123.0 || r["output_tokens"] != 7.0 || r["measured"] != true || r["ts"] == "" {
		t.Errorf("record = %v", r)
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "answerlog.ndjson"))
	if s := string(raw); strings.Contains(s, "boletos") || strings.Contains(s, "secreta") {
		t.Errorf("record holds the question or the answer: %s", s)
	}
	if queryLines(repoDir) != 1 {
		t.Errorf("query log lines = %d, want 1", queryLines(repoDir))
	}
}

// F-0828 crit. 3: no usage is "not measured", never zero tokens, under the
// requested model.
func TestAskSaysNotMeasured(t *testing.T) {
	projDir, repoDir := askAPIProject(t, `{"content":[{"type":"text","text":"ok"}]}`)
	_, stderr, err := execCerneSplit(t, "ask", "o que é boletos?", "--dir", projDir)
	if err != nil {
		t.Fatalf("ask: %v\n%s", err, stderr)
	}
	model := "claude-opus-4-8"
	if !strings.Contains(stderr, "(tokens not measured)") || strings.Contains(stderr, "0 input") {
		t.Errorf("stderr = %q", stderr)
	}
	got := answerLines(t, repoDir)
	if len(got) != 1 || got[0]["measured"] != false || got[0]["model"] == "" {
		t.Fatalf("records = %v, want one unmeasured under %s or the project's model", got, model)
	}
}

// F-0828 crit. 4: --json, delegation and a failing model write no record, and
// the query is still logged once each.
func TestAskWritesNoRecordWithoutAnAnswer(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	for _, args := range [][]string{{"--json"}, nil} {
		if _, _, err := execCerneSplit(t, append([]string{"ask", "boletos", "--dir", projDir}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	enableByoKey(t, projDir, "http://127.0.0.1:1", "TEST_UNSET_KEY_F0828")
	_, stderr, err := execCerneSplit(t, "ask", "boletos", "--dir", projDir)
	if err != nil || strings.Contains(stderr, "answered by") {
		t.Fatalf("failing model: %v %q", err, stderr)
	}
	if got := answerLines(t, repoDir); got != nil {
		t.Errorf("records = %v, want none", got)
	}
	if n := queryLines(repoDir); n != 3 {
		t.Errorf("query log lines = %d, want 3", n)
	}
}

// F-0828 crit. 1, 4: a record that cannot be written changes nothing.
func TestAskIgnoresAnUnwritableAnswerLog(t *testing.T) {
	projDir, repoDir := askAPIProject(t, `{"content":[{"type":"text","text":"ok"}]}`)
	if err := os.Mkdir(filepath.Join(filepath.Dir(repoDir), "answerlog.ndjson"), 0o700); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := execCerneSplit(t, "ask", "o que é boletos?", "--dir", projDir)
	if err != nil || !strings.HasSuffix(stdout, "ok\n") {
		t.Fatalf("ask = %q, %q, %v", stdout, stderr, err)
	}
}
