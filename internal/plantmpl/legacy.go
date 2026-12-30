package plantmpl

import (
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// The plan template before F-0803, kept only so its lines still read as
// scaffold in a plan.md nobody filled.

const legacyBody = `<!-- COMO USAR: este é o plano de execução de uma feature já com spec APROVADA. Não repita a spec —
referencie-a e descreva COMO construir. Preencha cada seção e remova estas linhas-guia. Marque qualquer
incerteza com [ESCLARECER: pergunta específica] e não prossiga adivinhando. Dimensione pelo trabalho:
mudança trivial (≤3 arquivos) cabe em uma única tarefa e seções que não se aplicam viram uma linha ("N/A")
— não infle um plano pequeno com cerimônia. Antes de cerne feature start: nenhum [ESCLARECER] restante;
cada tarefa pequena, com teste e verificação ligada a um critério da spec. -->

<!-- METADADOS (preencha como linhas **Spec:** / **Branch:** / **Saída (Gauntlet):**):
Spec: link para a spec aprovada (./spec.md) — a fonte dos critérios de aceitação.
Branch: a branch/worktree onde o trabalho acontece.
Saída (Gauntlet): herde a barra da spec (repita a referência + acesso e a condição de saída — vencer/empatar,
derrota abre nova rodada, parar perdendo só por encerramento humano), OU declare em 1 linha por que o loop
não se aplica a esta entrega. Sem esta linha, a implementação começa sem saber contra o que será comparada. -->

## Estratégia
<!-- Em 2-3 frases: a abordagem e como o trabalho é fatiado (MR único ou N fases) e por quê. Não repita
a spec; aponte para ela. O leitor entende o "como", em alto nível, antes de descer aos detalhes.
ANTES de planejar: busque convenções registradas para este escopo — rode 'cerne note tags' (o menu de
tópicos) e puxe as notas relevantes com 'cerne note list --component <topico>'. Cite aqui os ids (N-NNNN)
das convenções aplicáveis — elas regem as tarefas abaixo. -->

## Sequência de tarefas
<!-- Tarefas pequenas e ORDENADAS; cada uma deixa o repositório verde (build/testes passando). Por tarefa:
- Arquivos: criar/editar/remover (caminhos reais).
- Teste primeiro: o teste que falha (TDD); depois a implementação mínima que o faz passar.
- Verificação: o comando que prova o sucesso (→ saída esperada), citando o número do critério da spec que satisfaz.
- Commit: a mensagem Conventional exata.
Marque [paralela] quando a tarefa não depende das anteriores. -->

## Dependências e ordem
<!-- O que destrava o quê (a ordem real, não só a lista); tarefas paralelizáveis; dependências externas
(outros casos, serviços, migrações). Se tudo é sequencial e simples, diga isso em uma linha. -->

## Riscos e rollback
<!-- Por risco: como detectar + como mitigar. Rollback: cada tarefa commitada é um ponto de retorno;
descreva como reverter (git revert / desfazer migração / etc.) e sinalize passos destrutivos ou irreversíveis. -->

## Restrições para o agente
<!-- Guardrails de execução: o que NÃO tocar; decisões já fechadas na spec a respeitar; onde PAUSAR para
revisão humana antes de prosseguir. Instruções literais — o agente segue ao pé da letra. Inclua as
convenções (notas N-NNNN citadas na Estratégia) que o agente deve obedecer ao executar. -->

## Definição de pronto
<!-- Checklist binário (cada item ATENDIDO/PENDENTE com evidência arquivo.go:linha — não "parece pronto"):
cada critério de aceitação da spec tem (a) implementação e (b) um teste que o prova, rastreado pelo número;
suíte completa verde; todas as tarefas concluídas; result.md escrito. É o portão de cerne feature complete. -->
`

const legacyBodyEN = `<!-- HOW TO USE: this is the execution plan of a feature whose spec is already APPROVED. Do not repeat the spec —
reference it and describe HOW to build. Fill in every section and remove these guide lines. Mark any
uncertainty with [CLARIFY: specific question] and do not proceed by guessing. Size it by the work:
a trivial change (≤3 files) fits in a single task, and sections that do not apply become one line ("N/A")
— do not inflate a small plan with ceremony. Before cerne feature start: no [CLARIFY] left;
every task small, with a test and a verification tied to a spec criterion. -->

<!-- METADATA (fill in as lines **Spec:** / **Branch:** / **Exit (Gauntlet):**):
Spec: link to the approved spec (./spec.md) — the source of the acceptance criteria.
Branch: the branch/worktree where the work happens.
Exit (Gauntlet): inherit the bar from the spec (repeat the reference + access and the exit condition — win/tie,
a loss opens a new round, stopping while losing only by a recorded human decision), OR state in 1 line why the loop
does not apply to this delivery. Without this line, implementation starts without knowing what it will be compared against. -->

## Strategy
<!-- In 2-3 sentences: the approach and how the work is sliced (single MR or N phases) and why. Do not repeat
the spec; point to it. The reader understands the "how", at a high level, before the details.
BEFORE planning: look for conventions registered for this scope — run 'cerne note tags' (the topic
menu) and pull the relevant notes with 'cerne note list --component <topic>'. Cite here the ids (N-NNNN)
of the applicable conventions — they govern the tasks below. -->

## Task sequence
<!-- Small, ORDERED tasks; each leaves the repository green (build/tests passing). Per task:
- Files: create/edit/remove (real paths).
- Test first: the failing test (TDD); then the minimal implementation that makes it pass.
- Verification: the command that proves success (→ expected output), citing the number of the spec criterion it satisfies.
- Commit: the exact Conventional message.
Mark [parallel] when the task does not depend on the previous ones. -->

## Dependencies and order
<!-- What unblocks what (the real order, not just the list); tasks that can run in parallel; external dependencies
(other cases, services, migrations). If everything is sequential and simple, say so in one line. -->

## Risks and rollback
<!-- Per risk: how to detect + how to mitigate. Rollback: every committed task is a return point;
describe how to revert (git revert / undo a migration / etc.) and flag destructive or irreversible steps. -->

## Constraints for the agent
<!-- Execution guardrails: what NOT to touch; decisions already settled in the spec to respect; where to PAUSE for
human review before going on. Literal instructions — the agent follows them to the letter. Include the
conventions (notes N-NNNN cited in the Strategy) the agent must obey while executing. -->

## Definition of done
<!-- Binary checklist (each item MET/UNMET with file.go:line evidence — not "looks done"):
every acceptance criterion of the spec has (a) an implementation and (b) a test that proves it, tracked by number;
full suite green; all tasks finished; result.md written. It is the gate of cerne feature complete. -->
`

// LegacyStubForEpicIn is the scaffold of the old template in language l.
func LegacyStubForEpicIn(l doclang.Lang, title string, children []EpicChild) string {
	body := legacyBody
	if l == doclang.EN {
		body = legacyBodyEN
	}
	return withExecutionMap(l, "# "+strings.TrimSpace(title)+"\n\n"+body, doclang.LegacyPlanSections(l)[2], children)
}
