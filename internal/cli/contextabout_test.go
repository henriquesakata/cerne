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
		"## kubernetes ingress\nNo note, decision or runbook in force answers this question."} {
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

// F-0774 crit. 4, 9: --file takes a path of the project, existing or not,
// absolute or relative to its root, and refuses one outside it, by "..", as an
// absolute path or through a link.
func TestContextAboutFilePaths(t *testing.T) {
	projDir, _, _ := aboutProject(t)
	mustCerne(t, "note", "new", "Mixer lock order", "--when", "edit:kitchen/**", "--dir", projDir)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(projDir, "away")); err != nil {
		t.Skip("no symlinks here: " + err.Error())
	}
	ask := []string{"context", "--about", "sourdough proofing", "--dir", projDir}
	for _, f := range []string{"kitchen/mixer.go", filepath.Join(projDir, "kitchen", "new.go")} {
		if out := mustCerne(t, append(ask, "--file", f)...); !strings.Contains(out, "Mixer lock order  · edit:kitchen/**") {
			t.Errorf("--file %s:\n%s", f, out)
		}
	}
	for _, f := range []string{"../x.go", "kitchen/../../x.go", filepath.Join(outside, "x.go"), "away/x.go", ".", ""} {
		out, err := execCerne(t, append(ask, "--file", f)...)
		if !errors.Is(err, errOutsideProject) {
			t.Errorf("--file %q: err = %v\n%s", f, err, out)
		}
	}
}

// F-0774 crit. 2, 4: the notes an agent gets are logged under the context
// "about", with no card; a person's run logs nothing.
func TestContextAboutLogsTheDelivery(t *testing.T) {
	noSession(t)
	t.Setenv("CERNE_ACTOR", "")
	for _, k := range []string{"CLAUDECODE", "CURSOR_AGENT", "COPILOT_CLI", "CODEX_THREAD_ID"} {
		t.Setenv(k, "")
	}
	projDir, _, repoDir := aboutProject(t)
	log := filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson")
	mustCerne(t, "context", "--about", "sourdough proofing", "--dir", projDir)
	if raw, err := os.ReadFile(log); err == nil {
		t.Fatalf("a person's run logged: %s", raw)
	}
	t.Setenv("CLAUDECODE", "1")
	mustCerne(t, "context", "--about", "sourdough proofing", "--dir", projDir)
	if got := deliveryLog(t, repoDir); !strings.Contains(got, `"note":"N-0001","channel":"context","context":"about","pack":true`) {
		t.Fatalf("log:\n%s", got)
	}
}

// F-0774 crit. 5: --budget reaches the package.
func TestContextAboutBudget(t *testing.T) {
	projDir, _, _ := aboutProject(t)
	out := mustCerne(t, "context", "--about", "sourdough proofing", "--budget", "1", "--dir", projDir)
	if !strings.Contains(out, "Left out by --budget: 1 answer.") || strings.Contains(out, "cold oven") {
		t.Fatalf("output:\n%s", out)
	}
}

// F-0774 crit. 2: a linked base's line comes under its own id.
func TestContextAboutLinkedBase(t *testing.T) {
	reader, _ := linkedCards(t)
	out := reader.ok(t, "context", "--about", "mask the taxpayer number")
	if !strings.Contains(out, "\nplat:N-9001  note  Mask the taxpayer number") {
		t.Fatalf("output:\n%s", out)
	}
}

// F-0774 crit. 4: the help says what a relative --file is relative to.
func TestContextAboutHelpOfFile(t *testing.T) {
	usage := newContextCmd().Flags().Lookup("file").Usage
	if !strings.Contains(usage, "relative to the project root or absolute") {
		t.Fatalf("usage = %q", usage)
	}
}

// F-0774 crit. 3: the help says the cap of delivered cards is per question.
func TestContextAboutHelpOfCards(t *testing.T) {
	if long := newContextCmd().Long; !strings.Contains(long, "up to three delivered cards like each question") {
		t.Fatalf("help = %q", long)
	}
}

// F-0774 crit. 3: every title is a line cerne search prints for the question,
// and a title is not logged as a delivered note.
func TestContextAboutTitlesAreSearchLines(t *testing.T) {
	noSession(t)
	t.Setenv("CLAUDECODE", "1")
	projDir, _, repoDir := aboutProject(t)
	mustCerne(t, "feature", "new", "Sourdough proofing timer", "--context", "the dough drifts", "--origin", "agent", "--dir", projDir)
	var got struct{ Titles []struct{ ID, Kind, State, Title string } }
	out := mustCerne(t, "context", "--about", "sourdough proofing", "--json", "--dir", projDir)
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	search := mustCerne(t, "search", "sourdough proofing", "--dir", projDir)
	if len(got.Titles) != 1 || got.Titles[0].State != "candidate" || got.Titles[0].Kind != "feature" || !strings.Contains(search, got.Titles[0].ID) {
		t.Fatalf("titles %+v, search:\n%s", got.Titles, search)
	}
	if log := deliveryLog(t, repoDir); strings.Contains(log, got.Titles[0].ID) {
		t.Fatalf("a title is not a delivery:\n%s", log)
	}
}

// F-0774 crit. 3: the help lists the titles among the parts of the package.
func TestContextAboutHelpOfTitles(t *testing.T) {
	if long := newContextCmd().Long; !strings.Contains(long, "titles of what else cerne search shows") {
		t.Fatalf("help = %q", long)
	}
}
