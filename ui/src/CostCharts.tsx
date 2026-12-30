import { useLayoutEffect, useRef } from 'react'
import type { CostDetail, CostFeature } from './api'
import { fmtShare, fmtTimes, fmtTok } from './costFormat'
import { costBins, costliest, isPartial, median, ROLE_ORDER, roleSeg, spend, weekSpend, type LevelPosition, type Week } from './costStats'
import { useT } from './i18n'
import { Bars, scaleTop, useDay, type Bar } from './UsageCharts'

// The charts #/costs adds to its two (F-0703), made by hand as they are: no
// chart library, every number also in text.

type Period = { features: CostFeature[]; since: string; until: string; now?: number }

const W = 1100
const LEFT = 56
const RIGHT = 16
const href = (id: string) => `#/costs/${encodeURIComponent(id)}`

// written: which weeks have room for their text, counted from the last one, so
// a long period spaces the labels and still names the week in progress.
const LABEL = 52 // the widest week total, "260,5 mi", with a gap
export const written = (i: number, n: number, slot: number) => (n - 1 - i) % Math.ceil(LABEL / slot) === 0

// totalsWritten picks the columns whose total has room: the tallest always, the
// others at the pace of the week labels, unless a taller neighbour stands where
// the text goes. Every total is in the list below the drawing anyway.
function totalsWritten(weeks: Column[], slot: number, width: number): Set<number> {
  const out = new Set<number>()
  if (slot >= LABEL) {
    weeks.forEach((w, i) => !w.empty && out.add(i))
    return out
  }
  const tallest = weeks.reduce((a, w, i) => (w.total > weeks[a].total ? i : a), 0)
  const fits = (i: number) =>
    weeks.every((w, j) => j === i || ((Math.abs(j - i) * slot >= (LABEL + width) / 2 || w.total <= weeks[i].total) && (!out.has(j) || Math.abs(j - i) * slot >= LABEL)))
  for (const i of [tallest, ...weeks.keys()]) {
    if (!weeks[i].empty && weeks[i].total > 0 && (i === tallest || written(i, weeks.length, slot)) && fits(i)) out.add(i)
  }
  return out
}

// Column is one column: a week of the costs screen, or a week or day of the
// dashboard (F-0708). week names it; empty has nothing to write on it.
export type Column = { week: string; start: number; total: number; byRole: Record<string, number>; empty?: boolean; skip?: boolean }

const weekLabel = (w: Column) => w.week.slice(5)

// WeekLabels writes each week under its column, "partial" below the cut ones.
function WeekLabels({
  weeks,
  slot,
  y,
  partial,
  labelOf = weekLabel,
}: {
  weeks: Column[]
  slot: number
  y: number
  partial: (w: Column) => boolean
  labelOf?: (w: Column) => string
}) {
  const { t } = useT()
  return (
    <>
      {weeks.map(
        (w, i) =>
          written(i, weeks.length, slot) && (
            <g key={w.week}>
              <text x={LEFT + (i + 0.5) * slot} y={y} textAnchor="middle">
                {labelOf(w)}
              </text>
              {partial(w) && (
                <text x={LEFT + (i + 0.5) * slot} y={y + 15} textAnchor="middle">
                  {t.costs.charts.partial}
                </text>
              )}
            </g>
          ),
      )}
    </>
  )
}

const DOT_TOP = 12
const DOT_PLOT = 220
const DOT_BASE = DOT_TOP + DOT_PLOT
const STEP = 6 // a band's height and the widest gap between two dots of it

// CardDots: one dot per card, delivery week across and cost up, on a log scale
// (a linear one would press almost every card onto the floor). The dots are a
// mouse shortcut; the keyboard path is the signal's list and the cards table.
export function CardDots({ features, outliers, since, until, now = Date.now() }: Period & { outliers: Set<string> }) {
  const { t, lang } = useT()
  const m = t.costs.charts
  const costs = features.map((f) => f.weighted).filter((v) => v > 0)
  if (costs.length === 0) return <p className="muted">{m.noData}</p>
  const weeks = weekSpend(features)
  const slot = (W - LEFT - RIGHT) / weeks.length
  const lo = Math.floor(Math.log10(Math.min(...costs)))
  const hi = Math.max(Math.ceil(Math.log10(Math.max(...costs))), lo + 1)
  const y = (v: number) => DOT_BASE - ((Math.log10(Math.max(v, 10 ** lo)) - lo) / (hi - lo)) * DOT_PLOT
  // ponytail: cards of one band spread side by side and overlap past the slot's
  // width; a real beeswarm, or canvas past some 5000 cards, if it gets unreadable.
  const dots = weeks.flatMap((w, i) => {
    const bands = new Map<number, CostFeature[]>()
    for (const f of w.cards) {
      const band = Math.round(y(f.weighted) / STEP)
      bands.set(band, [...(bands.get(band) ?? []), f])
    }
    return [...bands.values()].flatMap((cards) => {
      const gap = Math.min(STEP, (slot * 0.9) / cards.length)
      return cards.map((f, k) => ({ f, cx: LEFT + (i + 0.5) * slot + (k - (cards.length - 1) / 2) * gap }))
    })
  })
  const out = dots.filter((d) => outliers.has(d.f.id)).length
  return (
    <>
      <div className="dash-process-scroll">
        <svg className="costs-dots" viewBox={`0 0 ${W} ${DOT_BASE + 36}`} role="img" aria-label={m.dotsLabel(features.length, weeks.length, out)}>
          {Array.from({ length: hi - lo + 1 }, (_, i) => 10 ** (lo + i)).map((v) => (
            <g key={v}>
              <line className="tick" x1={LEFT} x2={W - RIGHT} y1={y(v)} y2={y(v)} />
              <text className="tick-label" x={LEFT - 6} y={y(v) + 4} textAnchor="end">
                {fmtTok(v, lang)}
              </text>
            </g>
          ))}
          <g aria-hidden="true">
            {/* the outliers last, so no other dot covers one */}
            {[...dots].sort((a, b) => Number(outliers.has(a.f.id)) - Number(outliers.has(b.f.id))).map(({ f, cx }) => (
              <circle
                key={f.id}
                data-id={f.id}
                className={outliers.has(f.id) ? 'out' : undefined}
                cx={cx}
                cy={y(f.weighted)}
                r={outliers.has(f.id) ? 4.5 : 2.5}
                onClick={() => (window.location.hash = href(f.id))}
              >
                <title>{`${f.id} · ${f.title} · ${fmtTok(f.weighted, lang)}`}</title>
              </circle>
            ))}
          </g>
          {weeks.map(
            (w, i) =>
              w.cards.length > 0 && (
                <line
                  key={w.week}
                  className="costs-dots-median"
                  x1={LEFT + (i + 0.5) * slot - Math.min(slot * 0.4, 30)}
                  x2={LEFT + (i + 0.5) * slot + Math.min(slot * 0.4, 30)}
                  y1={y(w.median)}
                  y2={y(w.median)}
                />
              ),
          )}
          <WeekLabels weeks={weeks} slot={slot} y={DOT_BASE + 16} partial={(w) => isPartial(w.start, since, until, now)} />
        </svg>
      </div>
      <p className="muted costs-dots-note">{m.dotsNote(out > 0)}</p>
    </>
  )
}

const COL_TOP = 20
const COL_PLOT = 180
const COL_BASE = COL_TOP + COL_PLOT
const GAP = 2

// WeekSpend: each week's spend as a column stacked by role, the total on top.
export function WeekSpend({ features, since, until, now }: Period) {
  const { t, lang } = useT()
  const m = t.costs.charts
  const rank = (role: string) => ROLE_ORDER.indexOf(role) + 1 || ROLE_ORDER.length + 1
  // In the old sum (F-0776) the roles add up to their own total: the columns
  // are drawn by it, so a column never holds two sums.
  const cards = features.some((f) => f.old_sum?.includes('roles'))
    ? features.map((f) => ({ ...f, weighted: Object.values(f.weighted_by_role).reduce((a, b) => a + b, 0) }))
    : features
  const total = spend(cards)
  return (
    <WeekColumns
      weeks={weekSpend(cards)}
      total={total}
      since={since}
      until={until}
      now={now}
      order={(a, b) => rank(a) - rank(b) || a.localeCompare(b)}
      name={(role) => t.costs.roles[role] ?? role}
      seg={roleSeg}
      label={(weeks) => m.spendLabel(weeks, fmtTok(total, lang))}
      partsName={m.spendRoles}
      weeksName={m.spendWeeks}
    />
  )
}

// labelRows gives each mark's label, written just right of its x, the first row
// where it covers no other.
export function labelRows(xs: number[], ids: string[]): number[] {
  const ends: number[] = [] // per row, where its last label ends
  return xs.map((at, i) => {
    let row = ends.findIndex((end) => end < at)
    if (row < 0) row = ends.push(0) - 1
    ends[row] = at + 3 + 7.5 * ids[i].length
    return row
  })
}

// WeekColumns draws one column per week, stacked by the parts of its items: the
// cards' roles (F-0703) or the works' models (F-0706).
export function WeekColumns({
  weeks,
  total,
  since,
  until,
  now = Date.now(),
  order,
  name,
  seg,
  whole,
  label,
  partsName,
  weeksName,
  width: W0 = W,
  format,
  labelOf = weekLabel,
  span = 7 * 24 * 60 * 60 * 1000,
  marks = [],
  emptyText,
  beside = false,
  emptyMark,
  describe,
  pick,
  keepEmpty = false,
  marksBehind = false,
}: {
  weeks: Column[]
  total: number
  since: string
  until: string
  now?: number
  order: (a: string, b: string) => number
  name: (part: string) => string
  seg: (part: string) => string
  whole?: string // the class of a column with no parts to stack
  label: (weeks: number) => string
  partsName: string
  weeksName: string
  width?: number // the drawing's own width, so a narrow card keeps its text size
  format?: (v: number) => string // default: compact tokens
  labelOf?: (w: Column) => string
  span?: number // a column's length in ms
  marks?: { id: string; at: string }[] // a dashed line at each date inside the chart
  emptyText?: string // what an empty column says in the list
  beside?: boolean // the parts side by side, for counts that do not add up
  emptyMark?: string // what an empty column draws, so that it never reads as zero
  describe?: (w: Column) => string // the column's line in the list, whole
  // picking a column: by mouse and touch, and by keyboard where it has a label
  pick?: { at: number; on: (i: number) => void; label?: (w: Column) => string }
  keepEmpty?: boolean // draw the columns even with nothing to add up: they carry more than the sum
  // the marks under the drawing, their labels in one line above it: one that
  // would touch the next is not written
  marksBehind?: boolean
}) {
  const { t, lang } = useT()
  const m = t.costs.charts
  if (total === 0 && !keepEmpty) return <p className="muted">{m.noData}</p>
  const slot = (W0 - LEFT - RIGHT) / weeks.length
  const width = Math.min(slot * 0.6, 64)
  const fmt = format ?? ((v: number) => fmtTok(v, lang))
  const top = scaleTop(Math.max(...weeks.map((w) => w.total), 1))
  const h = (v: number) => (v / top) * COL_PLOT
  const partsOf = (by: Record<string, number>) => Object.keys(by).filter((k) => by[k] > 0).sort(order)
  const present = partsOf(Object.fromEntries(weeks.flatMap((w) => Object.entries(w.byRole).filter(([, v]) => v > 0))))
  const partial = (w: Column) => isPartial(w.start, since, until, now, span)
  const totals = totalsWritten(weeks, slot, width)
  const marked = marks
    .map((mark) => ({ ...mark, x: LEFT + ((Date.parse(mark.at) - weeks[0].start) / (span * weeks.length)) * (W0 - LEFT - RIGHT) }))
    .filter((mark) => mark.x >= LEFT && mark.x <= W0 - RIGHT)
  const rows = marksBehind ? [] : labelRows(marked.map((mark) => mark.x), marked.map((mark) => mark.id))
  const head = marksBehind ? 16 : 0
  // where each label of the one line goes, newest first; null has no room
  let free = Infinity
  const places = marked.map(() => null as { x: number; end: boolean } | null)
  for (let i = marked.length - 1; marksBehind && i >= 0; i--) {
    const long = 7.5 * marked[i].id.length
    const end = marked[i].x + 3 + long > W0
    const left = end ? marked[i].x - 3 - long : marked[i].x + 3
    if (left + long + 4 > free) continue
    free = left
    places[i] = { x: end ? marked[i].x - 3 : left, end }
  }
  const drawn = marked.map((mark, i) => (
    <g key={`${mark.id} ${i}`} className="costs-mark">
      <line x1={mark.x} x2={mark.x} y1={marksBehind ? 2 : COL_TOP} y2={COL_BASE} strokeDasharray="4 3" />
      {(!marksBehind || places[i]) && (
        <text x={places[i]?.x ?? mark.x + 3} y={marksBehind ? -4 : COL_TOP - 8 + 12 * rows[i]} textAnchor={places[i]?.end ? 'end' : undefined}>
          {mark.id}
        </text>
      )}
    </g>
  ))
  return (
    <div className="costs-weekspend">
      <div className="dash-process-scroll">
        <svg className="costs-columns" viewBox={`0 ${-head} ${W0} ${COL_BASE + 36 + head}`} role={pick?.label ? 'group' : 'img'} aria-label={label(weeks.length)}>
          {[0, top / 2, top].map((v) => (
            <g key={v}>
              <line className="tick" x1={LEFT} x2={W0 - RIGHT} y1={COL_BASE - h(v)} y2={COL_BASE - h(v)} />
              <text className="tick-label" x={LEFT - 6} y={COL_BASE - h(v) + 4} textAnchor="end">
                {fmt(v)}
              </text>
            </g>
          ))}
          {marksBehind && drawn}
          {weeks.map((w, i) => {
            const cx = LEFT + (i + 0.5) * slot
            const parts = partsOf(w.byRole)
            let at = 0
            const on = pick && (() => pick.on(i))
            return (
              <g
                key={w.week}
                {...(pick && { className: 'costs-pick', 'data-on': pick.at === i || undefined, onClick: on, onMouseEnter: on })}
                {...(pick?.label && { tabIndex: 0, role: 'button', 'aria-label': pick.label(w), 'aria-pressed': pick.at === i, onFocus: on })}
              >
                {pick && <rect className="costs-pick-area" x={LEFT + i * slot} y={COL_TOP} width={slot} height={COL_PLOT + 36} />}
                {w.empty && emptyMark && (
                  <text className="costs-week-empty" x={cx} y={COL_BASE - 6} textAnchor="middle">
                    {emptyMark}
                  </text>
                )}
                {beside &&
                  parts.map((part, k, all) => {
                    const one = width / all.length
                    const x = cx - width / 2 + k * one
                    const y = COL_BASE - h(w.byRole[part])
                    return (
                      <g key={part}>
                        <rect className={seg(part)} x={x} y={y} width={one - 1} height={h(w.byRole[part])} />
                        {/* its number, where the bar has room for it */}
                        {one >= 14 && (
                          <text className="costs-week-total costs-beside-total" x={x + one / 2} y={y - 5} textAnchor="middle">
                            {fmt(w.byRole[part])}
                          </text>
                        )}
                      </g>
                    )
                  })}
                {!beside && parts.map((part) => {
                  const size = h(w.byRole[part])
                  const gap = at > 0 ? GAP : 0
                  at += size
                  return <rect key={part} className={seg(part)} x={cx - width / 2} y={COL_BASE - at} width={width} height={Math.max(size - gap, 0.5)} />
                })}
                {whole && parts.length === 0 && w.total > 0 && (
                  <rect className={whole} x={cx - width / 2} y={COL_BASE - h(w.total)} width={width} height={h(w.total)} />
                )}
                {!beside && totals.has(i) && (
                  <text className="costs-week-total" x={cx} y={COL_BASE - h(w.total) - 5} textAnchor="middle">
                    {fmt(w.total)}
                  </text>
                )}
              </g>
            )
          })}
          {!marksBehind && drawn}
          <WeekLabels weeks={weeks} slot={slot} y={COL_BASE + 16} partial={partial} labelOf={labelOf} />
        </svg>
      </div>
      {present.length > 0 && (
        <ul className="costs-legend" aria-label={partsName}>
          {present.map((part) => (
            <li key={part}>
              <span className={`costs-swatch ${seg(part)}`} aria-hidden="true" />
              {name(part)}
            </li>
          ))}
        </ul>
      )}
      {/* the segments' values, without a mouse */}
      <ul className="sr-only" aria-label={weeksName}>
        {weeks.filter((w) => !w.skip).map((w) => {
          if (describe) return <li key={w.week}>{describe(w)}</li>
          const parts = partsOf(w.byRole).map((p) => `${name(p)} ${fmt(w.byRole[p])}`)
          return (
            <li key={w.week}>
              {`${labelOf(w)}${partial(w) ? ` (${m.partial})` : ''}: ${w.empty ? emptyText : fmt(w.total)}${parts.length ? ` — ${parts.join(', ')}` : ''}`}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

const LEVELS = ['leve', 'padrão', 'avançado', 'unknown']
const TOP_CARDS = 5

// CostBars: the costliest cards, the median of each level and each model's spend.
export function CostBars({ features }: { features: CostFeature[] }) {
  const { t, lang } = useT()
  const m = t.costs.charts
  const total = spend(features)
  const top: Bar[] = costliest(features)
    .slice(0, TOP_CARDS)
    .map((f) => ({ key: f.id, label: <a href={href(f.id)}>{`${f.id} ${f.title}`}</a>, title: f.title, value: f.weighted, text: fmtTok(f.weighted, lang) }))
  const levels: Bar[] = LEVELS.flatMap((level) => {
    const costs = features.filter((f) => (f.level || 'unknown') === level).map((f) => f.weighted)
    if (costs.length === 0) return []
    const mid = median(costs)
    const name = level === 'unknown' ? t.costs.unknownValue : (t.costs.levels[level] ?? level)
    return [{ key: level, label: m.level(name, costs.length), value: mid, text: fmtTok(mid, lang) }]
  })
  const byModel: Record<string, number> = {}
  for (const f of features) for (const [model, v] of Object.entries(f.weighted_by_model)) byModel[model] = (byModel[model] ?? 0) + v
  const models: Bar[] = Object.entries(byModel)
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .map(([model, v]) => ({
      key: model,
      label: model === 'unknown' ? t.costs.unknownValue : model,
      title: model,
      value: v,
      text: `${fmtShare(v / total)} · ${fmtTok(v, lang)}`,
    }))
  return (
    <div className="costs-bars-grid">
      {(
        [
          [m.top, top],
          [m.levels, levels],
          [m.models, models],
        ] as const
      ).map(([name, bars]) => (
        <section key={name}>
          <h2>{name}</h2>
          {total === 0 ? <p className="muted">{m.noData}</p> : <Bars name={name} bars={bars} />}
        </section>
      ))}
    </div>
  )
}

const BINS = 20
const BIN_TOP = 36 // the card's label has its own line above the columns
const BIN_PLOT = 90
const BIN_BASE = BIN_TOP + BIN_PLOT
const EDGE = 150 // nearer a side than this, a label starts or ends at its mark

const anchor = (x: number) => (x < EDGE ? 'start' : x > W - EDGE ? 'end' : 'middle')

// LevelHistogram: the card among its level's cards (F-0704), on a log scale.
// The card's label, the median's and the axis take a line each, so they never
// collide, whichever band they fall in.
export function LevelHistogram({
  card,
  group,
  position,
  level,
  since,
  until,
}: {
  card: { id: string; weighted: number }
  group: CostFeature[]
  position: Extract<LevelPosition, { rank: number }>
  level: string
  since: string
  until: string
}) {
  const { t, lang } = useT()
  const day = useDay()
  const m = t.costs.card
  const tok = (v: number) => fmtTok(v, lang)
  const { lo, hi, counts, at } = costBins(group.map((f) => f.weighted), card.weighted, BINS)
  const slot = (W - 2 * RIGHT) / BINS
  const span = Math.log(hi / lo)
  const mine = at(card.weighted)
  const mineX = RIGHT + (mine + 0.5) * slot
  // one cost for the whole group has no scale: everything is on its one column
  const x = (v: number) => (span === 0 ? mineX : RIGHT + Math.min(1, Math.max(0, Math.log(v / lo) / span || 0)) * (W - 2 * RIGHT))
  const tallest = Math.max(...counts, 1)
  const height = (n: number) => Math.max((n / tallest) * BIN_PLOT, n > 0 ? 3 : 0)
  const midX = x(position.median)
  // On a narrow screen the chart scrolls in its box: it opens on this card.
  const box = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const el = box.current!
    el.scrollLeft = (mineX / W) * el.scrollWidth - el.clientWidth / 2
  }, [mineX])
  const decades = []
  for (let v = 10 ** Math.ceil(Math.log10(lo)); v < hi; v *= 10) if (x(v) > 90 && x(v) < W - 90) decades.push(v)
  const ratio = position.ratio === null ? '' : fmtTimes(position.ratio, lang)
  const place = position.inGroup ? m.position(position.rank, position.total) : m.outside(position.rank - 1, position.total)
  return (
    <div className="costs-level-chart">
      <p className="costs-position">
        <strong>{place}</strong>
        {ratio && ` · ${m.times(ratio)}`}
        {` · ${m.medianIs(tok(position.median))}`}
      </p>
      <div className="dash-process-scroll" ref={box}>
        <svg
          className="costs-histogram"
          viewBox={`0 0 ${W} ${BIN_BASE + 40}`}
          role="img"
          aria-label={m.levelLabel(level, position.total, tok(card.weighted), place, tok(position.median))}
        >
          {counts.map((n, i) => (
            <rect
              key={i}
              className={i === mine ? 'mark' : undefined}
              x={RIGHT + i * slot + 1}
              y={BIN_BASE - (i === mine ? Math.max(height(n), 3) : height(n))}
              width={slot - 2}
              height={i === mine ? Math.max(height(n), 3) : height(n)}
            />
          ))}
          <line className="costs-level-median" x1={midX} x2={midX} y1={BIN_TOP - 8} y2={BIN_BASE + 4} />
          <line className="costs-level-mine" x1={mineX} x2={mineX} y1={18} y2={BIN_BASE - Math.max(height(counts[mine]), 3) - 18} />
          <line className="tick" x1={RIGHT} x2={W - RIGHT} y1={BIN_BASE} y2={BIN_BASE} />
          {counts.map(
            (n, i) =>
              n > 0 && (
                <text key={i} className="costs-bin-count" x={RIGHT + (i + 0.5) * slot} y={BIN_BASE - height(n) - 4} textAnchor="middle">
                  {n}
                </text>
              ),
          )}
          <text className="costs-level-this" x={mineX} y={14} textAnchor={anchor(mineX)}>
            {m.thisCard(tok(card.weighted))}
          </text>
          <text className="costs-level-mid" x={midX} y={BIN_BASE + 18} textAnchor={anchor(midX)}>
            {m.medianMark(tok(position.median))}
          </text>
          {(span === 0 ? [lo] : [lo, ...decades, hi]).map((v, i, all) => (
            <text key={i} className="tick-label" x={x(v)} y={BIN_BASE + 36} textAnchor={i === 0 ? 'start' : i === all.length - 1 ? 'end' : 'middle'}>
              {tok(v)}
            </text>
          ))}
        </svg>
      </div>
      <ul className="sr-only" aria-label={m.bins}>
        {counts.map(
          (n, i) =>
            n > 0 && <li key={i}>{m.bin(tok(lo * Math.exp((span * i) / BINS)), tok(lo * Math.exp((span * (i + 1)) / BINS)), n)}</li>,
        )}
      </ul>
      <p className="muted costs-note">{m.group(day(since), day(until))}</p>
    </div>
  )
}

// ReviewTrail: the critic's passes in order, then the Gauntlet's rounds, each
// outcome in words. A side with nothing says so; both empty, one sentence.
export function ReviewTrail({ passes, rounds }: { passes: CostDetail['critic_passes']; rounds: CostDetail['round_list'] }) {
  const { t } = useT()
  const m = t.costs.card
  const critic = passes ?? []
  const played = rounds ?? []
  if (critic.length === 0 && played.length === 0) return <p className="muted">{m.noReview}</p>
  return (
    <ol className="costs-trail" aria-label={m.review}>
      {critic.length === 0 && <li className="costs-missing">{m.noPass}</li>}
      {critic.map((p) => {
        const went = (['fixed', 'refuted', 'limits'] as const).flatMap((k) => ((p[k] ?? []).length ? [m[k](p[k]!.length)] : []))
        return <li key={`p${p.n}`}>{`${m.pass(p.n, p.majors)}${went.length ? ` · ${went.join(', ')}` : ''}`}</li>
      })}
      {played.length === 0 && <li className="costs-missing">{t.costs.noRounds}</li>}
      {played.map((r) => (
        <li key={`r${r.n}`} className={r.outcome === 'loss' ? 'costs-defeat' : undefined}>
          {`${t.costs.round(r.n)} — ${t.costs.outcomes[r.outcome]}`}
        </li>
      ))}
    </ol>
  )
}
