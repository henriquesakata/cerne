import { useState, type FormEvent } from 'react'
import { fetchExperience, fetchExperiences, type ExperienceItem } from './api'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import Tag from './Tag'
import { useT } from './i18n'

// Experiências (F-0697): o que aconteceu em cada card entregue, do mais recente
// ao mais antigo. A lista mostra os números e a frase do juiz da última
// derrota; a experiência inteira abre sob demanda. O texto do filtro busca só
// nas experiências (o índice derivado), nunca nas specs.
export default function Experiences() {
  const [draft, setDraft] = useState('')
  const [q, setQ] = useState('')
  const [component, setComponent] = useState('')
  // Os componentes já vistos: filtrar por um não faz os outros sumirem.
  const [known, setKnown] = useState<Set<string>>(() => new Set())
  const { t } = useT()
  const load = useLiveLoad(async () => {
    const rep = await fetchExperiences(q, component)
    setKnown((prev) => new Set([...prev, ...rep.items.flatMap((i) => i.components)]))
    return rep
  }, [q, component])

  if (!load.data) return <LoadPending load={load} message={t.experiences.loadError} />
  const { items, total } = load.data
  const hasFilter = q !== '' || component !== ''
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setQ(draft.trim())
  }

  return (
    <main className="page">
      <LoadNotice load={load} />
      <h1>{t.experiences.title}</h1>
      <p className="counts">{t.experiences.counts(items.length, total)}</p>
      <p className="muted">{t.experiences.intro}</p>
      <form className="search-form" onSubmit={submit}>
        <input
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder={t.experiences.queryPlaceholder}
          aria-label={t.experiences.queryLabel}
        />
        <button type="submit">{t.experiences.searchButton}</button>
      </form>
      {known.size > 0 && (
        <div className="note-filter">
          <div className="note-filter-group">
            <span className="note-filter-label">{t.experiences.componentLabel}</span>
            {[...known].sort().map((c) => (
              <Tag key={c} axis="component" value={c} active={component === c} onToggle={(v) => setComponent(component === v ? '' : v)} />
            ))}
          </div>
          {hasFilter && (
            <button
              type="button"
              className="note-filter-clear"
              onClick={() => {
                setDraft('')
                setQ('')
                setComponent('')
              }}
            >
              {t.experiences.clear}
            </button>
          )}
        </div>
      )}
      {items.length === 0 && <p className="muted">{hasFilter ? t.experiences.noneMatch : t.experiences.none}</p>}
      <ul className="entity-list">
        {items.map((it) => (
          <ExperienceRow key={it.id} item={it} />
        ))}
      </ul>
    </main>
  )
}

function ExperienceRow({ item }: { item: ExperienceItem }) {
  const { t } = useT()
  const [text, setText] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [open, setOpen] = useState(false)
  const n = (v: number | null) => (v === null ? t.experiences.notMeasured : String(v))
  const toggle = () => {
    setOpen(!open)
    if (open || text !== null) return
    setError(null)
    fetchExperience(item.id)
      .then((d) => setText(d.text))
      .catch((e: unknown) => setError(e instanceof Error ? e.message : String(e)))
  }
  return (
    <li>
      <div className="entity-row">
        <span className="card-id">{item.id}</span>
        <span className="entity-title">{item.title}</span>
        {item.level && <span className="badge">{item.level}</span>}
      </div>
      <p className="muted">
        {t.experiences.rework}: {n(item.rework)} · {t.experiences.majors}: {n(item.critic_majors)} ·{' '}
        {t.experiences.roundsLost}: {n(item.rounds_lost)}
      </p>
      {item.last_loss && (
        <p className="search-snippet">
          {t.experiences.lastLoss}: “{item.last_loss}”
        </p>
      )}
      <button type="button" aria-expanded={open} onClick={toggle}>
        {open ? t.experiences.close : t.experiences.open}
      </button>{' '}
      <a href={`#/costs/${item.id}`}>{t.experiences.cost}</a>
      {open && error && <p className="status error">{t.experiences.textError(error)}</p>}
      {open && text !== null && <pre className="search-snippet">{text}</pre>}
    </li>
  )
}
