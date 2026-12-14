import { useId } from 'react'
import { fetchWorkCosts, type WorkCostRow } from './api'
import { fmtDur, fmtTok } from './costFormat'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { useInstant, useT } from './i18n'

// Aba Trabalhos da tela de custos (F-0614): os W- fechados no período com o
// custo que o `work done` gravou. Só lê o gravado — nunca uma transcrição.

export default function WorkCostsBody({
  params,
  onPeriod,
}: {
  params: URLSearchParams
  onPeriod: (key: 'since' | 'until', value: string) => void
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
  if (r === null) return <LoadPending load={load} message={t.costs.works.loadError} />
  const when = (s: string) => instant(s, 'datetime') || s // browser time zone unless the viewer chose another
  const dur = (row: WorkCostRow) => (row.active_seconds == null ? '—' : fmtDur(row.active_seconds))
  return (
    <>
      <LoadNotice load={load} />
      <fieldset className="costs-filters">
        <legend>{t.costs.filters}</legend>
        <div className="costs-filter-grid">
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
        {r.works.length > 0 && <p>{t.costs.works.total(fmtTok(r.weighted, lang), fmtTok(r.tokens, lang), fmtDur(r.active_seconds))}</p>}
      </div>
      {r.works.length === 0 ? (
        <p className="muted">{t.costs.works.empty}</p>
      ) : (
        <div className="dash-process-scroll">
          <table aria-label={t.costs.works.table}>
            <thead>
              <tr>
                <th>{t.costs.works.cols.title}</th>
                <th>{t.costs.works.cols.actor}</th>
                <th>{t.costs.works.cols.start}</th>
                <th>{t.costs.works.cols.end}</th>
                <th>{t.costs.works.cols.state}</th>
                <th className="num">{t.costs.works.cols.active}</th>
                <th className="num">{t.costs.works.cols.weighted}</th>
                <th className="num">{t.costs.works.cols.tokens}</th>
                <th>{t.costs.works.cols.refs}</th>
              </tr>
            </thead>
            <tbody>
              {r.works.map((w) => (
                <tr key={w.id}>
                  <td>
                    <code>{w.id}</code> {w.title}
                  </td>
                  <td>{w.actor}</td>
                  <td>{when(w.started_at)}</td>
                  <td>{when(w.ended_at)}</td>
                  <td>{t.costs.works.states[w.state] ?? w.state}</td>
                  <td className="num">{dur(w)}</td>
                  {w.unmeasured ? (
                    <td className="num muted">{t.costs.works.unmeasured(w.unmeasured)}</td>
                  ) : (
                    <td className="num">{fmtTok(w.weighted, lang)}</td>
                  )}
                  <td className="num">{w.unmeasured ? '—' : fmtTok(w.tokens, lang)}</td>
                  <td>{w.refs.join(', ')}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}
