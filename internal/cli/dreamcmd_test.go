package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamCLIProject is a project whose backend queue holds a project proposal
// (#1), a personal one sits in its cache (#2) and an instruction one (#3).
func dreamCLIProject(t *testing.T) (projDir, repoDir, cacheDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	t.Setenv("CERNE_ACTOR", "human")
	cacheDir = filepath.Dir(repoDir)
	if err := os.WriteFile(filepath.Join(projDir, "AGENTS.md"), []byte("# Rules\nRun `make test` before you push.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := store.DreamProposal{Count: 3, Sessions: []string{"s1", "s2", "s3"}, Status: store.DreamOpen, Reason: "repeated",
		Excerpts: []store.DreamExcerpt{{Session: "s1", Text: "always go test"}}}
	one, two, three := base, base, base
	one.N, one.Kind, one.Scope, one.Title, one.Text = 1, "new", "project", "Use go test", "Run go test, never make test."
	two.N, two.Kind, two.Scope, two.Text = 2, "new", "personal", "Answer in Portuguese."
	three.N, three.Kind, three.Scope, three.Target, three.Line, three.Text = 3, "instruction", "project", "AGENTS.md", "Run `make test` before you push.", "Run `go test ./...` before you push."
	err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{one, three})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SavePersonalDream(cacheDir, []store.DreamProposal{two}); err != nil {
		t.Fatal(err)
	}
	return projDir, repoDir, cacheDir
}

// F-0618 crit. 7, 14
func TestDreamPending_ListsBothQueuesAndMarksThePersonalOne(t *testing.T) {
	projDir, _, _ := dreamCLIProject(t)
	out, err := execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil {
		t.Fatalf("pending: %v\n%s", err, out)
	}
	for _, want := range []string{"#1", "new", "3 sessions", "Run go test, never make test.", "#2", "personal", "this machine only", "#3", "instruction", "AGENTS.md"} {
		if !strings.Contains(out, want) {
			t.Errorf("pending lacks %q:\n%s", want, out)
		}
	}
	var list []store.DreamProposal
	js, err := execCerne(t, "dream", "pending", "--json", "--dir", projDir)
	if err != nil || json.Unmarshal([]byte(js), &list) != nil || len(list) != 3 || list[1].Scope != "personal" {
		t.Fatalf("pending --json = %v\n%s", err, js)
	}
}

// F-0618 crit. 7, 13, 15
func TestDreamAcceptAndReject_ThroughTheCommand(t *testing.T) {
	projDir, repoDir, _ := dreamCLIProject(t)
	out, err := execCerne(t, "dream", "accept", "1", "--dir", projDir)
	if err != nil || !strings.Contains(out, "#1 accepted") || !strings.Contains(out, "N-") {
		t.Fatalf("accept: %v\n%s", err, out)
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 1 || notes[0].Title != "Use go test" {
		t.Fatalf("notes = %+v; want the one the proposal made", notes)
	}
	out, err = execCerne(t, "dream", "accept", "3", "--dir", projDir)
	if err != nil || !strings.Contains(out, "-Run `make test` before you push.") || !strings.Contains(out, "+Run `go test ./...` before you push.") || !strings.Contains(out, "nothing was committed") {
		t.Fatalf("accept instruction: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(projDir, "AGENTS.md")); !strings.Contains(string(b), "go test ./...") {
		t.Fatalf("AGENTS.md = %q", b)
	}
	if _, err := execCerne(t, "dream", "accept", "1", "--dir", projDir); !errors.Is(err, app.ErrDreamDecided) {
		t.Errorf("accept twice: %v, want ErrDreamDecided", err)
	}
	if _, err := execCerne(t, "dream", "accept", "x", "--dir", projDir); err == nil {
		t.Error("accept x: no error")
	}
	out, err = execCerne(t, "dream", "reject", "2", "--reason", "too personal to share", "--dir", projDir)
	if err != nil || !strings.Contains(out, "#2 rejected") {
		t.Fatalf("reject: %v\n%s", err, out)
	}
	if out, _ := execCerne(t, "dream", "pending", "--dir", projDir); !strings.Contains(out, "No open dream proposals") {
		t.Errorf("pending after every decision:\n%s", out)
	}
}

// F-0618 crit. 14
func TestDreamAccept_PersonalPrintsTheTextAndTheMemoryFolder(t *testing.T) {
	projDir, repoDir, _ := dreamCLIProject(t)
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	mem := filepath.Join(root, "projects", dreamCLISlug(projDir), "memory")
	if err := os.MkdirAll(mem, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "accept", "2", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Answer in Portuguese.") || !strings.Contains(out, mem) || !strings.Contains(out, "no note was created") {
		t.Fatalf("accept personal: %v\n%s", err, out)
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 0 {
		t.Fatalf("a personal proposal made notes: %+v", notes)
	}
}

// F-0618 crit. 8
func TestDreamDecisionsAreHuman(t *testing.T) {
	projDir, repoDir, _ := dreamCLIProject(t)
	t.Setenv("CERNE_ACTOR", "agent")
	for _, verb := range []string{"accept", "reject"} {
		if _, err := execCerne(t, "dream", verb, "1", "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
			t.Errorf("%s as an agent: %v, want ErrHumanGate", verb, err)
		}
	}
	if q, _ := store.LoadDreamProposals(repoDir); q[0].Status != store.DreamOpen {
		t.Errorf("status = %s, want open", q[0].Status)
	}
}

// dreamCLISlug is the folder name Claude Code gives the project.
func dreamCLISlug(projDir string) string {
	return regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(project.MainCheckout(projDir), "-")
}
