package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// lessonsProject is a dream project with n delivered cards of hooks.
func lessonsProject(t *testing.T, mode string, n int) (projDir, repoDir string) {
	t.Helper()
	projDir, repoDir = dreamPassProject(t, mode)
	for i := range n {
		addLessonsCard(t, repoDir, 7001+i, time.Hour)
	}
	return projDir, repoDir
}

func addLessonsCard(t *testing.T, repoDir string, n int, age time.Duration) {
	t.Helper()
	id, at := fmt.Sprintf("F-%04d", n), time.Now().Add(-age)
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Hook " + id, State: domain.StateDone, Components: []string{"hooks"}, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repoDir, "content", "features", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.md"), []byte("## Resultado\nok\n\n## Aprendizados e desvios\n- the hook repeats\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := domain.NewEvent(id, "feature.completed", nil, "t")
	ev.At = at
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "card "+id); err != nil {
		t.Fatal(err)
	}
}

// F-0752 crit. 1, 2, 3, 6, 7, 10: the command from the request to the page in
// force.
func TestDreamLessonsCommand(t *testing.T) {
	projDir, repoDir := lessonsProject(t, "delegation", 19)
	run := func(args ...string) (string, error) { return execCerne(t, append(args, "--dir", projDir)...) }
	if out, err := run("dream", "--lessons", "hooks"); err == nil || !strings.Contains(err.Error(), "has 19") {
		t.Fatalf("19 cards: %v\n%s", err, out)
	}
	addLessonsCard(t, repoDir, 7020, time.Hour)
	out, err := run("dream", "--lessons", "hooks")
	if err != nil || !strings.Contains(out, "20 delivered card(s) and 0 rejected one(s) to read, ~") || !strings.Contains(out, "confirm with the person") {
		t.Fatalf("%v\n%s", err, out)
	}
	if prompt, _ := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(lessonsPromptRel))); !strings.Contains(string(prompt), "the hook repeats") {
		t.Fatalf("request:\n%s", prompt)
	}
	answer := `[{"part":"wrong","text":"**The hook repeats.** Mark it once.","cards":["F-7001","F-7002"]},{"part":"worked","text":"no","cards":["F-9999"]}]`
	if err := os.WriteFile(filepath.Join(projDir, filepath.FromSlash(lessonsAnswerRel)), []byte(answer), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run("dream", "--lessons", "ui", "--ingest"); err == nil {
		t.Fatal("the answer of another component was collected")
	}
	if out, err = run("dream", "--lessons", "hooks", "--ingest"); err != nil || !strings.Contains(out, "Queued proposal 1") || !strings.Contains(out, "card-not-read: 1") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, _ = run("dream", "pending"); !strings.Contains(out, "written from 20 card(s)") || !strings.Contains(out, "| 1. **The hook repeats.** Mark it once. (F-7001, F-7002)") {
		t.Fatalf("pending:\n%s", out)
	}
	t.Setenv("CERNE_ACTOR", "agent:x")
	if _, err := run("dream", "accept", "1"); err == nil || !strings.Contains(err.Error(), "human act") {
		t.Fatalf("an agent accepted the page: %v", err)
	}
	if _, err := run("show", "wiki:lessons/hooks"); err == nil {
		t.Fatal("a page is shown before the accept")
	}
	t.Setenv("CERNE_ACTOR", "human")
	if out, err = run("dream", "accept", "1"); err != nil || !strings.Contains(out, "cerne show wiki:lessons/hooks") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err = run("show", "wiki:lessons/hooks"); err != nil || !strings.Contains(out, "from 20 cards") || !strings.Contains(out, "Mark it once.") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, _ = run("search", "Mark it once"); !strings.Contains(out, "wiki:lessons/hooks") {
		t.Fatalf("search:\n%s", out)
	}
	for i := range 10 {
		addLessonsCard(t, repoDir, 8001+i, 0)
	}
	if out, _ = run("dream", "pending"); !strings.Contains(out, "The lessons page of hooks can be redone: 10 card(s)") {
		t.Fatalf("pending:\n%s", out)
	}
	if out, _ = run("dream", "pending", "--json"); !strings.Contains(out, "[]") || !strings.Contains(out, "can be redone") { // the second on stderr
		t.Fatalf("pending --json:\n%s", out)
	}
}

// F-0752 crit. 2: a model mode says the cards and the tokens, and sends nothing
// without a yes.
func TestDreamLessonsAsksBeforeSending(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer srv.Close()
	projDir, _ := lessonsProject(t, "openai-compatible", 20)
	t.Setenv("CERNE_LLM_ENDPOINT", srv.URL)
	out, err := execCerne(t, "dream", "--lessons", "hooks", "--dir", projDir)
	if err != nil || calls != 0 || !strings.Contains(out, "20 delivered card(s)") || !strings.Contains(out, "Nothing sent: add --yes") {
		t.Fatalf("%v, %d calls\n%s", err, calls, out)
	}
}
