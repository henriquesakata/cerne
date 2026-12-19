package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0666 crit. 1: the origin of a section is its source word, with reference
// files counted as the skill.
func TestGuideRef(t *testing.T) {
	for _, c := range []struct {
		s    guide.Section
		want string
	}{
		{guide.Section{Title: "How do I X?", Source: "faq"}, "faq:How do I X?"},
		{guide.Section{Title: "Flow", Source: "skill: Flow"}, "skill:Flow"},
		{guide.Section{Title: "Moves", Source: "reference: lifecycle.md"}, "skill:Moves"},
		{guide.Section{Title: "cerne show", Source: "help: cerne show"}, "help:cerne show"},
	} {
		if got := guideRef(c.s); got != c.want {
			t.Errorf("guideRef(%+v) = %q, want %q", c.s, got, c.want)
		}
	}
}

func guideWant(t *testing.T, q string) []string {
	t.Helper()
	var want []string
	for _, s := range guide.Search(guide.Corpus(Root()), q, 3) {
		want = append(want, guideRef(s))
	}
	return want
}

// F-0666 crit. 1, 5: the question lands in the project's private query log,
// with --dir or from the working directory, never in the backend clone.
func TestGuideRecordsQuestion(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CERNE_ACTOR", "agent")
	t.Setenv("CERNE_SESSION", "sess-g")
	if out, err := execCerne(t, "guide", "settings", "--dir", projDir); err != nil {
		t.Fatalf("guide: %v\n%s", err, out)
	}
	t.Chdir(projDir)
	if out, err := execCerne(t, "guide", "settings"); err != nil {
		t.Fatalf("guide: %v\n%s", err, out)
	}
	want := guideWant(t, "settings")
	if len(want) == 0 {
		t.Fatal("fixture question matches no section")
	}
	got := queryLog(t, repoDir)
	if len(got) != 2 {
		t.Fatalf("lines = %+v, want 2", got)
	}
	for _, q := range got {
		if q.Command != "guide" || q.Channel != "cli" || q.Actor != "agent" || q.Query != "settings" ||
			q.Session != "sess-g" || q.Results != len(want) || strings.Join(q.Top, "|") != strings.Join(want, "|") {
			t.Fatalf("line = %+v, want top %v", q, want)
		}
	}
	file := filepath.Join(filepath.Dir(repoDir), "querylog.ndjson")
	if st, err := os.Stat(file); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", st.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(repoDir, "querylog.ndjson")); !os.IsNotExist(err) {
		t.Fatalf("the log leaked into the backend clone: %v", err)
	}
}

// F-0666 crit. 1: a question that matches no section is logged too, with no top.
func TestGuideRecordsQuestionWithNoSection(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	out, err := execCerne(t, "guide", "zzqxplugh", "--dir", projDir)
	if err != nil || !strings.Contains(out, "No guide section matches") {
		t.Fatalf("err %v\n%s", err, out)
	}
	got := queryLog(t, repoDir)
	if len(got) != 1 || got[0].Command != "guide" || got[0].Results != 0 || len(got[0].Top) != 0 {
		t.Fatalf("lines = %+v", got)
	}
}

// F-0666 crit. 1: the MCP guide tool is recorded on the mcp channel; a
// read-only server and the guide-only server (no project) write nothing.
func TestMCPGuideRecordsQuestionAsMCP(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CERNE_ACTOR", "agent")
	if _, err := jsonExec(projDir, false)([]string{"guide", "--json", "settings"}, ""); err != nil {
		t.Fatal(err)
	}
	got := queryLog(t, repoDir)
	if len(got) != 1 || got[0].Command != "guide" || got[0].Channel != "mcp" {
		t.Fatalf("lines = %+v", got)
	}
	if _, err := jsonExec(projDir, true)([]string{"guide", "--json", "settings"}, ""); err != nil {
		t.Fatal(err)
	}
	t.Chdir(projDir) // inside the project, where a write could land
	if _, err := jsonExec("", true)([]string{"guide", "--json", "settings"}, ""); err != nil {
		t.Fatal(err)
	}
	if got := queryLog(t, repoDir); len(got) != 1 {
		t.Fatalf("a read-only server recorded: %+v", got)
	}
}

// F-0666 crit. 1: the catalog, --topics and --json with no question log nothing.
func TestGuideCatalogAndTopicsRecordNothing(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	for _, args := range [][]string{{"guide"}, {"guide", "--topics"}, {"guide", "--topics", "settings"}, {"guide", "--json"}} {
		if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	if got := queryLog(t, repoDir); len(got) != 0 {
		t.Fatalf("recorded: %+v", got)
	}
}

// F-0666 crit. 1, 5: outside a project the guide answers and writes nothing.
func TestGuideOutsideProjectRecordsNothing(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("CERNE_CACHE_DIR", cache)
	work := t.TempDir()
	t.Chdir(work)
	if out, err := execCerne(t, "guide", "settings"); err != nil || out == "" {
		t.Fatalf("err %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(work, "querylog.ndjson")); !os.IsNotExist(err) {
		t.Errorf("a log landed in the working directory: %v", err)
	}
	_ = filepath.WalkDir(cache, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "querylog.ndjson" {
			t.Errorf("found %s", p)
		}
		return nil
	})
}

// F-0666 crit. 1: a blank question is the catalog, not a question to record.
func TestGuideBlankQuestionRecordsNothing(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	for _, args := range [][]string{{"guide", "   "}, {"guide", "   ", "--json"}} {
		if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	if got := queryLog(t, repoDir); len(got) != 0 {
		t.Fatalf("recorded: %+v", got)
	}
}

// F-0666 crit. 1: every section of the real corpus has an origin the screen
// knows, and each of the three origins exists.
func TestGuideRefOriginsOfTheRealCorpus(t *testing.T) {
	seen := map[string]int{}
	for _, s := range guide.Corpus(Root()) {
		origin, _, ok := strings.Cut(guideRef(s), ":")
		if !ok || (origin != "faq" && origin != "skill" && origin != "help") {
			t.Fatalf("section %+v has ref %q", s, guideRef(s))
		}
		seen[origin]++
	}
	for _, o := range []string{"faq", "skill", "help"} {
		if seen[o] == 0 {
			t.Errorf("no section with origin %s: %v", o, seen)
		}
	}
}

// F-0666 crit. 5: a log that cannot be written changes neither the answer nor
// the exit code.
func TestGuideLogFailureKeepsAnswer(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	want, err := execCerne(t, "guide", "settings", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(filepath.Dir(repoDir), "querylog.ndjson")
	if err := os.RemoveAll(logPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(logPath, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := execCerne(t, "guide", "settings", "--json", "--dir", projDir)
	if err != nil || got != want {
		t.Fatalf("err %v\nwant %s\ngot %s", err, want, got)
	}
}
