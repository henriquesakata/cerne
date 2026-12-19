import { Fragment, useState } from 'react'
import type { ActiveWorkItem } from './api'
import { useT } from './i18n'

// PlannedMark (F-0674) says an approved card already has an agent that planned
// it and will implement it. On the kanban it is only a dot of full ink in the
// card's top-right corner, no text on the card (the owner's request). The whole
// card is a link, so the dot is not focusable (no interactive content inside an
// <a>): what it means, with the work, actor, session and last signal, rides in
// its hover title and in a line of the card that is part of the link's
// accessible name and shows when the card has keyboard focus (crit. 12). A
// click on the dot opens that line in the card and another click closes it; the
// click does not follow the card's link. The dot stays out of the tab order and
// of the accessibility tree: keyboard and screen reader already get the line
// through the focus and the link's name. On the
// feature page (detailed) the same dot opens the written label, which is the
// legend of the kanban's symbol, and the data are written out, machine ids in
// <code> like the Agents panel (crit. 13).
export default function PlannedMark({
  works,
  detailed = false,
}: {
  works: ActiveWorkItem[]
  detailed?: boolean
}) {
  const { t } = useT()
  const [open, setOpen] = useState(false)
  if (!detailed) {
    const details = works.map(t.kanban.plannedDetail)
    return (
      <>
        <span
          className="planned-dot"
          aria-hidden="true"
          title={[t.kanban.plannedMark, ...details].join('\n')}
          onClick={(e) => {
            e.preventDefault()
            e.stopPropagation()
            setOpen((o) => !o)
          }}
        />
        <span className={`sr-only planned-tip${open ? ' planned-tip-open' : ''}`}>
          {t.kanban.plannedMark}:{' '}
          {works.map((w, i) => (
            <Fragment key={w.id}>
              {i > 0 && '; '}
              <WorkDetail w={w} />
            </Fragment>
          ))}
        </span>
      </>
    )
  }
  return (
    <>
      <span className="badge badge-planned">
        <span className="planned-glyph" aria-hidden="true" />
        {t.kanban.plannedMark}
      </span>
      {works.map((w) => (
        <span key={w.id} className="planned-detail">
          <WorkDetail w={w} />
        </span>
      ))}
    </>
  )
}

// WorkDetail writes one work as the page and the card's focus line show it:
// machine ids in <code>, which never break inside a narrow card.
function WorkDetail({ w }: { w: ActiveWorkItem }) {
  const { t } = useT()
  return (
    <>
      <code>{w.id}</code> · <code>{w.actor}</code>
      {w.session && (
        <>
          {' · '}
          {t.kanban.plannedSession} <code>{w.session}</code> · {t.kanban.plannedSignal(w.last_signal)}
        </>
      )}
    </>
  )
}
