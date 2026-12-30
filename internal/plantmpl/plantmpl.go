// Package plantmpl holds the canonical PLAN template that cerne scaffolds when a
// feature is approved and asks the LLM to fill. It is the single source of truth
// for the plan structure, shared by the stub writer (internal/app) and the
// plan-draft prompt (internal/cli) so the two never drift. It is the execution
// counterpart of spectmpl: the spec says what to build, the plan says how.
//
// The plan keeps only what the builder needs and would not find alone (F-0803),
// in three optional sections: it must not duplicate the spec.
package plantmpl

import (
	"fmt"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// EpicChild is the minimal shape StubForEpic needs from a child feature/task:
// id and title. Kept independent of internal/store so plantmpl carries no
// dependency on the entity model.
type EpicChild struct {
	ID    string
	Title string
}

// Sections are the canonical plan sections, in template order.
var Sections = doclang.Sections(doclang.Plan, doclang.PT)

// Body is the plan template skeleton: the three section headings, each with its
// guidance as HTML comments. It carries no frontmatter and no title heading.
// doccheck treats headings and comments as scaffold, so a freshly scaffolded
// plan reads as a stub (the start gate stays closed) until something is written.
// The [ESCLARECER: token is the spec template's ambiguity marker.
const Body = `<!-- COMO USAR: plano de uma feature com spec aprovada. Escreva só o que quem constrói precisa saber e
não acharia sozinho na spec, no código, no CLAUDE.md ou no perfil dele. Não repita a spec. Nenhuma seção é
obrigatória: apague a seção que não tiver nada a acrescentar, e apague estas linhas-guia. Sem nada a
acrescentar, o plano inteiro pode ser uma linha: "Nada a acrescentar à spec." Não liste tarefas, arquivos,
testes nem mensagens de commit, e não escreva estratégia nem definição de pronto. Recomendado: até 2 KB.
Marque incerteza com [ESCLARECER: pergunta específica] e não prossiga adivinhando. -->

## Regras que valem aqui
<!-- Uma linha por regra: o que fazer e o número da nota (N-NNNN). Procure com 'cerne note tags' e
'cerne note list --component <topico>'. Fica de fora a regra que o CLAUDE.md ou o perfil do construtor já diz. -->

## Armadilhas
<!-- Caso de borda, teste de guarda que vai reclamar, passo que não se desfaz, onde parar e perguntar. -->

## Ordem
<!-- Só quando a ordem muda o resultado, como numa migração ou numa dependência externa. -->
`

// BodyEN is Body in English (F-0359).
const BodyEN = `<!-- HOW TO USE: the plan of a feature whose spec is approved. Write only what the builder needs to know and
would not find alone in the spec, the code, CLAUDE.md or its own profile. Do not repeat the spec. No section
is required: delete the section that has nothing to add, and delete these guide lines. With nothing to add,
the whole plan can be one line: "Nothing to add to the spec." Do not list tasks, files, tests or commit
messages, and write no strategy and no definition of done. Recommended: up to 2 KB.
Mark uncertainty with [CLARIFY: specific question] and do not proceed by guessing. -->

## Rules that apply here
<!-- One line per rule: what to do and the note's number (N-NNNN). Look them up with 'cerne note tags' and
'cerne note list --component <topic>'. Leave out the rule CLAUDE.md or the builder's profile already states. -->

## Traps
<!-- Edge case, guard test that will complain, step that cannot be undone, where to stop and ask. -->

## Order
<!-- Only when the order changes the result, as in a migration or an external dependency. -->
`

// BodyIn returns the template body in language l.
func BodyIn(l doclang.Lang) string {
	if l == doclang.EN {
		return BodyEN
	}
	return Body
}

// StubIn is Stub in language l.
func StubIn(l doclang.Lang, title string) string {
	return "# " + strings.TrimSpace(title) + "\n\n" + BodyIn(l)
}

// Stub returns the plan body cerne scaffolds when a feature enters the plan
// phase: the title heading followed by the template Body. Callers prepend the
// cerne_id frontmatter.
func Stub(title string) string {
	return "# " + strings.TrimSpace(title) + "\n\n" + Body
}

// executionMapGuide is the authoring instruction closing the scaffolded
// execution map, telling the author to group children into real parallel
// steps (cerne only knows the flat child list, not real dependency).
const executionMapGuide = "TODO: agrupe em etapas — mesma etapa = paralelas"

// StubForEpic returns the plan scaffold for a feature that already has
// children (an epic): identical to Stub, except the "Ordem" section gets a provisional Mapa de execução — one numbered step per child,
// in the canonical "Etapa N: ID (title)" format, wrapped in an HTML comment
// (like the rest of the template guidance) so it still reads as scaffold —
// the start gate stays closed until the author fills a real section (spec
// criterion 4). With no children it is byte-identical to Stub (criterion 2).
func StubForEpic(title string, children []EpicChild) string {
	return StubForEpicIn(doclang.PT, title, children)
}

// StubForEpicIn is StubForEpic in language l. The execution map keeps its
// "Etapa N: ID (title)" lines in every language: the agent that runs the epic
// follows that format.
func StubForEpicIn(l doclang.Lang, title string, children []EpicChild) string {
	return withExecutionMap(l, StubIn(l, title), doclang.Sections(doclang.Plan, l)[2], children)
}

// withExecutionMap puts the provisional execution map under section in s; with
// no children s comes back as it is.
func withExecutionMap(l doclang.Lang, s, section string, children []EpicChild) string {
	if len(children) == 0 {
		return s
	}
	var m strings.Builder
	m.WriteString("<!-- Mapa de execução:\n")
	for i, c := range children {
		fmt.Fprintf(&m, "Etapa %d: %s (%s)\n", i+1, c.ID, c.Title)
	}
	m.WriteString(executionMapGuide + " -->")
	heading := "## " + section + "\n"
	return strings.Replace(s, heading, heading+"\n"+m.String()+"\n", 1)
}
