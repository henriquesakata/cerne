import { Fragment, useId } from 'react'
import { fetchWorkCosts, type WorkCostRow, type WorkCostsReport } from './api'
import { WeekColumns } from './CostCharts'
import { fmtDur, fmtShare, fmtTok } from './costFormat'
import { median, modelSeg, weekSpend } from './costStats'
import { entityHref } from './entityRoute'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { useInstant, useT } from './i18n'
import { instantMs, pageRows, Pager, sortRows, useSortPage } from './sortPage'
import { Bars, type Bar } from './UsageCharts'
import Detail from './UsageDetail'

// Aba Trabalhos da tela de custos (F-0614): os W- fechados no período com o
// custo que o `work done` gravou. Só lê o gravado — nunca uma transcrição.

type Col = 'id' | 'title' | 'state' | 'weighted' | 'tokens' | 'active' | 'actor' | 'start' | 'end'
const COLS: { key: Col; num?: boolean; value: (w: WorkCostRow, state: string) => string | number | null }[] = [
  { key: 'id', value: (w) => w.id },
  { key: 'title', value: (w) => w.title },
  { key: 'state', value: (_, state) => state },
  { key: 'weighted', num: true, value: (w) => (w.unmeasured ? null : w.weighted) },
  { key: 'tokens', num: true, value: (w) => (w.unmeasured ? null : w.tokens) },
  { key: 'active', num: true, value: (w) => w.active_seconds },
  { key: 'start', value: (w) => instantMs(w.started_at) },
  { key: 'end', value: (w) => instantMs(w.ended_at) },
  { key: 'actor', value: (w) => w.actor },
]
const KEYS = COLS.map((c) => c.key)

// Refs writes the cards a work is linked to; a kind with no page of its own (a
// W-, say) is text, not a dead link.
function Refs({ refs }: { refs: string[] }) {
  return refs.map((ref, i) => {
    const href = entityHref(ref)
    return (
      <Fragment key={ref}>
        {i > 0 && ', '}
        {href ? (
          <a className="work-ref" href={href}>
            {ref}
          </a>
        ) : (
          <span className="work-ref">{ref}</span>
        )}
      </Fragment>
    )
  })
}

const TOP_WORKS = 5

// Charts are the tab's indicators and charts (F-0706), over the measured works
// only: one with no measure has no number to add.
function Charts({ r }: { r: WorkCostsReport }) {
  const { t, lang } = useT()
  const m = t.costs.works
  const measured = r.works.filter((w) => !w.unmeasured)
  const costliest = [...measured].sort((a, b) => b.weighted - a.weighted || a.id.localeCompare(b.id))
  const share = (v: number) => (r.weighted > 0 ? fmtShare(v / r.weighted) : '—')
  // An older server sends no split at all: the weeks stay whole and nothing is
  // said about models. A work with no split, from this one, is unknown.
  const older = measured.every((w) => w.weighted_by_model === undefined)
  const split = (w: WorkCostRow): Record<string, number> =>
    older ? {} : Object.keys(w.weighted_by_model ?? {}).length ? w.weighted_by_model! : { unknown: w.weighted }
  const byModel: Record<string, number> = {}
  for (const w of measured) for (const [model, v] of Object.entries(split(w))) byModel[model] = (byModel[model] ?? 0) + v
  const models = Object.keys(byModel).sort((a, b) => byModel[b] - byModel[a] || a.localeCompare(b))
  const seg = modelSeg(r.models ?? [])
  const name = (model: string) => (model === 'unknown' ? t.costs.unknownValue : model)
  const weekTitle = older ? m.weekWhole : m.week
  const top: Bar[] = costliest.slice(0, TOP_WORKS).map((w) => ({
    key: w.id,
    title: `${w.id} ${w.title}`,
    label: (
      <>
        <span className="costs-work-title">{`${w.id} ${w.title}`}</span>
        {w.refs.length > 0 && (
          <span className="costs-work-refs">
            <Refs refs={w.refs} />
          </span>
        )}
      </>
    ),
    value: w.weighted,
    text: `${fmtTok(w.weighted, lang)} · ${share(w.weighted)}`,
  }))
  const modelBars: Bar[] = models.map((model) => ({
    key: model,
    label: name(model),
    title: name(model),
    value: byModel[model],
    text: `${fmtTok(byModel[model], lang)} · ${share(byModel[model])}`,
    seg: seg(model),
  }))
  return (
    <>
      <dl className="costs-top costs-sums" role="group" aria-label={m.totals}>
        {[
          [m.kpi.spend, fmtTok(r.weighted, lang)],
          [m.kpi.median, fmtTok(median(measured.map((w) => w.weighted)), lang)],
          [m.kpi.top, share(costliest[0]?.weighted ?? 0)],
          [m.kpi.active, fmtDur(r.active_seconds)],
        ].map(([label, value]) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      <section>
        <h2>{weekTitle}</h2>
        <WeekColumns
          weeks={weekSpend(measured, { date: (w) => w.ended_at, parts: split })}
          total={r.weighted}
          since={r.since}
          until={r.until}
          order={(a, b) => models.indexOf(a) - models.indexOf(b)}
          name={name}
          seg={seg}
          whole="costs-seg-unknown"
          label={(weeks) => m.weekLabel(weekTitle, fmtTok(r.weighted, lang), weeks)}
          partsName={m.weekModels}
          weeksName={m.weekList}
        />
      </section>
      <div className="costs-bars-grid">
        <section>
          <h2>{m.top}</h2>
          <Bars name={m.top} bars={top} />
        </section>
        <section>
          <h2>{m.models}</h2>
          {older ? <p className="muted">{m.noModels}</p> : <Bars name={m.models} bars={modelBars} />}
        </section>
      </div>
    </>
  )
}

export default function WorkCostsBody({
  params,
  onPeriod,
  onParams,
}: {
  params: URLSearchParams
  onPeriod: (key: 'since' | 'until', value: string) => void
  onParams: (patch: Record<string, string>) => void
}) {
  const { t, lang } = useT()
  const instant = useInstant()
  const id = useId()
  // O servidor só conhece o período; a aba nunca manda os filtros de feature.
  const p = new URLSearchParams()
  for (const k of ['since', 'until'] as const) {
    const v = params.get(k)
    if (v) p.set(k, v)
  }
  const query = p.toString()
  const load = useLiveLoad(() => fetchWorkCosts(query), [query])
  const r = load.data
  const { sort, page: want, onSort, onPage, topRef } = useSortPage<Col>(params, onParams, { key: 'end', dir: 'desc' }, KEYS)
  if (r === null) return <LoadPending load={load} message={t.costs.works.loadError} />
  const when = (iso: string) => (
    // browser time zone unless the viewer chose another; the whole instant on hover
    <time dateTime={iso} title={instant(iso, 'full')}>
      {instant(iso, 'datetime') || iso}
    </time>
  )
  const dur = (row: WorkCostRow) => (row.active_seconds == null ? '—' : fmtDur(row.active_seconds))
  // A Refs column empty on every row says nothing: it only appears when some work has one.
  const col = COLS.find((c) => c.key === sort.key)!
  const sorted = sortRows(r.works, (w) => col.value(w, t.costs.works.states[w.state] ?? w.state), sort.dir, (w) => w.id)
  const { rows, page, pages } = pageRows(sorted, want)
  const refs = r.works.some((w) => w.refs.length > 0)
  return (
    <>
      <LoadNotice load={load} />
      <fieldset className="costs-filters">
        <legend>{t.costs.filters}</legend>
        {/* auto-fill: the two dates keep the width and place they have on the Features tab */}
        <div className="costs-filter-grid costs-period">
          {(['since', 'until'] as const).map((k) => (
            <div key={k} className="costs-field">
              <label htmlFor={`${id}-${k}`}>{t.costs[k]}</label>
              <input id={`${id}-${k}`} type="date" value={params.get(k) ?? r[k]} onChange={(e) => onPeriod(k, e.target.value)} />
            </div>
          ))}
        </div>
      </fieldset>
      <div className="costs-context">
        {/* closed with nothing measured (F-0706): one sentence stands for the coverage and the charts */}
        {r.closed > 0 && r.measured === 0 ? (
          <p>{t.costs.works.none(r.closed)}</p>
        ) : (
          <p>
            {t.costs.works.coverage(r.closed, r.measured)}
            {r.closed > r.measured && <span> · {t.costs.works.unmeasuredCount(r.closed - r.measured)}</span>}
          </p>
        )}
      </div>
      {r.closed === 0 && <p className="muted">{t.costs.works.empty}</p>}
      {r.measured > 0 && <Charts r={r} />}
      {r.works.length > 0 && (
        <Detail title={t.costs.works.all} count={r.works.length} openOn={params.has('sort') || params.has('page')}>
          {r.measured > 0 && <p className="muted">{t.costs.works.rawTokens(fmtTok(r.tokens, lang))}</p>}
          {/* The Features tab's ledger table: id, title, then the numbers; when and who last, so a
              narrow window scrolls past metadata, never past the cost. When comes before who: the
              table opens sorted by Fim, and a long actor would push that column out of view (F-0616). */}
          <div className="dash-process-scroll costs-works" ref={topRef} tabIndex={-1}>
            <table className="costs-features" aria-label={t.costs.works.table}>
              <thead>
                <tr>
                  {COLS.map((c) => (
                    <th key={c.key} className={c.num ? 'num' : undefined} aria-sort={sort.key === c.key ? (sort.dir === 'desc' ? 'descending' : 'ascending') : 'none'}>
                      <button type="button" className="costs-sort" onClick={() => onSort(c.key)}>
                        {t.costs.works.cols[c.key]}
                      </button>
                    </th>
                  ))}
                  {refs && <th>{t.costs.works.cols.refs}</th>}
                </tr>
              </thead>
              <tbody>
                {rows.map((w) => (
                  <tr key={w.id}>
                    <td className="costs-id">{w.id}</td>
                    <td className="costs-title">{w.title}</td>
                    <td className="costs-level">
                      {/* the chip the work wears on Activity: done in green, abandoned struck */}
                      <span className={w.state === 'done' ? 'chip chip-done' : 'chip chip-obsolete'}>
                        {t.costs.works.states[w.state] ?? w.state}
                      </span>
                    </td>
                    {w.unmeasured ? (
                      // the reason covers both token columns it explains, and wraps there
                      <td className="num muted costs-unmeasured" colSpan={2}>
                        {t.costs.works.unmeasured(w.unmeasured)}
                      </td>
                    ) : (
                      <>
                        <td className="num">{fmtTok(w.weighted, lang)}</td>
                        <td className="num">{fmtTok(w.tokens, lang)}</td>
                      </>
                    )}
                    <td className="num">{dur(w)}</td>
                    <td className="costs-meta">{when(w.started_at)}</td>
                    <td className="costs-meta">{when(w.ended_at)}</td>
                    <td className="costs-meta">{w.actor}</td>
                    {refs && (
                      <td className="costs-refs">
                        {w.refs.length === 0 ? '—' : <Refs refs={w.refs} />}
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <Pager page={page} pages={pages} total={sorted.length} onPage={onPage} />
        </Detail>
      )}
    </>
  )
}
