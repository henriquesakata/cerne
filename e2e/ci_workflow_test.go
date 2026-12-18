package e2e_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// B-0126: the UI's vitest suite must run in the `test` job of ci.yml, the only
// place a red UI test fails a check the ruleset requires on main.
func TestCIRunsVitestInTheTestJob(t *testing.T) {
	raw, err := os.ReadFile("../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	job := string(raw)
	i := strings.Index(job, "\n  test:\n")
	if i < 0 {
		t.Fatal("ci.yml has no `test` job")
	}
	job = job[i+1:]
	if m := regexp.MustCompile(`\n  [\w-]+:\n`).FindStringIndex(job[len("  test:\n"):]); m != nil {
		job = job[:len("  test:\n")+m[0]]
	}
	for _, want := range []string{"vitest run", "working-directory: ui", "npm ci", "cache-dependency-path: ui/package-lock.json"} {
		if !strings.Contains(job, want) {
			t.Errorf("the ci.yml `test` job lacks %q", want)
		}
	}
}
