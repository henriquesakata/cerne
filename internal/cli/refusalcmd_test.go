package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0775 crit. 1, 3: bug new without origin, level and module shows the three
// in one output, writes nothing and spends no id.
func TestBugNewListsOriginLevelAndModule(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "agent")
	projDir, origin, repoDir := setupProject(t, "core", "web")
	head := gitOut(t, origin, "rev-parse", "HEAD")
	_, err := execCerne(t, "bug", "new", "Salvar quebra", "--context", "falha", "--dir", projDir)
	if err == nil {
		t.Fatal("want a refusal")
	}
	for _, want := range []string{"3 problems, nothing was created", "--on-behalf", "--origin agent", "--level", "--module is required in this project (modules: core, web)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal lacks %q:\n%v", want, err)
		}
	}
	for _, is := range []error{app.ErrOriginChoiceRequired, errBugLevelRequired} {
		if !errors.Is(err, is) {
			t.Errorf("errors.Is(%v) = false", is)
		}
	}
	if ExitCode(err) != 1 {
		t.Errorf("exit = %d, want 1", ExitCode(err))
	}
	if gitOut(t, origin, "rev-parse", "HEAD") != head {
		t.Error("a refused bug new moved the backend")
	}
	if id, _ := store.NextID(repoDir, "B"); id != "B-0001" {
		t.Errorf("next id = %s, want B-0001", id)
	}
}

// F-0775 crit. 1, 2: the other three commands list their own refusals with the
// backend's.
func TestNewCommandsListRefusals(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, repoDir := setupProject(t, "core", "web")
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"feature", "new", "A"}, []string{"2 problems", "--context", "(modules: core, web)"}},
		{[]string{"epic", "new", "B", "--context", "c", "--facet", "bogus"}, []string{"2 problems", "(one of infra,", "(modules: core, web)"}},
		{[]string{"task", "new", "C", "--context", "c"}, []string{"2 problems", "--parent", "(modules: core, web)"}},
		{[]string{"task", "new", "C", "--context", "c", "--module", "core", "--parent", "F-9999", "--priority", "p9"}, []string{"2 problems", "--priority: invalid priority: p9 (valid: p0, p1, p2, p3)", "--parent: parent feature (epic) not found: F-9999"}},
		{[]string{"bug", "new", "D", "--context", "c", "--level", "médio", "--module", "nope"}, []string{"2 problems", "light, standard, advanced", `module "nope"`}},
		{[]string{"feature", "new", "E", "--context", "c", "--on-behalf", " "}, []string{"2 problems", "--on-behalf needs", "(modules: core, web)"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			_, err := execCerne(t, append(tc.args, "--dir", projDir)...)
			if err == nil {
				t.Fatal("want a refusal")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("refusal lacks %q:\n%v", w, err)
				}
			}
		})
	}
	if all, _ := store.LoadAllFeatures(repoDir); len(all) != 0 {
		t.Errorf("refused creations wrote %d cards", len(all))
	}
}

// F-0775 crit. 1: a --file that cannot be read does not also charge the title,
// context and level it may hold.
func TestUnreadableFileDoesNotCascade(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, _ := setupProject(t, "core", "web")
	missing := filepath.Join(t.TempDir(), "nope.md")
	_, err := execCerne(t, "bug", "new", "--file", missing, "--dir", projDir)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want the file error", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "2 problems") || !strings.Contains(msg, "(modules: core, web)") {
		t.Fatalf("err = %v, want only the file and the module", err)
	}
}

// F-0775 crit. 7: with the backend out of reach, what the command already
// knows comes out, as it did before the backend was asked.
func TestRefusalSurvivesUnreachableBackend(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, origin, _ := setupProject(t)
	if err := os.RemoveAll(origin); err != nil {
		t.Fatal(err)
	}
	gitback.ResetSyncMarks() // or the refresh is skipped as recently done
	if _, err := execCerne(t, "feature", "new", "Com contexto", "--context", "c", "--dir", projDir); err == nil {
		t.Fatal("fixture: want the refresh to fail")
	}
	gitback.ResetSyncMarks()
	_, err := execCerne(t, "feature", "new", "Sem contexto", "--dir", projDir)
	if !errors.Is(err, errFeatureContextRequired) || err.Error() != errFeatureContextRequired.Error() {
		t.Fatalf("err = %v, want today's context refusal alone", err)
	}
}

// F-0775 crit. 1: a --file that cannot be read hides neither a blank title
// given as an argument nor a flag that conflicts with --file whatever it holds.
func TestUnreadableFileKeepsWhatItCannotSupply(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, _ := setupProject(t)
	missing := filepath.Join(t.TempDir(), "nope.md")
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"bug", "new", "  "}, []string{"2 problems", "give a title"}},
		{[]string{"feature", "new", "A", "--context", "c"}, []string{"2 problems", "--file/stdin and --context are mutually exclusive"}},
		{[]string{"bug", "new", "B", "--context", "c"}, []string{"2 problems", "--file/stdin and --context are mutually exclusive"}},
		{[]string{"bug", "new", "C", "--steps", "1. x"}, []string{"2 problems", "--steps/--expected are mutually exclusive"}},
		{[]string{"bug", "new", "D", "--expected", "y"}, []string{"2 problems", "--steps/--expected are mutually exclusive"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			_, err := execCerne(t, append(tc.args, "--file", missing, "--dir", projDir)...)
			if err == nil || !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("err = %v, want the file error among the problems", err)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("refusal lacks %q:\n%v", w, err)
				}
			}
		})
	}
}

// F-0775 crit. 1: an invalid --level over a report that has its own asks to
// drop the flag, not to correct it and be refused again.
func TestInvalidLevelOverReportLevel(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, _ := setupProject(t)
	report := filepath.Join(t.TempDir(), "r.md")
	if err := os.WriteFile(report, []byte("**Nível:** leve\n\n## Contexto\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := execCerne(t, "bug", "new", "Titulo", "--file", report, "--level", "médio", "--dir", projDir)
	if !errors.Is(err, errBugLevelTwice) || errors.Is(err, errBugLevelInvalid) {
		t.Fatalf("err = %v, want only the level given twice", err)
	}
	if out, err := execCerne(t, "bug", "new", "Titulo", "--file", report, "--dir", projDir); err != nil {
		t.Fatalf("the second run the refusal leads to: %v\n%s", err, out)
	}
}
