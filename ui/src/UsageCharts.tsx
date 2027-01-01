import type { ReactNode } from 'react'
import { useDatePrefs, useT } from './i18n'

// The hand-made charts of #/usage (F-0702), as WeeklyChart in Costs: no chart
// library. Colour names data only: ink for volume, --danger for what failed,
// the faded rule for "others" and "no measure"; every value is also text.

// useDay writes a calendar day of the report (YYYY-MM-DD) in the viewer's date
// format, like every instant on the screen. The day has no zone to convert.
export function useDay(): (day: string) => string {
  const { locale } = useDatePrefs()
  return (day) => new Date(`${day}T00:00:00Z`).toLocaleDateString(locale, { day: '2-digit', month: '2-digit', timeZone: 'UTC' })
}

export type Bar = { key: string; label: ReactNode; title?: string; value: number; part?: number; text: string; tone?: 'danger' | 'faint'; seg?: string; dim?: boolean }

// Bars compares sizes: one line per item, label, bar and value. part is a
// darker stretch of the same bar (the used of the delivered).
// max sets one scale across lists; without it, the list's own largest.
export function Bars({ name, bars, max: scale }: { name: string; bars: Bar[]; max?: number }) {
  const max = scale ?? Math.max(...bars.map((b) => b.value), 1)
  const width = (v: number) => ({ width: `${(v / max) * 100}%` })
  return (
    <ul className="usage-bars" aria-label={name}>
      {bars.map((b) => (
        <li key={b.key} className={b.dim ? 'usage-bar-dim' : undefined}>
          <span className="usage-bar-label" title={b.title}>
            {b.label}
          </span>
          <span className="usage-bar-track" aria-hidden="true">
            {b.value > 0 && <span className={`usage-bar-fill${b.tone ? ` ${b.tone}` : ''}${b.seg ? ` ${b.seg}` : ''}`} style={width(b.value)} />}
            {!!b.part && <span className="usage-bar-part" style={width(b.part)} />}
          </span>
          <span className="usage-bar-value">{b.text}</span>
        </li>
      ))}
    </ul>
  )
}

// value null with measured true is a day with nothing to divide by.
export type DayPoint = { day: string; measured: boolean; value: number | null; text: string }

const W = 520
const H = 160
const LEFT = 44
const RIGHT = 14
const TOP = 18
const PLOT = 122
const BASE = TOP + PLOT
// Past this many days a label per column would collide.
const ALL_LABELS = 10

// scaleTop is the first round number at or above v, so the grid lines read as
// round values and never repeat the peak's own label.
export function scaleTop(v: number): number {
  const unit = 10 ** Math.floor(Math.log10(v))
  return unit * [1, 1.2, 1.6, 2, 3, 4, 5, 6, 8, 10].find((s) => s * unit >= v)!
}

export function DayColumns({ name, points, format, tone }: { name: string; points: DayPoint[]; format: (v: number) => string; tone?: 'danger' }) {
  const { t } = useT()
  const m = t.usage.charts
  const short = useDay()
  const n = points.length
  const slot = (W - LEFT - RIGHT) / Math.max(n, 1)
  const width = Math.min(slot * 0.7, 44)
  const valued = points.filter((p): p is DayPoint & { value: number } => p.value !== null)
  const top = scaleTop(Math.max(...valued.map((p) => p.value), 1))
  const y = (v: number) => BASE - (v / top) * PLOT
  const peak = valued.reduce((a, b) => (b.value > a.value ? b : a), valued[0])
  const last = valued[valued.length - 1]
  // The last value gives way when it would print over the peak's: the chart's
  // own sentence says it.
  const collides = last && last !== peak && (points.indexOf(last) - points.indexOf(peak)) * slot < 36 && y(last.value) - y(peak.value) < 12
  const labelled = (p: DayPoint) => n <= ALL_LABELS || p === peak || (p === last && !collides)
  // Each run of unmeasured days gets one "not measured" over it.
  const runs: { from: number; to: number }[] = []
  points.forEach((p, i) => {
    if (p.measured) return
    const run = runs[runs.length - 1]
    if (run && run.to === i) run.to = i + 1
    else runs.push({ from: i, to: i + 1 })
  })
  const label = valued.length
    ? m.dayLabel(name, short(valued[0].day), valued[0].text, short(last.day), last.text, peak.text, short(peak.day))
    : name
  return (
    <div className="usage-cols">
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={label}>
        {/* Half a call is no value to mark: an odd scale has no middle line. */}
        {(Number.isInteger(top / 2) ? [0, top / 2, top] : [0, top]).map((v) => (
          <g key={v}>
            <line className="usage-col-grid" x1={LEFT} x2={W - RIGHT} y1={y(v)} y2={y(v)} />
            <text className="usage-col-tick" x={LEFT - 6} y={y(v) + 4} textAnchor="end">
              {format(v)}
            </text>
          </g>
        ))}
        {points.map((p, i) => {
          const x = LEFT + i * slot
          const cx = x + slot / 2
          return (
            <g key={p.day}>
              <title>{`${short(p.day)}: ${p.text}`}</title>
              {!p.measured && <line className="usage-col-unmeasured" x1={x + 3} x2={x + slot - 3} y1={BASE - 1} y2={BASE - 1} />}
              {p.value !== null && (
                <>
                  <rect className={tone} x={cx - width / 2} y={y(p.value)} width={width} height={BASE - y(p.value)} />
                  {labelled(p) && (
                    <text className="usage-col-value" x={cx} y={y(p.value) - 5} textAnchor="middle">
                      {p.text}
                    </text>
                  )}
                </>
              )}
              {(n <= ALL_LABELS || (n - 1 - i) % 5 === 0) && (
                <text className="usage-col-day" x={cx} y={H - 4} textAnchor="middle">
                  {short(p.day)}
                </text>
              )}
            </g>
          )
        })}
        {runs.map((r) => {
          const w = (r.to - r.from) * slot
          return (
            // A run too narrow for the words sits above the columns.
            <text key={r.from} className="usage-col-none" x={Math.max(LEFT + 34, LEFT + r.from * slot + w / 2)} y={w >= 64 ? BASE - 8 : TOP + 8} textAnchor="middle">
              {m.unmeasured}
            </text>
          )
        })}
      </svg>
      <ul className="sr-only">
        {points.map((p) => (
          <li key={p.day}>{`${short(p.day)}: ${p.text}`}</li>
        ))}
      </ul>
    </div>
  )
}
