package cli

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var updateNoBases = flag.Bool("update-nobases", false, "rewrite internal/cli/testdata/f0763")

// F-0763 crit. 18: without knowledge.bases, what pull, next, show, context and
// search print, both streams, is what the release before the key printed: the
// golden was written by that code.
func TestNoBasesKeepsTodaysOutput(t *testing.T) {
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
	if err := os.WriteFile(body, []byte("Retry the queue with backoff.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("note", "new", "Retry with backoff", "--file", body)
	run("feature", "new", "Queue worker retries", "--origin", "agent", "--context", "The worker drops a job on the first error.")
	var got strings.Builder
	for _, args := range [][]string{
		{"pull"}, {"next"}, {"next", "--json"}, {"show", "N-0001"}, {"show", "N-0001", "--json"},
		{"context", "F-0001"}, {"search", "queue backoff"},
	} {
		got.WriteString("$ cerne " + strings.Join(args, " ") + "\n" + run(args...))
	}
	text := strings.NewReplacer(proj, "<proj>", origin, "<origin>").Replace(got.String())
	for _, r := range []struct{ re, with string }{
		{`\d{4}-\d\d-\d\d(T\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d))?`, "<date>"},
		{`\b[0-9a-f]{7,64}\b`, "<hex>"},
		{`\d+(\.\d+)?(ms|µs|s)\b`, "<took>"},
	} {
		text = regexp.MustCompile(r.re).ReplaceAllString(text, r.with)
	}
	path := filepath.Join("testdata", "f0763", "nobases.golden")
	if *updateNoBases {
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
