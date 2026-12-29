// Package restmpl holds the canonical RESULT template that cerne scaffolds when a
// feature starts development and asks the LLM to fill. It is the single source of
// truth for the result-record structure, shared by the stub writer (internal/app)
// and the result-draft prompt (internal/cli) so the two never drift — the fourth
// member of the spectmpl/plantmpl/dectmpl family.
//
// The result closes the lifecycle loop: the spec defines numbered acceptance
// criteria, the plan defines "done", and the result verifies done with evidence.
// The section order is load-bearing: Resultado and Aceitação sit at the top, so
// the outcome and its proof land where long-context models attend best (primacy),
// and the softer Aprendizados e desvios sits last (recency is fine). Show
// evidence, never assertion; keep Aceitação binary and 1:1 with the spec. The
// rationale and its sources are registered in the cerne backend as references.
package restmpl

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/models"
)

// exampleModel is the model id the stamp example shows — the catalog's default,
// so the example never names a model the catalog has retired (F-0311).
var exampleModel = models.Baseline().DefaultModel

// Sections are the canonical result sections, in template order.
var Sections = doclang.Sections(doclang.Result, doclang.PT)

// Body is the result template skeleton: the canonical section headings in order,
// each with inline authoring guidance as HTML comments. It carries no
// frontmatter and no title heading — callers prepend those. doccheck treats
// markdown headings and HTML-comment guidance as scaffold, so a freshly
// scaffolded result reads as a stub (the feature complete gate stays closed)
// until a section is filled. The [ESCLARECER: token is the same ambiguity marker
// the rest of the family uses (spectmpl.AmbiguityMarker), asserted by the tests.
var Body = `<!-- COMO USAR: este é o registro do que a feature ENTREGOU (não o que planejou). Mostre EVIDÊNCIA —
número de testes, arquivo:linha, saída de comando — não afirmação ("pronto" sem prova não vale). A Aceitação
é binária e 1:1 com os critérios da spec. Preencha cada seção e remova estas linhas-guia. Marque qualquer
incerteza com [ESCLARECER: pergunta específica]. Dimensione pelo trabalho: entrega pequena tem seções curtas
— não infle. É o portão de cerne feature complete.
O código já é documentação: escreva só o que não se encontra no código ou é muito difícil de encontrar nele
— as decisões que a spec não tomou, os desvios, os limites aceitos e o que não foi verificado.
Não liste arquivos, funções nem módulos: o diff e o git log já dizem. -->

<!-- METADADOS (preencha como linhas **Spec:** / **Data:** / **Agente:**):
Spec: link para a spec que esta entrega fecha (./spec.md) — a fonte dos critérios.
Data: AAAA-MM-DD — quando entregou.
Agente: quem implementou, autodeclarado — só o id do modelo, ex.: "` + exampleModel + `". Sem agente: "humano".
Não escreva o esforço: ele sai medido no ## Custo, pelo cerne cost --stamp. É registro histórico: o id
concreto do modelo que rodou, não uma categoria genérica. -->

## Resultado
<!-- Em 1-2 frases: o que foi entregue e o estado (entregue / parcial), com o que uma pessoa nota de
diferente. O resultado de cima, antes do detalhe. -->

## Aceitação
<!-- O critério de aceitação escrito aqui → ATENDIDO/PENDENTE, com EVIDÊNCIA (nome do teste, arquivo:linha,
números). Binário e 1:1 com a spec — nada de "parece pronto". Cite "critério N" (forma literal) para o
critério sem teste marcado ou com ressalva: é o que o cerne feature complete confere. O critério com teste
marcado no código (um comentário "F-NNNN crit. N") não precisa de linha: o complete grava a dele. Se a marca
não vale para o card (conferência desligada, projeto sem teste, card antigo, épico), cite cada critério. -->

## Débitos e follow-ups
<!-- O que ficou de fora ou incompleto, dívidas conhecidas e itens adiados — como trabalho concreto (vira
feature/caso novo), não TODO órfão. "Nenhum" quando não houver. -->

## Aprendizados e desvios
<!-- As decisões que a spec não tomou, os desvios do plano/spec (o que e por quê), os limites aceitos, o que
não foi verificado e o que aprendeu. Conciso; "N/A" se nada notável. -->

## Gauntlet
<!-- Registro do loop de comparação; o cerne feature complete recusa o result sem ele (menos num card só com o crítico, que deve a passada
gravada com cerne gauntlet critic). Escreva fora deste
comentário, uma linha por item (as formas literais abaixo, sem o rótulo antes dos dois-pontos):
Linha da barra: Barra: <referência nomeada + acesso (URL, comando ou arquivo)>
Linha de cada rodada: Rodada N — <vitória|derrota|empate>: "<citação curta do veredito do juiz>"
Linha dos achados: Achados do crítico: <n> — corrigidos <…>; refutados <… com file:line>; aceitos como limite <…>
Sem barra aplicável: Barra: não aplicável (<justificativa>)
Dispensa pelo humano: Barra: dispensada por decisão humana (<citação>)
Uma passada só do crítico, sem juiz, vai em "Achados do crítico", nunca numa linha "Rodada N": a linha
"Rodada N" leva o veredito citado do juiz. -->
`

// BodyEN is Body in English (F-0359). The literal forms it shows are the ones
// the result reader accepts (internal/lint/resultgauntlet.go).
var BodyEN = `<!-- HOW TO USE: this is the record of what the feature DELIVERED (not what it planned). Show EVIDENCE —
number of tests, file:line, command output — not assertion ("done" without proof does not count). Acceptance
is binary and 1:1 with the spec criteria. Fill in every section and remove these guide lines. Mark any
uncertainty with [CLARIFY: specific question]. Size it by the work: a small delivery has short sections
— do not inflate. It is the gate of cerne feature complete.
The code is already documentation: write only what cannot be found in the code or is very hard to find there
— the decisions the spec did not make, the deviations, the accepted limits and what was not verified.
Do not list files, functions or modules: the diff and git log already say. -->

<!-- METADATA (fill in as lines **Spec:** / **Date:** / **Agent:**):
Spec: link to the spec this delivery closes (./spec.md) — the source of the criteria.
Date: YYYY-MM-DD — when it was delivered.
Agent: who implemented it, self-declared — only the model id, e.g. "` + exampleModel + `". No agent: "human".
Do not write the effort: it comes measured in the ## Custo block, by cerne cost --stamp. It is a historical
record: the concrete id of the model that ran, not a generic category. -->

## Result
<!-- In 1-2 sentences: what was delivered and its state (delivered / partial), with what a person notices
as different. The bottom line, before the detail. -->

## Acceptance
<!-- An acceptance criterion written here → MET/UNMET, with EVIDENCE (test name, file:line,
numbers). Binary and 1:1 with the spec — no "looks done". Cite "criterion N" (literal form) for a criterion
with no marked test or with a reservation: it is what cerne feature complete checks. A criterion whose test is
marked in the code (a comment "F-NNNN crit. N") needs no line: the complete writes its own. Where the mark
does not count for the card (check off, project with no test, old card, epic), cite every criterion. -->

## Debts and follow-ups
<!-- What was left out or incomplete, known debts and deferred items — as concrete work (it becomes a new
feature/case), not an orphan TODO. "None" when there is nothing. -->

## Learnings and deviations
<!-- The decisions the spec did not make, the deviations from the plan/spec (what and why), the accepted limits,
what was not verified and what you learned. Concise; "N/A" if nothing notable. -->

## Gauntlet
<!-- Record of the comparison loop; cerne feature complete refuses the result without it (except on a critic-only card, which owes the pass
recorded with cerne gauntlet critic). Write outside this
comment, one line per item (the literal forms below, without the label before the colon):
Bar line: Bar: <named reference + access (URL, command or file)>
Line of each round: Round N — <win|loss|tie>: "<short quote of the judge's verdict>"
Findings line: Critic findings: <n> — fixed <…>; refuted <… with file:line>; accepted as a limit <…>
No applicable bar: Bar: not applicable (<justification>)
Waived by the human: Bar: waived by human decision (<quote>)
A critic-only pass, with no judge, goes in "Critic findings", never on a "Round N" line: the
"Round N" line carries the judge's quoted verdict. -->
`

// BodyIn returns the template body in language l.
func BodyIn(l doclang.Lang) string {
	if l == doclang.EN {
		return BodyEN
	}
	return Body
}

// TaskBarNote is the line a task's result scaffold ends with (T-0007): the bar
// its spec declares, which decides the Gauntlet record the result owes. It
// sits inside a guide comment, so the scaffold still reads as a stub.
func TaskBarNote(l doclang.Lang, bar string) string {
	if l == doclang.EN {
		return "<!-- This task's bar, declared in its spec: a named bar owes a round in this section; not applicable, waived or inherited owes none; \"critic only\" owes a pass recorded with cerne gauntlet critic and no round. " + bar + " -->\n"
	}
	return "<!-- Barra desta task, declarada na spec: barra nomeada pede uma rodada nesta seção; não aplicável, dispensada ou herdada não pede rodada; \"só o crítico\" pede uma passada gravada com cerne gauntlet critic e nenhuma rodada. " + bar + " -->\n"
}

// StubIn is Stub in language l.
func StubIn(l doclang.Lang, title string) string {
	return "# " + strings.TrimSpace(title) + "\n\n" + BodyIn(l)
}

// ShortStubIn is StubIn for a card of level light (F-0779): the Result and
// Acceptance sections of the same template, and the Gauntlet one when gauntlet
// says the card's bar has a name.
func ShortStubIn(l doclang.Lang, title string, gauntlet bool) string {
	parts := strings.Split(StubIn(l, title), "\n## ")
	note := "<!-- Nível leve: só estas seções. Acrescente \"## %s\" ou \"## %s\" se houver o que registrar. -->\n"
	if l == doclang.EN {
		note = "<!-- Light level: these sections only. Add \"## %s\" or \"## %s\" when there is something to record. -->\n"
	}
	names := doclang.Sections(doclang.Result, l)
	out := parts[0] + "\n" + fmt.Sprintf(note, names[2], names[3])
	for _, part := range parts[1:] {
		heading, _, _ := strings.Cut(part, "\n")
		if heading == names[0] || heading == names[1] || gauntlet && heading == names[4] {
			out += "\n## " + strings.TrimRight(part, "\n") + "\n"
		}
	}
	return out
}

// Stub returns the result body cerne scaffolds when a feature enters
// development: the title heading followed by the template Body. Callers prepend
// the cerne_id frontmatter.
func Stub(title string) string {
	return "# " + strings.TrimSpace(title) + "\n\n" + Body
}

var (
	commentRe   = regexp.MustCompile(`(?s)<!--.*?-->`)
	agentLineRe = regexp.MustCompile(`(?i)\b(?:agente|agent)[*_]*:`)
	effortRe    = regexp.MustCompile(`(?i)\b(?:esfor(?:ç|c\x{0327}|c)o|effort)[ \t]+([\pL\pM\pN/-]+)`)
)

// effortLevels is the closed set a declared effort is read from: the harness
// scales and the pt-BR words, kept as written — médio and medium stay apart.
var effortLevels = map[string]bool{"low": true, "medium": true, "high": true, "xhigh": true, "max": true,
	"baixo": true, "médio": true, "alto": true}

// DeclaredEffort reads the effort the agent declared about itself on the
// result's Agente/Agent metadata line (F-0279): the word after the first
// "esforço" or "effort" past the label, lower-cased, when it is one of
// effortLevels. "" when no such line sits above the first "## " section, when
// it names no effort, or when the word is anything else (desconhecido,
// unknown, "do dev", "n/d"): nothing is inferred (F-0391).
func DeclaredEffort(result []byte) string {
	for _, line := range strings.Split(commentRe.ReplaceAllString(string(result), ""), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "## ") {
			break
		}
		loc := agentLineRe.FindStringIndex(line)
		if loc == nil {
			continue
		}
		m := effortRe.FindStringSubmatch(line[loc[1]:])
		if m == nil {
			return ""
		}
		if e := strings.ReplaceAll(strings.ToLower(m[1]), "e\u0301", "é"); effortLevels[e] {
			return e
		}
		return ""
	}
	return ""
}
