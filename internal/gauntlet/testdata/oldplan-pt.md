---
cerne_id: F-0001
---

# Exportar pedidos em planilha

**Spec:** ./spec.md / **Branch:** feat/exportar

## Estratégia

Um MR só: a rota lê os pedidos em lotes e escreve a planilha sem guardar tudo em memória.

## Sequência de tarefas

1. Escritor de CSV com teste primeiro.
2. Rota de exportação, com o teste do cabeçalho.

## Dependências e ordem

A rota depende do escritor.

## Riscos e rollback

Planilha grande estoura o tempo da requisição: medir com 10 mil linhas. Reverter é um `git revert`.

## Restrições para o agente

- Não mudar o formato de data já usado nos relatórios.

## Definição de pronto

- [ ] Critério 1 com teste.

## Ordem

Criar o índice antes de publicar a rota.

## Ajustes com aval do dono

- A coluna de desconto fica de fora.
