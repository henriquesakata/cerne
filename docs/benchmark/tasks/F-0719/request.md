# cerne feature amend e cerne feature spec juntam o rascunho antigo com o texto atual quando as edições não se cruzam, com --merge

## Problema

O `cerne feature amend` e o `cerne feature spec` recusam um rascunho que partiu de uma versão antiga e apagaria o texto de outro ([[F-0714]]). A recusa mostra as linhas e quem as escreveu (`internal/app/draftcheck.go:161`), e o agente as copia à mão para o rascunho. Isso é necessário quando as duas edições mexem no mesmo trecho. Quando mexem em trechos separados, é trabalho mecânico, e o `cerne pull` já o faz sozinho com o `gitback.MergeFile` (`internal/gitback/execgit.go:593`, chamado em `internal/cli/pullcmd.go:362`).

No Gauntlet da F-0714, com uma sessão por lado e por cenário:

| Cenário | Chamadas depois da recusa: amend | `cerne push` e `cerne pull` | Tokens: amend | `cerne push` e `cerne pull` |
|---|---|---|---|---|
| dois acréscimos separados na spec | 4, mais 1 de conferência | 2 | 53.389 | 43.838 |
| plano mudado por outra sessão | 6 | 2 | 60.563 | 41.091 |

A F-0714 deixou a junção automática fora do escopo, porque ninguém teria lido o texto juntado antes de ele valer. Desde então, o Gauntlet mediu o custo de copiar à mão, e a recusa já entregue mostra as linhas do outro antes de qualquer gravação. Este card não junta sozinho: o agente pede a junção depois de ler essas linhas.

O tamanho do caso, medido neste backend em 2026-12-23:

- **Os textos reais da F-0710 não se juntam.** A junção do rascunho com a versão da outra sessão dá 4 conflitos. No caso que deu origem à F-0714, este card não muda nada.
- **Duas sessões seguidas costumam mexer no mesmo trecho.** Desde 2026-12-01 há 7 pares de gravações seguidas do mesmo documento por sessões diferentes, e os 7 se cruzam. O teste desfaz a primeira edição por cima da segunda e vê se dá conflito. Ele exagera o cruzamento, porque quem fez a segunda edição já tinha lido a primeira.
- **O result depois do registro da entrega se separa sempre.** Em 22 de 22 gravações do result feitas logo depois de uma escrita do próprio cerne ou sem evento de autor, as duas não se cruzam. O ganho só alcança o rascunho que saiu do `cerne show` ou do `.docs/`, porque o escrito do zero não tem versão de partida.
- **Ainda não há recusa em uso real.** Nenhuma versão publicada tem a F-0714: a última é a 0.21.0.

## Objetivo e critérios de aceitação

Quando as duas edições não se cruzam, o agente chega ao documento com as duas numa chamada depois da recusa, sabendo quais linhas vieram do outro, e nada é gravado sem ele ter pedido a junção daquela versão.

Neste texto, **versão de partida**, **versão atual** e **escrita alheia** são as da [[F-0714]]. Duas edições **se cruzam** quando a junção do `cerne pull` dá conflito: mudam a mesma linha ou linhas vizinhas, ou acrescentam texto no mesmo ponto.

1. QUANDO o comando recusa um rascunho cuja versão de partida está no histórico, e as duas edições não se cruzam, O SISTEMA DEVE acrescentar à recusa a saída `--merge <current version>`, antes da do `--base`, e listar todas as linhas que o rascunho apagaria, sem o limite de 20. O resto da recusa fica como hoje, e nada é gravado.
2. QUANDO as duas edições se cruzam, ou a versão de partida não é conhecida ou não está no histórico, a recusa DEVE ser a de hoje, com o mesmo texto e sem citar `--merge`.
3. QUANDO o comando recebe `--merge <current version>` e as duas edições não se cruzam, O SISTEMA DEVE gravar a junção do rascunho com a versão atual sobre a versão de partida, feita pelo mesmo `MergeFile` do `cerne pull`, numa gravação só: no máximo uma revisão, um evento e um commit.
4. QUANDO o comando recebe `--merge` e a versão de partida não é a atual, O SISTEMA DEVE gravar o texto juntado ou não gravar nada. Não grava quando a versão citada já não é a atual, quando as edições se cruzam, quando a versão de partida não é conhecida ou não está no histórico, e quando a junção não pôde rodar. Se o rascunho apagaria uma escrita alheia, a resposta é a recusa do critério 1 ou 2, já com a versão nova. Se não apagaria, é uma linha com o motivo e a versão atual. QUANDO a versão de partida já é a atual, o comando grava como hoje.
5. QUANDO `--merge` tem menos de 12 caracteres ou algo que não é hexadecimal, ou vem junto com `--base`, O SISTEMA DEVE recusar antes de tocar o backend.
6. As regras que cada comando aplica ao rascunho DEVEM valer para o texto juntado: a emenda anexada como seção, a conferência do result e o vínculo do plano com a spec. A trava de sessão da [[F-0485]] continua valendo, e o `--merge` não a dispensa. QUANDO o texto juntado é igual à versão atual, o comando sai sem gravar e diz que nada mudou.
7. QUANDO o comando grava uma junção, a saída DEVE trazer, depois da linha de sucesso de hoje:
   - a versão que entrou e quem fez a última escrita alheia nela, com a mesma frase da recusa;
   - todas as linhas que a junção pôs no rascunho ou tirou dele, com `+` e `-`, sem limite. Se a própria sessão gravou no meio, as linhas dela aparecem aqui também;
   - o aviso de que linhas separadas ainda podem se contradizer;
   - o aviso de que o arquivo do rascunho não tem essas linhas, com o `cerne show` que dá o ponto de partida da próxima edição.
8. QUANDO a versão atual da spec é um texto que um humano aprovou, a junção DEVE ser permitida, com o mesmo efeito de qualquer emenda naquele estado: em `approved` a aprovação vence e o dono precisa reaprovar; em `in_development` vale na hora. A data da aprovação DEVE aparecer na recusa, como hoje, e na saída do critério 7. A junção nunca conta como aprovação.
9. O evento da gravação DEVE levar `merged: <12 primeiros caracteres da versão que entrou>`, e a linha dessa emenda no bloco `## amendments` do `cerne show <id>` DEVE dizer `merged with <version>`.
10. Os critérios 1 a 9 DEVEM valer para o `cerne feature amend` da spec, do plano e do result e para o `cerne feature spec`, com a junção feita dentro da trava, sobre a versão mais nova do backend, e refeita a cada nova tentativa de gravar. Sem `--merge`, só a recusa do critério 1 muda. O chat do Backlog, o `cerne push`, o `cerne pull` e as escritas do próprio cerne continuam como hoje.
11. A ajuda dos dois comandos e o `reference/lifecycle.md` DEVEM explicar o `--merge`, e `cerne guide "my amend was refused because another session edited a different part of the document: how do I keep both edits?"` DEVE responder com isso em primeiro lugar.

## Fora de escopo

- **Edições que se cruzam.** Continuam com a recusa de hoje e a cópia à mão.
- **Rascunho sem versão de partida.** Sem ela não há sobre o que juntar. Adivinhar a versão pela semelhança foi recusado na F-0714.
- **Contradição entre trechos separados.** A junção é de linhas. Dois critérios que se contradizem passam, e por isso a saída manda ler.
- **Editor da página no `cerne ui`.** Ele já recusa a gravação sobre uma versão antiga e marca na diferença o que veio do backend ([[F-0464]]). Um botão de juntar ali seria outro card, e nenhum foi aberto.
- **Documentos gravados com quebra de linha do Windows.** Todas as linhas contam como mudadas, e o comando recusa como hoje. Dos 2.579 documentos de features deste backend, 83 têm uma forma diferente da que o comando grava, e nenhum deles é de feature a partir da F-0640.
- **Notas, decisões e runbooks.** Pela CLI eles mudam pelo `cerne push`, que já tem a junção do `cerne pull`.

## Build and test

```bash
go build -o bin/cerne ./cmd/cerne
go test ./internal/<package>/ -run <TestName> -count=1
go vet ./...
```

The full suite runs in the CI after you finish; run the tests of what you changed. There is a limit of 90 minutes for everything, tests included.

Finish with the code and its tests in the working tree; nobody will answer questions.
