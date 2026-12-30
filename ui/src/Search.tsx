import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { search, type IdeaNotice as Notice, type SearchHit, type SearchSwap } from './api'
import { entityHref } from './entityRoute'
import { useT } from './i18n'
import IdeaNotice from './IdeaNotice'
import { IdRef } from './Usage'

// Quantos itens em vigor abrem a resposta, como no resumo do cerne search (F-0756).
const OPENING = 3

// initialQuery chega da rota #/search/<termo> (F-0196): a palette entrega o
// usuário aqui com o termo já aplicado, sem exigir um segundo submit. Sem a
// prop, a página segue inerte até o submit — o comportamento de sempre.
export default function Search({ initialQuery }: { initialQuery?: string }) {
  const [query, setQuery] = useState(initialQuery ?? '')
  const [hits, setHits] = useState<SearchHit[] | null>(null)
  const [opening, setOpening] = useState<SearchHit[]>([])
  const [rest, setRest] = useState<SearchHit[]>([])
  const [swaps, setSwaps] = useState<SearchSwap[]>([])
  const [uncovered, setUncovered] = useState(false)
  const [weak, setWeak] = useState(false)
  const [ideas, setIdeas] = useState<Notice>()
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const { t } = useT()

  const runQuery = useCallback((raw: string) => {
    const q = raw.trim()
    if (q === '') return
    setBusy(true)
    setError(null)
    search(q)
      .then((r) => {
        // Cada item aparece uma vez, na parte que vem primeiro (F-0750).
        const group = r.current ?? []
        const isWeak = r.weak_in_force ?? false
        const without = (hs: SearchHit[], shown: SearchHit[]) =>
          hs.filter((h) => !shown.some((s) => s.entity_id === h.entity_id))
        const first = isWeak ? [] : group.slice(0, OPENING)
        const list = without(r.results, first)
        setOpening(first)
        setHits(list)
        setRest(without(group, [...first, ...list]))
        setWeak(isWeak)
        setSwaps(r.swaps ?? [])
        setUncovered(r.nothing_in_force ?? false)
        setIdeas(r.ideas)
        setBusy(false)
      })
      .catch((err: unknown) => {
        setError(err instanceof Error ? err.message : String(err))
        setBusy(false)
      })
  }, [])

  useEffect(() => {
    if (initialQuery === undefined) return
    setQuery(initialQuery)
    runQuery(initialQuery)
  }, [initialQuery, runQuery])

  const run = (e: FormEvent) => {
    e.preventDefault()
    runQuery(query)
  }

  const inForce = opening.length + rest.length > 0

  return (
    <main className="page">
      <h1>{t.search.title}</h1>
      <p className="muted">
        {t.search.intro}
      </p>
      <form className="search-form" onSubmit={run}>
        <input
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder={t.search.placeholder}
          autoFocus
        />
        <button type="submit" disabled={busy || query.trim() === ''}>
          {t.search.button}
        </button>
      </form>
      {error && <p className="status error">{t.search.error(error)}</p>}
      {hits &&
        swaps.map((s) => (
          <p key={s.note} className="muted">
            {t.search.swap(s.from, s.to)} <IdRef id={s.note} />
          </p>
        ))}
      {hits && !inForce && hits.length === 0 && (
        <p className="muted">{t.search.nothing}</p>
      )}
      {hits && <IdeaNotice notice={ideas} />}
      {hits && uncovered && hits.length > 0 && (
        <p className="muted">{t.search.uncovered}</p>
      )}
      {hits && weak && <p className="muted">{t.search.weak}</p>}
      {hits && opening.length > 0 && (
        <section className="entity-group">
          <h2>{t.search.current}</h2>
          <HitList hits={opening} />
        </section>
      )}
      {hits && hits.length > 0 && (
        <section className="entity-group">
          {(inForce || uncovered || weak) && <h2>{t.search.others}</h2>}
          <HitList hits={hits} />
        </section>
      )}
      {hits && rest.length > 0 && (
        <section className="entity-group">
          <h2>{weak ? t.search.loose : t.search.alsoCurrent}</h2>
          <HitList hits={rest} />
        </section>
      )}
    </main>
  )
}

function HitList({ hits }: { hits: SearchHit[] }) {
  const { t } = useT()
  return (
    <ul className="entity-list">
      {hits.map((h, i) => {
        // An entity kind with no page of its own is a text row, not a link.
        const href = entityHref(h.entity_id)
        const row = (
          <>
            <span className="card-id">{h.entity_id}</span>
            <span className="badge">
              {t.search.docLabels[h.doc] ??
                `${(t.search.kindLabels as Record<string, string>)[h.kind] ?? h.kind}${h.doc && h.doc !== 'doc' ? `/${h.doc}` : ''}`}
            </span>
            <span className="entity-title">{h.title}</span>
            {h.superseded_by && (
              <span className="card-superseded-by">→ {h.superseded_by}</span>
            )}
          </>
        )
        return (
          <li key={`${h.entity_id}-${h.doc}-${i}`}>
            {href ? (
              <a className="entity-row" href={href}>
                {row}
              </a>
            ) : (
              <div className="entity-row">{row}</div>
            )}
            {h.snippet && <p className="search-snippet">{h.snippet}</p>}
          </li>
        )
      })}
    </ul>
  )
}
