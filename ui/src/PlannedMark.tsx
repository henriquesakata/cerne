import type { ActiveWorkItem } from './api'
import { useT } from './i18n'

// PlannedMark (F-0674) says an approved card already has an agent that planned
// it and will implement it, readable without hover. On the kanban the whole
// card is a link, so the mark is not focusable (no interactive content inside
// an <a>): its work, actor, session and last signal ride in the hover title and
// in a line of the card that is part of the link's accessible name and shows
// when the card has keyboard focus (crit. 12). On the feature page (detailed)
// the same data are written out, machine ids in <code> like the Agents panel.
export default function PlannedMark({
  works,
  detailed = false,
}: {
  works: ActiveWorkItem[]
  detailed?: boolean
}) {
  const { t } = useT()
  if (!detailed) {
    return (
      <>
        <span className="badge badge-planned" title={works.map(t.kanban.plannedDetail).join('\n')}>
          {t.kanban.plannedMark}
        </span>
        <span className="sr-only planned-tip">{works.map(t.kanban.plannedDetail).join('; ')}</span>
      </>
    )
  }
  return (
    <>
      <span className="badge badge-planned">{t.kanban.plannedMark}</span>
      {works.map((w) => (
        <span key={w.id} className="planned-detail">
          <code>{w.id}</code> · <code>{w.actor}</code>
          {w.session && (
            <>
              {' · '}
              {t.kanban.plannedSession} <code>{w.session}</code> · {t.kanban.plannedSignal(w.last_signal)}
            </>
          )}
        </span>
      ))}
    </>
  )
}
