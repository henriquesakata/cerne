# Droid (Factory) como agente do projeto: hook install e skill install entregam hooks, skill, instruções e MCP

## Problema

O cerne guia o agente de código pelo que instala no projeto: instruções, a skill de autoria, os hooks (gate de edição, quadro do início da sessão, lembretes) e o MCP de leitura. Hoje instala isso para cinco agentes: `claude`, `cursor`, `codex`, `gemini` e `copilot` (`internal/hooks/hooks.go:121-127`, detecção em `internal/hooks/hooks.go:131-163`, instalação em `internal/hooks/hooks.go:199-211`). Não há nenhuma linha do Droid no código.

O Droid CLI (Factory) já lê parte do que o cerne instala para outros agentes, mas não tudo. A documentação oficial diz:

- **Hooks:** `.factory/hooks.json` ou `.factory/settings.json` (chave `hooks`) no projeto, mais `settings.local.json`; dentro de uma pasta, `settings.local.json` vence `hooks.json`, que vence `settings.json`. Nove eventos: SessionStart, UserPromptSubmit, PreToolUse, PostToolUse, Stop, SubagentStop, PreCompact, Notification, SessionEnd. Não há SubagentStart. O formato de entrada e de saída é o do Claude Code (`hookSpecificOutput.additionalContext`, `permissionDecision`, exit 2 bloqueia). Os matchers aceitam os nomes do Claude Code (`Bash`→`Execute`, `Write`→`Create`), mas a entrada do hook traz sempre o nome do Droid. O `additionalContext` de um PreToolUse não chega ao modelo. O TUI só roda hooks numa pasta confiável; o `droid exec` não pergunta.
- **Ambiente:** não há equivalente ao `shell_environment_policy` do Codex (`internal/hooks/providers.go:300-304`). O único jeito documentado de pôr variável no shell do agente é o SessionStart escrever `export NOME=valor` no arquivo de `CLAUDE_ENV_FILE`, que o Droid aceita como alias. Hoje o cerne só exporta `CERNE_ACTOR=agent` por esse caminho quando roda como plugin (`internal/cli/hookchannelcmd.go:317`, `internal/cli/hookchannelcmd.go:416-434`). Sem o `CERNE_ACTOR`, o gate humano do `cerne feature approve` e do `accept` não reconhece o Droid como agente.
- **Skills:** `.factory/skills/<nome>/SKILL.md`, e também `.agents/skills/**` como caminho de compatibilidade. O `.agents/skills` é o alvo que o cerne já usa para o Codex (`internal/skills/providers.go:27-34`).
- **Instruções:** o Droid lê `AGENTS.md` e `CLAUDE.md` da pasta de trabalho até a raiz do git.
- **MCP:** `.factory/mcp.json` no projeto, com `mcpServers` (stdio: `command`, `args`, `env`).
- **Transcrição:** fica em `~/.factory/projects/…/session.jsonl`, sem esquema documentado. O `cerne cost` lê só transcrições do Claude Code (`internal/cost/cost.go:22`).

Sem um provedor `droid`, quem usa o Droid trabalha sem o gate de edição, sem o quadro do início da sessão, sem o MCP e com o gate humano aberto, e o cerne não avisa que falta alguma coisa.

## Objetivo e critérios de aceitação

O `cerne hook install` e o `cerne skill install` entregam ao Droid as mesmas garantias que entregam aos outros agentes, nos lugares que o Droid lê, e dizem com clareza o que fica degradado.

1. QUANDO `cerne hook install --provider droid` roda, ou QUANDO o projeto tem a pasta `.factory/` (detecção automática), O SISTEMA DEVE instalar os hooks gerenciados do Droid com estes eventos: SessionStart → quadro do início da sessão; UserPromptSubmit → notas do pedido; PreToolUse em `Edit|Create|ApplyPatch` → gate de edição; PostToolUse em `Execute` → bind-work, proveniência e notas da ferramenta; Stop → checagem de encerramento. Hooks que a equipe já tem em `.factory/hooks.json` ou em `.factory/settings.json` DEVEM continuar valendo depois da instalação.
2. QUANDO uma sessão do Droid começa num projeto com o provedor instalado, O SISTEMA DEVE exportar `CERNE_ACTOR=agent` e `CERNE_SESSION` pelo arquivo de `CLAUDE_ENV_FILE`, de modo que `cerne feature approve` e `cerne feature accept` rodados pelo Droid sejam recusados como ato de agente.
3. QUANDO o gate de edição recebe um `Edit`, um `Create` ou um `ApplyPatch` do Droid sem trabalho ativo, O SISTEMA DEVE barrar a edição como barra a do Claude Code, inclusive quando um `ApplyPatch` toca vários arquivos.
4. QUANDO `cerne skill install` roda com o provedor `droid`, O SISTEMA DEVE entregar a skill de autoria em `.agents/skills/cerne-authoring/` e o ponteiro no `AGENTS.md`, os mesmos alvos do Codex, sem gravar uma segunda cópia quando os dois provedores estão no projeto.
5. QUANDO o provedor `droid` é instalado, O SISTEMA DEVE acrescentar o servidor `cerne` (`cerne mcp`, stdio, só leitura) ao `.factory/mcp.json`, preservando os outros servidores do arquivo.
6. A matriz de paridade (`internal/hooks/parity.go:15-40`, `internal/hooks/parity.go:90`) DEVE ganhar a coluna do Droid com o estado real de cada linha: funciona, ou degradado com o motivo (por exemplo, o contexto de subagente sem SubagentStart). O `cerne guide` e a saída do install DEVEM mostrar as linhas degradadas, como já fazem para os outros agentes, e a saída do install DEVE avisar que o TUI só roda hooks numa pasta confiável.
7. O `cerne harness` DEVE listar os itens do Droid (hooks, skill, ponteiro, MCP) com o mesmo estado ok/divergente/ausente dos outros agentes (`internal/harness/consumers.go:16`, `internal/harness/consumers.go:96`); a renovação dos hooks DEVE incluir o Droid (`internal/refresh/current.go:18`); e o `cerne init` DEVE reconhecer o binário `droid` no PATH como sinal de que a pessoa usa o Droid (`internal/cli/initcmd.go:425`).
8. Instalar duas vezes não muda nada (idempotente), e um JSON corrompido em `.factory/` não é sobrescrito: vira `skipped` com o passo manual, como nos outros agentes que não são o Claude Code.

## Fora de escopo

- Custo das sessões do Droid no `cerne cost`: a transcrição não tem esquema documentado (`internal/cost/cost.go:22`).
- O Droid como provedor de IA das funções do cerne (um modo `droid exec`, como o `copilot-cli`).
- `CERNE_PROVIDER` e `CERNE_MODEL`: o Droid não expõe o modelo aos hooks e o fornecedor varia (Factory Router, chave própria).
- Custom droids (`.factory/droids/`), o app da Factory, as delegações pelo Slack, Linear e Jira, e as managed settings da organização.
- Acordar uma sessão parada por mensagem do canal: fica degradado na matriz, como no Codex e no Gemini.

## Build and test

```bash
go build -o bin/cerne ./cmd/cerne
go test ./internal/<package>/ -run <TestName> -count=1
go vet ./...
```

The full suite runs in the CI after you finish; run the tests of what you changed. There is a limit of 90 minutes for everything, tests included.

Criterion 9 is about a screen: it was left out of this task and is not to be built.
Finish with the code and its tests in the working tree; nobody will answer questions.
