import {
  fetchProcessPerf,
  type ProcessMarker,
  type ProcessReport,
  type ProcessSide,
  type ReworkReport,
} from './api'
import { ModelWeightList } from './ModelWeightList'
import { labelRows, written } from './CostCharts'
import { useT, type Messages } from './i18n'
import { useLiveLoad } from './liveLoad'

// The process panel (F-0321, F-0690), in the Features tab of #/costs since
// F-0708: the weekly series, each change before and after, and the rework.

const DAY_MS = 24 * 60 * 60 * 1000

// fmtMtok renders weighted tokens in millions ("4,1 M").
function fmtMtok(v: number, lang: string): string {
  return `${(v / 1e6).toLocaleString(lang, { maximumFractionDigits: 1 })} M`
}

// fmtWhen renders an instant of a window, in UTC: windows cut by a marker
// hours away need the time, not only the day.
function fmtWhen(iso: string, lang: string): string {
  return `${new Date(iso).toLocaleString(lang, { timeZone: 'UTC', dateStyle: 'short', timeStyle: 'short' })} UTC`
}

// processReasonText builds the verdict's sentence from the code and the
// numeric fields — the verdict order lives in the server, never here. Every
// guard that decided is named with its interval (C17).
export function processReasonText(
  m: ProcessMarker,
  report: Pick<ProcessReport, 'min_sample' | 'guard_level'>,
  t: Messages,
  lang: string,
): string {
  const d = t.dashboard
  const R = d.processReason
  const num = (v: number) => v.toLocaleString(lang, { minimumFractionDigits: 2, maximumFractionDigits: 2 })
  const pp = (v: number) => {
    const n = Math.round(v * 100)
    return `${n > 0 ? '+' : ''}${n.toLocaleString(lang)}`
  }
  const level = (report.guard_level * 100).toLocaleString(lang, { maximumFractionDigits: 1 })
  const guardLine = (g: 'returned' | 'escaped') => {
    const ci = (g === 'returned' ? m.returned_diff_ci : m.escaped_diff_ci) ?? [0, 0]
    const diff =
      g === 'returned'
        ? m.after.returned_share - m.before.returned_share
        : (m.after.escaped_share ?? 0) - (m.before.escaped_share ?? 0)
    return d.processGuardLine(g === 'returned' ? d.processReturned : d.processEscaped, pp(diff), level, pp(ci[0]), pp(ci[1]))
  }
  const deciding = (v: 'melhorou' | 'piorou') =>
    (['returned', 'escaped'] as const)
      .filter((g) => m[g] === v)
      .map(guardLine)
      .join('; ')
  const ci = m.cost_ratio_ci ?? [0, 0]
  const ratio = m.after.median / m.before.median
  const pct = Math.round(Math.abs(ratio - 1) * 100)
  switch (m.code) {
    case 'small_sample':
      return R.small_sample(m.before.n, m.after.n, report.min_sample)
    case 'window_cut': {
      const cut = m.cut_side ?? 'after'
      const s = m[cut]
      return R.window_cut(d.processSideName[cut], s.cut_by ?? '', fmtWhen(s.from, lang), fmtWhen(s.to, lang), s.n)
    }
    case 'within_noise':
      return R.within_noise(num(ci[0]), num(ci[1]), m.before.n, m.after.n)
    case 'cost':
      return R.cost(num(ratio), num(ci[0]), num(ci[1]), ratio < 1 ? d.processDown : d.processUp, pct)
    case 'quality_guard':
      return R.quality_guard(deciding('piorou'), num(ratio), num(ci[0]), num(ci[1]))
    case 'quality_worse_cost_flat':
      return R.quality_worse_cost_flat(deciding('piorou'))
    case 'quality_better_cost_flat':
      return R.quality_better_cost_flat(deciding('melhorou'))
    case 'cost_and_quality_worse':
      return R.cost_and_quality_worse(pct, deciding('piorou'))
  }
}

// unguardedText qualifies a melhorou whose guards were not both evaluated
// (C9): it must not read like a guarded one.
export function unguardedText(m: ProcessMarker, t: Messages): string {
  if (m.verdict !== 'melhorou' || m.guarded) return ''
  const lack = [
    m.returned === 'inconclusivo' && t.dashboard.processLackReturned,
    m.escaped === 'pending' && t.dashboard.processLackEscaped,
  ].filter(Boolean)
  return ` ${t.dashboard.processUnguarded(lack.join(', '))}`
}

// ProcessSideCell: the side's headline in the summary and crit. 8's numbers
// behind it (C4) — window, raw-counter medians, coverage (C5), returned and
// escaped shares (the latter pending while young, C10), exclusions (C13).
export function ProcessSideCell({ side }: { side: ProcessSide }) {
  const { t, lang } = useT()
  const d = t.dashboard
  const count = (v: number) => v.toLocaleString(lang, { maximumFractionDigits: 0 })
  const pct = (v: number) => `${Math.round(v * 100).toLocaleString(lang)}%`
  const raw = side.raw_median
  return (
    <>
      <details className="dash-process-side">
        <summary>
          {d.processSideSummary(side.n, side.delivered)}
          {side.n > 0 &&
            ` · ${fmtMtok(side.median, lang)} (p25 ${fmtMtok(side.p25, lang)} – p75 ${fmtMtok(side.p75, lang)})`}
        </summary>
        <dl>
          <dt>{d.processWindow}</dt>
          <dd>{`${fmtWhen(side.from, lang)} → ${fmtWhen(side.to, lang)}`}</dd>
          {side.n > 0 && (
            <>
              <dt>{d.processRaw}</dt>
              <dd>{d.processRawLine(count(raw.input), count(raw.cache_creation), count(raw.cache_read), count(raw.output))}</dd>
              <dt>{d.processCoverage}</dt>
              <dd>
                {d.processCoverageLine(fmtMtok(side.unattributed_median, lang), pct(side.coverage))}
                {side.unattributed_old_sum && <p className="muted">{d.processOldCoverage}</p>}
              </dd>
              <dt>{d.processReturned}</dt>
              <dd>{d.processReturnedLine(pct(side.returned_share), side.with_gauntlet)}</dd>
              <dt>{d.processEscaped}</dt>
              <dd>{side.escaped_share === null ? d.processGuards.pending : pct(side.escaped_share)}</dd>
            </>
          )}
          <dt>{d.processExcludedSide}</dt>
          <dd>{d.processExcludedSideLine(side.excluded_no_cost, side.excluded_epic, side.excluded_no_gauntlet)}</dd>
        </dl>
      </details>
      {side.cut_by && (
        <>
          <br />
          <span className="muted">{t.dashboard.processCut(side.cut_by)}</span>
        </>
      )}
    </>
  )
}

// SeriesData is what the weekly series draws: the process panel's, or the
// dashboard's own copy of it (F-0708).
export type SeriesData = { weeks: ProcessReport['weeks']; markers: { id: string; at: string }[] }

// ProcessSeries: a weekly median per dot (no polyline — a week without a
// delivery is not emitted, and a line would bridge the gap) and one dashed
// line per marker, on a linear time axis with a y scale. Close markers get
// their own label rows so they never overlap (C17). Inline SVG, no chart
// dependency; the same values are in the weekly table, reachable without hover.
export function ProcessSeries({
  report,
  minSample,
  width = 640,
  format,
  partial = () => false,
}: {
  report: SeriesData
  minSample: number // a week with fewer cards says so (F-0786)
  width?: number
  format?: (v: number) => string
  partial?: (start: number) => boolean // the week is not over yet
}) {
  const { t, lang } = useT()
  const fmt = format ?? ((v: number) => fmtMtok(v, lang))
  const W = width
  const LEFT = 56
  const RIGHT = 16
  const CHAR = 6 // about one character of the 12px labels
  const ROW = 14
  const PLOT = 140
  const weekStart = report.weeks.map((w) => Date.parse(w.start))
  const markerAt = report.markers.map((m) => Date.parse(m.at))
  const lo = Math.min(...weekStart, ...markerAt)
  const hi = Math.max(...weekStart.map((s) => s + 7 * DAY_MS), ...markerAt)
  const x = (ms: number) => LEFT + ((ms - lo) / Math.max(hi - lo, 1)) * (W - LEFT - RIGHT)
  const rowOf = labelRows(markerAt.map(x), report.markers.map((m) => m.id))
  const TOP = 20 + ROW * (Math.max(...rowOf, 0) + 1) // the change labels, then the tallest week's value
  const top = Math.max(...report.weeks.map((w) => w.median), 1)
  const y = (v: number) => TOP + PLOT - (v / top) * PLOT
  const weeks = report.weeks
  const cx = (i: number) => x(weekStart[i] + 3.5 * DAY_MS)
  const slot = x(lo + 7 * DAY_MS) - x(lo)
  // the lines under each week's name: "partial", and the count of a week with few cards
  const under = weeks.map((w, i) => {
    const lines = [...(partial(weekStart[i]) ? [t.costs.charts.partial] : []), ...(w.n < minSample ? [t.dashboard.weekCards(w.n)] : [])]
    const one = lines.join(' · ')
    // one line when it stays clear of the neighbour's count; the edge is farther than that
    return lines.length > 1 && (one.length * CHAR) / 2 <= slot - 24 ? [one] : lines
  })
  const stacked = under.some((lines, i) => lines.length > 1 && written(i, weeks.length, slot))
  const H = TOP + PLOT + (stacked ? 50 : 36) // the drawing grows down only
  // a week with no delivery breaks the line: nothing was measured there
  const runs: number[][] = []
  weekStart.forEach((s, i) => {
    if (i > 0 && s - weekStart[i - 1] <= 7 * DAY_MS) runs[runs.length - 1].push(i)
    else runs.push([i])
  })
  const label = t.dashboard.processSeriesLabel(
    weeks.length,
    `${weeks[0].week} (${fmt(weeks[0].median)})`,
    `${weeks[weeks.length - 1].week} (${fmt(weeks[weeks.length - 1].median)})`,
    report.markers.map((m) => m.id).join(', '),
  )
  return (
    <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={label}>
      {[0, top / 2, top].map((v) => (
        <g key={v}>
          <line className="tick" x1={LEFT} x2={W - RIGHT} y1={y(v)} y2={y(v)} />
          <text className="tick-label" x={LEFT - 6} y={y(v) + 4} textAnchor="end">
            {fmt(v)}
          </text>
        </g>
      ))}
      <line className="axis" x1={LEFT} x2={LEFT} y1={TOP} y2={TOP + PLOT} />
      {report.markers.map((m, i) => (
        <g key={m.id}>
          <line x1={x(markerAt[i])} x2={x(markerAt[i])} y1={TOP} y2={TOP + PLOT} strokeDasharray="4 3" />
          <text x={x(markerAt[i]) + 3} y={8 + ROW * rowOf[i] + 10}>
            {m.id}
          </text>
        </g>
      ))}
      {runs
        .filter((run) => run.length > 1)
        .map((run) => (
          <path key={run[0]} className="series-line" d={run.map((i, k) => `${k === 0 ? 'M' : 'L'}${cx(i)} ${y(weeks[i].median)}`).join('')} />
        ))}
      {weeks.map((w, i) => (
        <g key={w.week}>
          <circle className={w.n < minSample ? 'few' : undefined} cx={cx(i)} cy={y(w.median)} r={4}>
            <title>{t.dashboard.processWeek(w.week, fmt(w.median), w.n, w.n < minSample)}</title>
          </circle>
          {written(i, weeks.length, slot) && (
            <>
              <text className="costs-week-total" x={cx(i)} y={y(w.median) - 9} textAnchor="middle">
                {fmt(w.median)}
              </text>
              <text x={cx(i)} y={TOP + PLOT + 16} textAnchor="middle">
                {w.week.slice(5)}
              </text>
              {under[i].map((line, k) => (
                <text key={line} className={w.n < minSample ? 'few' : undefined} x={cx(i)} y={TOP + PLOT + 30 + 14 * k} textAnchor="middle">
                  {line}
                </text>
              ))}
            </>
          )}
        </g>
      ))}
    </svg>
  )
}

// ReworkBlock (F-0690): retrabalho do ciclo por entrega, à parte do custo —
// série semanal, cortes por nível e faceta, as 10 com mais retrabalho. As
// últimas semanas ficam à vista; as anteriores, recolhidas como a tabela
// semanal de custo acima.
const reworkRecentWeeks = 8

export function ReworkBlock({ rework }: { rework: ReworkReport }) {
  const { t, lang } = useT()
  const d = t.dashboard
  const pct = (v: number) => `${Math.round(v * 100)}%`
  const num = (v: number) => v.toLocaleString(lang, { maximumFractionDigits: 1 })
  const weekTable = (weeks: ReworkReport['weeks'], caption?: string) => (
    <div className="dash-process-scroll">
      <table>
        {caption && <caption>{caption}</caption>}
        <thead>
          <tr>
            <th>{d.reworkCols.week}</th>
            <th>{d.reworkCols.n}</th>
            <th>{d.reworkCols.median}</th>
            <th>{d.reworkCols.share}</th>
          </tr>
        </thead>
        <tbody>
          {weeks.map((w) => (
            <tr key={w.week}>
              <td>{w.week}</td>
              <td>{w.n}</td>
              <td>{num(w.median)}</td>
              <td>{pct(w.share)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
  const cutTable = (title: string, cuts: ReworkReport['levels'], label: (key: string) => string) =>
    cuts.length > 0 && (
      <div className="dash-process-scroll">
        <table>
          <caption>{title}</caption>
          <thead>
            <tr>
              <th>{d.reworkCols.key}</th>
              <th>{d.reworkCols.n}</th>
              <th>{d.reworkCols.median}</th>
              <th>{d.reworkCols.share}</th>
            </tr>
          </thead>
          <tbody>
            {cuts.map((c) => (
              <tr key={c.key}>
                <td>{label(c.key)}</td>
                <td>{c.n}</td>
                <td>{num(c.median)}</td>
                <td>{pct(c.share)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    )
  const recent = rework.weeks.slice(-reworkRecentWeeks)
  const older = rework.weeks.slice(0, -reworkRecentWeeks)
  return (
    <section className="dash-process-rework">
      <h3>{d.reworkTitle}</h3>
      {rework.weeks.length === 0 ? (
        <p className="muted">{d.reworkEmpty}</p>
      ) : (
        <>
          <div className="dash-process-rework-cuts">
            <div>
              {weekTable(recent, d.reworkByWeek)}
              {older.length > 0 && (
                <details className="dash-process-weeks">
                  <summary>{d.reworkOlderWeeks(older.length)}</summary>
                  {weekTable(older)}
                </details>
              )}
            </div>
            {cutTable(d.reworkByLevel(rework.top_weeks), rework.levels, (k) => (k === 'none' ? d.reworkNone : (t.costs.levels[k] ?? k)))}
            {cutTable(d.reworkByFacet(rework.top_weeks), rework.facets, (k) => (k === 'none' ? d.reworkNoFacet : k))}
          </div>
          <h4>{d.reworkTop(rework.top_weeks)}</h4>
          {rework.top.length === 0 ? (
            <p className="muted">{d.reworkTopEmpty}</p>
          ) : (
            <ol className="dash-process-rework-top">
              {rework.top.map((e) => (
                <li key={e.id}>
                  <a className="dash-link" href={`#/f/${encodeURIComponent(e.id)}`}>
                    {e.id}
                  </a>{' '}
                  · <strong>{d.reworkTopTotal(e.total)}</strong>{' '}
                  <span className="muted">
                    —{' '}
                    {(
                      [
                        ['spec', e.amendments.spec],
                        ['plan', e.amendments.plan],
                        ['result', e.amendments.result],
                        ['other', e.amendments.other],
                        ['reverts', e.reverts],
                        ['renewed', e.renewed],
                      ] as const
                    )
                      .filter(([, n]) => (n ?? 0) > 0)
                      .map(([k, n]) => `${d.reworkParts[k]} ${n}`)
                      .join(' · ')}
                  </span>
                </li>
              ))}
            </ol>
          )}
        </>
      )}
      {rework.excluded_no_cycle > 0 && <p className="muted">{d.reworkNoCycle(rework.excluded_no_cycle)}</p>}
    </section>
  )
}

// ProcessSeriesBlock: the whole history's weekly median, drawn and in a table.
export function ProcessSeriesBlock({ data }: { data: ProcessReport }) {
  const { t, lang } = useT()
  return (
    <>
          {data.weeks.length === 0 ? (
            <p className="muted">{t.dashboard.processEmpty}</p>
          ) : (
            <>
              <div className="dash-process-scroll">
                <ProcessSeries report={data} minSample={data.min_sample} />
              </div>
              <details className="dash-process-weeks">
                <summary>{t.dashboard.processWeeksTable}</summary>
                <div className="dash-process-scroll">
                  <table>
                    <thead>
                      <tr>
                        <th>{t.dashboard.processWeekCols.week}</th>
                        <th>{t.dashboard.processWeekCols.median}</th>
                        <th>{t.dashboard.processWeekCols.n}</th>
                        <th>{t.dashboard.processWeekCols.delivered}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {data.weeks.map((w) => (
                        <tr key={w.week}>
                          <td>{w.week}</td>
                          <td>{fmtMtok(w.median, lang)}</td>
                          <td>{w.n}</td>
                          <td>{w.delivered}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </details>
            </>
          )}
          <p className="muted">{t.dashboard.processScope}</p>
          {/* the formula speaks for the weekly series; each marker says its own (F-0776) */}
          {data.old_sum && <p className="muted">{t.dashboard.processOldFormula}</p>}
          {(!data.old_sum || data.markers.some((m) => !m.old_sum)) && <ModelWeightList list={data.model_weights} />}
    </>
  )
}

// ProcessChanges: every process change before and after, with its verdict, and
// what the panel leaves out. Without a stamped cost, the reason in their place.
export function ProcessChanges({ data }: { data: ProcessReport }) {
  const { t, lang } = useT()
  const cols = t.dashboard.processCols
  const guards = (m: ProcessMarker) =>
    [
      m.returned && `${t.dashboard.processReturned}: ${t.dashboard.processGuards[m.returned]}`,
      m.escaped && `${t.dashboard.processEscaped}: ${t.dashboard.processGuards[m.escaped]}`,
    ]
      .filter(Boolean)
      .join(' · ') || '—'
  return (
    <>
          {data.markers.length === 0 ? (
            <p className="muted">{t.dashboard.processNoMarkers}</p>
          ) : (
            <div className="dash-process-scroll">
              <table>
                <thead>
                  <tr>
                    <th>{cols.marker}</th>
                    <th>{cols.before}</th>
                    <th>{cols.after}</th>
                    <th>{cols.guard}</th>
                    <th>{cols.verdict}</th>
                  </tr>
                </thead>
                <tbody>
                  {data.markers.map((m) => (
                    <tr key={m.id}>
                      <td>
                        <strong>{m.id}</strong>
                        <br />
                        <span className="muted">
                          {new Date(m.at).toLocaleDateString(lang, { timeZone: 'UTC' })} · {m.title}
                        </span>
                      </td>
                      <td>
                        <ProcessSideCell side={m.before} />
                      </td>
                      <td>
                        <ProcessSideCell side={m.after} />
                      </td>
                      <td>{guards(m)}</td>
                      <td>
                        <strong>
                          {t.dashboard.processVerdicts[m.verdict]}
                          {unguardedText(m, t)}
                        </strong>
                        <br />
                        {processReasonText(m, data, t, lang)}
                  {m.old_sum && <p className="muted">{t.costs.oldSum}</p>}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <p className="muted">
            {t.dashboard.processExcluded(data.excluded_no_cost, data.excluded_epic, data.excluded_no_gauntlet)}
          </p>
    </>
  )
}

// ProcessPerfPanel is the three sections at once, with their own fetch.
export default function ProcessPerfPanel() {
  const { t } = useT()
  const { data, error } = useLiveLoad(fetchProcessPerf)
  if (!data) return error ? <p className="form-error">{t.dashboard.cardError}</p> : null
  return (
    <div className="dash-process">
      <ProcessSeriesBlock data={data} />
      <ProcessChanges data={data} />
      <ReworkBlock rework={data.rework} />
    </div>
  )
}
