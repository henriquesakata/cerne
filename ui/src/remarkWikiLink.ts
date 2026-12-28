import { RESERVED } from './baseIds'
type MdNode = {
  type: string
  value?: string
  url?: string
  children?: MdNode[]
  data?: Record<string, unknown>
}

// BaseLink is how a cited rule of a linked base reads: text absent, nothing is
// known of it but the id; gone says that it is no longer in force.
export type BaseLink = { text?: string; gone?: string; title: string }

export type WikiLinkOptions = {
  // resolve gives the href of an id; null = the kind has no page, left as text.
  resolve: (id: string) => string | null
  // known: when given, an id outside it renders as a broken link.
  known?: ReadonlySet<string>
  // tooltip of the broken-link span
  brokenTitle?: string
  // base renders [[name:ID]], a rule of a linked base (F-0766): never a link,
  // as no page of the ui opens a document of a base.
  base?: (cited: string, name: string, alias?: string) => BaseLink
}

// Same pattern as internal/mdlink/mdlink.go (N-0076): id-form only, optional
// alias, no alternation. [[some title]] is not a wiki-link by design (F-0167).
// The optional name of a linked base is what mdlink leaves out (F-0766).
const WIKI_RX = /\[\[(?:([a-z][a-z0-9-]*):)?([A-Za-z]+-\d+)(?:\|([^\]\n]*))?\]\]/g

// baseLabel is what is cited, marked, then its full id; the id alone when the
// base says nothing of it.
function baseLabel(cited: string, { text, gone }: BaseLink): MdNode[] {
  const span = (className: string, children: MdNode[]): MdNode => ({ type: 'wikiBasePart', children, data: { hName: 'span', hProperties: { className } } })
  const plain = (value: string): MdNode => ({ type: 'text', value })
  const id = span('wikilink-base-id', [plain(cited)])
  if (!text) return [span('wikilink-base-title', [id])]
  return [span('wikilink-base-title', [plain(text)]), plain(' '), span('wikilink-base-note', [plain('('), id, plain(gone ? `, ${gone})` : ')')])]
}

function split(value: string, opts: WikiLinkOptions): MdNode[] | null {
  const out: MdNode[] = []
  let last = 0
  let hit = false
  for (const m of value.matchAll(WIKI_RX)) {
    const name = m[1]
    const id = m[2].toUpperCase()
    // wiki: and cerne: are no base names (domain.ReservedBaseName).
    const base = name && !RESERVED.includes(name) ? opts.base?.(`${name}:${id}`, name, m[3]?.trim()) : undefined
    const href = name ? null : opts.resolve(id)
    if (href === null && !base) continue
    hit = true
    if (m.index > last) out.push({ type: 'text', value: value.slice(last, m.index) })
    const label: MdNode[] = [{ type: 'text', value: m[3]?.trim() || id }]
    out.push(
      base
        ? { type: 'wikiBase', children: baseLabel(`${name}:${id}`, base), data: { hName: 'span', hProperties: { className: 'wikilink-base', title: base.title } } }
        : opts.known && !opts.known.has(id)
        ? { type: 'wikiBroken', children: label, data: { hName: 'span', hProperties: { className: 'wikilink-broken', title: opts.brokenTitle } } }
        : { type: 'link', url: href!, children: label, data: { hProperties: { className: 'wikilink' } } },
    )
    last = m.index + m[0].length
  }
  if (!hit) return null
  if (last < value.length) out.push({ type: 'text', value: value.slice(last) })
  return out
}

// remarkWikiLink swaps [[ID]] / [[ID|text]] in text nodes for links. Code
// blocks and inline code are other node types, so they are never touched.
export function remarkWikiLink(opts: WikiLinkOptions) {
  const walk = (node: MdNode) => {
    if (!node.children || node.type === 'link') return
    const next: MdNode[] = []
    for (const c of node.children) {
      const parts = c.type === 'text' && c.value?.includes('[[') ? split(c.value, opts) : null
      if (parts) next.push(...parts)
      else {
        walk(c)
        next.push(c)
      }
    }
    node.children = next
  }
  return (tree: MdNode) => walk(tree)
}
