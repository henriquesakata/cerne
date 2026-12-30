package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// T-0006 criterion 5: the UI form posts prefix "B" with the three fields; the
// card is born approved with a human origin, even when the server runs inside
// an agent session (the person at the form is the human).
func TestServerCreatesBug(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "agent")
	repoDir, projDir, _ := newGitBackend(t)

	var got struct {
		Feature store.Feature `json:"feature"`
	}
	rec := doJSON(t, New(repoDir, projDir, ""), http.MethodPost, "/api/features",
		`{"prefix":"B","title":"Salvar quebra","context":"O salvar falha","steps":"1. salvar","expected":"salvar ok"}`, &got)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body: %s", rec.Code, rec.Body.String())
	}
	if f := got.Feature; !strings.HasPrefix(f.ID, "B-") || f.State != domain.StateApproved || f.Origin != "human" {
		t.Fatalf("feature = %+v, want a B- approved with human origin", f)
	}
	spec, err := os.ReadFile(app.FeatureDocPath(repoDir, got.Feature.ID, "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"O salvar falha", "1. salvar", "salvar ok", "Barra: não aplicável"} {
		if !strings.Contains(string(spec), want) {
			t.Errorf("spec missing %q:\n%s", want, spec)
		}
	}

	// The form's origin is human by construction: no relayed quote is invented.
	evs, err := store.ReadAllEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if e.EntityID == got.Feature.ID && e.Type == "feature.created" {
			if _, ok := e.Payload["on_behalf"]; ok {
				t.Fatalf("payload = %v, want no on_behalf key", e.Payload)
			}
			if e.Payload["approved"] != "by report" {
				t.Fatalf("payload = %v, want approved=by report", e.Payload)
			}
		}
	}

	var errBody map[string]string
	rec = doJSON(t, New(repoDir, projDir, ""), http.MethodPost, "/api/features",
		`{"prefix":"B","title":"Sem relato"}`, &errBody)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty report status = %d, want 422; body: %s", rec.Code, rec.Body.String())
	}
}

// F-0611 crit. 8: the form's optional level goes on top of the report as the
// level line; no choice writes no line and is no refusal; a value outside the
// set is 422 and writes no card.
func TestServerBugLevel(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	post := func(title, level string) (int, store.Feature) {
		var got struct {
			Feature store.Feature `json:"feature"`
		}
		rec := doJSON(t, New(repoDir, projDir, ""), http.MethodPost, "/api/features",
			`{"prefix":"B","title":"`+title+`","context":"O salvar falha","level":"`+level+`"}`, &got)
		return rec.Code, got.Feature
	}
	specOf := func(f store.Feature) string {
		raw, err := os.ReadFile(app.FeatureDocPath(repoDir, f.ID, "spec.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	// The values the form's select really sends, then an English one.
	for i, tc := range []struct{ title, sent, line string }{
		{"Alfa tela de ajustes", "padrão", "**Nível:** padrão"},
		{"Delta lista de contatos", "leve", "**Nível:** leve"},
		{"Epsilon relatorio mensal", "avançado", "**Nível:** avançado"},
		{"Zeta busca global", "standard", "**Nível:** padrão"},
	} {
		if code, f := post(tc.title, tc.sent); code != http.StatusCreated || !strings.Contains(specOf(f), "\n"+tc.line+"\n\n## Contexto") {
			t.Fatalf("case %d (%s): %d\n%s", i, tc.sent, code, specOf(f))
		}
	}
	if code, f := post("Beta exportar planilha", ""); code != http.StatusCreated || strings.Contains(specOf(f), "Nível") {
		t.Fatalf("no level: %d\n%s", code, specOf(f))
	}
	before, _ := store.LoadAllFeatures(repoDir)
	if code, _ := post("Gama importar contatos", "médio"); code != http.StatusUnprocessableEntity {
		t.Fatalf("médio: status = %d, want 422", code)
	}
	if after, _ := store.LoadAllFeatures(repoDir); len(after) != len(before) {
		t.Fatal("a refused level wrote a card")
	}
}

// F-0802 crit. 8: the card page gets the situation of a voted bug, and nothing
// for any other card.
func TestServerFeatureCarriesTheBugVote(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "agent")
	repoDir, projDir, _ := newGitBackend(t)
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte("[project]\nname = \"demo\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := app.CreateBugWithSpec(repoDir, projDir, "Save crashes", "", "", []string{"code"}, []string{"store"}, nil,
		spectmpl.BugBodyIn(doclang.PT, "breaks at save", "1. save", "saves", "padrão"), false, "", "", "", app.DocAuthor{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	vote := func() string {
		var got struct {
			BugVote string `json:"bug_vote"`
		}
		rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/features/"+f.ID, "", &got)
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return got.BugVote
	}
	check := func(verdict, report string) {
		if _, err := app.VerifyBug(repoDir, projDir, f.ID, app.BugCheck{Verdict: verdict, Report: report}); err != nil {
			t.Fatal(err)
		}
	}
	if got := vote(); got != "" {
		t.Errorf("no check: %q", got)
	}
	check("not-a-bug", "one")
	if got := vote(); got != "second_vote" {
		t.Errorf("one not-a-bug: %q", got)
	}
	check("not-a-bug", "two")
	if got := vote(); got != "reject" {
		t.Errorf("two: %q", got)
	}
	check("unsure", "three")
	if got := vote(); got != "person" {
		t.Errorf("disagreement: %q", got)
	}
	if err := project.SetSetting(projDir, "gates.bug_check", project.ScopeProject, "off"); err != nil {
		t.Fatal(err)
	}
	if got := vote(); got != "" {
		t.Errorf("key off: %q", got)
	}
	if err := project.SetSetting(projDir, "gates.bug_check", project.ScopeProject, "on"); err != nil {
		t.Fatal(err)
	}
	// F-0802 crit. 5: the person at the screen ends it, whatever env the server runs in.
	rec := doJSON(t, New(repoDir, projDir, ""), http.MethodPost, "/api/features/"+f.ID+"/transition", `{"action":"reject","reason":"by design"}`, &map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("reject from the screen: %d %s", rec.Code, rec.Body.String())
	}
}
