package cli

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var updateContextNoBases = flag.Bool("update-context-nobases", false, "rewrite internal/cli/testdata/f0765")

// F-0765 crit. 4: without knowledge.bases, cerne context prints what main
// printed before the feature, plain and --json, at a wide and at a tight
// budget: the golden was written by that code.
func TestContextWithoutBasesKeepsTodaysOutput(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	t.Setenv("CERNE_ACTOR", "")
	origin, proj := newOrigin(t), t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", proj)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	if out, err := execInit(t, "--docs-language", "en", "--name", "plain", "--backend", origin, "--dir", proj); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("Retry the queue with backoff, the worker drops jobs.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("note", "new", "Retry with backoff", "--file", body, "--component", "queue")
	run("note", "new", "The worker logs every dropped job", "--file", body)
	run("note", "new", "Queue names are lower case", "--file", body, "--component", "queue")
	run("feature", "new", "Queue worker retries", "--origin", "agent", "--context", "The worker drops a job on the first error.", "--component", "queue")
	// A card nothing reaches, whose document alone is past a small budget.
	run("feature", "new", "Zzz qwerty", "--origin", "agent", "--context", "Xyzzy plugh.")
	var got strings.Builder
	for _, args := range [][]string{
		{"context", "F-0001"}, {"context", "F-0001", "--json"},
		{"context", "F-0001", "--budget", "60"}, {"context", "F-0001", "--budget", "60", "--json"},
		{"context", "F-0002", "--budget", "60"}, {"context", "F-0002", "--budget", "60", "--json"},
	} {
		got.WriteString("$ cerne " + strings.Join(args, " ") + "\n" + run(args...))
	}
	text := strings.NewReplacer(proj, "<proj>", origin, "<origin>").Replace(got.String())
	text = regexp.MustCompile(`\d{4}-\d\d-\d\d(T\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d))?`).ReplaceAllString(text, "<date>")
	path := filepath.Join("testdata", "f0765", "context.golden")
	if *updateContextNoBases {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != text {
		t.Errorf("output differs:\n--- want\n%s\n--- got\n%s", want, text)
	}
}
