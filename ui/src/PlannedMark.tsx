import { Fragment, useEffect, useState } from 'react'
import type { ActiveWorkItem, CardHandoff, HoldMark, PersonTurn, RunningCheck } from './api'
import { formatInstant } from './datetime'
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
// F-0811: one symbol per card. A mark or a pending handoff turns it into a
// clock (it replaced B-0140's ring), opened by the same click and read the same
// way; its text says the mark, the handoff, then who already planned the card.
//
// F-0827: an approved card that only waits its turn in a handoff of several
// cards keeps the dot, whose text speaks of the queue. A mark wins over it.
//
// F-0821: while a bug check or a spec read is in progress its symbol takes the
// corner, a magnifying glass, and its line comes first.
//
// F-0831: a card that is a person's turn takes a raised hand, which blinks
// until its text is read. One symbol in the corner: glass, hand, clock, dot.
export default function PlannedMark({
  works,
  mark,
  handoff,
  running,
  turn,
  issue,
  detailed = false,
}: {
  works: ActiveWorkItem[]
  mark?: HoldMark
  handoff?: CardHandoff
  running?: RunningCheck[]
  turn?: PersonTurn
  issue?: string // the linked issue's id, which a tracker turn names
  detailed?: boolean
}) {
  const { t } = useT()
  const [open, setOpen] = useState(false)
  const wait = useWaitLines(mark, handoff)
  const live = useRunning(running)
  const turnSays = useTurnLines()
  // A work that was handed off is said by the handoff itself.
  const planned = handoff ? works.filter((w) => !w.handoff) : works
  const waiting = planned.every((w) => w.handoff)
  const unplanned = planned.some((w) => w.no_plan)
  const label = waiting
    ? t.kanban.plannedWaiting
    : unplanned
      ? t.kanban.plannedQueued
      : t.kanban.plannedMark
  if (!detailed) {
    const lines = [...live.map(t.running), ...(turn ? turnSays(turn, issue) : []), ...wait.mark, ...wait.handoff]
    const last = live[0] // the one started last gives the shape
    const boxed = lines.length > 0
    // What was running is over and the card says nothing else.
    if (!boxed && planned.length === 0) return null
    const symbol = last
      ? `check-mark${last.lost ? ' check-mark-lost' : ''}`
      : turn
        ? `turn-mark${open ? ' turn-mark-read' : ''}`
        : boxed && !wait.queued
        ? `wait-clock${wait.overdue ? ' wait-clock-overdue' : ''}`
        : 'planned-dot'
    const title = [...lines, ...(planned.length > 0 ? [label, ...planned.map(t.kanban.plannedDetail)] : [])]
    const who = planned.length > 0 && (
      <>
        {label}:{' '}
        {planned.map((w, i) => (
          <Fragment key={w.id}>
            {i > 0 && '; '}
            <WorkDetail w={w} />
          </Fragment>
        ))}
      </>
    )
    return (
      <>
        <span
          className={symbol}
          aria-hidden="true"
          title={title.join('\n')}
          onClick={(e) => {
            e.preventDefault()
            e.stopPropagation()
            setOpen((o) => !o)
          }}
        >
          {last ? <CheckGlyph lost={last.lost} /> : turn ? <><Hand /><Hand /></> : boxed && !wait.queued && <Clock overdue={wait.overdue} />}
        </span>
        <span className={`sr-only planned-tip${open ? ' planned-tip-open' : ''}`}>
          {boxed
            ? [...lines.map((l) => withCode(l, handoff?.id)), ...(who ? [who] : [])].map((l, i) => (
                <Fragment key={i}>
                  <span className="wait-line">{l}</span>{' '}
                </Fragment>
              ))
            : who}
        </span>
      </>
    )
  }
  if (planned.length === 0) return null
  return (
    <>
      <span className="badge badge-planned">
        <span className="planned-glyph" aria-hidden="true" />
        {label}
      </span>
      {planned.map((w) => (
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

// useTurnLines words whose turn a card is (F-0831): the case and the reason,
// then what the agent wrote, which stays text.
function useTurnLines() {
  const { t } = useT()
  return (turn: PersonTurn, issue = '') => {
    if (turn.case === 'answer') return [t.turn.answer, ...(turn.questions ?? [])]
    const { critic, code } = turn
    const reason =
      code === 'impact' && critic
        ? t.turn.critic(critic.reversible, critic.structural)
        : code === 'tracker'
          ? t.turn.tracker(issue, turn.statuses ?? [])
          : t.turn.reasons[code as keyof typeof t.turn.reasons]
    return [
      // A stale spec that waits for nothing else is not "ready" to its reader.
      t.turn.approve(turn.stale ? t.turn.stale(code === 'ready' ? '' : reason) : reason),
      ...(critic && code !== 'impact' ? [t.turn.critic(critic.reversible, critic.structural)] : []),
      ...(critic?.why ? [t.turn.why(critic.why)] : []),
    ]
  }
}

// TurnNote is the card page's turn (F-0831 crit. 11), beside the approve
// button, which it describes: why it is the person's, then the critic's answers
// written out, which the sentence does not repeat.
export function TurnNote({ turn, issue }: { turn: PersonTurn; issue?: string }) {
  const { t } = useT()
  const { critic } = turn
  const [head, ...rest] = useTurnLines()({ ...turn, critic: undefined }, issue)
  return (
    <div className="feature-note feature-turn" id="turn-note">
      <span className="wait-glyph">
        <Hand />
      </span>
      <div>
        <p>{head}</p>
        {rest.map((l, i) => (
          <p key={i}>{l}</p>
        ))}
        {critic?.reversible && (
          <p>
            {t.turn.reversible} <strong>{t.turn.said[critic.reversible]}</strong>
          </p>
        )}
        {critic?.structural && (
          <p>
            {t.turn.structural} <strong>{t.turn.said[critic.structural]}</strong>
          </p>
        )}
        {critic?.why && <p>{t.turn.why(critic.why)}</p>}
      </div>
    </div>
  )
}

// Hand: a raised hand, never a figure of a person, which the kanban uses for an
// agent at work. The corner takes two, one over the other: the inked tile of
// the second blinks over the first, which is in ink alone.
function Hand() {
  return (
    <svg className="hand" viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <path d="M5.4 9V3.6M8 9V2M10.6 9V2.6M13.2 9.5V4.8M5.6 12 2.3 8.5" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
      <path d="M4.65 8.4h9.3v1.9a4.8 4.8 0 0 1-4.8 4.8 4.9 4.9 0 0 1-3.7-1.7l-.8-1Z" fill="currentColor" />
    </svg>
  )
}

// withCode writes the handoff's id in <code>, which never breaks in a narrow
// card.
function withCode(line: string, id?: string) {
  if (!id) return line
  return line.split(id).map((part, i) => (
    <Fragment key={i}>
      {i > 0 && <code>{id}</code>}
      {part}
    </Fragment>
  ))
}

// WaitNote is the card page's wait (F-0811 crit. 9): the mark and the handoff
// written out, no click, with the symbol of the kanban. works only name who
// passed the card on.
export function WaitNote({
  mark,
  handoff,
  works,
}: {
  mark?: HoldMark
  handoff?: CardHandoff
  works: ActiveWorkItem[]
}) {
  const { t } = useT()
  const wait = useWaitLines(mark, handoff)
  if (!mark && !handoff) return null
  const from = works.find((w) => w.handoff && w.handoff.id === handoff?.id)?.actor
  return (
    <div className="feature-note feature-wait">
      <span className="wait-glyph">
        {wait.queued ? <span className="planned-glyph" /> : <Clock overdue={wait.overdue} />}
      </span>
      <div>
        {wait.mark.map((l) => (
          <p key={l}>{l}</p>
        ))}
        {handoff && wait.queued && (
          <>
            <p>
              {t.kanban.queueHandoff}{' '}
              <a href={`#/handoffs/${handoff.id}`}>
                <code>{handoff.id}</code>
              </a>
              , {t.kanban.queueHandoffAge(handoff.at)}, {t.kanban.plannedHandoffNobody}
            </p>
            {handoff.next && (
              <p>
                {t.kanban.queueNext}: {handoff.next}
              </p>
            )}
          </>
        )}
        {handoff && !wait.queued && (
          <>
            {handoff.next && (
              <p>
                {t.kanban.plannedNext}: {handoff.next}
              </p>
            )}
            <p>
              {t.kanban.plannedHandoff}{' '}
              <a href={`#/handoffs/${handoff.id}`}>
                <code>{handoff.id}</code>
              </a>{' '}
              {from && (
                <>
                  {t.kanban.plannedHandoffBy} <code>{from}</code>{' '}
                </>
              )}
              {t.kanban.plannedHandoffAge(handoff.at)}, {t.kanban.plannedHandoffNobody}
            </p>
          </>
        )}
      </div>
    </div>
  )
}

// RunningNote is the card page's check or read in progress (F-0821): written
// out, no click, with its symbol.
export function RunningNote({ running }: { running?: RunningCheck[] }) {
  const { t } = useT()
  const live = useRunning(running)
  const last = live[0]
  if (!last) return null
  return (
    <div className="feature-note feature-running">
      <span className="wait-glyph">
        <CheckGlyph lost={last.lost} />
      </span>
      <div>
        {live.map((r) => (
          <p key={r.kind}>{t.running(r)}</p>
        ))}
      </div>
    </div>
  )
}

// With no answer the symbol changes after 1 h and goes after 4 h.
const LOST_AFTER = 3_600_000
const GONE_AFTER = 4 * LOST_AFTER

// useRunning is what is still in progress by the reader's clock, which it
// follows while there is something to follow: no backend change turns it. The
// one started last comes first, so the first line says what the symbol shows.
export function useRunning(running: RunningCheck[] | undefined) {
  const [now, setNow] = useState(Date.now)
  const any = !!running?.length
  useEffect(() => {
    if (!any) return
    setNow(Date.now())
    const id = setInterval(() => setNow(Date.now()), 30_000)
    return () => clearInterval(id)
  }, [any])
  return (running ?? [])
    .map((r) => ({ ...r, lost: now - Date.parse(r.at) >= LOST_AFTER, gone: now - Date.parse(r.at) >= GONE_AFTER }))
    .filter((r) => !r.gone)
    .reverse()
}

// CheckGlyph: a magnifying glass while it runs; with no answer, another shape,
// a question in a broken ring.
function CheckGlyph({ lost }: { lost: boolean }) {
  return lost ? (
    <svg className="clock lost" viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <circle cx="8" cy="8" r="6.6" fill="none" stroke="currentColor" strokeWidth="1.5" strokeDasharray="3 2.2" />
      <path d="M6.1 6.3a1.9 1.9 0 1 1 2.7 1.8c-.6.3-.8.7-.8 1.3" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
      <circle cx="8" cy="11.6" r="1" fill="currentColor" />
    </svg>
  ) : (
    <svg className="clock glass" viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <circle cx="6.8" cy="6.8" r="4.6" fill="none" stroke="currentColor" strokeWidth="1.8" />
      <path d="m10.4 10.4 3.8 3.8" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" />
    </svg>
  )
}

// localDay is today on the reader's calendar as YYYY-MM-DD, never UTC's.
export function localDay(): string {
  const d = new Date()
  const two = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`
}

// useWaitLines writes the mark and the handoff, one fact a line.
function useWaitLines(mark: HoldMark | undefined, handoff: CardHandoff | undefined) {
  const { t, lang } = useT()
  const overdue = !!mark?.until && mark.until < localDay()
  const queued = !mark && !!handoff?.queue
  // An agent's id says nothing to a reader (the history keeps it), and a
  // person's shell signs "local" or "human", which names nobody.
  const agent = mark?.by === 'agent' || !!mark?.by.startsWith('agent:')
  const who = agent ? t.wait.agent : mark?.by === 'local' || mark?.by === 'human' ? t.wait.person : (mark?.by ?? '')
  const nobody = t.kanban.plannedHandoffNobody
  return {
    overdue,
    queued,
    mark: mark
      ? [
          t.wait.onHold(mark.reason || t.wait.noReason),
          // The day is written as stored: read and shown both in UTC.
          ...(mark.until
            ? [
                t.wait.until(formatInstant(`${mark.until}T00:00:00Z`, 'calendarDay', { locale: lang, timeZone: 'UTC' })) +
                  (overdue ? ` · ${t.wait.passed}` : ''),
              ]
            : []),
          t.wait.setBy(who, mark.for === 'person' && agent, mark.at),
        ]
      : [],
    handoff: !handoff
      ? []
      : queued
        ? [
            // The next step is the queue's, not the card's: it comes after.
            `${t.kanban.queueHandoff} ${handoff.id}, ${t.kanban.queueHandoffAge(handoff.at)}, ${nobody}`,
            ...(handoff.next ? [`${t.kanban.queueNext}: ${handoff.next}`] : []),
          ]
        : [
            // What it waits for comes first; who can take it, after.
            ...(handoff.next ? [`${t.kanban.plannedNext}: ${handoff.next}`] : []),
            `${t.kanban.plannedHandoff} ${handoff.id} ${t.kanban.plannedHandoffAge(handoff.at)}, ${nobody}`,
          ],
  }
}

// Clock: inline SVG, like Expand's Chevron. Overdue is another shape, an alarm
// clock ringing, so it does not rest on colour.
export function Clock({ overdue = false }: { overdue?: boolean }) {
  return (
    <svg className="clock" viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      {overdue ? (
        <>
          <path d="M1.2 4.2 4.2 1.4M14.8 4.2l-3-2.8" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" />
          <circle cx="8" cy="9" r="6.5" fill="currentColor" />
          <path d="M8 5.8V9l2.3 1.5" fill="none" stroke="var(--surface)" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
        </>
      ) : (
        <>
          <circle cx="8" cy="8" r="6.4" fill="none" stroke="currentColor" strokeWidth="1.6" />
          <path d="M8 4.5V8l2.4 1.6" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
        </>
      )}
    </svg>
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
