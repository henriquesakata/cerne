import { Fragment, useState } from 'react'
import type { ActiveWorkItem } from './api'
import { useT } from './i18n'

// PlannedMark (F-0674) says an approved card already has an agent that will
// implement it, and planned it when its plan is filled (B-0159: no_plan). On the kanban it is only a dot of full ink in the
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
//
// B-0140 (the owner's choice): a filled dot means an agent holds the card; when
// every work on it was handed off and nobody took the HO-, the dot becomes a
// ring and the label reads "Waiting for an agent". Such a work is written as its
// handoff (id, who passed it, how long ago, nobody took it); the hover title and
// the feature page add the handoff's next step, the card's line stays short. On
// the feature page the HO- links to its page.
export default function PlannedMark({
  works,
  detailed = false,
}: {
  works: ActiveWorkItem[]
  detailed?: boolean
}) {
  const { t } = useT()
  const [open, setOpen] = useState(false)
  const waiting = works.every((w) => w.handoff)
  const unplanned = works.some((w) => w.no_plan)
  const label = waiting
    ? t.kanban.plannedWaiting
    : unplanned
      ? t.kanban.plannedQueued
      : t.kanban.plannedMark
  if (!detailed) {
    const details = works.map(t.kanban.plannedDetail)
    return (
      <>
        <span
          className={`planned-dot${waiting ? ' planned-dot-waiting' : ''}`}
          aria-hidden="true"
          title={[label, ...details].join('\n')}
          onClick={(e) => {
            e.preventDefault()
            e.stopPropagation()
            setOpen((o) => !o)
          }}
        />
        <span className={`sr-only planned-tip${open ? ' planned-tip-open' : ''}`}>
          {label}:{' '}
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
        <span className={`planned-glyph${waiting ? ' planned-glyph-waiting' : ''}`} aria-hidden="true" />
        {label}
      </span>
      {works.map((w) => (
        <Fragment key={w.id}>
          <span className="planned-detail">
            <WorkDetail w={w} link />
          </span>
          {w.handoff?.next && (
            <span className="planned-detail">
              {t.kanban.plannedNext}: {w.handoff.next}
            </span>
          )}
        </Fragment>
      ))}
    </>
  )
}

// WorkDetail writes one work as the page and the card's focus line show it:
// machine ids in <code>, which never break inside a narrow card. link makes the
// pending HO- a link to its page (not inside the kanban card, itself a link).
function WorkDetail({ w, link = false }: { w: ActiveWorkItem; link?: boolean }) {
  const { t } = useT()
  if (w.handoff) {
    const ho = <code>{w.handoff.id}</code>
    return (
      <>
        {t.kanban.plannedHandoff} {link ? <a href={`#/handoffs/${w.handoff.id}`}>{ho}</a> : ho}{' '}
        {t.kanban.plannedHandoffBy} <code>{w.actor}</code> {t.kanban.plannedHandoffAge(w.handoff.at)},{' '}
        {t.kanban.plannedHandoffNobody}
      </>
    )
  }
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
