# t

<!-- COMO USAR: preencha cada seção e remova estas linhas-guia. Marque qualquer
incerteza com [ESCLARECER: pergunta específica] e não prossiga adivinhando. Antes de
cerne feature approve: nenhum [ESCLARECER] restante; critérios testáveis; nada ambíguo. -->

<!-- METADADOS (preencha como linhas **Tipo:** / **Origem:** / **Nível:**):
Tipo: Novo recurso | Corretivo | Refactor — o caráter da mudança em uma linha.
Origem: o que disparou (relato de agente, dor recorrente, decisão do usuário), com quem/onde e
a data; ex.: "Relato de agente: cerne push falha em worktree paralelo (sessão 2026-05-14)".
Nível: leve | padrão | avançado — capacidade de modelo sugerida para implementar + 1 frase
de porquê (leve = mecânica, padrão existente, 1 pacote; padrão = multi-arquivo com testes;
avançado = design novo / cross-cutting). Genérico — nunca nome de modelo/vendor.
Campo que você não sabe: escreva "desconhecido" nele — nunca palpite; sabe só parte, escreva a parte
e "desconhecido" no resto (ex.: "Relato de agente: … (sessão desconhecida)"). Tipo e Nível são fechados
— escolha um dos valores; o approve cobra a linha Nível: ("desconhecido" não vale). Estado do ciclo de vida não entra aqui: é dado do card (cerne status). -->

## Problema
<!-- O que falta ou quebra HOJE, ancorado em código real (arquivo.go:linha). Por que agora;
o custo de não resolver. Só o problema — a solução vem depois. -->

## Objetivo e critérios de aceitação
<!-- Uma frase de objetivo; depois critérios NUMERADOS e testáveis (1 critério : 1 teste).
EARS para comportamento: QUANDO <condição> O SISTEMA DEVE <comportamento observável>.
Invariantes estruturais entram como asserção direta e mensurável. -->

## Decisões do design
<!-- Tabela | Fork (a questão) | Decisão | Razão |; registre também as alternativas rejeitadas. -->

## Desenho
<!-- Por módulo/pacote, ancorado em arquivos reais, com contratos explícitos (assinaturas,
schemas, endpoints, eventos). Inclua o HOW — não o omita. -->

## Verificação
<!-- Plano de testes (TDD), 1:1 com os critérios de aceitação. Padrão de parada (Gauntlet),
uma destas formas literais: Barra (referência nomeada + acesso) + Método (comparação cega, crítico
fresco) + Saída (vencer/empatar; parar perdendo só por encerramento humano); "Barra: não
aplicável (<justificativa de 1 linha>) — padrão alternativo: <teste/benchmark/invariante>";
ou "Barra: dispensada por decisão humana". Com barra nomeada, logo abaixo de Saída: vai
"Pergunta ao juiz: <a pergunta que o juiz cego responde>".
Quando vale o Gauntlet: mudança de comportamento, de contrato, de formato persistido ou de UI
com escolha de desenho. Quando os testes bastam (efeito único e local, ou correção com teste de
regressão): "Barra: não aplicável (<por que os testes bastam>)" — o approve --check mostra o
custo medido do Gauntlet no projeto.
"Barra: só o crítico (<motivo>)" (sem juiz e sem pergunta): mudança de comportamento, de
contrato ou de formato sem nada da mesma classe para pôr lado a lado. -->


## Execução recomendada (agente)
<!-- Capacidade de modelo sugerida (vocabulário genérico, coerente com a linha **Nível:**) e esforço.
Tarefas a manter no mesmo agente (contexto compartilhado) e por quê; tarefas separáveis. -->

## Fora de escopo
<!-- O que NÃO será feito agora e por quê (ou o que vira follow-up). -->
