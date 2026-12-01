package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// instructionFixture is a project in git whose AGENTS.md cites a file that is
// not there (line 3).
func instructionFixture(t *testing.T) string {
	t.Helper()
	projDir, _, _ := setupProject(t)
	text := "# Agents\n\nSee [the guide](docs/sumiu.md).\n"
	if err := os.WriteFile(filepath.Join(projDir, "AGENTS.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "AGENTS.md"}, {"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", projDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return projDir
}

// F-0539 crit. 6: the finding shows in the default lint and never fails it.
func TestLintInstructionBrokenPathIsAdvisory(t *testing.T) {
	projDir := instructionFixture(t)
	out, err := execCerne(t, "lint", "--dir", projDir)
	if err != nil {
		t.Fatalf("an advisory finding must not fail the lint: %v\n%s", err, out)
	}
	if !strings.Contains(out, "INSTRUCTION-BROKEN-PATH") || !strings.Contains(out, "AGENTS.md:3") || !strings.Contains(out, "docs/sumiu.md") {
		t.Errorf("output missing the finding:\n%s", out)
	}
}

// F-0539 crit. 7
func TestLintInstructionSkippedWhenStaged(t *testing.T) {
	projDir := instructionFixture(t)
	if out, _ := execCerne(t, "lint", "--staged", "--dir", projDir); strings.Contains(out, "INSTRUCTION-") {
		t.Errorf("--staged must not run the instruction rules:\n%s", out)
	}
}

// F-0539 crit. 8
func TestLintInstructionJSONCarriesRuleFileLine(t *testing.T) {
	projDir := instructionFixture(t)
	out, err := execCerne(t, "lint", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("lint --json: %v\n%s", err, out)
	}
	var got []struct {
		Rule, File string
		Line       int
	}
	if err := json.NewDecoder(strings.NewReader(out)).Decode(&got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	for _, f := range got {
		if f.Rule == "instruction-broken-path" {
			if f.File != "AGENTS.md" || f.Line != 3 {
				t.Errorf("finding = %+v", f)
			}
			return
		}
	}
	t.Errorf("no instruction-broken-path in %+v", got)
}

// F-0539 crit. 6: cerne next lists the advisory finding among the debts.
func TestNextListsInstructionBrokenPath(t *testing.T) {
	projDir := instructionFixture(t)
	out, err := execCerne(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"rule": "instruction-broken-path"`) {
		t.Errorf("next lacks the finding:\n%s", out)
	}
}
