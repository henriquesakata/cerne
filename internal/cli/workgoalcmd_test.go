package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0835 crit. 12, 13, 16: --goal on start and link, and the goal in the list
// and in show, text and --json.
func TestWorkGoalCommands(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	mustCerne(t, "work", "start", "Conduzir a fila", "--goal", "Ver o custo por modelo", "--dir", projDir)
	for _, args := range [][]string{{"work", "list"}, {"show", "W-0001"}} {
		if out := mustCerne(t, append(args, "--dir", projDir)...); !strings.Contains(out, "goal: Ver o custo por modelo") {
			t.Errorf("%v without the goal:\n%s", args, out)
		}
		out := mustCerne(t, append(args, "--json", "--dir", projDir)...)
		if !json.Valid([]byte(out)) || !strings.Contains(out, `"goal": "Ver o custo por modelo"`) {
			t.Errorf("%v --json without the goal:\n%s", args, out)
		}
	}
	if out := mustCerne(t, "work", "link", "W-0001", "--goal", "Outro alvo", "--dir", projDir); !strings.Contains(out, "W-0001: goal Outro alvo") || strings.Contains(out, "nothing to change") {
		t.Fatalf("link --goal: %q", out)
	}
	if out := mustCerne(t, "work", "link", "W-0001", "--goal", "", "--dir", projDir); !strings.Contains(out, "W-0001: goal cleared") {
		t.Fatalf("link --goal \"\": %q", out)
	}
	if w, err := store.LoadWork(repoDir, "W-0001"); err != nil || w.Goal != "" {
		t.Fatalf("goal = %q, %v", w.Goal, err)
	}
	if out := mustCerne(t, "work", "list", "--dir", projDir); strings.Contains(out, "goal:") {
		t.Fatalf("list shows an empty goal: %q", out)
	}
	if _, err := execCerne(t, "work", "link", "W-0001", "--dir", projDir); err == nil {
		t.Fatal("link with no flag: want a refusal")
	}
	if _, err := execCerne(t, "work", "start", "Outra", "--goal", "a\nb", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "one line") {
		t.Fatalf("goal with a line break: %v", err)
	}
}

// handoff link shares the flags of work link and takes no goal.
func TestHandoffLinkTakesNoGoal(t *testing.T) {
	projDir, _ := handoffProject(t)
	if _, err := execCerne(t, "handoff", "link", "HO-0001", "--goal", "x", "--dir", projDir); err == nil {
		t.Fatal("handoff link --goal: want a refusal")
	}
}

// F-0835 crit. 15: a work left open with two cards and no goal gets one line
// with the command, in the docs language; one card, or a goal, gets none.
func TestWorkGoalReminder(t *testing.T) {
	projDir, repoDir := handoffProject(t)
	newFeature(t, projDir, "Feature B", 2)
	const ask = `cerne work link W-0001 --goal "`
	out := mustCerne(t, "work", "link", "W-0001", "--ref", "F-0002", "--dir", projDir)
	if !strings.Contains(out, ask) || !strings.Contains(out, string(store.DocsLanguage(repoDir))) || !strings.Contains(out, "no ids") {
		t.Fatalf("link to two cards: %q", out)
	}
	if out := mustCerne(t, "work", "link", "W-0001", "--unlink", "F-0002", "--dir", projDir); strings.Contains(out, "--goal") {
		t.Fatalf("link back to one card: %q", out)
	}
	mustCerne(t, "work", "link", "W-0001", "--ref", "F-0002", "--dir", projDir)
	if out := mustCerne(t, "handoff", "take", "HO-0001", "--dir", projDir); !strings.Contains(out, `cerne work link W-0002 --goal "`) {
		t.Fatalf("take of two cards: %q", out)
	}
	if out := mustCerne(t, "work", "link", "W-0002", "--goal", "Alvo", "--dir", projDir); strings.Contains(out, "--goal") {
		t.Fatalf("link that sets the goal: %q", out)
	}
	if out := mustCerne(t, "work", "start", "Investigar dois cards", "--ref", "F-0001,F-0002", "--dir", projDir); !strings.Contains(out, `cerne work link W-0003 --goal "`) {
		t.Fatalf("start with two cards: %q", out)
	}
	if out := mustCerne(t, "work", "start", "Revisar algo isolado", "--ref", "F-0001", "--dir", projDir); strings.Contains(out, "--goal") {
		t.Fatalf("start with one card: %q", out)
	}
}
