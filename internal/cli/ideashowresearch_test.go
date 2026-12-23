package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0718 crit. 4, 7: show I- lists the research that informs the idea, newest
// first, in every state, in text and JSON, leaving out one that does not read.
func TestShowIdeaListsInformingResearch(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	ideaCmd(t, projDir, "new", "exportar o kanban")
	ideaCmd(t, projDir, "new", "outra ideia")
	ideaCmd(t, projDir, "new", "ideia sem pesquisa")
	show := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(append([]string{"show"}, args...), "--dir", projDir)...)
		if err != nil {
			t.Fatalf("show %v: %v\n%s", args, err, out)
		}
		return out
	}
	bare := show("I-0003")
	// before the research: a mutation cleans what is not committed
	ideaCmd(t, projDir, "promote", "I-0001", "--allow-incomplete")
	ideaCmd(t, projDir, "drop", "I-0002", "--reason", "não deu")

	for i, day := range []int{2, 9, 5} {
		q := store.Research{ID: []string{"Q-0001", "Q-0002", "Q-0003"}[i], Title: []string{"a primeira", "a última", "a do meio"}[i],
			Informs: []string{"I-0001", "I-0002"}, CreatedAt: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC)}
		if err := store.SaveResearch(repoDir, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repoDir, "entities", "research", "Q-0004.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	want := "## research\nQ-0002  2026-12-09  a última\nQ-0003  2026-12-05  a do meio\nQ-0001  2026-12-02  a primeira\n"
	for _, id := range []string{"I-0001", "I-0002"} {
		if out := show(id); !strings.Contains(out, want) {
			t.Fatalf("show %s lacks the research block:\n%s", id, out)
		}
		var doc struct {
			Research []store.Research `json:"research"`
			Content  []showDocJSON    `json:"content"`
		}
		out := show(id, "--json")
		if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Research) != 3 || doc.Research[0].ID != "Q-0002" || doc.Research[0].Title != "a última" {
			t.Fatalf("show %s --json: %v\n%s", id, err, out)
		}
		for _, d := range doc.Content {
			if d.Name == "research" {
				t.Fatalf("show %s --json repeats the research as content:\n%s", id, out)
			}
		}
	}
	if out := show("I-0003"); out != bare || strings.Contains(show("I-0003", "--json"), `"research"`) {
		t.Fatalf("an idea with no research changed:\n%s\nwas:\n%s", out, bare)
	}
}
