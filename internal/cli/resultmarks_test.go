package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const bareResult = "---\ncerne_id: F-0001\n---\n\n# Título\n\n## Resultado\n\nEntregue.\n\n## Aceitação\n\n"

// threeCriteria is a light card's spec with three criteria, the third closed by
// hand when manual says so.
func threeCriteria(manual bool) string {
	third := "3. Faz a terceira."
	if manual {
		third = "3. Faz a terceira (verificação manual)."
	}
	return strings.Replace(lightSpec("F-0001", "leve", waivedBarLine), "1. O sistema faz a coisa (verificação manual).",
		"1. Faz a primeira.\n2. Faz a segunda.\n"+third, 1)
}

// marksFile is a test file of the project marking nums of F-0001.
func marksFile(t *testing.T, projDir, nums string) {
	t.Helper()
	mustWrite(t, filepath.Join(projDir, "a_test.go"), "package x\n\n// F-0001 crit. "+nums+"\n")
}

// markedCard is a light card in development, started after the criterion-test
// rule, with the given spec and result.
func markedCard(t *testing.T, spec, result string) (projDir, repoDir string) {
	t.Helper()
	return markedCardIn(t, "pt-BR", spec, result)
}

// markedCardIn is markedCard in a project documented in lang.
func markedCardIn(t *testing.T, lang, spec, result string) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProjectIn(t, lang)
	startCard(t, projDir, repoDir, "Alfa ajusta rótulo", 1, "leve", waivedBarLine)
	writeDocRaw(t, repoDir, "F-0001", "spec.md", spec)
	writeDocRaw(t, repoDir, "F-0001", "result.md", result)
	ev := domain.NewEvent("F-0001", "feature.started", nil, "agent")
	ev.At = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	return projDir, repoDir
}

func completeMarked(t *testing.T, projDir string, more ...string) (string, error) {
	t.Helper()
	return execCerne(t, append([]string{"feature", "complete", "F-0001", "--no-stamp", "--dir", projDir}, more...)...)
}

func storedResult(t *testing.T, repoDir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoDir, "content", "features", "F-0001", "result.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const markedNote = "teste marcado no código (linha do cerne)"

// F-0795 crit. 4, 7
func TestCompleteAcceptsMarkedCriteriaAndSaysSoInTheResult(t *testing.T) {
	projDir, repoDir := markedCard(t, threeCriteria(false), bareResult+"Nada a ressalvar.\n")
	marksFile(t, projDir, "1, 2, 3")
	if out, err := completeMarked(t, projDir); err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	if got := storedResult(t, repoDir); !strings.Contains(got, "\nCritérios 1, 2, 3: "+markedNote+"\n") {
		t.Errorf("result has no line of the marked criteria:\n%s", got)
	}
	if out, _ := execCerne(t, "lint", "--dir", projDir); strings.Contains(out, "result-missing-evidence") {
		t.Errorf("lint of the closed card:\n%s", out)
	}
}

// F-0795 crit. 7
func TestCompleteWritesTheLineBesideTheDeliveryBlock(t *testing.T) {
	projDir, repoDir := markedCard(t, threeCriteria(false), bareResult+"Nada.\n")
	marksFile(t, projDir, "1, 2, 3")
	if out, err := completeMarked(t, projDir, "--mr", "https://example.com/o/r/pull/7"); err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	want := "- PR: [o/r#7](https://example.com/o/r/pull/7)\n\nCritérios 1, 2, 3: " + markedNote + "\n"
	if got := storedResult(t, repoDir); !strings.Contains(got, want) {
		t.Errorf("result = %s\nwant %q in it", got, want)
	}
}

// F-0795 crit. 5
func TestCompleteStillRefusesAnUnmarkedCriterionWithNoLine(t *testing.T) {
	projDir, _ := markedCard(t, threeCriteria(true), bareResult+"Nada.\n")
	marksFile(t, projDir, "1, 2")
	out, err := completeMarked(t, projDir)
	if !errors.Is(err, app.ErrResultIncomplete) || !strings.Contains(err.Error(), "criterion(s) 3 (") {
		t.Errorf("complete = %v\n%s", err, out)
	}
}

// F-0795 crit. 6
func TestCompleteChargesEveryLineWhenTheMarkRuleIsOff(t *testing.T) {
	for name, arrange := range map[string]func(projDir string){
		"setting off": func(projDir string) {
			marksFile(t, projDir, "1, 2, 3")
			if out, err := execCerne(t, "settings", "set", "lint.criterion_tests", "false", "--scope", "project", "--dir", projDir); err != nil {
				t.Fatalf("settings: %v\n%s", err, out)
			}
		},
		"no test file": func(string) {},
	} {
		projDir, _ := markedCard(t, threeCriteria(false), bareResult+"Nada.\n")
		arrange(projDir)
		out, err := completeMarked(t, projDir)
		if !errors.Is(err, app.ErrResultIncomplete) || !strings.Contains(err.Error(), "criterion(s) 1, 2, 3") {
			t.Errorf("%s: complete = %v\n%s", name, err, out)
		}
	}
}

// F-0795 crit. 9
func TestCompleteAgainRedoesTheLine(t *testing.T) {
	projDir, repoDir := markedCard(t, threeCriteria(false), bareResult+"Nada.\n")
	marksFile(t, projDir, "1, 2, 3")
	if out, err := completeMarked(t, projDir); err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "feature", "revert", "F-0001", "--reason", "ajuste", "--dir", projDir); err != nil {
		t.Fatalf("revert: %v\n%s", err, out)
	}
	// the third criterion loses its mark and becomes a check by hand
	writeDocRaw(t, repoDir, "F-0001", "spec.md", threeCriteria(true))
	commitBackend(t, repoDir)
	marksFile(t, projDir, "1, 2")
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	res := materializedResultPath(t, projDir, "F-0001")
	body, err := os.ReadFile(res)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, res, strings.Replace(string(body), "Nada.", "Ajustado.", 1))
	if out, err := execCerne(t, "push", "--dir", projDir); err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
	out, err := completeMarked(t, projDir)
	if !errors.Is(err, app.ErrResultIncomplete) || !strings.Contains(err.Error(), "criterion(s) 3 (") {
		t.Fatalf("the earlier line still vouches for criterion 3: %v\n%s", err, out)
	}
	body, _ = os.ReadFile(res)
	mustWrite(t, res, strings.Replace(string(body), "Ajustado.", "Ajustado. critério 3: conferido à mão.", 1))
	if out, err := execCerne(t, "push", "--dir", projDir); err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
	if out, err := completeMarked(t, projDir); err != nil {
		t.Fatalf("complete again: %v\n%s", err, out)
	}
	got := storedResult(t, repoDir)
	if strings.Count(got, markedNote) != 1 || !strings.Contains(got, "\nCritérios 1, 2: "+markedNote+"\n") {
		t.Errorf("want the one line of criteria 1, 2:\n%s", got)
	}
}

// F-0795 crit. 10
func TestReminderAndNextDoNotAskALineOfAMarkedCriterion(t *testing.T) {
	projDir, repoDir := markedCard(t, threeCriteria(false), bareResult+"Nada.\n")
	marksFile(t, projDir, "1, 2, 3")
	_, missing, err := cardMissing(repoDir, projDir, "F-0001", "s1")
	if err != nil || strings.Contains(strings.Join(missing, "\n"), "no evidence") {
		t.Errorf("reminder = %q, %v", missing, err)
	}
	if out, err := execCerne(t, "next", "F-0001", "--dir", projDir); err != nil || !strings.Contains(out, "cerne feature complete F-0001") || strings.Contains(out, "refuse") {
		t.Errorf("next: %v\n%s", err, out)
	}
}

// F-0795 crit. 3
func TestCompleteAcceptsAResultThatStillHasWhatChanged(t *testing.T) {
	old := bareResult + "critérios 1, 2 e 3: conferidos.\n\n## O que mudou\n\n- `x.go`\n\n## Débitos e follow-ups\n\nNenhum.\n\n## Aprendizados e desvios\n\nN/A.\n\n## Gauntlet\n\n" + waivedBarLine + "\n"
	projDir, repoDir := markedCard(t, threeCriteria(false), old)
	marksFile(t, projDir, "1, 2, 3")
	if out, err := completeMarked(t, projDir); err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	if got := storedResult(t, repoDir); !strings.HasPrefix(got, strings.TrimRight(old, "\n")) {
		t.Errorf("the written text changed:\n%s", got)
	}
	if out, _ := execCerne(t, "lint", "--dir", projDir); strings.Contains(out, "result-missing") || strings.Contains(out, "missing template") {
		t.Errorf("lint:\n%s", out)
	}
}

func materializedResultPath(t *testing.T, projDir, id string) string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", id+"-*", "result.md"))
	if err != nil || len(found) != 1 {
		t.Fatalf("materialized result of %s: %v %v", id, found, err)
	}
	return found[0]
}

// F-0795 crit. 10: the reminder words no refusal of the marks, so it runs no git.
func TestReminderRunsNoGit(t *testing.T) {
	projDir, repoDir := markedCard(t, threeCriteria(false), bareResult+"Nada.\n")
	marksFile(t, projDir, "1")
	called := failingNetTools(t)
	_, missing, err := cardMissing(repoDir, projDir, "F-0001", "s1")
	if err != nil || !strings.Contains(strings.Join(missing, "\n"), "criterion(s) 2, 3 (") {
		t.Fatalf("reminder = %q, %v", missing, err)
	}
	if called() {
		t.Error("the reminder invoked git/ssh")
	}
}

// F-0795 crit. 10: the test files are read only when a line is missing.
func TestReminderScansTheTestsOnlyWhenALineIsMissing(t *testing.T) {
	for result, want := range map[string]int{"critérios 1, 2 e 3: conferidos.\n": 0, "Nada.\n": 1} {
		projDir, repoDir := markedCard(t, threeCriteria(false), bareResult+result)
		marksFile(t, projDir, "1, 2, 3")
		kept := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "*", "marks", "*.marks")
		before, _ := filepath.Glob(kept)
		for _, p := range before {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := cardMissing(repoDir, projDir, "F-0001", "s1"); err != nil {
			t.Fatal(err)
		}
		// the marks cache of 'next' is written by a scan and by nothing else here
		if found, _ := filepath.Glob(kept); len(found) != want {
			t.Errorf("%q: marks cache = %v, want %d file(s)", result, found, want)
		}
	}
}

// F-0795 crit. 7: cerne's line, last in the learnings section, is no learning.
func TestMarkedLineIsNoLearning(t *testing.T) {
	for _, lang := range []string{"pt-BR", "en"} {
		for _, learnt := range []string{"N/A.", "- licao-x"} {
			projDir, repoDir := markedCardIn(t, lang, threeCriteria(false), bareResult+"Nada.\n\n## Aprendizados e desvios\n\n"+learnt+"\n")
			marksFile(t, projDir, "1, 2, 3")
			out, err := completeMarked(t, projDir)
			if err != nil {
				t.Fatalf("complete: %v\n%s", err, out)
			}
			triage, err := execCerne(t, "feature", "learnings", "--dir", projDir)
			if err != nil {
				t.Fatalf("learnings: %v\n%s", err, triage)
			}
			line := doclang.MarkedTestLine([]int{1, 2, 3}, doclang.Lang(lang))
			if !strings.Contains(storedResult(t, repoDir), line) || strings.Contains(out+triage, line) {
				t.Errorf("%s %q: the line is read as a learning:\n%s\n%s", lang, learnt, out, triage)
			}
		}
	}
}

// F-0795 crit. 4: the marks of --ref accept the criteria, the checkout has none.
func TestCompleteRefAcceptsCriteriaByTheMarksOfTheBranch(t *testing.T) {
	projDir, repoDir := riskProject(t, []string{"code"}, "vitória", false, map[string]string{
		"internal/x/x.go": "package x\n", "internal/x/x_test.go": "package x\n\n// F-0001 crit. 1, 2\n"})
	writeDocRaw(t, repoDir, "F-0001", "result.md", bareResult+"Nada.\n\n## Gauntlet\n\n"+waivedBarLine+"\n")
	writeDocRaw(t, repoDir, "F-0001", "spec.md", strings.Replace(threeCriteria(false), "3. Faz a terceira.\n", "", 1))
	ev := domain.NewEvent("F-0001", "feature.started", nil, "agent")
	ev.At = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	gitRun(t, projDir, "checkout", "-q", "main")
	if out, err := completeMarked(t, projDir, "--ref", "feat/x"); err != nil {
		t.Fatalf("complete --ref: %v\n%s", err, out)
	}
	if got := storedResult(t, repoDir); !strings.Contains(got, "\nCritérios 1, 2: "+markedNote+"\n") {
		t.Errorf("result = %s", got)
	}
}
