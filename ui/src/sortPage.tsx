import { useRef, type RefObject } from 'react'
import { useT } from './i18n'

// Ordenação estável e paginação das tabelas da tela de Custos (F-0616). As duas
// abas usam o mesmo gancho, o mesmo corte e os mesmos controles; ordem e página
// vivem na hash (`sort`, `dir`, `page`), ao lado do período.

export const PAGE_SIZE = 100

// instantMs: an ISO instant as epoch ms, so offsets and fractions compare right;
// empty or invalid is missing (null).
export function instantMs(iso: string | undefined): number | null {
  const ms = iso ? Date.parse(iso) : NaN
  return Number.isNaN(ms) ? null : ms
}
export type Dir = 'asc' | 'desc'
export type SortState<K extends string> = { key: K; dir: Dir }

// Ausente (null, undefined ou '') fica no fim nas duas direções; o empate se desfaz pelo id.
export function sortRows<T>(rows: T[], value: (r: T) => string | number | null, dir: Dir, id: (r: T) => string): T[] {
  const sign = dir === 'desc' ? -1 : 1
  return [...rows].sort((a, b) => {
    const va = value(a)
    const vb = value(b)
    const ma = va == null || va === ''
    const mb = vb == null || vb === ''
    if (ma || mb) return ma && mb ? id(a).localeCompare(id(b)) : ma ? 1 : -1
    const c = typeof va === 'number' && typeof vb === 'number' ? va - vb : String(va).localeCompare(String(vb))
    return c * sign || id(a).localeCompare(id(b))
  })
}

// pageRows clamps an out-of-range page to the last one.
export function pageRows<T>(rows: T[], page: number, size = PAGE_SIZE): { rows: T[]; page: number; pages: number } {
  const pages = Math.max(1, Math.ceil(rows.length / size))
  const p = Math.min(Math.max(1, page), pages)
  return { rows: rows.slice((p - 1) * size, p * size), page: p, pages }
}

// ponytail: every page number is listed, no elision. One row holds ~15 pages at
// 1024 px (1500 rows); past that the numbers wrap. Add a window (1 … 4 5 6 … N)
// when a period gets there, next to the server paging the spec already defers.
export function Pager({ page, pages, total, onPage, size = PAGE_SIZE }: { page: number; pages: number; total: number; onPage: (p: number) => void; size?: number }) {
  const { t } = useT()
  if (total <= size) return null
  const k = t.costs.pager
  return (
    <nav className="costs-pager" aria-label={k.label}>
      <button type="button" disabled={page <= 1} onClick={() => onPage(page - 1)}>
        {k.prev}
      </button>
      <ol>
        {Array.from({ length: pages }, (_, i) => i + 1).map((n) => (
          <li key={n}>
            <button type="button" aria-current={n === page ? 'page' : undefined} aria-label={k.page(n)} onClick={() => onPage(n)}>
              {n}
            </button>
          </li>
        ))}
      </ol>
      <button type="button" disabled={page >= pages} onClick={() => onPage(page + 1)}>
        {k.next}
      </button>
      <span className="costs-pager-range">{k.rows((page - 1) * size + 1, Math.min(page * size, total), total)}</span>
    </nav>
  )
}

// useSortPage reads sort/dir/page from the params and writes through `update`
// (a patch; '' deletes a key). A new sort drops the page; the caller's `update`
// also drops it on any other change (period, filters).
export function useSortPage<K extends string>(
  params: URLSearchParams,
  update: (patch: Record<string, string>) => void,
  def: SortState<K>,
  keys: readonly K[],
): { sort: SortState<K>; page: number; onSort: (k: K) => void; onPage: (p: number) => void; topRef: RefObject<HTMLDivElement | null> } {
  const topRef = useRef<HTMLDivElement | null>(null)
  const k = params.get('sort') as K | null
  const sort: SortState<K> = k && keys.includes(k) ? { key: k, dir: params.get('dir') === 'desc' ? 'desc' : 'asc' } : def
  return {
    sort,
    page: Number(params.get('page')) || 1,
    onSort: (key) => update({ sort: key, dir: sort.key === key && sort.dir === 'asc' ? 'desc' : 'asc', page: '' }),
    onPage: (p) => {
      update({ page: p > 1 ? String(p) : '' })
      const el = topRef.current
      // the pressed button may become disabled (last page): keep the focus on the table's top
      el?.focus({ preventScroll: true })
      if (!el?.scrollIntoView) return
      el.scrollIntoView({ block: 'start' })
      // The sticky nav, while stuck, covers the header row just scrolled to: stop below it.
      const nav = document.querySelector('.nav')?.getBoundingClientRect().bottom ?? 0
      window.scrollBy(0, el.getBoundingClientRect().top - Math.max(nav, 0) - 12)
    },
    topRef,
  }
}
