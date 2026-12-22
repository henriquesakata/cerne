import type { UsageReport } from './api'
import { useInstant, useT } from './i18n'
import Detail from './UsageDetail'
import { withCode } from './withCode'

// O bloco Ferramentas de #/usage (F-0684): por agente (main ou o tipo do
// subagente), as chamadas de ferramenta do período, as falhas, as sessões em
// que apareceu e as 10 ferramentas mais chamadas; o resto vem somado.
export default function ToolsBlock({ rep }: { rep: UsageReport }) {
  const { t, lang } = useT()
  const instant = useInstant()
  const num = (n: number) => new Intl.NumberFormat(lang).format(n)
  const m = t.usage.tools
  const st = rep.tools ?? { agents: [], log_since: null } // a report from an older build has no tools
  const agents = st.agents ?? []
  return (
    <Detail id="usage-tools" title={m.title} count={agents.length}>
      <p className="muted">{st.log_since === null ? withCode(m.noLog) : m.since(instant(st.log_since, 'datetime'))}</p>
      {st.log_since !== null && agents.length === 0 && <p className="muted">{m.empty(rep.days)}</p>}
      {agents.length > 0 && (
        <div className="usage-pair">
          {agents.map((a) => (
            <div key={a.agent}>
              <h3>
                <code>{a.agent}</code>
              </h3>
              <p className="muted">{m.summary(a.calls, a.failed, a.sessions, num)}</p>
              <div className="usage-scroll">
                <table className="manage-table" aria-label={m.table(a.agent)}>
                  <thead>
                    <tr>
                      <th>{m.colTool}</th>
                      <th className="usage-num">{m.colCalls}</th>
                      <th className="usage-num">{m.colFailed}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {a.tools.map((c) => (
                      <tr key={c.name}>
                        <td>
                          <code>{c.name}</code>
                        </td>
                        <td className="usage-num">{num(c.calls)}</td>
                        <td className="usage-num">{num(c.failed)}</td>
                      </tr>
                    ))}
                    {a.other_tools > 0 && (
                      <tr>
                        <td className="muted">{m.other(a.other_tools)}</td>
                        <td className="usage-num">{num(a.other_calls)}</td>
                        <td className="usage-num">{num(a.other_failed)}</td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          ))}
        </div>
      )}
      <p className="muted">{withCode(m.limit)}</p>
    </Detail>
  )
}
