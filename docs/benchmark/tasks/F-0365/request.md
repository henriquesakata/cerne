# cerne init sem --backend cria um backend local

## Problema

`cerne init` exige `--backend` (`internal/cli/initcmd.go:61`). Antes do primeiro comando útil, o usuário novo precisa entender o que é o backend e criar um repositório para ele. O quickstart do `README.md` gasta uma linha (`git init --bare ~/my-project-docs.git`) e um conceito só para isso, e o instalador termina mandando rodar `cerne init`, que falha sem a flag.

## Objetivo e critérios de aceitação

O primeiro `cerne init` funciona sem o usuário criar nada antes.

1. QUANDO `cerne init --name <nome>` roda sem `--backend`, O SISTEMA DEVE criar um repositório git bare local, inicializar o projeto contra ele e imprimir o caminho criado.
2. O backend local fica fora do diretório do projeto, num caminho estável por nome de projeto, que sobrevive a apagar o cache.
3. QUANDO o caminho do backend local já existe, O SISTEMA DEVE entrar nele em vez de criar outro, como já faz com um backend remoto existente.
4. A saída do `init` diz, em uma linha, que o backend é local e qual comando o troca por um remoto.
5. QUANDO `--backend` é passado, O SISTEMA DEVE se comportar exatamente como hoje.
6. O quickstart do `README.md` e o `INSTALL.md` passam a usar `cerne init --name …` sem a linha do `git init --bare`.

## Fora de escopo

Criar backend remoto pelo usuário (GitHub, GitLab); sincronizar o backend local com outra máquina.

## How to build and test

```bash
go build -ldflags="-s -w" -o bin/cerne ./cmd/cerne
go test ./internal/<package>/ -count=1
go vet ./... && go test ./... -count=1 -timeout 30m   # full suite
```

Finish with the code and its tests in the working tree; nobody will answer questions.
