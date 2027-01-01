import { createContext, isValidElement, useContext, useId, useRef, useState, type ComponentProps, type KeyboardEvent } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import CopyButton from './CopyButton'
import { markerSpans, parseClarification, type ClarifyInfo, type MarkerSpan } from './clarify'
import { useT } from './i18n'
import { assetUrl } from './api'
import MermaidBlock from './MermaidBlock'
import { entityHref } from './entityRoute'
import { remarkWikiLink } from './remarkWikiLink'
import type { BaseRefs } from './api'

// stripFrontmatter remove um bloco "---\n…\n---" no início do doc (o cerne
// carimba cerne_id/imported_from ali) para que não seja renderizado como
// conteúdo. No-op quando não há frontmatter (ask/wiki já vêm sem).
export function stripFrontmatter(md: string): string {
  const m = /^---\n[\s\S]*?\n---\n?/.exec(md)
  return m ? md.slice(m[0].length).replace(/^\n+/, '') : md
}

// onAnswer recebe o marcador cru, seu offset no conteúdo ORIGINAL (com
// frontmatter — pronto para resolveMarker) e a resposta do humano.
export type AnswerHandler = (raw: string, offset: number, answer: string) => void

type MdNode = {
  type: string
  value?: string
  children?: MdNode[]
  position?: { start: { offset?: number }; end?: { offset?: number } }
  url?: string
}

// Seg é um filho do container com o intervalo que ele ocupa na FONTE. Fatiar um
// span exige esses offsets: é por eles que se descobre qual pedaço de texto
// sobra fora do marcador.
type Seg = { node: MdNode; start?: number; end?: number }

const startOf = (n: MdNode) => n.position?.start.offset
const endOf = (n: MdNode) => n.position?.end?.offset

// ownedBy decide se ESTE container é quem transforma o span: ele o contém e
// nenhum filho container o contém inteiro (esse filho, mais fundo, seria o
// dono). Garante que cada marcador vire exatamente UM chip, no nível mais
// profundo que ainda o enxerga completo.
function ownedBy(node: MdNode, span: MarkerSpan): boolean {
  const ns = startOf(node)
  const ne = endOf(node)
  if (ns === undefined || ne === undefined) return false
  const end = span.offset + span.raw.length
  if (span.offset < ns || end > ne) return false
  for (const c of node.children ?? []) {
    if (!c.children || c.children.length === 0) continue
    const cs = startOf(c)
    const ce = endOf(c)
    if (cs === undefined || ce === undefined) continue
    if (span.offset >= cs && end <= ce) return false
  }
  return true
}

// spliceSpans troca, na lista de filhos do container, o trecho coberto por cada
// span pelo nó de link do chip. Um filho de texto na borda é FATIADO (o pedaço
// fora do marcador sobrevive); um filho não-texto na borda é absorvido pelo
// chip — caso patológico (o "]" que fecha o marcador caindo dentro de código
// inline ou de um link), decidido na spec da F-0181 em favor de manter chip e
// contador sempre de acordo.
// mdUnescape desfaz os escapes de barra invertida do markdown (barra seguida de
// pontuação ASCII vira a pontuação). Sobra de texto recortada da FONTE precisa
// dele: o valor do nó já vem desescapado pelo parser, e é justamente essa
// diferença de comprimento que desalinhava o recorte antes (F-0282).
const mdUnescape = (s: string) => s.replace(/\\([!-/:-@[-`{-~])/g, '$1')

function spliceSpans(
  children: MdNode[],
  spans: MarkerSpan[],
  base: number,
  source: string,
): MdNode[] {
  const segs: Seg[] = children.map((c) => ({ node: c, start: startOf(c), end: endOf(c) }))
  const out: MdNode[] = []
  let i = 0
  for (const span of spans) {
    const end = span.offset + span.raw.length
    // Filhos que terminam antes do marcador saem intactos.
    while (i < segs.length) {
      const s = segs[i]
      if (s.end !== undefined && s.end > span.offset) break
      out.push(s.node)
      i++
    }
    if (i >= segs.length) break
    // Pedaço de texto ANTES do marcador, dentro do filho onde ele começa.
    const first = segs[i]
    if (
      first.node.type === 'text' &&
      first.node.value !== undefined &&
      first.start !== undefined &&
      span.offset > first.start
    ) {
      out.push({ type: 'text', value: mdUnescape(source.slice(first.start, span.offset)) })
    }
    out.push({
      type: 'link',
      url: `#clarify:${base + span.offset}`,
      children: [{ type: 'text', value: span.raw }],
    })
    // Consome o que o marcador cobre e trata o filho da borda final.
    while (i < segs.length) {
      const s = segs[i]
      if (s.end === undefined || s.start === undefined) {
        i++
        continue
      }
      if (s.end <= end) {
        i++
        continue
      }
      if (s.start >= end) break
      if (s.node.type === 'text' && s.node.value !== undefined) {
        // Sobra do texto: vira o novo segmento corrente, para que um segundo
        // marcador no MESMO nó de texto ainda seja encontrado.
        segs[i] = {
          node: { type: 'text', value: mdUnescape(source.slice(end, s.end)) },
          start: end,
          end: s.end,
        }
      } else {
        i++
      }
      break
    }
  }
  while (i < segs.length) {
    out.push(segs[i].node)
    i++
  }
  return out
}

// remarkClarify transforma cada marcador [ESCLARECER]/[ESCLARECIDO] em um nó de
// link `#clarify:<offset>` cujo rótulo é o marcador cru — o override de `a`
// abaixo o renderiza como chip. Os spans vêm de markerSpans, que lê a FONTE: é
// a mesma função que alimenta o contador do badge, então o que se conta e o que
// se renderiza não podem divergir (F-0181). Casar na fonte é o que faz funcionar
// o marcador cujo corpo tem markdown inline — ele atravessa vários nós do mdast
// e nenhum nó de texto o contém inteiro. `base` recoloca o offset no conteúdo
// original (frontmatter removido antes do parse).
function remarkClarify(options: { base: number; source: string }) {
  const spans = markerSpans(options.source)
  const walk = (node: MdNode) => {
    if (!node.children || node.children.length === 0) return
    for (const child of node.children) walk(child)
    const mine = spans.filter((s) => ownedBy(node, s))
    if (mine.length === 0) return
    node.children = spliceSpans(node.children, mine, options.base, options.source)
    // Numa tabela GFM o pipe cru é separador de CÉLULA: um marcador com opções
    // é fatiado em várias `tableCell` antes de qualquer lógica de chip, então
    // nenhuma célula o contém inteiro e o dono do span vira a `tableRow` — o nó
    // de link sairia como filho direto dela, estrutura que não é tabela, e o
    // chip não renderizava (F-0282). Reembrulhar o que não é célula devolve a
    // linha à forma válida: o chip renderiza dentro de um <td>, e responder
    // reescreve a fonte para a forma resolvida, que ocupa uma célula só. O
    // texto das células que o marcador cobre vive no rótulo do chip — é a mesma
    // regra de borda da F-0181 (nó não-texto na borda é absorvido pelo chip).
    if (node.type === 'tableRow') {
      node.children = node.children.map((c) =>
        c.type === 'tableCell' ? c : { type: 'tableCell', children: [c] },
      )
    }
  }
  return (tree: MdNode) => {
    if (spans.length > 0) walk(tree)
  }
}

// ClarifyChip renderiza um marcador: aberto vira chip âmbar (clicável quando
// há onAnswer — o popover oferece as opções propostas pelo agente e um campo
// livre, no modelo AskUserQuestion); resolvido vira chip verde estático com o
// rastro pergunta → resposta.
function ClarifyChip({
  raw,
  offset,
  onAnswer,
  onCorrect,
}: {
  raw: string
  offset: number
  onAnswer?: AnswerHandler
  onCorrect?: AnswerHandler
}) {
  const { t } = useT()
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const titleId = useId()
  const chipRef = useRef<HTMLButtonElement>(null)
  const info = parseClarification(raw)
  if (!info) return <>{raw}</>
  // B-0088: one close path for Cancelar and Esc; focus returns to the chip.
  const cancel = () => {
    setOpen(false)
    setText('')
    chipRef.current?.focus()
  }
  const onEsc = (e: KeyboardEvent<HTMLElement>) => {
    if (open && e.key === 'Escape' && !e.nativeEvent.isComposing) cancel()
  }
  const submit = (answer: string) => {
    // Aberto vai pelo onAnswer; resolvido, pelo onCorrect — dois caminhos
    // distintos de propósito (responder resolve, corrigir anexa à trilha).
    const handler = info.resolved ? onCorrect : onAnswer
    handler?.(raw, offset, answer)
    setOpen(false)
    setText('')
  }
  if (info.resolved) {
    const trail = info.question ? `${info.question} → ${info.answers.join(' → ')}` : info.answers.join(' → ')
    // Sem onCorrect (páginas somente-leitura) o chip segue estático.
    if (!onCorrect) {
      return (
        <span className="clarify-chip clarify-resolved" title={raw}>
          ✓ {trail}
        </span>
      )
    }
    return (
      <span className="clarify-anchor" onKeyDown={onEsc}>
        <button
          type="button"
          ref={chipRef}
          className="clarify-chip clarify-resolved"
          title={t.clarify.correctTitle}
          onClick={() => {
            setText(info.answer)
            setOpen(!open)
          }}
        >
          ✓ {trail}
        </button>
        {open && (
          <span className="clarify-pop" role="dialog" aria-labelledby={titleId}>
            <span id={titleId} className="clarify-pop-question">{info.question || t.clarify.noQuestion}</span>
            <span className="clarify-pop-current">{t.clarify.currentAnswer(info.answer)}</span>
            <textarea
              className="clarify-free"
              rows={3}
              placeholder={t.clarify.correctPlaceholder}
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
            <span className="clarify-pop-actions">
              <button
                className="queue-btn"
                type="button"
                disabled={text.trim() === '' || text.trim() === info.answer}
                onClick={() => submit(text.trim())}
              >
                {t.clarify.confirm}
              </button>
            </span>
          </span>
        )}
      </span>
    )
  }
  const label = info.question || t.clarify.noQuestion
  if (!onAnswer) {
    return <span className="clarify-chip clarify-open">? {label}</span>
  }
  return (
    <span className="clarify-anchor" onKeyDown={onEsc}>
      <button
        type="button"
        ref={chipRef}
        className="clarify-chip clarify-open"
        title={t.clarify.chipTitle}
        onClick={() => setOpen(!open)}
      >
        ? {label}
      </button>
      {open && (
        <span className="clarify-pop" role="dialog" aria-labelledby={titleId}>
          <span id={titleId} className="clarify-pop-question">{label}</span>
          <ClarifyAnswers info={info} onSubmit={submit} onCancel={cancel} />
        </span>
      )}
    </span>
  )
}

// ClarifyAnswers is how an open marker is answered: its options as buttons, the
// recommended one first (F-0517), and a free answer. The chip's popover and
// the Lint screen (F-0726) share it.
export function ClarifyAnswers({
  info,
  onSubmit,
  onCancel,
}: {
  info: ClarifyInfo
  onSubmit: (answer: string) => void
  onCancel?: () => void
}) {
  const { t } = useT()
  const [text, setText] = useState('')
  const [other, setOther] = useState(false)
  const hasOptions = info.options.length > 0
  const optionOrder = info.options.map((_, i) => i)
  if (info.recommended > 0) optionOrder.unshift(...optionOrder.splice(info.recommended - 1, 1))
  return (
    <>
      {optionOrder.map((i) => (
        <button
          type="button"
          key={i}
          className="clarify-option"
          aria-label={i === info.recommended - 1 ? `${info.options[i]}, ${t.clarify.recommended}` : undefined}
          onClick={() => onSubmit(info.options[i])}
        >
          {info.options[i]}
          {i === info.recommended - 1 && <span className="clarify-badge">{t.clarify.recommended}</span>}
        </button>
      ))}
      {hasOptions && !other && (
        <button type="button" className="clarify-option" onClick={() => setOther(true)}>
          {t.clarify.otherEntry}
        </button>
      )}
      {(!hasOptions || other) && (
        <textarea
          className="clarify-free"
          rows={3}
          autoFocus={hasOptions}
          aria-label={hasOptions ? t.clarify.otherAnswer : t.clarify.answerPlaceholder}
          placeholder={hasOptions ? t.clarify.otherAnswer : t.clarify.answerPlaceholder}
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
      )}
      <span className="clarify-pop-actions">
        {(!hasOptions || other) && (
          <button
            type="button"
            className="queue-btn"
            disabled={text.trim() === ''}
            onClick={() => onSubmit(text.trim())}
          >
            {t.clarify.confirm}
          </button>
        )}
        {onCancel && (
          <button type="button" className="queue-btn" onClick={onCancel}>
            {t.common.cancel}
          </button>
        )}
      </span>
    </>
  )
}

// CodeBlock (F-0247) envolve todo bloco cercado com um botão de copiar. O
// texto sai do textContent do <pre> renderizado — é o conteúdo do <code>, já
// sem a cerca e sem o rótulo de linguagem (critério 2), sem precisar recuperar
// offsets da fonte. Botão sempre visível: afordância só no hover não existe
// para teclado nem toque, e este bloco existe para ser copiado.
export function CodeBlock({ children, ...rest }: ComponentProps<'pre'>) {
  const ref = useRef<HTMLPreElement>(null)
  return (
    <div className="code-block">
      <pre ref={ref} {...rest}>
        {children}
      </pre>
      <CopyButton text={() => ref.current?.textContent ?? ''} />
    </div>
  )
}

// ChipHandlers reach the link renderer through context, so that renderer can
// be one stable component: an inline function there is a new component type
// on every render, and React remounted each chip, closing an open answer
// whenever the page re-rendered (a live reload, a load landing — F-0613).
type ChipHandlers = {
  onAnswer?: AnswerHandler
  onCorrect?: AnswerHandler
  chipNote?: { offset: number; text: string }
}
const ChipContext = createContext<ChipHandlers>({})

function MarkdownLink({ href, children: label, ...rest }: ComponentProps<'a'>) {
  const { onAnswer, onCorrect, chipNote } = useContext(ChipContext)
  if (href?.startsWith('#clarify:')) {
    const raw = Array.isArray(label) ? label.join('') : String(label ?? '')
    const offset = Number(href.slice('#clarify:'.length))
    return (
      <>
        <ClarifyChip raw={raw} offset={offset} onAnswer={onAnswer} onCorrect={onCorrect} />
        {chipNote?.offset === offset && (
          <span className="clarify-note" role="status">
            {chipNote.text}
          </span>
        )}
      </>
    )
  }
  return (
    <a href={href} {...rest}>
      <InLink.Provider value={true}>{label}</InLink.Provider>
    </a>
  )
}

// InLink marks what a link of the document wraps: its images add no link.
const InLink = createContext(false)

// An image of the project's content/assets (F-0760), as a document reaches it.
const ASSET_SRC = /^(?:\.\.\/){1,2}assets\/([^/]+)$/

function ProjectImage({ file, alt, title }: { file: string; alt: string; title?: string }) {
  const { t } = useT()
  const inLink = useContext(InLink)
  const [missing, setMissing] = useState(false)
  if (missing) {
    return (
      <span className="md-img-missing">
        {alt && <span>{alt}</span>} {t.vault.missingImage(file)}
      </span>
    )
  }
  const url = assetUrl(file)
  const image = <img className="md-img" src={url} alt={alt || file} title={title} onError={() => setMissing(true)} />
  if (inLink) return image
  return (
    <a href={url} target="_blank" rel="noreferrer">
      {image}
    </a>
  )
}

// MarkdownImage is stable, like MarkdownLink: a new type per render would load
// every image again (F-0613). Any other src renders as written.
function MarkdownImage({ node: _node, src, alt, title, ...rest }: ComponentProps<'img'> & { node?: unknown }) {
  const name = typeof src === 'string' ? ASSET_SRC.exec(src)?.[1] : undefined
  if (!name) return <img src={src} alt={alt} title={title} {...rest} />
  // the parser percent-encodes what a name may hold
  let file = name
  try {
    file = decodeURIComponent(name)
  } catch {
    // a lone % is the name itself
  }
  return <ProjectImage key={file} file={file} alt={alt ?? ''} title={title} />
}

// remarkUnder moves the doc's own headings so that its highest one is an h<under>,
// below the heading of the screen that holds it (F-0739).
function remarkUnder(under?: number) {
  return (tree: { children: { type: string; depth?: number }[] }) => {
    const heads = tree.children.filter((n) => n.type === 'heading')
    if (!under || !heads.length) return
    const by = under - Math.min(...heads.map((h) => h.depth!))
    for (const h of heads) h.depth = Math.min(6, h.depth! + by)
  }
}

// remarkComments drops the HTML comments, which react-markdown would write as
// text (B-0203): a template's guide lines are for who writes the document. A
// comment that never closes stays in sight, as it would hide all that follows.
// It works on the tree, not on the source, so a comment quoted in code stays and
// the offsets remarkClarify reads do not move.
function remarkComments() {
  const walk = (node: MdNode) => {
    node.children = node.children?.filter((child) => {
      walk(child)
      if (child.type !== 'html') return true
      child.value = child.value?.replace(/<!--[\s\S]*?-->/g, '')
      return child.value?.trim()
    })
  }
  return walk
}

// A fenced mermaid block becomes a diagram (F-0761); every other one stays a CodeBlock.
function MarkdownPre(props: ComponentProps<'pre'>) {
  const code = <CodeBlock {...props} />
  const child = props.children
  if (isValidElement<ComponentProps<'code'>>(child) && /(^| )language-mermaid( |$)/.test(child.props.className ?? '')) {
    return <MermaidBlock source={String(child.props.children ?? '')} code={code} />
  }
  return code
}

const components = { pre: MarkdownPre, a: MarkdownLink, img: MarkdownImage }

// BaseRefsContext is what the server said of the linked-base ids the shown
// documents cite (F-0766); a page with a document provides it.
export const BaseRefsContext = createContext<BaseRefs | undefined>(undefined)

// Markdown renderiza o conteúdo dos docs (spec/plan/result, decisões e
// referências). O plugin remark-gfm habilita o GitHub Flavored Markdown —
// tabelas, listas de tarefas, ~~tachado~~ e autolinks — que os docs do cerne
// usam bastante; sem ele, tabelas apareceriam como texto cru com pipes.
// Marcadores [ESCLARECER] viram chips (F-0175); onAnswer, quando fornecido
// (página da feature), torna o chip respondível inline.
export default function Markdown({
  children,
  onAnswer,
  onCorrect,
  wikiHref = entityHref,
  knownIds,
  chipNote,
  under,
}: {
  children: string
  under?: number
  onAnswer?: AnswerHandler
  onCorrect?: AnswerHandler
  // F-0556: a line shown right after the chip at offset — what an answer did
  // to the approval, next to the question it answered.
  chipNote?: { offset: number; text: string }
  // [[ID]] target (F-0463); the vault points it at its own route. Without
  // knownIds no link is marked broken.
  wikiHref?: (id: string) => string | null
  knownIds?: ReadonlySet<string>
}) {
  const { t } = useT()
  const refs = useContext(BaseRefsContext)
  const stripped = stripFrontmatter(children)
  const base = children.length - stripped.length
  const citedBase = (cited: string, name: string, alias?: string) => {
    const ref = refs?.[cited]
    // The full id stays in sight: it is what the reader hands to cerne show.
    if (!ref) return { text: alias, title: t.vault.baseUnknown(name) }
    return { text: alias || ref.title, gone: ref.in_force ? undefined : t.vault.baseGone, title: t.vault.baseRef(cited) }
  }
  return (
    <ChipContext.Provider value={{ onAnswer, onCorrect, chipNote }}>
      <ReactMarkdown
        // remarkWikiLink runs after remarkClarify: the chip reads source offsets
        // off the text nodes, which the wiki-link split would drop.
        remarkPlugins={[
          remarkGfm,
          [remarkUnder, under],
          [remarkClarify, { base, source: stripped }],
          remarkComments,
          [remarkWikiLink, { resolve: wikiHref, known: knownIds, brokenTitle: t.vault.brokenLink, base: citedBase, originTitle: t.vault.originId }],
        ]}
        components={components}
      >
        {stripped}
      </ReactMarkdown>
    </ChipContext.Provider>
  )
}
