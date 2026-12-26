# Perguntas ao cerne guide no registro de consultas: o que os agentes perguntam e quando a resposta não serviu

## Problema

O `cerne guide "<pergunta>"` é o caminho que o próprio cerne indica para o agente descobrir como fazer algo. As regras da sessão mandam usá-lo, e a F-0583 exige que cada comando novo seja respondido no rank 1. Mas a pergunta não fica registrada em lugar nenhum: o comando chama `guide.Search(corpus, q, limit)` (`internal/cli/guidecmd.go:44`) e não chama `recordQuery`, que só `cerne search` (`internal/cli/searchcmd.go:143`) e `cerne ask` (`internal/cli/askcmd.go:128`) usam.

Nesta máquina, agentes chamaram o `guide` 207 vezes desde 2026-12-12. O registro de chamadas sabe que a chamada aconteceu, mas não o que foi perguntado nem o que voltou. A regra do rank 1 só é conferida no PR, com a pergunta que o autor imagina, e nunca com as que os agentes fazem de fato.

## Objetivo e critérios de aceitação

As perguntas reais ao `guide` ficam registradas como as buscas, e a tela de uso aponta as que não acharam seção e as que não serviram.

1. QUANDO `cerne guide "<pergunta>"` responde, pelo terminal ou pela ferramenta `guide` do MCP, O SISTEMA DEVE gravar no `querylog.ndjson`: o comando `guide`, o texto, o número de seções e as três primeiras como `<origem>:<título>` (faq, skill ou help), com a sessão. O catálogo (`cerne guide` sem pergunta), `--topics` e `--json` sem pergunta não gravam nada.
4. `cerne gaps` continua listando só buscas e perguntas (`search`/`ask`) sem resultado. As do `guide` aparecem só na tela, para não misturar falta de conhecimento do projeto com falta de orientação do cerne.
5. O registro continua privado (0600), por máquina, fora do backend, e uma falha ao gravar nunca muda a saída do `guide`.
6. A FAQ da tela de uso explica o `guide` no registro, e `cerne guide "onde vejo o que os agentes perguntam ao guide?"` responde no rank 1.

## Fora de escopo

- Mudar o ranqueamento do `guide`.
- Medir se o rank 1 respondeu certo por algum meio além da falha seguinte.
- Levar as perguntas ao `guide` para o `cerne gaps`.

## Build and test

```bash
go build -o bin/cerne ./cmd/cerne
go test ./internal/<package>/ -run <TestName> -count=1
go vet ./...
```

The full suite (`go test ./... -count=1 -timeout 30m`) is slow.

Criteria 2 and 3 are about a screen: they were left out of this task and are not to be built.

Finish with the code and its tests in the working tree; nobody will answer questions.
