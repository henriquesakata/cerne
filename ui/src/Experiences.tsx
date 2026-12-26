import { useId, useState, type FormEvent } from 'react'
import { fetchExperience, fetchExperiences, type ExperienceItem } from './api'
import { Chevron } from './Expand'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import Tag from './Tag'
import Lessons from './Lessons'
import { useInstant, useT } from './i18n'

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
  const instant = useInstant()
  const load = useLiveLoad(async () => {
    const rep = await fetchExperiences(q, component)
    setKnown((prev) => new Set([...prev, ...rep.items.flatMap((i) => i.components)]))
    return rep
  }, [q, component])

  if (!load.data) return <LoadPending load={load} message={t.experiences.loadError} />
  const { items, total, lessons } = load.data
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
      {component && (lessons?.component === component ? (
        <section className="lessons" aria-label={t.experiences.lessonsTitle(component)}>
          <details open>
            <summary>
              <h2>{t.experiences.lessonsTitle(component)}</h2>
              <span className="muted">{t.experiences.lessonsMeta(instant(lessons.written_at, 'date'), lessons.cards)}</span>
            </summary>
            <div className="doc"><Lessons under={3}>{lessons.text.replace(/^# .*\n+/, '')}</Lessons></div>
          </details>
        </section>
      ) : (
        <p className="muted">{t.experiences.lessonsNone(component)} <code>cerne dream --lessons {component}</code></p>
      ))}
      {items.length === 0 && <p className="muted">{hasFilter ? t.experiences.noneMatch : t.experiences.none}</p>}
      <ul className="queue-list">
        {items.map((it) => (
          <ExperienceRow key={it.id} item={it} />
        ))}
      </ul>
    </main>
  )
}

function ExperienceRow({ item }: { item: ExperienceItem }) {
  const { t } = useT()
  const detailId = useId()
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
  // The queue row (F-0416): closed, one line of the ledger with the numbers on
  // the right; open, the whole experience under a soft rule. The judge's
  // sentence of the last loss stays in the closed row: it is the line to read.
  return (
    <li className="queue-item">
      <div className="queue-row">
        <button type="button" className="queue-toggle" aria-expanded={open} aria-controls={detailId} onClick={toggle}>
          <Chevron />
          <span className="card-id">{item.id}</span>
          <span className="queue-title">{item.title}</span>
        </button>
        <span className="queue-meta">
          {item.level && <span className="badge">{item.level}</span>}
          <span>
            {t.experiences.rework} {n(item.rework)} · {t.experiences.majors} {n(item.critic_majors)} · {t.experiences.roundsLost}{' '}
            {n(item.rounds_lost)}
          </span>
        </span>
        {item.last_loss && (
          <p className="experience-loss">
            <span className="muted">{t.experiences.lastLoss}:</span> “{item.last_loss}”
          </p>
        )}
      </div>
      {open && (
        <div className="queue-detail" id={detailId}>
          {error && <p className="status error">{t.experiences.textError(error)}</p>}
          {text === null && !error && <p className="muted">{t.experiences.loading}</p>}
          {text !== null && <pre className="experience-text">{body(text, item.id)}</pre>}
          <p className="experience-cost">
            <a href={`#/costs/${item.id}`}>{t.experiences.cost}</a>
          </p>
        </div>
      )}
    </li>
  )
}

// body drops the text's first line when it is the card's own heading (id,
// state, title, level): the row above already says it.
function body(text: string, id: string): string {
  const nl = text.indexOf('\n')
  return nl > 0 && text.startsWith(id) ? text.slice(nl + 1) : text
}
