package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// historyFixture: D-0001 on Docker, superseded by D-0002 on Kubernetes, which
// says nothing of Docker; a note that does, and a rejected card.
func historyFixture(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	card := newFeature(t, projDir, "Docker compose na esteira", 1)
	d1 := newDecision(t, projDir, "Rodar em Docker", 1)
	d2 := newDecision(t, projDir, "Rodar no Kubernetes", 2)
	for _, args := range [][]string{
		{"decision", "supersede", d1, "--by", d2, "--reason", "escala"},
		{"feature", "reject", card, "--reason", "foi para o Kubernetes"},
	} {
		if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	seedNote(t, repoDir, "N-0001", domain.NoteActive, "Limpar imagens", "A imagem docker antiga ocupa o disco.")
	reindex(t, projDir, repoDir)
	return projDir, repoDir
}

// reindex commits what a test seeded in the clone and builds the index anew.
func reindex(t *testing.T, projDir, repoDir string) {
	t.Helper()
	commitBackend(t, repoDir)
	if err := os.Remove(project.IndexPathForRepo(repoDir)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	search(t, projDir, "zzzz")
}

const goneLine = "2 abandoned results left out (replaced by D-0002 Rodar no Kubernetes): cerne search 'docker' --history"

// F-0746 crit. 1, 2, 3, 4: the common search leaves the abandoned out in every
// form, says how many, the command that brings them and what replaced them;
// --history brings them with state and successor.
func TestSearchLeavesTheAbandonedOut(t *testing.T) {
	projDir, _ := historyFixture(t)
	for _, flags := range [][]string{nil, {"--details"}, {"--per-doc"}} {
		got := search(t, projDir, append([]string{"docker"}, flags...)...)
		if strings.Contains(got, "D-0001") || strings.Contains(got, "F-0001") || !strings.Contains(got, "N-0001") {
			t.Errorf("%v lists the abandoned:\n%s", flags, got)
		}
		if !strings.Contains(got, strings.TrimSuffix(goneLine, " --history")) || !strings.Contains(got, "--history") {
			t.Errorf("%v lacks the line %q:\n%s", flags, goneLine, got)
		}
		got = search(t, projDir, append([]string{"docker"}, append(flags, "--history")...)...)
		for _, want := range []string{"D-0001", "superseded → D-0002", "F-0001", "rejected", "N-0001"} {
			if !strings.Contains(got, want) {
				t.Errorf("%v --history lacks %q:\n%s", flags, want, got)
			}
		}
		if strings.Contains(got, "left out") {
			t.Errorf("%v --history left something out:\n%s", flags, got)
		}
	}
	// What replaced it is already in the answer: not named twice.
	got := search(t, projDir, "rodar")
	if !strings.Contains(got, "D-0002 [active]") || !strings.Contains(got, "1 abandoned result left out: cerne search 'rodar' --history") {
		t.Errorf("replacement listed above:\n%s", got)
	}
}

// F-0746 crit. 8: the count is a field of its own.
func TestSearchAbandonedJSON(t *testing.T) {
	projDir, _ := historyFixture(t)
	type answer struct {
		Results   []struct{ State string }
		Abandoned *struct {
			Count      int
			ReplacedBy []struct{ ID, Title string } `json:"replaced_by"`
		}
	}
	read := func(args ...string) (a answer) {
		t.Helper()
		if err := json.Unmarshal([]byte(search(t, projDir, append([]string{"docker"}, append(args, "--json")...)...)), &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := read()
	if len(a.Results) != 1 || a.Abandoned == nil || a.Abandoned.Count != 2 ||
		len(a.Abandoned.ReplacedBy) != 1 || a.Abandoned.ReplacedBy[0].ID != "D-0002" || a.Abandoned.ReplacedBy[0].Title != "Rodar no Kubernetes" {
		t.Errorf("--json = %+v", a)
	}
	if a = read("--history"); len(a.Results) != 3 || a.Abandoned != nil {
		t.Errorf("--json --history = %+v", a)
	}
}

// F-0746 crit. 5: an abandoned entity takes no place of the limit.
func TestSearchAbandonedTakesNoPlace(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	for i := 1; i <= 6; i++ {
		seedNote(t, repoDir, fmt.Sprintf("N-%04d", i), domain.NoteSuperseded, "Docker docker", "docker docker docker")
	}
	for i := 7; i <= 9; i++ {
		id := fmt.Sprintf("F-%04d", i)
		now := time.Now().UTC()
		if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Card " + id + " docker de outra coisa", State: domain.StateCandidate, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	for _, flags := range [][]string{{"--limit", "3"}, {"--limit", "3", "--details"}, {"--limit", "3", "--per-doc"}} {
		got := search(t, projDir, append([]string{"docker"}, flags...)...)
		for _, id := range []string{"F-0007", "F-0008", "F-0009"} {
			if !strings.Contains(got, id) {
				t.Errorf("%v lacks %s:\n%s", flags, id, got)
			}
		}
		if !strings.Contains(got, "6 abandoned results left out: ") {
			t.Errorf("%v lacks the count:\n%s", flags, got)
		}
	}
	// crit. 2: the command printed brings every one of them.
	got := search(t, projDir, "docker")
	if !strings.Contains(got, "cerne search 'docker' --history --limit 6\n") {
		t.Fatalf("no --limit:\n%s", got)
	}
	if got = search(t, projDir, "docker", "--history", "--limit", "6"); strings.Count(got, "[superseded]") != 6 {
		t.Errorf("--history --limit 6:\n%s", got)
	}
}

// F-0746 crit. 6: only abandoned ones match.
func TestSearchOnlyAbandoned(t *testing.T) {
	projDir, _ := historyFixture(t)
	for _, flags := range [][]string{nil, {"--details"}, {"--per-doc"}} {
		got := search(t, projDir, append([]string{"compose"}, flags...)...)
		if !strings.HasPrefix(got, "Only abandoned results match \"compose\".\n") || strings.Contains(got, "Nothing") ||
			!strings.Contains(got, "1 abandoned result left out: cerne search 'compose' --history") {
			t.Errorf("%v = %q", flags, got)
		}
	}
	if got := search(t, projDir, "zzzz"); got != "Nothing found for \"zzzz\".\n" {
		t.Errorf("no match = %q", got)
	}
}

// F-0746 crit. 7: who asks for the id gets the entity, in any case.
func TestSearchAbandonedByID(t *testing.T) {
	projDir, repoDir := historyFixture(t)
	for i := 2; i <= 9; i++ { // more citations than the summary lists
		seedNote(t, repoDir, fmt.Sprintf("N-%04d", i), domain.NoteActive, fmt.Sprintf("Cita %d D-0001", i), "Ver D-0001 e D-0001.")
	}
	reindex(t, projDir, repoDir)
	for _, q := range []string{"D-0001", " d-0001 "} {
		for _, flags := range [][]string{nil, {"--details"}, {"--per-doc"}, {"--json"}} {
			got := search(t, projDir, append([]string{q}, flags...)...)
			if !strings.Contains(got, "Rodar em Docker") || strings.Contains(got, "left out") {
				t.Errorf("%q %v:\n%s", q, flags, got)
			}
		}
	}
}

// F-0746 crit. 11: the help describes the rule.
func TestSearchHelpSaysHistory(t *testing.T) {
	help, _ := execCerne(t, "search", "--help")
	for _, want := range []string{"--history", "is left out", "what replaced it"} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, help)
		}
	}
}

// F-0746 crit. 2, 4: the commands an answer prints bring what it counted.
func TestSearchHistoryCommandsReachWhatTheyCount(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	for i := 1; i <= 12; i++ {
		seedNote(t, repoDir, fmt.Sprintf("N-%04d", i), domain.NoteActive, fmt.Sprintf("Docker %d", i), "docker docker")
	}
	seedNote(t, repoDir, "N-0020", domain.NoteSuperseded, "Antiga", "conteiner")
	seedNote(t, repoDir, "N-0021", domain.NoteActive, "Zebra e girafa", "zebra girafa")
	seedNote(t, repoDir, "N-0022", domain.NoteSuperseded, "Listras", "zebra")
	for i := 30; i < 90; i++ {
		seedNote(t, repoDir, fmt.Sprintf("N-%04d", i), domain.NoteActive, "Lhama", "lhama lhama lhama")
	}
	seedNote(t, repoDir, "N-0090", domain.NoteSuperseded, "Bicho", "lhama "+strings.Repeat("outra coisa no meio do texto ", 80))
	reindex(t, projDir, repoDir)

	// The follow-up of a history answer keeps the history.
	if got := search(t, projDir, "docker", "--history"); !strings.Contains(got, "cerne search 'docker' --history --") {
		t.Errorf("follow-up loses --history:\n%s", got)
	}
	// Per document, partial matches only count when nothing has every term.
	if got := search(t, projDir, "zebra girafa", "--per-doc"); strings.Contains(got, "left out") {
		t.Errorf("--per-doc counts what --history --per-doc does not list:\n%s", got)
	}
	// Past the 50th line too.
	run := func(args ...string) string {
		t.Helper()
		got := search(t, projDir, args...)
		_, cmd, ok := strings.Cut(got, "left out: cerne search ")
		if !ok {
			t.Fatalf("%v has no abandoned line:\n%s", args, got)
		}
		return search(t, projDir, append(args[:1:1], strings.Fields(cmd)[1:]...)...)
	}
	if got := run("lhama"); !strings.Contains(got, "N-0090") {
		t.Errorf("the command printed does not bring N-0090:\n%s", got)
	}

	// A word the glossary swaps joins two lists.
	newTerm(t, projDir, "conteiner", "Processo isolado.", "docker")
	reindex(t, projDir, repoDir)
	for _, flags := range [][]string{nil, {"--details"}, {"--per-doc"}} {
		if got := run(append([]string{"docker"}, flags...)...); !strings.Contains(got, "N-0020") {
			t.Errorf("%v: the command printed does not bring N-0020:\n%s", flags, got)
		}
	}
}
