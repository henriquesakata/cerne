package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// aboutProject is a project with one note about an invented bakery.
func aboutProject(t *testing.T) (projDir, origin, repoDir string) {
	t.Helper()
	projDir, origin, repoDir = setupProject(t)
	mustCerne(t, "note", "new", "Sourdough proofing needs a cold oven", "--gist", "proof overnight in the fridge", "--dir", projDir)
	return projDir, origin, repoDir
}

// F-0774 crit. 1, 2, 6: --about answers each question of one call, a comma
// being part of a question, in text and in --json.
func TestContextAboutCmd(t *testing.T) {
	projDir, _, _ := aboutProject(t)
	args := []string{"context", "--about", "sourdough proofing, cold oven", "--about", "kubernetes ingress", "--dir", projDir}
	out := mustCerne(t, args...)
	for _, want := range []string{"## sourdough proofing, cold oven\n",
		"Sourdough proofing needs a cold oven — proof overnight in the fridge\n",
		"## kubernetes ingress\nNothing in force answers this question"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	var got struct {
		Questions []struct {
			Question   string
			Unanswered bool
			Items      []struct{ ID, Question, Summary string }
		}
	}
	out = mustCerne(t, append(args, "--json")...)
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got.Questions) != 2 || len(got.Questions[0].Items) != 1 || got.Questions[0].Items[0].Question != "sourdough proofing, cold oven" || !got.Questions[1].Unanswered {
		t.Fatalf("json:\n%s", out)
	}
}

// F-0774 crit. 10: the command reads what this machine has and builds a
// missing index: a remote that is gone changes nothing.
func TestContextAboutOfflineBuildsTheIndex(t *testing.T) {
	projDir, origin, repoDir := aboutProject(t)
	if err := os.RemoveAll(origin); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(filepath.Dir(repoDir), "index.db")
	if err := os.Remove(db); err != nil {
		t.Fatal(err)
	}
	out := mustCerne(t, "context", "--about", "sourdough proofing", "--dir", projDir)
	if !strings.Contains(out, "Sourdough proofing needs a cold oven") {
		t.Fatalf("output:\n%s", out)
	}
}

// F-0774 crit. 1: exactly one of an id and --about, --file only with --about,
// and no empty question.
func TestContextAboutArguments(t *testing.T) {
	projDir, _, _ := aboutProject(t)
	for _, args := range [][]string{
		{"F-0001", "--about", "sourdough"},
		{},
		{"--file", "main.go"},
		{"F-0001", "--file", "main.go"},
		{"--about", "  "},
		{"--about", "sourdough", "--about", ""},
	} {
		out, err := execCerne(t, append(append([]string{"context"}, args...), "--dir", projDir)...)
		if !errors.Is(err, errContextArgs) {
			t.Errorf("context %q: err = %v\n%s", args, err, out)
		}
	}
}
