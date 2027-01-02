import { useId, useState } from 'react'
import type { FeatureState, Work, WorkActivity } from './api'
import { entityHref, isFeatureFamily } from './entityRoute'
import { useInstant, useT } from './i18n'

// The active works of #/activity (F-0835): what each agent wants to deliver,
// how many cards are done, which one is on and which are left.

type Card = WorkActivity['cards'][number]

const GROUPS = ['done', 'accept', 'doing', 'open'] as const
type Group = (typeof GROUPS)[number]

const groupOf = (s: FeatureState): Group =>
  s === 'done' ? 'done' : s === 'implemented' ? 'accept' : s === 'in_development' ? 'doing' : 'open'

const inGroup = (cards: Card[], g: Group) => cards.filter((c) => groupOf(c.state) === g)

// How many open cards a work lists before it counts the rest.
const OPEN_SHOWN = 5

const minutesSince = (iso: string) => (Date.now() - Date.parse(iso)) / 60000

// The server says who is working, for a signal under 2 h. When it stops
// answering, the signal goes on aging here.
const isWorking = (a: WorkActivity) => a.working && minutesSince(a.last_signal ?? '') < 120

export type ActiveWork = { work: Work; activity: WorkActivity }

// Newest signal first, so who is working leads; the ones with none come last.
export function bySignal(a: ActiveWork, b: ActiveWork): number {
  const at = (w: ActiveWork) => (w.activity.last_signal ? Date.parse(w.activity.last_signal) : 0)
  return at(b) - at(a) || Date.parse(b.work.created_at) - Date.parse(a.work.created_at)
}

export function ActivitySummary({ works }: { works: ActiveWork[] }) {
  const { t } = useT()
  const cards = [...new Map(works.flatMap((w) => w.activity.cards).map((c) => [c.id, c])).values()]
  const working = works.filter((w) => isWorking(w.activity)).length
  const silent = works.filter((w) => !w.activity.last_signal).length
  const quiet = works.length - working - silent
  return (
    <section className="act-summary" aria-label={t.activity.summary}>
      {cards.length > 0 && (
        <>
          <Donut cards={cards} />
          <div>
            <h2>{t.activity.summaryCards}</h2>
            <p className="act-total">{t.activity.doneOf(inGroup(cards, 'done').length, cards.length)}</p>
            <ul className="act-legend">
              {GROUPS.map((g) => ({ g, n: inGroup(cards, g).length }))
                .filter(({ n }) => n > 0)
                .map(({ g, n }) => (
                  <li key={g}>
                    <span className={`act-seg act-seg-${g}`} aria-hidden="true" />
                    {t.activity.groupCount(g, n)}
                  </li>
                ))}
            </ul>
          </div>
        </>
      )}
      <div>
        <h2>{t.activity.summaryWorks}</h2>
        <ul className="act-legend">
          {working > 0 && <li><Mark kind="working" />{t.activity.countWorking(working)}</li>}
          {quiet > 0 && <li><Mark kind="quiet" />{t.activity.countQuiet(quiet)}</li>}
          {silent > 0 && <li><Mark kind="silent" />{t.activity.countNoSignal(silent)}</li>}
        </ul>
      </div>
    </section>
  )
}

function useChartLabel(cards: Card[]): string {
  const { t } = useT()
  const parts = GROUPS.map((g) => ({ g, n: inGroup(cards, g).length })).filter(({ n }) => n > 0)
  return t.activity.chartLabel(parts.map(({ g, n }) => t.activity.groupCount(g, n)).join(', '))
}

// Donut: one arc per group, told apart by texture and thickness too.
function Donut({ cards }: { cards: Card[] }) {
  const id = useId()
  const label = useChartLabel(cards)
  let start = 0
  return (
    <svg className="act-donut" viewBox="0 0 100 100" role="img" aria-label={label}>
      <defs>
        <pattern id={`${id}accept`} width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <rect className="act-fill-accept" width="3" height="5" />
        </pattern>
        <pattern id={`${id}doing`} width="5" height="5" patternUnits="userSpaceOnUse">
          <circle className="act-fill-doing" cx="2.5" cy="2.5" r="1.9" />
        </pattern>
      </defs>
      {GROUPS.map((g) => {
        const n = inGroup(cards, g).length
        if (n === 0) return null
        const offset = -start
        start += n
        return (
          <circle
            key={g}
            className={`act-arc act-arc-${g}`}
            cx="50"
            cy="50"
            r="40"
            pathLength={cards.length}
            strokeDasharray={`${n} ${cards.length - n}`}
            strokeDashoffset={offset}
            stroke={g === 'accept' || g === 'doing' ? `url(#${id}${g})` : undefined}
          />
        )
      })}
    </svg>
  )
}

function Mark({ kind }: { kind: 'working' | 'quiet' | 'silent' }) {
  return <span className={`act-mark act-mark-${kind}`} aria-hidden="true" />
}

function Situation({ activity }: { activity: WorkActivity }) {
  const { t } = useT()
  const kind = isWorking(activity) ? 'working' : activity.last_signal ? 'quiet' : 'silent'
  const min = minutesSince(activity.last_signal ?? '')
  return (
    <span className={`act-situation act-situation-${kind}`}>
      <Mark kind={kind} />
      {kind === 'working' ? t.activity.working(min) : kind === 'quiet' ? t.activity.quiet(min) : t.activity.noSignal}
    </span>
  )
}

export function WorkCard({ work, activity }: ActiveWork) {
  const { t } = useT()
  const titleId = useId()
  const { cards, last_entry, handoff } = activity
  const others = (work.refs ?? []).filter((r) => !isFeatureFamily(r))
  return (
    <article className="act-card" aria-labelledby={titleId}>
      <header>
        <h3 id={titleId} title={work.goal ? work.title : undefined}>{work.goal || work.title}</h3>
        <p className="act-meta">
          <span className="card-id">{work.id}</span>
          <span>{work.actor}</span>
          <span>{t.activity.opened(t.notif.age(minutesSince(work.created_at)))}</span>
        </p>
        <p className="act-meta">
          <Situation activity={activity} />
          {handoff && (
            <a className="chip chip-lint" href={`#/handoffs/${handoff}`}>
              {t.activity.handoffPending(handoff)}
            </a>
          )}
        </p>
      </header>
      {cards.length > 0 && <Progress cards={cards} />}
      {others.length > 0 && (
        <p className="act-meta">
          {t.activity.otherRefs}
          {others.map((r) => (
            <Ref key={r} id={r} />
          ))}
        </p>
      )}
      {last_entry && <LastStep entry={last_entry} />}
    </article>
  )
}

function Progress({ cards }: { cards: Card[] }) {
  const { t } = useT()
  const label = useChartLabel(cards)
  const done = inGroup(cards, 'done')
  const total = t.activity.doneOf(done.length, cards.length)
  return (
    <div className="act-progress">
      <div className="act-bar" role="img" aria-label={label}>
        {GROUPS.flatMap((g) => inGroup(cards, g).map((c) => <span key={c.id} className={`act-seg act-seg-${g}`} />))}
      </div>
      {done.length > 0 ? (
        <details>
          <summary>{total}</summary>
          <CardList cards={done} />
        </details>
      ) : (
        <p className="act-none">{total}</p>
      )}
      <Line group="doing" cards={inGroup(cards, 'doing')} />
      <Line group="accept" cards={inGroup(cards, 'accept')} />
      <Line group="open" cards={inGroup(cards, 'open')} max={OPEN_SHOWN} />
    </div>
  )
}

function Line({ group, cards, max = Infinity }: { group: Group; cards: Card[]; max?: number }) {
  const { t } = useT()
  if (cards.length === 0) return null
  return (
    <section>
      <h4>
        <span className={`act-seg act-seg-${group}`} aria-hidden="true" />
        {t.activity.groups[group]}
      </h4>
      <CardList cards={cards.slice(0, max)} />
      {cards.length > max && <p className="act-more">{t.activity.more(cards.length - max)}</p>}
    </section>
  )
}

function CardList({ cards }: { cards: Card[] }) {
  return (
    <ul className="act-list">
      {cards.map((c) => (
        <li key={c.id}>
          <a href={entityHref(c.id) ?? undefined}>
            <span className="card-id">{c.id}</span> <span>{c.title}</span>
          </a>
        </li>
      ))}
    </ul>
  )
}

// A kind with no page of its own (a W-, say) is named, not linked (B-0022).
export function Ref({ id }: { id: string }) {
  const href = entityHref(id)
  return href ? (
    <a className="work-ref" href={href}>
      {id}
    </a>
  ) : (
    <span className="work-ref">{id}</span>
  )
}

function LastStep({ entry }: { entry: NonNullable<WorkActivity['last_entry']> }) {
  const { t } = useT()
  const instant = useInstant()
  const [open, setOpen] = useState(false)
  return (
    <section>
      <h4>
        {t.activity.lastStep} <time dateTime={entry.utc}>{instant(entry.utc, 'short')}</time>
      </h4>
      <button type="button" className="act-step" aria-expanded={open} onClick={() => setOpen(!open)}>
        <span>{entry.text}</span>
      </button>
    </section>
  )
}
