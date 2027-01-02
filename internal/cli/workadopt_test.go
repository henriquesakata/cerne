package cli

import (
	"strings"
	"testing"
)

// F-0642 crit. 7, 10 through the CLI: the repeated start prints "adopted",
// says why, and lists the refs and paths the work keeps when asked for others.
func TestWorkStartAdoptedOutput(t *testing.T) {
	asSession(t, "s1")
	projDir, _, _ := setupProject(t)
	id, _ := startOwnWork(t, projDir, "Investigar o vinculo")
	out, err := execCerne(t, "work", "start", "Investigar o vinculo", "--paths", "x/**", "--goal", "Achar o vinculo", "--dir", projDir)
	if err != nil {
		t.Fatalf("second start: %v\n%s", err, out)
	}
	for _, want := range []string{id + " adopted (active) — Investigar o vinculo", "opened by this session", "kept as it is — refs: none; paths: none", id + ": goal Achar o vinculo"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "created (active)") || strings.Contains(out, "warning: paths overlap") {
		t.Fatalf("an adoption must not read as a creation or a conflict:\n%s", out)
	}
}
