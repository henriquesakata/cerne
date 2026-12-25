package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func loadNote(t *testing.T, repoDir, id string) store.Note {
	t.Helper()
	n, err := store.LoadNote(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// F-0742 crit. 5: a note takes its questions at birth and later, one line
// each, without repeats and at most five, its id and body untouched.
func TestNoteQuestions(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	mustCerne(t, "note", "new", "Binário obsoleto", "--component", "cli",
		"--question", "por que rodou a versão  velha?", "--question", "why did an old version run, twice?",
		"--question", "Why did an old version run, twice?", "--dir", projDir)
	want := []string{"por que rodou a versão velha?", "why did an old version run, twice?"}
	if got := loadNote(t, repoDir, "N-0001").Questions; !slices.Equal(got, want) {
		t.Fatalf("questions = %q, want %q", got, want)
	}
	body, err := store.LoadNoteContent(repoDir, "N-0001")
	if err != nil {
		t.Fatal(err)
	}

	out := mustCerne(t, "note", "questions", "N-0001", "um", "dois", "três", "--dir", projDir)
	if !strings.HasPrefix(out, "N-0001 questions:\n  um\n  dois\n  três\n") {
		t.Errorf("out = %q", out)
	}
	for _, bad := range [][]string{
		{"um", "dois", "três", "quatro", "cinco", "seis"}, // a sixth
		{"   "},
		{strings.Repeat("a", domain.GistMax+1)},
	} {
		if out, err := execCerne(t, append([]string{"note", "questions", "N-0001", "--dir", projDir, "--"}, bad...)...); err == nil {
			t.Errorf("%d questions accepted:\n%s", len(bad), out)
		}
	}
	if got := loadNote(t, repoDir, "N-0001").Questions; len(got) != 3 {
		t.Errorf("a refusal wrote: %q", got)
	}
	after, _ := store.LoadNoteContent(repoDir, "N-0001")
	if after != body {
		t.Errorf("body changed: %q", after)
	}
	events, err := store.ReadEventsOfType(repoDir, "note.questions")
	if err != nil || len(events) != 1 {
		t.Errorf("note.questions events = %d, %v; want 1", len(events), err)
	}

	if out := mustCerne(t, "note", "questions", "N-0001", "--clear", "--dir", projDir); !strings.HasPrefix(out, "N-0001 has no questions.\n") {
		t.Errorf("clear = %q", out)
	}
	if got := loadNote(t, repoDir, "N-0001").Questions; len(got) != 0 {
		t.Errorf("questions = %q after --clear", got)
	}
	// A refused sixth at birth writes no note.
	six := []string{"note", "new", "Outra", "--component", "cli", "--dir", projDir}
	for _, q := range []string{"a1", "a2", "a3", "a4", "a5", "a6"} {
		six = append(six, "--question", q)
	}
	if _, err := execCerne(t, six...); err == nil {
		t.Error("six questions accepted at birth")
	}
	if _, err := store.LoadNote(repoDir, "N-0002"); err == nil {
		t.Error("a refused note was written")
	}
}

// F-0742 crit. 5: a table writes many notes in one commit, is checked whole
// before the first write and can run again with no effect.
func TestNoteQuestionsFile(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	mustCerne(t, "note", "new", "Primeira", "--component", "cli", "--dir", projDir)
	mustCerne(t, "note", "new", "Segunda assunto diferente", "--component", "cli", "--dir", projDir)
	table := filepath.Join(t.TempDir(), "q.tsv")
	run := func(body string) (string, error) {
		if err := os.WriteFile(table, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return execCerne(t, "note", "questions", "--file", table, "--dir", projDir)
	}
	head := func() int {
		n, err := strconv.Atoi(strings.TrimSpace(gitOut(t, repoDir, "rev-list", "--count", "HEAD")))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := head()
	for _, bad := range []string{
		"N-0001\tum\nN-0099\tdois\n",
		"N-0001\tum\nN-0002 sem tab\n",
		"N-0001\t1\nN-0001\t2\nN-0001\t3\nN-0001\t4\nN-0001\t5\nN-0001\t6\n",
	} {
		if out, err := run(bad); err == nil {
			t.Errorf("accepted %q:\n%s", bad, out)
		}
	}
	if head() != before || len(loadNote(t, repoDir, "N-0001").Questions) != 0 {
		t.Fatal("a refused table wrote")
	}
	good := "# comment\nN-0001\tum\n\nN-0002\tdois\nN-0001\ttrês\n"
	out, err := run(good)
	if err != nil || !strings.HasPrefix(out, "✓ 2 notes updated — already synced.\n") {
		t.Fatalf("%q, %v", out, err)
	}
	if got := loadNote(t, repoDir, "N-0001").Questions; !slices.Equal(got, []string{"um", "três"}) {
		t.Errorf("N-0001 = %q", got)
	}
	once := head()
	if once != before+1 {
		t.Errorf("commits %d → %d, want one", before, once)
	}
	out, err = run(good)
	if err != nil || !strings.HasPrefix(out, "Every note already has these questions.\n") || head() != once {
		t.Errorf("again = %q, %v, head %d", out, err, head())
	}

	// The commit names a few notes and counts many; a table saved with a BOM
	// reads the same.
	subject := func() string { return strings.TrimSpace(gitOut(t, repoDir, "log", "-1", "--format=%s")) }
	if got := subject(); got != "cerne: questions N-0001, N-0002" {
		t.Errorf("subject = %q", got)
	}
	mustCerne(t, "note", "new", "Moeda do pedido", "--component", "cli", "--dir", projDir)
	mustCerne(t, "note", "new", "Fila de envio", "--component", "cli", "--dir", projDir)
	if out, err := run("\ufeffN-0001\ta\nN-0002\tb\nN-0003\tc\nN-0004\td\n"); err != nil {
		t.Fatalf("table with a BOM: %v\n%s", err, out)
	}
	if got := subject(); got != "cerne: questions on 4 notes" {
		t.Errorf("subject = %q", got)
	}
	if body := gitOut(t, repoDir, "log", "-1", "--format=%b"); !strings.Contains(body, "N-0001, N-0002, N-0003, N-0004") {
		t.Errorf("body = %q", body)
	}
	if _, err := execCerne(t, "note", "questions", "N-0001", "x", "--file", table, "--dir", projDir); err == nil {
		t.Error("an id with --file accepted")
	}
}

// F-0742 crit. 6: both shows list the questions.
func TestNoteShowQuestions(t *testing.T) {
	projDir, _, _ := setupProject(t)
	mustCerne(t, "note", "new", "Primeira", "--component", "cli", "--question", "como faço, hoje?", "--dir", projDir)
	for _, args := range [][]string{{"show", "N-0001"}, {"note", "show", "N-0001"}} {
		if out := mustCerne(t, append(args, "--dir", projDir)...); !strings.Contains(out, "question: como faço, hoje?\n") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
	if out := mustCerne(t, "note", "show", "N-0001", "--json", "--dir", projDir); !strings.Contains(out, `"questions"`) {
		t.Errorf("json:\n%s", out)
	}
}

// F-0742 crit. 5: a successor inherits the questions; past five, the first
// five stay and the output names the rest.
func TestNoteQuestionsSupersedeAndMerge(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	note := func(title string, qs ...string) {
		args := []string{"note", "new", title, "--component", "cli", "--dir", projDir}
		for _, q := range qs {
			args = append(args, "--question", q)
		}
		mustCerne(t, args...)
	}
	body := filepath.Join(t.TempDir(), "body.md")
	write := func(s string) {
		if err := os.WriteFile(body, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	note("Alfa sobre binários", "a1", "a2")
	write("# Alfa corrigida\n\nTexto.\n")
	out := mustCerne(t, "note", "supersede", "N-0001", "--reason", "r", "--file", body, "--dir", projDir)
	if got := loadNote(t, repoDir, "N-0002").Questions; !slices.Equal(got, []string{"a1", "a2"}) || strings.Contains(out, "did not fit") {
		t.Errorf("successor = %q\n%s", got, out)
	}
	note("Beta sobre tabelas", "b1", "b2", "b3", "b4")
	write("# Junta\n\nTexto.\n")
	out = mustCerne(t, "note", "merge", "N-0002", "N-0003", "--reason", "r", "--file", body, "--dir", projDir)
	if got := loadNote(t, repoDir, "N-0004").Questions; !slices.Equal(got, []string{"a1", "a2", "b1", "b2", "b3"}) {
		t.Errorf("merged = %q", got)
	}
	if !strings.Contains(out, "did not fit (5 at most): b4\n") {
		t.Errorf("out:\n%s", out)
	}
}
