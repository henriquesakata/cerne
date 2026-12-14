import { Fragment, useId } from 'react'
import { fetchWorkCosts, type WorkCostRow } from './api'
import { fmtDur, fmtTok } from './costFormat'
import { entityHref } from './entityRoute'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { useInstant, useT } from './i18n'
import { instantMs, pageRows, Pager, sortRows, useSortPage } from './sortPage'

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
        <p>{t.costs.works.coverage(r.closed, r.measured)}</p>
      </div>
      {r.works.length === 0 ? (
        <p className="muted">{t.costs.works.empty}</p>
      ) : (
        <>
          <dl className="costs-top costs-sums" role="group" aria-label={t.costs.works.totals}>
            <div>
              <dt>{t.costs.works.cols.weighted}</dt>
              <dd>{fmtTok(r.weighted, lang)}</dd>
            </div>
            <div>
              <dt>{t.costs.works.cols.tokens}</dt>
              <dd>{fmtTok(r.tokens, lang)}</dd>
            </div>
            <div>
              <dt>{t.costs.works.cols.active}</dt>
              <dd>{fmtDur(r.active_seconds)}</dd>
            </div>
          </dl>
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
                        {w.refs.length === 0
                          ? '—'
                          : w.refs.map((ref, i) => {
                              // A kind with no page of its own (a W-, say) is text, not a dead link.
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
                            })}
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <Pager page={page} pages={pages} total={sorted.length} onPage={onPage} />
        </>
      )}
    </>
  )
}
