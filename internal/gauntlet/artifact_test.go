package gauntlet

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

const specPT = "# T\n\n## Problema\n\nprosa\n\n## Objetivo e critérios de aceitação\n\n1. QUANDO x O SISTEMA DEVE y.\n\n```\n## nao e secao\n```\n\n## Verificação\n\ntestes\n"
const planPT = "# P\n\n## Estratégia\n\nlivre\n\n## Contratos fixados pelo TL\n\n- contrato A\n\n## Restrições para o agente\n\n- nada de X\n\n## Definição de pronto\n\n- [ ] ok\n"

func TestAssemble(t *testing.T) {
	cases := []struct {
		name    string
		in      Input
		has     []string
		hasNot  []string
		ordered []string
	}{
		{
			name: "pt with contracts and notes",
			in:   Input{Lang: doclang.PT, Spec: specPT, Plan: planPT, Notes: "desvio 1", Diff: "diff --git a/x b/x\n"},
			has: []string{"## Objetivo e critérios de aceitação", "QUANDO x O SISTEMA DEVE y", "## nao e secao",
				"## Contratos fixados pelo TL", "- contrato A", "## Restrições para o agente",
				"## Desvios declarados pelo builder", "desvio 1", "diff --git a/x b/x"},
			hasNot: []string{"prosa", "livre", "## Verificação", "## Estratégia", "Definição de pronto", "(no plan contracts)"},
			ordered: []string{"=== CRITÉRIOS (início) ===", "## Objetivo", "## Contratos", "## Desvios", "=== CRITÉRIOS (fim) ===",
				"=== DIFF (início) ===", "diff --git", "=== DIFF (fim) ==="},
		},
		{
			name: "en without plan or notes",
			in: Input{Lang: doclang.EN, Spec: "## Problem\n\nx\n\n## Goal and acceptance criteria\n\n1. WHEN a THE SYSTEM SHALL b.\n",
				Plan: "", Diff: "d\n"},
			has:    []string{"=== CRITERIA (start) ===", "=== CRITERIA (end) ===", "=== DIFF (start) ===", "=== DIFF (end) ===", "(no plan contracts)", "WHEN a THE SYSTEM SHALL b"},
			hasNot: []string{"Builder's declared deviations"},
		},
		{
			name:   "criteria section with ### subheadings",
			in:     Input{Lang: doclang.PT, Spec: "## Objetivo e critérios de aceitação\n\n1. a\n\n### Detalhe\n\nmais\n\n## Verificação\n\nnao\n", Diff: "d"},
			has:    []string{"1. a", "### Detalhe", "mais"},
			hasNot: []string{"nao"},
		},
		{
			name:   "plan with only template sections",
			in:     Input{Lang: doclang.PT, Spec: specPT, Plan: "## Estratégia\n\nx\n\n## Definição de pronto\n\ny\n", Diff: ""},
			has:    []string{"(no plan contracts)"},
			hasNot: []string{"## Estratégia"},
		},
		{
			name: "en notes title and EN template sections",
			in: Input{Lang: doclang.EN, Spec: "## Goal and acceptance criteria\n\n1. a\n",
				Plan: "## Strategy\n\ns\n\n## Constraints for the agent\n\n- c\n\n## Owner adjustments\n\n- o\n", Notes: "n", Diff: "d"},
			has:    []string{"## Builder's declared deviations", "## Constraints for the agent", "## Owner adjustments"},
			hasNot: []string{"## Strategy"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Assemble(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range tc.has {
				if !strings.Contains(got, s) {
					t.Errorf("missing %q in:\n%s", s, got)
				}
			}
			for _, s := range tc.hasNot {
				if strings.Contains(got, s) {
					t.Errorf("unexpected %q in:\n%s", s, got)
				}
			}
			pos := 0
			for _, s := range tc.ordered {
				i := strings.Index(got[pos:], s)
				if i < 0 {
					t.Fatalf("%q out of order/missing", s)
				}
				pos += i + len(s)
			}
		})
	}
}

func TestAssembleNoCriteria(t *testing.T) {
	// A feature spec with only a "Contexto" is no bug report (B-0037 review).
	for _, spec := range []string{"", "## Problema\n\nx\n", "## Contexto\n\nx\n", "## Context\n\nx\n\n## Steps to reproduce\n\ny\n"} {
		if _, err := Assemble(Input{Lang: doclang.PT, Spec: spec}); !errors.Is(err, ErrNoCriteria) {
			t.Errorf("spec %q: err = %v, want ErrNoCriteria", spec, err)
		}
	}
}

// planContracts reads the constraints section by position in the plan template.
func TestConstraintsIndexPinned(t *testing.T) {
	want := map[doclang.Lang]string{doclang.PT: "Restrições para o agente", doclang.EN: "Constraints for the agent"}
	for l, h := range want {
		if got := doclang.LegacyPlanSections(l)[constraintsIdx]; got != h {
			t.Errorf("%s: index %d = %q, want %q", l, constraintsIdx, got, h)
		}
	}
}

func TestAssembleEvidence(t *testing.T) {
	ev := []Evidence{{Name: "a.txt", Body: "out A\nline2\n"}, {Name: "b.log", Body: "out B"}}
	cases := []struct {
		lang    doclang.Lang
		ordered []string
	}{
		{doclang.PT, []string{"=== CRITÉRIOS (fim) ===", "=== EVIDÊNCIA: a.txt (início) ===", "out A\nline2", "=== EVIDÊNCIA: a.txt (fim) ===",
			"=== EVIDÊNCIA: b.log (início) ===", "out B", "=== EVIDÊNCIA: b.log (fim) ===", "=== DIFF (início) ==="}},
		{doclang.EN, []string{"=== CRITERIA (end) ===", "=== EVIDENCE: a.txt (start) ===", "out A\nline2", "=== EVIDENCE: a.txt (end) ===",
			"=== EVIDENCE: b.log (start) ===", "out B", "=== EVIDENCE: b.log (end) ===", "=== DIFF (start) ==="}},
	}
	for _, tc := range cases {
		got, err := Assemble(Input{Lang: tc.lang, Spec: specPT, Diff: "d", Evidence: ev})
		if err != nil {
			t.Fatal(err)
		}
		pos := 0
		for _, s := range tc.ordered {
			i := strings.Index(got[pos:], s)
			if i < 0 {
				t.Fatalf("%s: %q out of order/missing in:\n%s", tc.lang, s, got)
			}
			pos += i + len(s)
		}
	}
}

// criterion 7 by bytes: without evidence the bundle is what origin/main's
// Assemble produced for the same inputs (expected strings captured from it).
func TestAssembleGoldenWithoutEvidence(t *testing.T) {
	spec := "## Problema\n\nprosa\n\n## Objetivo e critérios de aceitação\n\n1. QUANDO x O SISTEMA DEVE y.\n\n## Verificação\n\nt\n"
	plan := "## Estratégia\n\nlivre\n\n## Contratos fixados pelo TL\n\n- contrato A\n"
	cases := []struct {
		in   Input
		want string
	}{
		{Input{Lang: doclang.PT, Spec: spec, Plan: plan, Notes: "desvio 1", Diff: "diff --git a/x b/x\n+a\n\n"},
			"=== CRITÉRIOS (início) ===\n## Objetivo e critérios de aceitação\n\n1. QUANDO x O SISTEMA DEVE y.\n\n## Contratos fixados pelo TL\n\n- contrato A\n\n## Desvios declarados pelo builder\n\ndesvio 1\n=== CRITÉRIOS (fim) ===\n\n=== O QUE MAIS ATACAR (início) ===\nAlém dos critérios, ataque:\n- Método ou função grande, que junta vários passos: aponte o método e diga que passos ele junta.\n- Classe ou módulo que mistura responsabilidades: julgue pela coesão, por quem tem a informação (especialista) e pelo acoplamento, e diga o que está junto e não devia. O tamanho da classe não é achado.\n- Repetição dentro do próprio diff.\n- Teste que depende de fuso horário, idioma, relógio, ordem ou rede.\n- Segurança, se o diff recebe dado externo, decide quem pode, guarda segredo ou apaga: confira quem escreve cada valor em que o código confia, se a permissão é checada em todos os caminhos, se um segredo chega aonde outros possam ler, e se o alvo do que é apagado pode ser trocado. Diga quem ataca, por onde entra e o que consegue; sem esse caminho, não é achado. O achado vale mesmo quando um critério manda fazer o que o causa.\n=== O QUE MAIS ATACAR (fim) ===\n\n=== TESTES AFROUXADOS (início) ===\nNenhum sinal encontrado. A busca só conhece Go, JavaScript, TypeScript e Python: sobre outra linguagem isto não diz nada.\n=== TESTES AFROUXADOS (fim) ===\n\n=== REGRAS DO PROJETO (início) ===\nNenhuma nota do projeto em vigor vale para os arquivos deste diff.\n=== REGRAS DO PROJETO (fim) ===\n\n=== DIFF (início) ===\ndiff --git a/x b/x\n+a\n=== DIFF (fim) ===\n"},
		{Input{Lang: doclang.EN, Spec: "## Goal and acceptance criteria\n\n1. WHEN a THE SYSTEM SHALL b.\n", Diff: "d\n"},
			"=== CRITERIA (start) ===\n## Goal and acceptance criteria\n\n1. WHEN a THE SYSTEM SHALL b.\n\n(no plan contracts)\n=== CRITERIA (end) ===\n\n=== WHAT ELSE TO ATTACK (start) ===\nBesides the criteria, attack:\n- A large method or function that joins several steps: point at the method and say which steps it joins.\n- A class or module that mixes responsibilities: judge it by cohesion, by who holds the information (expert) and by coupling, and say what is together and should not be. The size of the class is not a finding.\n- Repetition within the diff itself.\n- A test that depends on the time zone, the locale, the clock, ordering or the network.\n- Security, if the diff takes outside data, decides who may act, holds a secret or deletes: check who writes each value the code trusts, whether permission is checked on every path, whether a secret lands where others can read it, and whether the target of a delete can be swapped. Say who attacks, where they get in and what they gain; without that path it is not a finding. The finding stands even when a criterion asks for the very behavior that causes it.\n=== WHAT ELSE TO ATTACK (end) ===\n\n=== LOOSENED TESTS (start) ===\nNo signal found. The search only knows Go, JavaScript, TypeScript and Python: for any other language this says nothing.\n=== LOOSENED TESTS (end) ===\n\n=== PROJECT RULES (start) ===\nNo active project note applies to the files of this diff.\n=== PROJECT RULES (end) ===\n\n=== DIFF (start) ===\nd\n=== DIFF (end) ===\n"},
	}
	for _, tc := range cases {
		got, err := Assemble(tc.in)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("%s: bytes differ:\n got %q\nwant %q", tc.in.Lang, got, tc.want)
		}
	}
}

// the evidence body is kept whole: only a missing final newline is added.
func TestAssembleEvidenceKeptWhole(t *testing.T) {
	got, err := Assemble(Input{Lang: doclang.EN, Spec: specPT, Diff: "d",
		Evidence: []Evidence{{Name: "a", Body: "x\n\n\n"}, {Name: "b", Body: "y"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"=== EVIDENCE: a (start) ===\nx\n\n\n=== EVIDENCE: a (end) ===", "=== EVIDENCE: b (start) ===\ny\n=== EVIDENCE: b (end) ==="} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// A bug card has no criteria section: its report is the critic's bar (B-0037).
func TestAssembleBugReport(t *testing.T) {
	for _, l := range doclang.Langs() {
		s := doclang.Sections(doclang.Bug, l)
		spec := "# B\n\n## " + s[0] + "\n\nctx\n\n## " + s[1] + "\n\nrepro\n\n## " + s[2] + "\n\nbar\n\n## Outra\n\nfora\n"
		out, err := Assemble(Input{Lang: l, Spec: spec, Diff: "d\n"})
		if err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		for _, want := range []string{"## " + s[0], "ctx", "## " + s[1], "repro", "## " + s[2], "bar"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: bundle lacks %q", l, want)
			}
		}
		if strings.Contains(out, "fora") {
			t.Errorf("%s: bundle carries a section outside the report", l)
		}
	}
}

func TestAssembleHistory(t *testing.T) { // F-0594 crit. 4
	// F-0788 crit. 5: the rule covers only refuted and limits.
	hist := []Pass{{N: 1, Head: "aaaaaaa", Notes: "desvio um\n"}, {N: 2, Head: "bbbbbbb", Notes: "achado A refutado\n"}}
	cases := []struct {
		lang    doclang.Lang
		ordered []string
	}{
		{doclang.PT, []string{"=== CRITÉRIOS (início) ===", "## Histórico das passadas", "Só não reporte de novo um achado refutado ou aceito como limite, salvo se o DELTA o reabrir.",
			"### Passada 1 (aaaaaaa)", "desvio um", "### Passada 2 (bbbbbbb)", "achado A refutado", "=== CRITÉRIOS (fim) ==="}},
		{doclang.EN, []string{"=== CRITERIA (start) ===", "## Pass history", "Only a finding that was refuted or accepted as a limit is not to be reported again, unless the DELTA reopens it.",
			"### Pass 1 (aaaaaaa)", "desvio um", "### Pass 2 (bbbbbbb)", "=== CRITERIA (end) ==="}},
	}
	for _, tc := range cases {
		got, err := Assemble(Input{Lang: tc.lang, Spec: specPT, Notes: "notas soltas", Diff: "d", History: hist})
		if err != nil {
			t.Fatal(err)
		}
		pos := 0
		for _, s := range tc.ordered {
			i := strings.Index(got[pos:], s)
			if i < 0 {
				t.Fatalf("%q out of order/missing in:\n%s", s, got)
			}
			pos += i + len(s)
		}
		if strings.Contains(got, "notas soltas") || strings.Contains(got, "Desvios declarados") {
			t.Errorf("history must take the place of the deviations section:\n%s", got)
		}
	}
}

func TestAssembleDelta(t *testing.T) { // F-0594 crit. 5
	cases := []struct {
		lang    doclang.Lang
		ordered []string
	}{
		{doclang.PT, []string{"=== CRITÉRIOS (fim) ===", "=== EVIDÊNCIA: e.txt (fim) ===", "=== DELTA: abc1234..HEAD (início) ===", "delta-body", "=== DELTA: abc1234..HEAD (fim) ===", "=== DIFF (início) ===", "full-diff", "=== DIFF (fim) ==="}},
		{doclang.EN, []string{"=== CRITERIA (end) ===", "=== EVIDENCE: e.txt (end) ===", "=== DELTA: abc1234..HEAD (start) ===", "delta-body", "=== DELTA: abc1234..HEAD (end) ===", "=== DIFF (start) ===", "full-diff"}},
	}
	for _, tc := range cases {
		got, err := Assemble(Input{Lang: tc.lang, Spec: specPT, Diff: "full-diff", Delta: "delta-body\n", DeltaFrom: "abc1234", Evidence: []Evidence{{Name: "e.txt", Body: "x"}}})
		if err != nil {
			t.Fatal(err)
		}
		pos := 0
		for _, s := range tc.ordered {
			i := strings.Index(got[pos:], s)
			if i < 0 {
				t.Fatalf("%q out of order/missing in:\n%s", s, got)
			}
			pos += i + len(s)
		}
	}
}

// F-0594 crit. 10: without history and delta the bundle is the one of before.
func TestAssembleUnchangedWithoutHistory(t *testing.T) {
	got, _ := Assemble(Input{Lang: doclang.PT, Spec: specPT, Notes: "n", Diff: "d"})
	want := "=== CRITÉRIOS (início) ===\n## Objetivo e critérios de aceitação\n\n1. QUANDO x O SISTEMA DEVE y.\n\n```\n## nao e secao\n```\n\n(no plan contracts)\n\n## Desvios declarados pelo builder\n\nn\n=== CRITÉRIOS (fim) ===\n\n=== O QUE MAIS ATACAR (início) ===\nAlém dos critérios, ataque:\n- Método ou função grande, que junta vários passos: aponte o método e diga que passos ele junta.\n- Classe ou módulo que mistura responsabilidades: julgue pela coesão, por quem tem a informação (especialista) e pelo acoplamento, e diga o que está junto e não devia. O tamanho da classe não é achado.\n- Repetição dentro do próprio diff.\n- Teste que depende de fuso horário, idioma, relógio, ordem ou rede.\n- Segurança, se o diff recebe dado externo, decide quem pode, guarda segredo ou apaga: confira quem escreve cada valor em que o código confia, se a permissão é checada em todos os caminhos, se um segredo chega aonde outros possam ler, e se o alvo do que é apagado pode ser trocado. Diga quem ataca, por onde entra e o que consegue; sem esse caminho, não é achado. O achado vale mesmo quando um critério manda fazer o que o causa.\n=== O QUE MAIS ATACAR (fim) ===\n\n=== TESTES AFROUXADOS (início) ===\nNenhum sinal encontrado. A busca só conhece Go, JavaScript, TypeScript e Python: sobre outra linguagem isto não diz nada.\n=== TESTES AFROUXADOS (fim) ===\n\n=== REGRAS DO PROJETO (início) ===\nNenhuma nota do projeto em vigor vale para os arquivos deste diff.\n=== REGRAS DO PROJETO (fim) ===\n\n=== DIFF (início) ===\nd\n=== DIFF (fim) ===\n"
	if got != want {
		t.Errorf("bundle changed:\n%q\n%q", got, want)
	}
}

func TestAssembleDeltaTo(t *testing.T) { // F-0594 review: the fence names where the delta ends
	got, _ := Assemble(Input{Lang: doclang.EN, Spec: specPT, Diff: "d", Delta: "x\n", DeltaFrom: "abc1234", DeltaTo: "def5678"})
	if !strings.Contains(got, "=== DELTA: abc1234..def5678 (start) ===") || !strings.Contains(got, "=== DELTA: abc1234..def5678 (end) ===") {
		t.Errorf("fence:\n%s", got)
	}
}
