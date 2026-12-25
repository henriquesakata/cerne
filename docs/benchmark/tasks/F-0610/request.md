# gauntlet record sincroniza sozinho: puxa o result antes de gravar a linha e envia depois

## Problema

O `cerne gauntlet record` resolve o projeto sem atualizar o clone (`internal/cli/gauntletcmd.go:290`, com o comentário "local edit: the clone is not refreshed, push does the sending"). Ele lê o result do `.docs/` (`:294-301`), escreve a linha ali (`:335`) e termina com `run 'cerne push' to send it` (`:347`). Quando há pacote do juiz, o evento do veredito vai ao backend na hora (`:323-326` e `:338-345`, por `app.CloseJudgePack`, `internal/app/gauntletjudge.go:76-80`). A linha `Rodada N` não vai. O pacote aberto também é lido do clone local (`gauntletjudge.go:99-101`), e a F-0596 deixou "de outra máquina, `cerne pull` antes" como passo à mão.

[[N-0193]] registra o que acontece sem o pull. Na F-0598 (2026-12-13), o result do dev tinha 10.264 bytes no backend, enviados de outro worktree. O `.docs/` do TL ainda tinha o modelo vazio do `feature start`. A rodada caiu no modelo, e o `cerne pull` seguinte guardou a versão do backend em `.docs/.conflicts/` e manteve a local. A saída levou quatro passos à mão: ler o result do clone com `git show`, reaplicar a linha, apagar a cópia de conflito e publicar com `cerne push --reason`. No fechamento da F-0603 foram três comandos (`cerne pull`, `gauntlet record`, `cerne push`) e a nota para gravar uma linha.

O que já existe:

- O `cerne sync` é `runPull` seguido de `runPush` (`internal/cli/synccmd.go:29-37`, [[F-0077]]).
- O pull reaplica a edição local não enviada com merge de três vias. Num conflito no mesmo documento, guarda a versão do backend em `.docs/.conflicts/`, mantém a local e devolve erro (`internal/cli/pullcmd.go:121-129` e `:447-454`).
- O push reconcilia por documento e reaplica sobre um avanço em outro documento (`internal/cli/pushcmd.go:156-191`). Mas envia todo documento alterado do `.docs/` (`collectChangedDocs`, `pushcmd.go:88` e `:392`), e o result editado de uma feature `implemented` exige `--reason` (`pushcmd.go:117-119`).

## Objetivo e critérios de aceitação

Objetivo: o `cerne gauntlet record` traz o result do backend antes de escrever e envia a linha depois, num comando só. `--no-push` mantém o comportamento de hoje.

1. QUANDO `cerne gauntlet record F-NNNN` roda sem `--no-push`, com `--verdict` ou com `--critic`, O SISTEMA DEVE fazer o mesmo pull do `cerne pull` (`runPull`, com os padrões do `.cernerc`) depois de ler o arquivo do veredito e antes de ler o pacote aberto e o result do `.docs/`.
2. QUANDO o pull falha, ou termina com conflito em qualquer documento, O SISTEMA DEVE parar sem escrever a linha e sem fechar o pacote. O erro traz o do pull e a frase `nothing recorded`. O pacote continua aberto, então o mesmo comando roda de novo depois que o conflito for resolvido.
3. QUANDO o result tem uma edição local não enviada e o backend mudou outra parte dele O SISTEMA DEVE gravar a linha no result que o pull juntou, com as duas edições, e nunca na cópia velha.
4. Depois de escrever a linha, e de fechar o pacote quando há um, O SISTEMA DEVE enviar ao backend só o `result.md` da feature, pelo caminho do `cerne push`. Outros documentos com edição local não enviada ficam no `.docs/` como estavam, sem envio.
5. QUANDO o result é de uma feature `implemented` O SISTEMA DEVE enviá-lo pelo caminho de amend do push, sem pedir `--reason`, com a razão `Gauntlet round N recorded` (no modo `--critic`, `Gauntlet critic findings recorded`).
6. QUANDO o envio falha depois de a linha ser escrita O SISTEMA DEVE deixar a linha no `.docs/` e o pacote fechado, sair com erro e dizer `the line is in .docs/ but was not sent: run 'cerne push'`.
7. QUANDO o envio dá certo O SISTEMA DEVE imprimir `cerne: recorded <what> in F-NNNN result and sent it` no lugar de `…; run 'cerne push' to send it`. A linha `ours was …` do pacote (critério 5 da F-0596) continua igual.
8. QUANDO `--no-push` é dado O SISTEMA DEVE fazer o que faz hoje: sem pull, sem envio, e a mesma saída `…; run 'cerne push' to send it`. Os testes de `record` em `internal/cli/gauntletcmd_test.go` seguem verdes só com `--no-push` acrescentado aos comandos.
9. O FAQ do `cerne guide` (`internal/guide/faq.md`) ganha uma entrada que diz que o `record` puxa antes e envia depois, o que acontece num conflito, que só o result vai, e para que serve `--no-push`. A `reference/gauntlet.md:68` perde o "then `cerne push`", e o help do comando (`gauntletcmd.go:244`) muda junto. `cerne guide "do I still need to pull before recording the judge's round and push after?"` traz a entrada nova em 1º lugar.

## Fora de escopo

- O `cerne gauntlet critic` também escreve no `.docs/` e pede `cerne push` (`gauntletcmd.go:448` e `:454`). Mas a linha dele sai das passadas que já estão no backend, e o comando sem `--pass` a refaz (`reference/gauntlet.md:70`).
- Seguir o `record` quando o conflito do pull está em outro documento: o TL resolve antes.
- Juntar o evento do veredito e o result num commit só: não muda nada para quem usa.
- Pull com `--no-push`: quem pede o modo manual cuida do pull.

## Build and test

```bash
go build -o bin/cerne ./cmd/cerne
go test ./internal/<package>/ -run <TestName> -count=1
go vet ./...
```

The full suite (`go test ./... -count=1 -timeout 30m`) is slow.

Finish with the code and its tests in the working tree; nobody will answer questions.
