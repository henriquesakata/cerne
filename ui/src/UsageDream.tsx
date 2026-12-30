import type { DreamPass, DreamReport } from './api'
import { fmtTok } from './costFormat'
import { entityHref } from './entityRoute'
import { useInstant, useT } from './i18n'
import Detail from './UsageDetail'

// Bloco Dreaming de #/usage (F-0731): como cada passada se saiu. O que o
// evento não tem aparece como não medido, nunca como zero.
export default function DreamBlock({ dream }: { dream: DreamReport | null | undefined }) {
  const { t, lang } = useT()
  const instant = useInstant()
  if (!dream) return null
  const m = t.usage.dream
  const kind = (k: string) => (t.dream.kind as Record<string, string>)[k] ?? k
  const cost = (c: DreamPass['cost']) => {
    if (c.state === 'measured')
      return (
        <span title={c.old_sum ? t.costs.oldSum : undefined}>
          {fmtTok(c.weighted, lang)}
          {c.old_sum && '*'}
        </span>
      )
    if (c.state === 'unmeasured') return <span className="muted">{c.reason ? m.unmeasuredWhy(c.reason) : m.unmeasured}</span>
    const on = c.on ?? ''
    return (
      <span className="muted">
        {c.state === 'card' ? m.onCard : m.shared} <a href={entityHref(on) ?? '#/activity'}>{on}</a>
      </span>
    )
  }
  return (
    <Detail id="usage-dream" title={m.title} count={dream.passes.length}>
      {dream.passes.length === 0 ? (
        <p className="muted">{m.none}</p>
      ) : (
        <>
          <p>
            {dream.per_accepted === null ? m.perAcceptedNone : m.perAccepted(fmtTok(dream.per_accepted, lang))}
            {dream.cost_left_out > 0 && <span className="muted"> · {m.leftOut(dream.cost_left_out)}</span>}
          </p>
          {(dream.cost_old_sum || dream.passes.some((p) => p.cost.old_sum)) && <p className="muted">* {t.costs.oldSum}</p>}
          {dream.models_without_weights?.map((model) => (
            <p key={model} className="muted">{`${model} (${t.costs.noPrice})`}</p>
          ))}
          <div className="usage-scroll">
            <table className="manage-table" aria-label={m.passes}>
              <thead>
                <tr>
                  {m.cols.map((c, i) => (
                    <th key={c} className={i >= 3 && i <= 5 ? 'usage-num' : undefined}>
                      {c}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {dream.passes.map((p) => (
                  <tr key={`${p.at} ${p.type}`}>
                    <td className="usage-when">{instant(p.at, 'datetime')}</td>
                    <td>{m.types[p.type] ?? p.type}</td>
                    <td>{p.version || <span className="muted">{m.unmeasured}</span>}</td>
                    <td className="usage-num">{p.read}</td>
                    <td className="usage-num">{p.received}</td>
                    <td className="usage-num">
                      {p.queued}
                      {p.personal > 0 && <div className="muted">{m.personal(p.personal)}</div>}
                    </td>
                    <td>
                      {Object.entries(p.dropped).map(([reason, n]) => (
                        <div key={reason}>{`${m.dropped[reason] ?? reason}: ${n}`}</div>
                      ))}
                      {Object.keys(p.dropped).length === 0 && '—'}
                    </td>
                    <td className="usage-lines">
                      {p.accepted > 0 && <div>{m.accepted(p.accepted)}</div>}
                      {p.rejected > 0 && <div>{m.rejected(p.rejected)}</div>}
                      {p.open > 0 && <div className="muted">{m.open(p.open)}</div>}
                      {p.accepted + p.rejected + p.open === 0 && '—'}
                    </td>
                    <td>{cost(p.cost)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      {dream.rates.length > 0 && (
        <>
          <h3>{m.rates}</h3>
          <div className="usage-scroll">
            <table className="manage-table" aria-label={m.rates}>
              <thead>
                <tr>
                  {m.rateCols.map((c, i) => (
                    <th key={c} className={i > 0 ? 'usage-num' : undefined}>
                      {c}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {dream.rates.map((r) => (
                  <tr key={r.kind}>
                    <td>{kind(r.kind)}</td>
                    <td className="usage-num">{r.accepted}</td>
                    <td className="usage-num">{r.rejected}</td>
                    <td className="usage-num">{r.open}</td>
                    <td className="usage-num">{r.rate === null ? '—' : `${Math.round(r.rate * 100)}%`}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="muted">{m.rateNote}</p>
        </>
      )}
      {dream.reasons.length > 0 && (
        <>
          <h3>{m.reasons}</h3>
          <ul className="dash-list">
            {dream.reasons.map((r) => (
              <li key={r.n}>
                <span className="muted">{`#${r.n} ${kind(r.kind)}`}</span>
                <span>{r.reason}</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </Detail>
  )
}
