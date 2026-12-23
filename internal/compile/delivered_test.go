package compile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/ask"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func addResult(t *testing.T, dir, id, body string) {
	t.Helper()
	p := filepath.Join(dir, "content", "features", id, "result.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func addErrata(t *testing.T, dir, id, text string) {
	t.Helper()
	if err := store.AppendErrata(dir, id, text, "ator", time.Unix(0, 0).UTC()); err != nil {
		t.Fatal(err)
	}
}

func mustPage(t *testing.T, dir, name string) Page {
	t.Helper()
	pages, err := Pages(dir)
	if err != nil {
		t.Fatalf("Pages: %v", err)
	}
	p, ok := pageByName(pages, name)
	if !ok {
		t.Fatalf("no %s page in %v", name, pageRels(pages))
	}
	return p
}

// F-0716 crit. 1: an accepted feature feeds the module page, or the project
// page of a project with no modules, and counts as skipped without a module.
func TestPagesIncludeDone(t *testing.T) {
	t.Run("module", func(t *testing.T) {
		dir := seedBackend(t, "finance", "identity")
		addFeature(t, dir, "F-0001", "finance", domain.StateDone, "# F-0001\n")
		addFeature(t, dir, "F-0002", "", domain.StateDone, "# F-0002\n")
		if got := sourceIDs(mustPage(t, dir, "finance")); !equalStrings(got, []string{"F-0001"}) {
			t.Errorf("finance sources = %v, want [F-0001]", got)
		}
		if got := sourceIDs(mustPage(t, dir, "identity")); len(got) != 0 {
			t.Errorf("identity sources = %v, want none", got)
		}
		if n, err := ModulelessSkipped(dir); err != nil || n != 1 {
			t.Errorf("ModulelessSkipped = %d, %v, want 1", n, err)
		}
	})
	t.Run("no modules", func(t *testing.T) {
		dir := seedBackend(t)
		addFeature(t, dir, "F-0001", "", domain.StateDone, "# F-0001\n")
		addFeature(t, dir, "F-0002", "", domain.StateRejected, "# F-0002\n")
		addFeature(t, dir, "F-0003", "", domain.StateSuperseded, "# F-0003\n")
		if got := sourceIDs(mustPage(t, dir, "project")); !equalStrings(got, []string{"F-0001"}) {
			t.Errorf("project sources = %v, want [F-0001]", got)
		}
	})
}

// F-0716 crit. 2: a delivered feature reaches the prompt by what it delivered;
// with no filled result section, by the start of its documents, as before.
func TestDeliveredSourceCarriesTheResult(t *testing.T) {
	const spec = "# T\n\n## Problema\n\nHoje nada funciona.\n"
	cases := []struct {
		name, result string
		state        domain.FeatureState
		want, not    string
	}{
		{"done", "# T\n\n## Resultado\n<!-- guia -->\nEntrega o boleto.\n\n## Aceitação\n\nok\n", domain.StateDone, "Entrega o boleto.", "Hoje nada funciona"},
		{"implemented, English heading", "# T\n\n## Result\n\nShips the invoice.\n", domain.StateImplemented, "Ships the invoice.", "Hoje nada funciona"},
		{"section opens with a subheading", "# T\n\n## Resultado\n\n### Tela\n\nEntrega o boleto.\n\n## Aceitação\n\nok\n", domain.StateDone, "Entrega o boleto.", "Hoje nada funciona"},
		{"heading and comment inside a code fence", "# T\n\n## resultado\n\n```sh\n# instala\n```\n\nEntrega o boleto.\n", domain.StateDone, "Entrega o boleto.", "Hoje nada funciona"},
		{"section still the template", "# T\n\n## Resultado\n<!-- guia -->\n\n## Aceitação\n", domain.StateDone, "Hoje nada funciona", ""},
		{"no section", "# T\n\nTexto importado.\n", domain.StateDone, "Hoje nada funciona", ""},
		{"no result", "", domain.StateDone, "Hoje nada funciona", ""},
		{"not delivered yet", "# T\n\n## Resultado\n\nRascunho do result.\n", domain.StateInDevelopment, "Hoje nada funciona", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := seedBackend(t)
			addFeature(t, dir, "F-0001", "", c.state, spec)
			if c.result != "" {
				addResult(t, dir, "F-0001", c.result)
			}
			prompt := BuildPagePrompt(doclang.PT, mustPage(t, dir, "project"))
			if !strings.Contains(prompt, c.want) {
				t.Errorf("prompt misses %q:\n%s", c.want, prompt)
			}
			if c.not != "" && strings.Contains(prompt, c.not) {
				t.Errorf("prompt still carries %q:\n%s", c.not, prompt)
			}
		})
	}
}

// F-0716 crit. 2: the result excerpt has its own cap and an errata still
// reaches the prompt after a long result.
func TestDeliveredExcerptCapKeepsErrata(t *testing.T) {
	dir := seedBackend(t)
	addFeature(t, dir, "F-0001", "", domain.StateDone, "# T\n")
	addResult(t, dir, "F-0001", "## Resultado\n\n"+strings.Repeat("palavra ", 300)+"FIM\n")
	addErrata(t, dir, "F-0001", "Correção: o prazo é de 3 dias.")
	prompt := BuildPagePrompt(doclang.PT, mustPage(t, dir, "project"))
	if strings.Contains(prompt, "FIM") {
		t.Errorf("the long result entered whole")
	}
	if !strings.Contains(prompt, "o prazo é de 3 dias") {
		t.Errorf("the errata did not reach the prompt:\n%s", prompt)
	}
}

// complete records the delivery of a feature on the given day.
func complete(t *testing.T, dir, id string, day int) {
	t.Helper()
	ev := domain.Event{Type: "feature.completed", EntityID: id, At: time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC)}
	if err := store.AppendEvent(dir, ev); err != nil {
		t.Fatal(err)
	}
}

// F-0716 crit. 3: what is not delivered comes first, then the deliveries from
// the newest to the oldest, by the completion and not by the id; a card with no
// completion (imported) counts by its creation.
func TestPageOrdersByDelivery(t *testing.T) {
	dir := seedBackend(t)
	for _, id := range []string{"F-0001", "F-0002", "F-0003", "F-0004"} {
		addFeature(t, dir, id, "", domain.StateDone, "# T\n")
	}
	addFeature(t, dir, "F-0005", "", domain.StateApproved, "# T\n")
	addFeature(t, dir, "F-0006", "", domain.StateImplemented, "# T\n")
	complete(t, dir, "F-0002", 1)
	complete(t, dir, "F-0003", 9)
	complete(t, dir, "F-0004", 5)
	complete(t, dir, "F-0006", 7)
	complete(t, dir, "F-0002", 8) // delivered again after a revert: the last one counts
	want := []string{"F-0005", "F-0003", "F-0002", "F-0006", "F-0004", "F-0001"}
	if got := sourceIDs(mustPage(t, dir, "project")); !equalStrings(got, want) {
		t.Errorf("sources = %v, want %v", got, want)
	}
}

// F-0716 crit. 3, 5: whatever the number of features, the prompt stays under
// the ceiling and keeps the newest deliveries; the ones outside are counted,
// and only a change inside marks the page.
func TestPagePromptCeiling(t *testing.T) {
	const total = 400
	dir := seedBackend(t, "core")
	for i := 1; i <= total; i++ {
		id := fmt.Sprintf("F-%04d", i)
		addFeature(t, dir, id, "core", domain.StateDone, "# T\n")
		addResult(t, dir, id, "## Resultado\n\n"+strings.Repeat("ação ", 100)+"\n")
	}
	addFeature(t, dir, "F-0500", "core", domain.StateCandidate, "# T\n\nAinda não.\n")

	p := mustPage(t, dir, "core")
	n := utf8.RuneCountInString(BuildPagePrompt(doclang.PT, p))
	if n > maxPagePromptChars || n < maxPagePromptChars-1000 {
		t.Errorf("prompt has %d characters, want just under %d", n, maxPagePromptChars)
	}
	if ids := sourceIDs(p); ids[0] != "F-0500" || ids[1] != "F-0400" {
		t.Errorf("sources start with %v, want the live card and then the newest delivery", ids[:2])
	}
	if p.LeftOut == 0 || len(p.Sources)+p.LeftOut != total+1 {
		t.Errorf("%d sources + %d left out, want %d", len(p.Sources), p.LeftOut, total+1)
	}

	addResult(t, dir, "F-0001", "## Resultado\n\nOutro texto.\n")
	if mustPage(t, dir, "core").InputHash() != p.InputHash() {
		t.Error("a change in a feature left out marked the page")
	}
	addResult(t, dir, "F-0400", "## Resultado\n\nOutro texto.\n")
	if mustPage(t, dir, "core").InputHash() == p.InputHash() {
		t.Error("a change in a feature of the prompt did not mark the page")
	}
}

// F-0716 crit. 5: of a delivered feature, only the text the prompt carries
// marks the page, and a new delivery does.
func TestDeliveredHashFollowsThePrompt(t *testing.T) {
	dir := seedBackend(t)
	addFeature(t, dir, "F-0001", "", domain.StateDone, "# T\n")
	addResult(t, dir, "F-0001", "## Resultado\n\nEntrega.\n\n## Gauntlet\n\nRodada 1.\n")
	before := mustPage(t, dir, "project").InputHash()
	addResult(t, dir, "F-0001", "## Resultado\n\nEntrega.\n\n## Gauntlet\n\nRodada 2.\n")
	if mustPage(t, dir, "project").InputHash() != before {
		t.Error("an edit outside the result section marked the page")
	}
	addFeature(t, dir, "F-0002", "", domain.StateDone, "# T\n")
	if mustPage(t, dir, "project").InputHash() == before {
		t.Error("a new delivery did not mark the page")
	}
}

// F-0716 crit. 6: a compiled page with no source left is stale: the module lost
// its last feature or left the project, or the project gained modules. A file
// without the cerne stamp is not a compiled page.
func TestStaleListsOrphans(t *testing.T) {
	dir := seedBackend(t, "core", "gone")
	addFeature(t, dir, "F-0001", "core", domain.StateDone, "# T\n")
	addFeature(t, dir, "F-0002", "gone", domain.StateRejected, "# T\n")
	writeCompiled(t, dir, mustPage(t, dir, "core"))
	for _, p := range []Page{{Name: "gone", Rel: "modules/gone"}, {Name: "undeclared", Rel: "modules/undeclared"}, {Name: "project", Rel: "project"}} {
		writeCompiled(t, dir, p)
	}
	if err := os.WriteFile(filepath.Join(dir, "content", "wiki", "mine.md"), []byte("# Mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stale, err := Stale(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pageRels(stale), []string{"project", "modules/gone", "modules/undeclared"}; !equalStrings(got, want) {
		t.Errorf("Stale = %v, want %v", got, want)
	}

	// ask reads "which page has a source" from its own copy of the rule.
	for _, modules := range [][]string{{"core", "gone"}, nil} {
		dir := seedBackend(t, modules...)
		addFeature(t, dir, "F-0001", "core", domain.StateDone, "# T\n")
		addFeature(t, dir, "F-0002", "gone", domain.StateRejected, "# T\n")
		if err := store.SaveDecision(dir, store.Decision{ID: "D-0001", Title: "ADR", State: domain.DecisionActive, CreatedAt: time.Unix(0, 0).UTC(), UpdatedAt: time.Unix(0, 0).UTC()}); err != nil {
			t.Fatal(err)
		}
		pages, err := Pages(dir)
		if err != nil {
			t.Fatal(err)
		}
		live, err := ask.LiveWikiPages(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range pages {
			if live[p.Rel] != (len(p.Sources) > 0) {
				t.Errorf("modules %v, page %s: ask says live=%v, compile has %d sources", modules, p.Rel, live[p.Rel], len(p.Sources))
			}
		}
		if compilable := Compilable(pages, ""); len(live) != len(compilable) {
			t.Errorf("modules %v: ask says %v, compile %v", modules, live, pageRels(compilable))
		}
	}
}
