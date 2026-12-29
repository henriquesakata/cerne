package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// deliveredSummaryCard seeds F-0001 in state with a spec, a plan and a result
// whose body is result, with no Gauntlet record: no measured experience.
func deliveredSummaryCard(t *testing.T, state domain.FeatureState, result string) (projDir, repoDir string, docs map[string]string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	docs = map[string]string{"spec": realDoc("F-0001", "Corpo da spec."), "plan": realDoc("F-0001", "Corpo do plano."), "result": "---\ncerne_id: F-0001\n---\n\n# Título\n\n" + result + "\n"}
	seedDocFeature(t, repoDir, "F-0001", state, docs["spec"], docs["plan"])
	writeDoc(t, repoDir, "F-0001", "result.md", docs["result"])
	commitBackend(t, repoDir)
	return projDir, repoDir, docs
}

// docLine is how the summary names a document: name (N lines) and its command.
func docLine(id, name, body string) string {
	return docSize(name, body) + ": cerne show " + id + " --doc " + name
}

func summaryDocLines(docs map[string]string) string {
	var lines []string
	for _, name := range featureDocNames {
		lines = append(lines, docLine("F-0001", name, docs[name]))
	}
	return "\n## documents\n" + strings.Join(lines, "\n") + "\n"
}

// F-0778 crit. 1: a delivered card, implemented or done, prints the header, the
// Result section, the experience and a line per document, in that order.
func TestShowSummaryOfDeliveredCard(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := deliveredWithCriticPass(t, projDir, repoDir, "atribuicaoerrada")
	result := realDoc(id, "## Resultado\n\nParcelas entregues.\n\n### Detalhe\n\nSem juros.\n\n## Entrega\n\n- Commit: abc\n\nCritérios aceitos pela marca de teste: 1\n\n## Aceitação\n\nnaoentra")
	writeDoc(t, repoDir, id, "result.md", result)
	commitBackend(t, repoDir)
	for _, state := range []domain.FeatureState{domain.StateImplemented, domain.StateDone} {
		setState(t, repoDir, id, state)
		exp, err := app.ExperienceOf(repoDir, id)
		if err != nil {
			t.Fatal(err)
		}
		out := runOK(t, "show", id, "--dir", projDir)
		// the header already gives the id, the state and the title
		_, experience, _ := strings.Cut(exp.Text, "\n")
		header := id + "  feature  [" + string(state) + "]  Parcelamento\n"
		section := "\n## Resultado\n\nParcelas entregues.\n\n### Detalhe\n\nSem juros.\n"
		at := -1
		for _, part := range []string{header, section, "\n## experience\n" + experience, "\n## documents\nspec (", "\nresult ("} {
			i := strings.Index(out, part)
			if i <= at {
				t.Fatalf("%s: %q missing or out of order:\n%s", state, part, out)
			}
			at = i
		}
		wantAll(t, "summary", out, docLine(id, "result", result))
		wantNone(t, "summary", out, "naoentra", "## Entrega", "Corpo do", "## result\n", "(continues")
	}
}

// F-0778 crit. 1: the section goes by the document language's name, and a light
// card's short result is summarised like any other.
func TestShowSummaryOfEnglishResult(t *testing.T) {
	projDir, _, docs := deliveredSummaryCard(t, domain.StateDone, "## Result\n\nShipped.")
	out := runOK(t, "show", "F-0001", "--dir", projDir)
	want := "F-0001  feature  [done]  Feature F-0001\n\n## Result\n\nShipped.\n" + summaryDocLines(docs)
	if out != want {
		t.Fatalf("show =\n%s\nwant\n%s", out, want)
	}
}

// F-0778 crit. 2: a Result section past 1,500 characters is cut at the end of a
// paragraph, and the summary says it goes on.
func TestShowSummaryCutsALongResult(t *testing.T) {
	var paras []string
	for i := range 40 {
		paras = append(paras, fmt.Sprintf("p%02d %s", i, strings.Repeat("ç", 95)))
	}
	projDir, _, docs := deliveredSummaryCard(t, domain.StateDone, "## Resultado\n\n"+strings.Join(paras, "\n\n"))
	out := runOK(t, "show", "F-0001", "--dir", projDir)
	// 14 paragraphs of 99 characters and their blank lines make 1,412 (with the
	// heading, 1,426); the 15th would pass 1,500.
	want := "F-0001  feature  [done]  Feature F-0001\n\n## Resultado\n\n" + strings.Join(paras[:14], "\n\n") +
		"\n\n(continues: cerne show F-0001 --doc result)\n" + summaryDocLines(docs)
	if out != want {
		t.Fatalf("show =\n%s\nwant\n%s", out, want)
	}
}

// F-0778 crit. 2: a list has no blank lines: each item ends a paragraph. A
// blank line inside a code fence ends none.
func TestCutAtParagraph(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
		cut            bool
	}{
		{"fits", "aaa\n\nbbb", "aaa\n\nbbb", false},
		{"blank line", "aaaa\n\nbbbb\n\ncccc", "aaaa\n\nbbbb", true},
		{"list items", "- aaaa\n- bbbb\n  more\n- cccc", "- aaaa", true},
		{"numbered items", "1. aaaa\n2. bbbb\n3. cccc", "1. aaaa", true},
		{"intro and numbered items", "in:\n1) aa\n2) bb\n3) cc", "in:\n1) aa", true},
		{"a year is not an item", "aa landed in\n2026. bbbb\n\ncc", "aa landed in\n2026. bbbb", true},
		{"a heading is not the end", "aaaa\n\n### b\n\nccccccc", "aaaa", true},
		{"a heading keeps its paragraph", "### b\n\nccccccccccccc\n\ndd", "### b\n\nccccccccccccc", true},
		{"fence", "aa\n\n```\nbbbb\n\ncccc\n```", "aa", true},
		{"one long paragraph stays whole", "aaaaaaaaaaaaaaa\nbbbb\n\ncc", "aaaaaaaaaaaaaaa\nbbbb", true},
		{"no paragraph end", "aaaaaaaaaaaaaaaaaaaa", "aaaaaaaaaaaaaaaaaaaa", false},
	} {
		got, cut := cutAtParagraph(tc.in, 12)
		if got != tc.want || cut != tc.cut {
			t.Errorf("%s: cutAtParagraph = %q, %v; want %q, %v", tc.name, got, cut, tc.want, tc.cut)
		}
	}
}

// F-0778 crit. 3: no measured experience, no experience block; no Result
// section (or an empty one), the whole result as before.
func TestShowSummaryWithoutExperienceOrSection(t *testing.T) {
	projDir, _, _ := deliveredSummaryCard(t, domain.StateDone, "## Resultado\n\nFeito.")
	wantNone(t, "no experience", runOK(t, "show", "F-0001", "--dir", projDir), "## experience")

	for name, body := range map[string]string{"no section": "Só texto.", "empty section": "## Resultado\n<!-- guia -->\n\n## Aceitação\n\ncrit 1 ok."} {
		projDir, _, docs := deliveredSummaryCard(t, domain.StateDone, body)
		out := runOK(t, "show", "F-0001", "--dir", projDir)
		want := "F-0001  feature  [done]  Feature F-0001\n\n## result\n" + strings.TrimRight(docs["result"], "\n") + "\n\n" +
			otherDocsLine("F-0001", docSize("spec", docs["spec"]), docSize("plan", docs["plan"])) + "\n"
		if out != want {
			t.Fatalf("%s: show =\n%s\nwant\n%s", name, out, want)
		}
	}
}

// F-0778 crit. 4: --doc result, --all and --json answer as before.
func TestShowSummaryLeavesTheOtherReadsAlone(t *testing.T) {
	projDir, _, docs := deliveredSummaryCard(t, domain.StateDone, "## Resultado\n\nFeito.")
	raw := strings.TrimRight(docs["result"], "\n")
	if got, want := runOK(t, "show", "F-0001", "--doc", "result", "--dir", projDir), app.AddDraftBase(raw, []byte(docs["result"]))+"\n"; got != want {
		t.Errorf("--doc result =\n%q\nwant\n%q", got, want)
	}
	all := "F-0001  feature  [done]  Feature F-0001\n"
	for _, name := range featureDocNames {
		all += "\n## " + name + "\n" + strings.TrimRight(docs[name], "\n") + "\n"
	}
	if got := runOK(t, "show", "F-0001", "--all", "--dir", projDir); got != all {
		t.Errorf("--all =\n%q\nwant\n%q", got, all)
	}
	var j struct {
		Content []struct{ Name, Body string } `json:"content"`
	}
	out := runOK(t, "show", "F-0001", "--json", "--dir", projDir)
	if err := json.Unmarshal([]byte(out), &j); err != nil || len(j.Content) != 3 {
		t.Fatalf("--json: %v\n%s", err, out)
	}
	for i, name := range featureDocNames {
		if j.Content[i].Name != name || j.Content[i].Body != strings.TrimRight(docs[name], "\n") {
			t.Errorf("--json content %d = %+v", i, j.Content[i])
		}
	}
}

// F-0778 crit. 5: a card still open answers with the document of its stage.
func TestShowSummaryNotForAnOpenCard(t *testing.T) {
	for state, doc := range map[domain.FeatureState]string{domain.StateCandidate: "spec", domain.StateApproved: "spec", domain.StateInDevelopment: "plan"} {
		projDir, _, docs := deliveredSummaryCard(t, state, "## Resultado\n\nFeito.")
		out := runOK(t, "show", "F-0001", "--dir", projDir)
		wantAll(t, string(state), out, "\n## "+doc+"\n"+strings.TrimRight(docs[doc], "\n")+"\n", "other documents: ")
		wantNone(t, string(state), out, "## documents", "## Resultado\n\nFeito.\n\n## documents")
	}
}

// F-0778 crit. 6: the errata and the amendments stay after the summary.
func TestShowSummaryKeepsErrataAndAmendments(t *testing.T) {
	projDir, repoDir, _ := deliveredSummaryCard(t, domain.StateDone, "## Resultado\n\nFeito.")
	t.Chdir(projDir)
	runOK(t, "feature", "errata", "F-0001", "errataunica")
	ev := domain.Event{ID: "ev-amend-1", EntityID: "F-0001", Type: "feature.doc_edited", At: time.Now().UTC(), Actor: "human",
		Payload: map[string]string{"doc": "spec", "rev": "1", "reason": "emendaunica"}}
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	out := runOK(t, "show", "F-0001", "--dir", projDir)
	wantAll(t, "summary", out, "\n## documents\n", "\n## amendments\nspec r1 · ", "emendaunica", "\n## errata\n", "errataunica")
}

// F-0778 crit. 9: the help of show, the MCP help and the skill say a delivered
// card comes summarised and how to ask for the whole text.
func TestShowSummaryIsTaught(t *testing.T) {
	wantAll(t, "show --help", runOK(t, "show", "--help"), "comes summarised", "--doc")
	wantAll(t, "mcp --help", runOK(t, "mcp", "--help"), "search and show return its text")
	lifecycle, err := os.ReadFile("../../skills/cerne-authoring/reference/lifecycle.md")
	if err != nil {
		t.Fatal(err)
	}
	wantAll(t, "lifecycle.md", string(lifecycle), "comes summarised", "`--doc result`")
	out := runOK(t, "guide", "how do I read a delivered card")
	first, _, _ := strings.Cut(out, "\n## ")
	wantAll(t, "guide", first, "How do I read a delivered card", "--doc result")
}
