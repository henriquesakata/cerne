package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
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

// F-0548 crit. 11: the research_new tool, through the real command path,
// records what `cerne research new` records: the body as the document, the
// sources linked, the follows saved, a bad body refused with nothing written.
func TestMCP_ResearchNewRecords(t *testing.T) {
	projDir, origin, repoDir := mcpFixture(t)
	cs, _, stop := startMCP(t, projDir)
	callTool(t, cs, "reference_new", map[string]any{"title": "Fonte", "url": "https://example.com/a", "body": "resumo"})
	// The fixture backend documents in pt-BR: only its headings count (F-0548 crit. 2).
	body := "## Método\n\nCinco buscas.\n\n## Achados\n\nA deriva dói.\n\n## Lacunas\n\nNenhuma.\n"
	if text := callTool(t, cs, "research_new", map[string]any{"question": "What hurts in SDD?", "body": body, "sources": []any{"R-0001"}, "components": []any{"sdd"}}); !strings.Contains(text, "Q-0001 recorded") {
		t.Fatalf("research_new = %q, want the created id", text)
	}
	if text := callTool(t, cs, "research_new", map[string]any{"question": "Counter-check on SDD", "body": body, "follows": []any{"Q-0001:contradicts"}}); !strings.Contains(text, "Q-0002 recorded") {
		t.Fatalf("research_new follows = %q", text)
	}
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "research_new", Arguments: map[string]any{"question": "No sections", "body": "just text"}})
	if err != nil || !res.IsError {
		t.Fatalf("a bad body must be a tool error: %v %+v", err, res)
	}
	before := gitHead(t, origin)
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if gitHead(t, origin) != before || gitHead(t, repoDir) != before {
		t.Error("the refused research moved the backend")
	}
	q1, err := store.LoadResearch(repoDir, "Q-0001")
	if err != nil || q1.Title != "What hurts in SDD?" || !slices.Equal(q1.Components, []string{"sdd"}) {
		t.Fatalf("Q-0001 = %+v (%v)", q1, err)
	}
	wantDoc(t, repoDir, "content/research/Q-0001.md", "Q-0001", body)
	if ref, _ := store.LoadReference(repoDir, "R-0001"); !slices.Equal(ref.Informs, []string{"Q-0001"}) {
		t.Errorf("R-0001 informs = %v, want Q-0001", ref.Informs)
	}
	if q2, _ := store.LoadResearch(repoDir, "Q-0002"); len(q2.Follows) != 1 || q2.Follows[0].Relation != "contradicts" {
		t.Errorf("Q-0002 follows = %+v", q2.Follows)
	}
}

// F-0548 crit. 9: brief lists the research, in text and in --json (with --all
// since F-0744, which counts it in the default map).
func TestBriefListsResearch(t *testing.T) {
	projDir, _, _ := setupProject(t)
	recordResearch(t, projDir, "Quais as dores do SDD?")
	out, err := execCerne(t, "brief", "--all", "--dir", projDir)
	if err != nil || !strings.Contains(out, "RESEARCH (1)") || !strings.Contains(out, "Q-0001") || !strings.Contains(out, "Quais as dores do SDD?") {
		t.Fatalf("brief: %v\n%s", err, out)
	}
	out, err = execCerne(t, "brief", "--all", "--json", "--dir", projDir)
	var d struct{ Research []struct{ ID, State, Title string } }
	if err != nil || json.Unmarshal([]byte(out), &d) != nil || len(d.Research) != 1 || d.Research[0].ID != "Q-0001" {
		t.Fatalf("brief --json: %v\n%s", err, out)
	}
}

// F-0635 crit. 3: show W- lists the research that informs the work, in text
// and in --json.
func TestShowWorkListsItsResearch(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if out, err := execCerne(t, "work", "start", "Investigar falta de memória", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	recordResearch(t, projDir, "Por que falta memória?", "--informs", "W-0001")
	out, err := execCerne(t, "show", "W-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("show: %v\n%s", err, out)
	}
	if !strings.Contains(out, "## research\nQ-0001  Por que falta memória?") {
		t.Fatalf("show W-0001 lacks its research:\n%s", out)
	}
	js, err := execCerne(t, "show", "W-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(js, "Q-0001  Por que falta memória?") {
		t.Fatalf("show --json lacks the research:\n%s", js)
	}
}

// F-0670 crit. 4, 5: show prints who made a research, with the effort when
// there is one; --json carries writes with effort and session; a research
// from before the stamp has no line and "writes": [].
func TestShowResearchWriter(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	for _, id := range []string{"Q-0001", "Q-0002", "Q-0003"} { // entities seeded bare: no stamp but the events below
		if err := store.SaveResearch(repoDir, store.Research{ID: id, Title: "Pesquisa " + id, CreatedAt: time.Now().UTC(), CreatedBy: "agent:m"}); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	for _, ev := range []domain.Event{
		{ID: "w1", At: day, EntityID: "Q-0001", Type: "research.created", Payload: map[string]string{"provider": "anthropic", "model": "claude-opus-5-5", "effort": "high", "source": "transcript", "session": "sess-1"}},
		{ID: "w2", At: day, EntityID: "Q-0002", Type: "research.created", Payload: map[string]string{"provider": "openai", "model": "gpt-x", "source": "declared"}},
	} {
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	for id, want := range map[string]string{
		"Q-0001": "written by anthropic/claude-opus-5-5 (effort high) on 2026-11-02\n",
		"Q-0002": "written by openai/gpt-x on 2026-11-02\n",
	} {
		out, err := execCerne(t, "show", id, "--dir", projDir)
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("show %s lacks %q (%v):\n%s", id, want, err, out)
		}
	}
	if out, _ := execCerne(t, "show", "Q-0003", "--dir", projDir); strings.Contains(out, "written by") {
		t.Errorf("an old research got a writer:\n%s", out)
	}
	js, err := execCerne(t, "show", "Q-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Writes []struct{ Effort, Session string }
	}
	if err := json.Unmarshal([]byte(js), &got); err != nil || len(got.Writes) != 1 || got.Writes[0].Effort != "high" || got.Writes[0].Session != "sess-1" {
		t.Errorf("json writes = %+v (%v)\n%s", got.Writes, err, js)
	}
	if js, _ := execCerne(t, "show", "Q-0003", "--json", "--dir", projDir); !strings.Contains(js, `"writes": []`) && !strings.Contains(js, `"writes":[]`) {
		t.Errorf("old research json lacks \"writes\": []:\n%s", js)
	}
}

// F-0670 crit. 8: research retag swaps the tags, refuses a near-duplicate
// component without --force, and leaves the rest of the research alone.
func TestResearchRetagCommand(t *testing.T) {
	projDir, _, _ := setupProject(t)
	recordResearch(t, projDir, "Quais as dores?", "--component", "sdd")
	if out, err := execCerne(t, "research", "retag", "Q-0001", "--dir", projDir); err == nil {
		t.Fatalf("retag with no axis ran:\n%s", out)
	}
	if out, err := execCerne(t, "research", "retag", "Q-0001", "--facet", "process", "--component", "docs", "--dir", projDir); err != nil || !strings.Contains(out, "Q-0001 retagged") {
		t.Fatalf("retag: %v\n%s", err, out)
	}
	out, _ := execCerne(t, "show", "Q-0001", "--dir", projDir)
	if !strings.Contains(out, "facets: process") || !strings.Contains(out, "components: docs") {
		t.Fatalf("show after retag:\n%s", out)
	}
	if out, err := execCerne(t, "research", "retag", "Q-0001", "--component", "docss", "--dir", projDir); err == nil {
		t.Fatalf("a near component was accepted:\n%s", out)
	}
	if out, err := execCerne(t, "research", "retag", "Q-0001", "--component", "docss", "--force", "--dir", projDir); err != nil {
		t.Fatalf("forced retag: %v\n%s", err, out)
	}
}
