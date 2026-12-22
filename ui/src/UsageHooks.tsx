import { type HookStat, type UsageReport } from './api'
import { useInstant, useT } from './i18n'
import Detail from './UsageDetail'

// O que o cerne põe no prompt (F-0668): quanto texto cada hook entregou ao
// agente por sessão, em bytes. As partes do início de sessão ficam logo abaixo
// dele: é o bloco que entra em toda sessão e o que mais cresce com o projeto.
// useBytes writes a size: bytes below 1000, kB (base 1000) above with one
// decimal always, so a column of kB lines up on the decimal mark.
export function useBytes() {
  const { lang } = useT()
  const kB = new Intl.NumberFormat(lang, { minimumFractionDigits: 1, maximumFractionDigits: 1 })
  return (n: number) => (n < 1000 ? `${n} B` : `${kB.format(n / 1000)} kB`)
}

export default function HooksBlock({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const instant = useInstant()
  const h = rep.hooks
  const m = t.usage.hooks
  const size = useBytes()
  const row = (s: HookStat, label: string, part = false) => (
    <tr key={(part ? 'part-' : '') + s.name} className={part ? 'usage-part' : undefined}>
      <td>{label}</td>
      <td className="usage-num">{s.sessions}</td>
      <td className="usage-num">{size(s.median)}</td>
      <td className="usage-num">{size(s.max)}</td>
      <td className="usage-num">{size(s.total)}</td>
    </tr>
  )
  return (
    <Detail id="usage-hooks" title={m.title} count={h.hooks.length}>
      <p className="muted">{h.log_since === null ? m.noLog : m.since(instant(h.log_since, 'datetime'))}</p>
      {h.hooks.length === 0 ? (
        <p className="muted">{m.none}</p>
      ) : (
        <>
          <p>{m.summary(h.sessions, size(h.median), size(h.max), size(h.total))}</p>
          <div className="usage-scroll">
            <table className="manage-table" aria-labelledby="usage-hooks">
              <thead>
                <tr>
                  <th>{m.colHook}</th>
                  <th className="usage-num">{m.colSessions}</th>
                  <th className="usage-num">{m.colMedian}</th>
                  <th className="usage-num">{m.colMax}</th>
                  <th className="usage-num">{m.colTotal}</th>
                </tr>
              </thead>
              <tbody>
                {h.hooks.flatMap((s) => [
                  row(s, m.names[s.name] ?? s.name),
                  ...(s.name === 'session-start' ? h.parts.map((p) => row(p, m.parts[p.name] ?? p.name, true)) : []),
                ])}
              </tbody>
            </table>
          </div>
          {h.no_session > 0 && <p className="muted">{m.noSession(h.no_session)}</p>}
        </>
      )}
      <p className="muted">{m.limit}</p>
    </Detail>
  )
}
