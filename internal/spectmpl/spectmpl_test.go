package spectmpl_test

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/spectmpl"
)

// TestSectionsCanonical pins the canonical sections and their order. Ordering is
// load-bearing (problem/criteria first, verification last), so it is asserted.
func TestSectionsCanonical(t *testing.T) {
	want := []string{
		"Problema",
		"Objetivo e critérios de aceitação",
		"Decisões do design",
		"Desenho",
		"Verificação",
		"Execução recomendada (agente)",
		"Fora de escopo",
	}
	if !reflect.DeepEqual(spectmpl.Sections, want) {
		t.Fatalf("Sections = %v, want %v", spectmpl.Sections, want)
	}
}

// TestBodyHasSectionsInOrder ensures every canonical section is present in the
// template body as a level-2 heading, in the Sections order.
func TestBodyHasSectionsInOrder(t *testing.T) {
	prev := -1
	for _, s := range spectmpl.Sections {
		i := strings.Index(spectmpl.Body, "## "+s)
		if i < 0 {
			t.Fatalf("Body missing section heading %q", s)
		}
		if i < prev {
			t.Fatalf("section %q appears out of canonical order", s)
		}
		prev = i
	}
}

// TestBodyHasGuidanceMarkers checks the body teaches the ambiguity marker and
// the EARS phrasing for behavioural criteria.
func TestBodyHasGuidanceMarkers(t *testing.T) {
	for _, want := range []string{spectmpl.AmbiguityMarker, "O SISTEMA DEVE"} {
		if !strings.Contains(spectmpl.Body, want) {
			t.Fatalf("Body missing guidance %q", want)
		}
	}
}

// TestBodyHasCapabilityLevelGuidance pins F-0194: the METADADOS block teaches
// the suggested-capability-level line with the generic vocabulary, and the
// vocabulary itself is exported so the draft prompt derives from it (no drift).
func TestBodyHasCapabilityLevelGuidance(t *testing.T) {
	wantLevels := []string{"leve", "padrão", "avançado"}
	if !reflect.DeepEqual(spectmpl.Levels, wantLevels) {
		t.Fatalf("Levels = %v, want %v", spectmpl.Levels, wantLevels)
	}
	if !strings.Contains(spectmpl.Body, "Nível:") {
		t.Fatalf("Body missing the Nível: guidance line")
	}
	for _, l := range spectmpl.Levels {
		if !strings.Contains(spectmpl.Body, l) {
			t.Fatalf("Body missing level %q in the guidance", l)
		}
	}
}

// TestBodyHasAgentExecutionSection pins F-0207 criterion 1 ("Execução
// recomendada (agente)" sits between Verificação and Fora de escopo) plus the
// F-0266 reversal: the section is now IN Sections too, so incomplete-doc
// charges it. F-0207 had kept it Body-only to spare pre-template specs; that
// motive died once the rule started scanning live features only — history is
// never checked.
func TestBodyHasAgentExecutionSection(t *testing.T) {
	verificacao := strings.Index(spectmpl.Body, "## Verificação")
	agente := strings.Index(spectmpl.Body, "## Execução recomendada (agente)")
	foraDeEscopo := strings.Index(spectmpl.Body, "## Fora de escopo")
	if agente < 0 {
		t.Fatalf("Body missing '## Execução recomendada (agente)' section")
	}
	if !(verificacao < agente && agente < foraDeEscopo) {
		t.Fatalf("agent-execution section out of place (verificacao=%d agente=%d foraDeEscopo=%d)", verificacao, agente, foraDeEscopo)
	}
	want := []string{"Verificação", "Execução recomendada (agente)", "Fora de escopo"}
	if got := spectmpl.Sections[len(spectmpl.Sections)-3:]; !reflect.DeepEqual(got, want) {
		t.Fatalf("Sections tail = %v, want %v (F-0266)", got, want)
	}
}

// TestStub composes the scaffold cerne writes for a new feature: title heading
// then the template body.
func TestStub(t *testing.T) {
	s := spectmpl.Stub("  Login com Google  ")
	if !strings.HasPrefix(s, "# Login com Google\n\n") {
		t.Fatalf("Stub should start with the trimmed title heading:\n%s", s)
	}
	if !strings.Contains(s, spectmpl.Body) {
		t.Fatalf("Stub should embed the template Body")
	}
}

// TestStubWithContext seeds the Problema section with the creation-time
// context (F-0120): the text lands after the Problema heading and before the
// next section, with every canonical section intact.
func TestStubWithContext(t *testing.T) {
	ctx := "Agentes registram a feature e não voltam para a spec."
	s := spectmpl.StubWithContext("Captura de contexto", "  "+ctx+"  ")
	problema := strings.Index(s, "## Problema")
	objetivo := strings.Index(s, "## Objetivo")
	seeded := strings.Index(s, ctx)
	if seeded < 0 {
		t.Fatalf("StubWithContext should contain the context text:\n%s", s)
	}
	if !(problema < seeded && seeded < objetivo) {
		t.Fatalf("context should sit inside the Problema section (problema=%d seeded=%d objetivo=%d)", problema, seeded, objetivo)
	}
	for _, sec := range spectmpl.Sections {
		if !strings.Contains(s, "## "+sec) {
			t.Fatalf("StubWithContext lost section %q", sec)
		}
	}
}

// TestStubWithContextEnglishUsesEnMarker pins F-0182 criterion 10: a scaffold
// seeded with English context carries the en vocabulary in the marker
// guidance, so the agent filling it authors [CLARIFY: …] naturally. The pt
// path stays byte-identical to before.
func TestStubWithContextEnglishUsesEnMarker(t *testing.T) {
	ctx := "The provisioning path does not know about the host and needs a way to validate the credentials that already exist."
	s := spectmpl.StubWithContext("Self-hosted target", ctx)
	if !strings.Contains(s, "[CLARIFY:") {
		t.Fatalf("English-context scaffold should cite the en marker word:\n%s", s)
	}
	if strings.Contains(s, "[ESCLARECER") {
		t.Fatalf("English-context scaffold should not keep the pt marker word:\n%s", s)
	}
	// pt context keeps the pt vocabulary untouched.
	pt := spectmpl.StubWithContext("Alvo self-hosted", "O provisionamento não conhece o host e precisa de um caminho para validar as credenciais que já existem.")
	if !strings.Contains(pt, "[ESCLARECER:") || strings.Contains(pt, "[CLARIFY") {
		t.Fatalf("pt-context scaffold should keep the pt marker word:\n%s", pt)
	}
}

// TestStubWithContextEmptyDegradesToStub pins the no-context path.
func TestStubWithContextEmptyDegradesToStub(t *testing.T) {
	if spectmpl.StubWithContext("X", "   ") != spectmpl.Stub("X") {
		t.Fatal("empty context should degrade to the plain Stub")
	}
}

// TestBodyDropsStatusField pins F-0280 criterion 1: the METADADOS block no
// longer asks for a **Status:** line — lifecycle state is data on the card
// (cerne status), and duplicating it in prose is the "documentation that lies"
// problem the founding spec exists to kill.
func TestBodyDropsStatusField(t *testing.T) {
	if strings.Contains(spectmpl.Body, "Status:") {
		t.Fatalf("Body must not ask for a Status: metadata line:\n%s", spectmpl.Body)
	}
	if !strings.Contains(spectmpl.Body, "cerne status") {
		t.Fatalf("Body should point the reader at the state as data (cerne status):\n%s", spectmpl.Body)
	}
}

// TestBodyHasOrigemExample pins F-0280 criterion 2: the Origem: guidance ships a
// literal filled line, quoted, in the shape the author copies — the field the
// blind judges called the weakest for having categories but no form. The example
// is exported so the draft prompt derives from it instead of restating it.
func TestBodyHasOrigemExample(t *testing.T) {
	if !strings.HasPrefix(spectmpl.OrigemExample, `"`) || !strings.HasSuffix(spectmpl.OrigemExample, `"`) {
		t.Fatalf("OrigemExample must be a quoted literal line, got %q", spectmpl.OrigemExample)
	}
	// Anchored on the guidance lines (line starts), not the header that
	// enumerates the fields — the header names them all before any guidance.
	origem := strings.Index(spectmpl.Body, "\nOrigem:")
	nivel := strings.Index(spectmpl.Body, "\nNível:")
	example := strings.Index(spectmpl.Body, spectmpl.OrigemExample)
	if origem < 0 || example < 0 {
		t.Fatalf("Body missing the Origem: guidance or its example:\n%s", spectmpl.Body)
	}
	if !(origem < example && example < nivel) {
		t.Fatalf("the Origem example must sit inside the Origem guidance (origem=%d example=%d nivel=%d)", origem, example, nivel)
	}
}

// TestBodyHasUnknownFieldRule pins F-0280 criterion 3: the METADADOS block tells
// the author what to write when a value is not known, and forbids guessing —
// the same "desconhecido" the result template already uses (restmpl), so the two
// halves of the family speak one vocabulary.
func TestBodyHasUnknownFieldRule(t *testing.T) {
	if spectmpl.UnknownMarker != "desconhecido" {
		t.Fatalf("UnknownMarker = %q, want the restmpl vocabulary %q", spectmpl.UnknownMarker, "desconhecido")
	}
	for _, want := range []string{spectmpl.UnknownMarker, "palpite"} {
		if !strings.Contains(spectmpl.Body, want) {
			t.Fatalf("Body missing the unknown-field rule token %q:\n%s", want, spectmpl.Body)
		}
	}
}

// TestStubBarFormsNeedNoPriorConfirmation (F-0308): the "não aplicável"
// justification is a one-line proposal the human approve confirms — the
// template no longer asks for it to be confirmed beforehand.
func TestStubBarFormsNeedNoPriorConfirmation(t *testing.T) {
	s := spectmpl.Stub("t")
	if !strings.Contains(s, "aplicável (<justificativa de 1 linha>)") {
		t.Fatalf("stub lacks the one-line justification form:\n%s", s)
	}
	if strings.Contains(s, "justificativa confirmada") {
		t.Fatalf("stub still asks for a confirmed justification:\n%s", s)
	}
}

// TestWithoutGauntlet (F-0364, Ajuste 2): the light-mode scaffold keeps the
// Verificação guide but asks for no bar, in both languages; the full
// template still carries the Gauntlet sentence.
func TestWithoutGauntlet(t *testing.T) {
	for name, stub := range map[string]string{"pt": spectmpl.Stub("t"), "en": spectmpl.StubIn(doclang.EN, "t")} {
		if !strings.Contains(stub, "(Gauntlet)") {
			t.Fatalf("%s: full template lost the Gauntlet guide", name)
		}
		light := spectmpl.WithoutGauntlet(stub)
		for _, banned := range []string{"Gauntlet", "Barra", "Bar:"} {
			if strings.Contains(light, banned) {
				t.Errorf("%s: light scaffold still says %q:\n%s", name, banned, light)
			}
		}
		// What Verification asks for besides the bar stays in light mode.
		kept := map[string]string{"pt": "difícil de provar", "en": "hard to prove"}[name]
		if !strings.Contains(flat(light), kept) {
			t.Errorf("%s: light scaffold lost the test guide", name)
		}
	}
	if got := spectmpl.WithoutGauntlet("Barra: minha — escrita pelo autor\n"); got != "Barra: minha — escrita pelo autor\n" {
		t.Fatalf("author text changed: %q", got)
	}
}

// TestStubAsksForJudgeQuestion (F-0381 crit. 4): the Gauntlet guide places the
// question line under the bar's Saída/Exit line, in both languages, and light
// mode drops it with the rest of the guide.
func TestStubAsksForJudgeQuestion(t *testing.T) {
	for name, tc := range map[string]struct{ stub, line string }{
		"pt": {spectmpl.Stub("t"), "Pergunta ao juiz: <a pergunta que o juiz cego responde>"},
		"en": {spectmpl.StubIn(doclang.EN, "t"), "Question for the judge: <the question the blind judge answers>"},
	} {
		if !strings.Contains(tc.stub, tc.line) {
			t.Errorf("%s: stub lacks %q", name, tc.line)
		}
		light := spectmpl.WithoutGauntlet(tc.stub)
		if strings.Contains(light, "juiz") || strings.Contains(light, "judge") {
			t.Errorf("%s: light scaffold still asks for the question", name)
		}
	}
}

// TestStubSaysWhenTestsSuffice (F-0390 crit. 4): the Verificação guide says
// when the Gauntlet pays and when the tests suffice, with the "não aplicável"
// form, in both languages; light mode drops it with the rest of the guide.
func TestStubSaysWhenTestsSuffice(t *testing.T) {
	for name, tc := range map[string]struct {
		stub  string
		wants []string
	}{
		"pt": {spectmpl.Stub("t"), []string{
			"Quando vale o Gauntlet: mudança de comportamento, de contrato, de formato persistido ou de UI\ncom escolha de desenho.",
			"Quando os testes bastam (efeito único e local, ou correção com teste de\nregressão): \"Barra: não aplicável (<por que os testes bastam>)\"",
		}},
		"en": {spectmpl.StubIn(doclang.EN, "t"), []string{
			"When the Gauntlet pays: a change of behaviour, of contract, of persisted format, or of UI with a\ndesign choice.",
			"When the tests suffice (a single, local effect, or a fix with a regression test):\n\"Bar: not applicable (<why the tests suffice>)\"",
		}},
	} {
		for _, want := range tc.wants {
			if !strings.Contains(tc.stub, want) {
				t.Errorf("%s: stub lacks %q", name, want)
			}
		}
		if light := spectmpl.WithoutGauntlet(tc.stub); strings.Contains(light, "bastam") || strings.Contains(light, "suffice") {
			t.Errorf("%s: light scaffold still carries the rule:\n%s", name, light)
		}
	}
}

// F-0611 crit. 7: the METADATA comment of both templates says the approve
// charges the level line.
func TestTemplateSaysTheApproveChargesTheLevel(t *testing.T) {
	for lang, want := range map[doclang.Lang]string{
		doclang.PT: "o approve cobra a linha Nível:",
		doclang.EN: "the approve charges the Level: line",
	} {
		if body := spectmpl.BodyIn(lang); !strings.Contains(body, want) {
			t.Errorf("%s template lacks %q", lang, want)
		}
	}
}

// flat is the text with its line wrapping undone.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

// section is the guidance of the i-th section of the template in language l,
// or what sits above the first one when i is -1.
func section(l doclang.Lang, i int) string {
	parts := strings.Split(spectmpl.BodyIn(l), "\n## ")
	return flat(parts[i+1])
}

func assertAsks(t *testing.T, l doclang.Lang, i int, wants, banned []string) {
	t.Helper()
	got := section(l, i)
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("%s: section %d lacks %q:\n%s", l, i, w, got)
		}
	}
	for _, b := range banned {
		if strings.Contains(got, b) {
			t.Errorf("%s: section %d still says %q", l, i, b)
		}
	}
}

// F-0796 crit. 1: the seven sections, in the same order, in both languages.
func TestTemplateKeepsTheSevenSections(t *testing.T) {
	for l, want := range map[doclang.Lang][]string{
		doclang.PT: {"Problema", "Objetivo e critérios de aceitação", "Decisões do design", "Desenho", "Verificação", "Execução recomendada (agente)", "Fora de escopo"},
		doclang.EN: {"Problem", "Goal and acceptance criteria", "Design decisions", "Design", "Verification", "Recommended execution (agent)", "Out of scope"},
	} {
		var got []string
		for _, line := range strings.Split(spectmpl.BodyIn(l), "\n") {
			if h, ok := strings.CutPrefix(line, "## "); ok {
				got = append(got, h)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: sections = %v, want %v", l, got, want)
		}
	}
}

// F-0796 crit. 2: the template opens with the rule in two questions.
func TestTemplateOpensWithTheTwoQuestions(t *testing.T) {
	assertAsks(t, doclang.PT, -1, []string{"o agente acharia isto lendo o código? Ele iria procurar?", "Quando as duas respostas forem sim, fica de fora."}, nil)
	assertAsks(t, doclang.EN, -1, []string{"would the agent find this by reading the code? Would it go looking for it?", "When both answers are yes, leave it out."}, nil)
}

// F-0796 crit. 3: the demand and the criteria always, "N/A" elsewhere; the
// bar always with the Gauntlet, and no word of it without.
func TestTemplateSaysWhatAlwaysGoesIn(t *testing.T) {
	assertAsks(t, doclang.PT, -1, []string{"A demanda (o Problema) e os critérios vêm sempre", `escreva só "N/A" quando nada passar nas duas perguntas`, "a barra, na Verificação, também vem sempre"}, nil)
	assertAsks(t, doclang.EN, -1, []string{"The demand (the Problem) and the criteria always go in", `write only "N/A" when nothing passes the two questions`, "the bar, in Verification, always goes in too"}, nil)
	mentionsBar := regexp.MustCompile(`(?i)\b(barra|bar|gauntlet)\b`)
	for _, l := range doclang.Langs() {
		light := spectmpl.WithoutGauntlet(spectmpl.BodyIn(l))
		if m := mentionsBar.FindString(light); m != "" {
			t.Errorf("%s: light template says %q:\n%s", l, m, light)
		}
		if !strings.Contains(light, `"N/A"`) {
			t.Errorf("%s: light template lost the N/A rule", l)
		}
	}
}

// F-0796 crit. 4: the Problem asks for the pain and one or two proofs.
func TestTemplateProblemAsksForThePain(t *testing.T) {
	assertAsks(t, doclang.PT, 0, []string{"A dor de HOJE", "para quem e por que agora", "uma ou duas provas em arquivo.go:linha", "não um mapa do código"}, []string{"ancorado em código real"})
	assertAsks(t, doclang.EN, 0, []string{"The pain TODAY", "for whom and why now", "one or two proofs as file.go:line", "not a map of the code"}, []string{"anchored in real code"})
}

// F-0796 crit. 5: the Design asks for the approach, the contracts and where
// else the change shows, never the files to edit.
func TestTemplateDesignAsksWhereElseItShows(t *testing.T) {
	assertAsks(t, doclang.PT, 3, []string{"A abordagem técnica", "comando, formato, evento, texto de tela", `"Onde mais aparece"`, "por busca antes do approve", "textos, avisos, telas, leitores do mesmo dado e dados de teste", "Não liste os arquivos a editar"}, []string{"Por módulo"})
	assertAsks(t, doclang.EN, 3, []string{"The technical approach", "command, format, event, on-screen text", `"Where else it shows"`, "by search before the approve", "texts, warnings, screens, readers of the same data and test data", "Do not list the files to edit"}, []string{"By module"})
}

// F-0796 crit. 6: Verification asks for the bar, the focused commands and what
// is hard to prove, not one test per criterion.
func TestTemplateVerificationAsksForNoTestList(t *testing.T) {
	assertAsks(t, doclang.PT, 4, []string{"Barra", "comandos de teste focados", "só o que for difícil de provar ou manual", "Não liste um teste por critério", "a marca no teste"}, []string{"1:1", "Plano de testes"})
	assertAsks(t, doclang.EN, 4, []string{"Bar", "focused test commands", "only what is hard to prove or manual", "Do not list one test per criterion", "the mark in the test"}, []string{"1:1", "Test plan"})
}

// F-0796 crit. 7: the recommended execution is one line.
func TestTemplateExecutionIsOneLine(t *testing.T) {
	assertAsks(t, doclang.PT, 5, []string{"Uma linha", "A ordem do trabalho, só quando ela importa"}, []string{"mesmo agente"})
	assertAsks(t, doclang.EN, 5, []string{"One line", "The order of the work, only when it matters"}, []string{"same agent"})
}
