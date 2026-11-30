// clarify espelha internal/clarify no lado do browser: reconhece os
// marcadores de esclarecimento deixados por agentes nos docs (catálogo por
// idioma — pt [ESCLARECER]/[ESCLARECIDO], en [CLARIFY]/[CLARIFIED]; F-0182) e
// o rastro resolvido [ESCLARECIDO: pergunta → resposta]. O parse é duplicado
// de propósito (decisão da spec F-0175): um endpoint de spans acoplaria o
// render da UI ao servidor. A sincronia com internal/clarify/clarify.go é
// travada pelo corpus compartilhado (internal/clarify/testdata/corpus.json),
// lido pelos testes dos dois lados.

export type ClarifyInfo = {
  question: string
  options: string[]
  // Posição (base 1) em options da primeira opção com o sufixo
  // (recomendada)/(recommended); 0 quando nenhuma (F-0517). options já vem sem o sufixo.
  recommended: number
  resolved: boolean
  // answers é a trilha de respostas em ordem cronológica (F-0197); answer é a
  // corrente (a última). Marcador escrito antes das correções é trilha de um
  // elemento, então nenhum documento precisa ser migrado.
  answers: string[]
  answer: string
}

// Catálogo de vocabulários por idioma (F-0182), espelho da tabela em
// internal/clarify/clarify.go. Conjunto fechado: regex aberto engoliria prosa
// entre colchetes. Idioma novo = uma linha aqui, a irmã no Go e uma fixture
// no corpus compartilhado (o teste de paridade quebra o lado que atrasar).
const VOCABS = [
  { open: 'ESCLARECER', resolved: 'ESCLARECIDO' },
  { open: 'CLARIFY', resolved: 'CLARIFIED' },
]

// Palavras em ordem de tamanho (maior primeiro) para que uma palavra que é
// prefixo de outra (CLARIFY / CLARIFIED) nunca sombreie a forma longa.
const MARKER_WORDS = VOCABS.flatMap((v) => [v.open, v.resolved]).sort(
  (a, b) => b.length - a.length,
)
const RESOLVED_WORDS = new Set(VOCABS.map((v) => v.resolved))

// Mesma forma do Go: palavra do catálogo com guilhemets legados opcionais e
// corpo opcional (sem ] fora de código inline — par de crases fechado na 1ª linha, ou uma última crase solta; sem ambiguidade de propósito, B-0001) que atravessa quebras simples de linha dentro do
// parágrafo — cada continuação precisa de um não-branco que não seja colchete depois
// da indentação (linha em branco encerra) e nenhuma continuação contém [, então
// um marcador que começa numa linha POSTERIOR nunca é absorvido (F-0317). Exclui prefixos como
// [ESCLARECEDOR] e [CLARIFIER]. Classes explícitas, nunca \s (RE2 x JS).
// ponytail: marcador multi-linha com [ numa continuação não é reconhecido
// (segue invisível, como antes); abertura sem fecho ainda absorve marcador que
// começa depois dela na MESMA linha, como antes (a classe da 1ª linha admite [); fronteira de bloco markdown não é detectada,
// então marcador SEM fecho absorve as linhas seguintes sem [ do parágrafo;
// upgrade = span via mdast.
// Link wiki por id, [[F-0123]] ou [[F-0123|texto]] (F-0167), aceito no corpo
// (B-0095). A parte do id tem a forma de id do cerne (letras, traço,
// alfanuméricos; solta o bastante para o placeholder F-NNNN), então
// [[ESCLARECER: x]] NÃO é link e um marcador entre colchetes duplos segue
// marcador. O pipe do alias pode levar o escape GFM que o Resolve grava. Sem
// colchete nem crase: a classe de um caractere só é tentada no "[" depois que o
// link falha, e morre no "]" — sem backtracking exponencial (B-0001).
// ponytail: alias com código inline ([[F-1|`x`]]) não é link aqui e ainda
// fecha o marcador no primeiro "]". Espelho de wikiLink no Go.
const WIKI_LINK = '\\[\\[[A-Za-z]+-[A-Za-z0-9]+(?:\\\\?\\|[^\\[\\]\\n`]*)?\\]\\]'

export const CLARIFY_RE = new RegExp(
  `\\[«?(${MARKER_WORDS.join('|')})»?(?::[ \\t]*((?:\`[^\`\\n]*\`|${WIKI_LINK}|[^\\]\\n\`])*(?:\`[^\`\\]\\n]*)?(?:\\n[ \\t]*[^\\[\\] \\t\\r\\n](?:${WIKI_LINK}|[^\\[\\]\\n])*)*))?\\]`,
  'g',
)

// Contextos de citação: marcador dentro deles é o doc FALANDO da convenção,
// não um esclarecimento autorado. Comentários HTML carregam o guia dos
// templates (aberto engole até o fim); fence e código inline são como a prosa
// cita a sintaxe — os mesmos contextos que o render markdown não transforma.
const COMMENT_RE = /<!--[\s\S]*?(-->|$)/g
const FENCED_RE = /^```[^\n]*\n[\s\S]*?^```/gm
// ponytail: código inline que quebra linha não é citação, então um marcador
// citado nele é lido como marcador (falso positivo visível, aceito em
// 2026-11-04); upgrade = span via mdast, nunca um regex mais largo (escondia
// marcador real, F-0317 rodada 2).
const INLINE_CODE_RE = /`[^`\n]+`/g

// Dentro de uma tabela GFM um pipe cru é separador de CÉLULA: o parser fatia
// um marcador com opções em várias células antes de qualquer lógica de chip,
// e sobra texto cru na célula, sem como responder (F-0282). A saída é o escape
// do próprio markdown — numa tabela os pipes de opção do marcador são escritos
// `\|`, o que mantém a célula inteira. Logo a forma escapada separa opções
// exatamente como a crua, e a barra invertida cai na leitura.
//
// Na forma RESOLVIDA não há opções — o corpo é partido só pela seta — então ali
// `\|` é pipe literal: o parse desescapa e resolveMarker/correctMarker escapam
// na escrita, que é o que impede uma resposta digitada com pipe de corromper a
// tabela em que vive. Espelho de unescapeSeparator/unescapeResolved/escapePipe
// no Go.

// unescapeSeparator devolve o separador escapado a pipe simples, e para aí: é
// tudo de que a forma ABERTA precisa, porque nada escreve escape num marcador
// aberto. Ler barra dupla como escape aqui reescreveria em silêncio prosa já
// autorada (um caminho do Windows, um regex), sem ganho nenhum.
const unescapeSeparator = (s: string) => s.replaceAll('\\|', '|')

// Na forma resolvida a barra escapa a si mesma além do pipe, numa passada só:
// sem isso, uma resposta digitada como barra invertida seguida de pipe seria
// gravada com a barra escapando a barra, e o GFM leria o pipe seguinte como
// separador de célula — a corrupção que o escape existe para impedir.
const unescapeResolved = (s: string) => s.replace(/\\([\\|])/g, '$1')
const escapePipe = (s: string) => s.replace(/[\\|]/g, (c) => '\\' + c)

// Sufixo da opção recomendada, lido só no fim da opção; as duas palavras valem
// nos dois idiomas. Espelho de recommendedRe no Go (F-0517).
const RECOMMENDED_RE = /[ \t]*\((?:recomendada|recommended)\)$/i

// parseClarification decompõe um marcador cru; null quando não é marcador.
export function parseClarification(raw: string): ClarifyInfo | null {
  const m = new RegExp(CLARIFY_RE.source).exec(raw)
  if (!m || m[0] !== raw) return null
  const body = (m[2] ?? '').replace(/[ \t]*\r?\n[ \t]*(?:>[ \t]*)*/g, ' ').trim()
  if (RESOLVED_WORDS.has(m[1])) {
    // A pergunta é o que precede a PRIMEIRA seta; o resto é a trilha, cada
    // correção anexada com a mesma seta (F-0197). Sem seta alguma, o corpo
    // inteiro é a única resposta — a forma legada.
    const arrow = body.indexOf('→')
    const question = arrow >= 0 ? unescapeResolved(body.slice(0, arrow).trim()) : ''
    const rest = arrow >= 0 ? body.slice(arrow + 1) : body
    const answers = rest.split('→').map((s) => unescapeResolved(s.trim()))
    return {
      question,
      options: [],
      recommended: 0,
      resolved: true,
      answers,
      answer: answers[answers.length - 1],
    }
  }
  // O pipe de [[id|texto]] não separa opções (B-0095).
  const parts = unescapeSeparator(body)
    .replace(new RegExp(WIKI_LINK, 'g'), (l) => l.replaceAll('|', '\0'))
    .split('|')
    .map((p) => p.replaceAll('\0', '|'))
  let recommended = 0
  const options: string[] = []
  for (const p of parts.slice(1)) {
    let opt = p.trim()
    if (opt === '') continue
    // Sufixos repetidos saem todos; um sufixo sozinho segue sendo opção.
    let marked = false
    for (let m = RECOMMENDED_RE.exec(opt); m && m.index > 0; m = RECOMMENDED_RE.exec(opt)) {
      opt = opt.slice(0, m.index).trim()
      marked = true
    }
    if (marked && recommended === 0) recommended = options.length + 1
    options.push(opt)
  }
  return {
    question: parts[0].trim(),
    options,
    recommended,
    resolved: false,
    answers: [],
    answer: '',
  }
}

// citationRanges devolve os intervalos [início, fim) de todos os contextos de
// citação (comentários, fences, código inline).
function citationRanges(content: string): Array<[number, number]> {
  const ranges: Array<[number, number]> = []
  for (const re of [COMMENT_RE, FENCED_RE, INLINE_CODE_RE]) {
    for (const m of content.matchAll(re)) {
      ranges.push([m.index, m.index + m[0].length])
    }
  }
  return ranges
}

// MarkerSpan é uma ocorrência de marcador no conteúdo: o texto cru e o offset
// que o ancora (o que o resolveMarker exige para reescrever só ela).
export type MarkerSpan = { raw: string; offset: number; resolved: boolean }

// markerSpans devolve todos os marcadores fora de contexto de citação, em
// ordem de documento. É a FONTE ÚNICA dos spans no browser: o contador do
// badge e o render do Markdown consomem esta mesma função, para que o que se
// conta e o que se renderiza não possam divergir (F-0181 — antes o render
// casava o regex nó a nó do mdast e perdia marcador que atravessa nós inline).
// Espelha internal/clarify.Parse: cita quem COMEÇA dentro da citação.
export function markerSpans(content: string): MarkerSpan[] {
  const citations = citationRanges(content)
  const out: MarkerSpan[] = []
  for (const m of content.matchAll(CLARIFY_RE)) {
    if (citations.some(([a, b]) => m.index >= a && m.index < b)) continue
    out.push({ raw: m[0], offset: m.index, resolved: RESOLVED_WORDS.has(m[1]) })
  }
  return out
}

// countOpen conta os marcadores abertos fora de contextos de citação —
// alimenta o badge das abas de doc (critério 9 da F-0175).
export function countOpen(content: string): number {
  return markerSpans(content).filter((s) => !s.resolved).length
}

// resolveMarker substitui UMA ocorrência do marcador pela forma resolvida —
// no MESMO vocabulário do marcador aberto ([CLARIFY] vira [CLARIFIED], nunca
// [ESCLARECIDO]; F-0182) — ancorada no offset exato para não tocar
// duplicatas. Devolve null se o offset não bate com raw (conteúdo mudou sob
// os pés — recarregue em vez de salvar errado).
export function resolveMarker(
  content: string,
  raw: string,
  offset: number,
  answer: string,
): string | null {
  if (content.slice(offset, offset + raw.length) !== raw) return null
  const info = parseClarification(raw)
  if (!info || info.resolved) return null
  const word = new RegExp(CLARIFY_RE.source).exec(raw)?.[1]
  const vocab = VOCABS.find((v) => v.open === word)
  if (!vocab) return null
  const resolved = info.question
    ? `[${vocab.resolved}: ${escapePipe(info.question)} → ${escapePipe(answer)}]`
    : `[${vocab.resolved}: ${escapePipe(answer)}]`
  return content.slice(0, offset) + resolved + content.slice(offset + raw.length)
}

// correctMarker substitui UMA ocorrência de marcador RESOLVIDO pela forma com
// a nova resposta anexada à trilha — o espelho de clarify.Correct no Go
// (F-0197). Corrigir não apaga o que foi corrigido: o doc carrega a resposta
// antiga junto da nova, corrente por último. Devolve null quando o offset não
// bate com raw (conteúdo mudou sob os pés) ou quando o marcador ainda está
// aberto — responder é trabalho do resolveMarker.
export function correctMarker(
  content: string,
  raw: string,
  offset: number,
  answer: string,
): string | null {
  if (content.slice(offset, offset + raw.length) !== raw) return null
  const info = parseClarification(raw)
  if (!info || !info.resolved) return null
  const word = new RegExp(CLARIFY_RE.source).exec(raw)?.[1]
  if (!word || !RESOLVED_WORDS.has(word)) return null
  const trail = [...info.answers, answer].map(escapePipe).join(' → ')
  // Sem pergunta, a trilha ainda precisa da seta inicial: sem ela, a primeira
  // resposta seria reparseada como pergunta.
  const corrected = info.question
    ? `[${word}: ${escapePipe(info.question)} → ${trail}]`
    : `[${word}: → ${trail}]`
  return content.slice(0, offset) + corrected + content.slice(offset + raw.length)
}
