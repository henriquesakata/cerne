package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const researchBody = "## Método\n\nBusquei cinco fontes.\n\n## Achados\n\nA deriva da spec dói mais.\n\n## Lacunas\n\nNenhuma.\n"

// recordResearch runs `research new` through the CLI and returns stdout and
// stderr.
func recordResearch(t *testing.T, projDir, question string, extra ...string) (stdout, stderr string) {
	t.Helper()
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte(researchBody), 0o644); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"research", "new", question, "--file", body, "--dir", projDir}, extra...)
	stdout, stderr, err := execCerneSplit(t, args...)
	if err != nil {
		t.Fatalf("research new: %v\n%s\n%s", err, stdout, stderr)
	}
	return stdout, stderr
}

func newSource(t *testing.T, projDir, url string) {
	t.Helper()
	if out, err := execCerne(t, "reference", "new", "Fonte "+url, "--url", url, "--dir", projDir); err != nil {
		t.Fatalf("reference new: %v\n%s", err, out)
	}
}

// F-0548 crit. 6: show prints the question, date, actor, body, sources, what
// it follows and what follows it; --json carries the same.
func TestShowResearch(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newSource(t, projDir, "http://a")
	newSource(t, projDir, "http://b")
	recordResearch(t, projDir, "Quais as dores do SDD?", "--sources", "R-0001,R-0002", "--component", "sdd")
	recordResearch(t, projDir, "Contraprova do SDD", "--follows", "Q-0001:contradicts")

	out, err := execCerne(t, "show", "Q-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("show: %v\n%s", err, out)
	}
	for _, want := range []string{"Q-0001", "research", "Quais as dores do SDD?", "by: ", "components: sdd", "A deriva da spec dói mais.",
		"R-0001", "R-0002", "http://a", "followed by: Q-0002 (contradicts)"} {
		if !strings.Contains(out, want) {
			t.Errorf("show Q-0001 lacks %q:\n%s", want, out)
		}
	}
	out, _ = execCerne(t, "show", "Q-0002", "--dir", projDir)
	if !strings.Contains(out, "follows: Q-0001 (contradicts)") {
		t.Errorf("show Q-0002 lacks the follows line:\n%s", out)
	}

	out, err = execCerne(t, "show", "Q-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Kind   string `json:"kind"`
		Entity struct {
			ID         string `json:"id"`
			Title      string `json:"title"`
			CreatedAt  string `json:"created_at"`
			CreatedBy  string `json:"created_by"`
			Sources    []struct{ ID string }
			FollowedBy []struct{ ID, Relation string } `json:"followed_by"`
		}
		Content []struct{ Body string }
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	e := got.Entity
	if got.Kind != "research" || e.ID != "Q-0001" || e.CreatedAt == "" || e.CreatedBy == "" || len(e.Sources) != 2 ||
		len(e.FollowedBy) != 1 || e.FollowedBy[0].ID != "Q-0002" || e.FollowedBy[0].Relation != "contradicts" ||
		len(got.Content) != 1 || !strings.Contains(got.Content[0].Body, "Lacunas") {
		t.Fatalf("show --json = %+v\n%s", got, out)
	}
}

// F-0548 crit. 7: list is newest first, shows the source count and what each
// follows; --component filters.
func TestResearchList(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newSource(t, projDir, "http://a")
	recordResearch(t, projDir, "Primeira pergunta", "--sources", "R-0001", "--component", "sdd")
	recordResearch(t, projDir, "Segunda pergunta", "--follows", "Q-0001:confirms", "--component", "redis")

	out, err := execCerne(t, "research", "list", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	i1, i2 := strings.Index(out, "Q-0001"), strings.Index(out, "Q-0002")
	if i2 < 0 || i1 < 0 || i2 > i1 {
		t.Fatalf("not newest first:\n%s", out)
	}
	if !strings.Contains(out, "1 source") || !strings.Contains(out, "follows Q-0001:confirms") {
		t.Errorf("list lacks the source count or the follows:\n%s", out)
	}
	out, _ = execCerne(t, "research", "list", "--component", "sdd", "--dir", projDir)
	if !strings.Contains(out, "Q-0001") || strings.Contains(out, "Q-0002") {
		t.Errorf("--component sdd:\n%s", out)
	}
	out, err = execCerne(t, "research", "list", "--json", "--dir", projDir)
	var js struct{ Research []struct{ ID string } }
	if err != nil || json.Unmarshal([]byte(out), &js) != nil || len(js.Research) != 2 || js.Research[0].ID != "Q-0002" {
		t.Fatalf("list --json: %v\n%s", err, out)
	}
}

// F-0548 crit. 8: a similar earlier question is a stderr warning, never a refusal.
func TestResearchNewWarnsOnSimilar(t *testing.T) {
	projDir, _, _ := setupProject(t)
	recordResearch(t, projDir, "Quais as dores de quem usa spec-driven development?")
	_, stderr := recordResearch(t, projDir, "Quais são as dores de quem usa spec-driven development")
	if !strings.Contains(stderr, "similar earlier research: Q-0001") || !strings.Contains(stderr, "--follows Q-0001:") {
		t.Fatalf("stderr = %q", stderr)
	}
}

// F-0548 crit. 2: a refused body prints the model and writes nothing.
func TestResearchNewRefusesWithoutSections(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	body := filepath.Join(t.TempDir(), "b.md")
	_ = os.WriteFile(body, []byte("so um texto\n"), 0o644)
	out, err := execCerne(t, "research", "new", "Q?", "--file", body, "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "## Método") || !strings.Contains(err.Error(), "## Lacunas") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if _, statErr := os.Stat(filepath.Join(repoDir, "entities", "research", "Q-0001.json")); statErr == nil {
		t.Error("a refused research was written")
	}
}

// F-0548 crit. 4 (N-0162): a malformed --follows is refused by the command,
// with a real project and --dir so the error is the flag's, not the config's.
func TestResearchNewRefusesBadFollows(t *testing.T) {
	projDir, _, _ := setupProject(t)
	body := filepath.Join(t.TempDir(), "b.md")
	_ = os.WriteFile(body, []byte(researchBody), 0o644)
	for _, bad := range []string{"Q-0001", "Q-0001:agrees"} {
		_, err := execCerne(t, "research", "new", "Q?", "--file", body, "--follows", bad, "--dir", projDir)
		if err == nil || !strings.Contains(err.Error(), "--follows") {
			t.Errorf("--follows %q: err = %v", bad, err)
		}
	}
}

// F-0548 crit. 3: reference new and reference link accept a research as target.
func TestReferenceInformsResearchCLI(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	recordResearch(t, projDir, "Uma pergunta")
	if out, err := execCerne(t, "reference", "new", "Fonte", "--url", "http://a", "--informs", "Q-0001", "--dir", projDir); err != nil {
		t.Fatalf("reference new --informs Q-: %v\n%s", err, out)
	}
	newSource(t, projDir, "http://b")
	if out, err := execCerne(t, "reference", "link", "R-0002", "--informs", "Q-0001", "--dir", projDir); err != nil {
		t.Fatalf("reference link --informs Q-: %v\n%s", err, out)
	}
	if _, err := execCerne(t, "reference", "link", "R-0002", "--informs", "Q-0009", "--dir", projDir); err == nil {
		t.Error("link to a missing research accepted")
	}
	if out, _ := execCerne(t, "show", "Q-0001", "--dir", projDir); !strings.Contains(out, "R-0001") || !strings.Contains(out, "R-0002") {
		t.Errorf("show lacks the sources:\n%s", out)
	}
	_ = repoDir
}

// F-0548 crit. 9: brief lists the research, in text and in --json.
func TestBriefListsResearch(t *testing.T) {
	projDir, _, _ := setupProject(t)
	recordResearch(t, projDir, "Quais as dores do SDD?")
	out, err := execCerne(t, "brief", "--dir", projDir)
	if err != nil || !strings.Contains(out, "RESEARCH (1)") || !strings.Contains(out, "Q-0001") || !strings.Contains(out, "Quais as dores do SDD?") {
		t.Fatalf("brief: %v\n%s", err, out)
	}
	out, err = execCerne(t, "brief", "--json", "--dir", projDir)
	var d struct{ Research []struct{ ID, State, Title string } }
	if err != nil || json.Unmarshal([]byte(out), &d) != nil || len(d.Research) != 1 || d.Research[0].ID != "Q-0001" {
		t.Fatalf("brief --json: %v\n%s", err, out)
	}
}
