import type { ActiveWorkItem } from './api'
import { useT } from './i18n'

// PlannedMark (F-0674) says an approved card already has an agent that planned
// it and will implement it: readable without hover, and focusable so the work,
// actor, session and last signal reach the keyboard and the screen reader too.
// On the feature page (detailed) the same data is written next to the mark.
export default function PlannedMark({
  works,
  detailed = false,
}: {
  works: ActiveWorkItem[]
  detailed?: boolean
}) {
  const { t } = useT()
  const detail = works.map(t.kanban.plannedDetail).join('\n')
  return (
    <>
      <span
        className="badge badge-planned"
        role="note"
        tabIndex={0}
        title={detail}
        aria-label={`${t.kanban.plannedMark}: ${detail.replaceAll('\n', '; ')}`}
      >
        {t.kanban.plannedMark}
      </span>
      {detailed && <span className="planned-detail">{detail.replaceAll('\n', '; ')}</span>}
    </>
  )
}
