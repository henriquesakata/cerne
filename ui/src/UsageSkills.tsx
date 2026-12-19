import type { SkillCount, UsageReport } from './api'
import { FixBlock } from './Harness'
import { useInstant, useT } from './i18n'
import { withCode } from './withCode'

// O bloco Skills de #/usage (F-0667): por skill, em quantas sessões esteve
// listada, quantas vezes foi chamada e quanto ocupa na listagem. A listada e
// nunca chamada vem primeiro e em destaque; numa learned-* o comando que tira
// a promoção só aparece quando o cerne desta máquina o tem (skills.demote).

const never = (s: SkillCount) => s.sessions > 0 && s.calls === 0

export default function SkillsBlock({ rep }: { rep: UsageReport }) {
  const { t, lang } = useT()
  const instant = useInstant()
  const m = t.usage.skills
  const st = rep.skills
  const rows = st.skills ?? [] // a log from an older build can answer null
  const num = (n: number) => new Intl.NumberFormat(lang).format(n)
  return (
    <section className="usage-block">
      <h2 id="usage-skills">{m.title}</h2>
      <p className="muted">{st.log_since === null ? withCode(m.noLog) : m.since(instant(st.log_since, 'datetime'))}</p>
      {st.log_since !== null && rows.length === 0 && <p className="muted">{m.empty(rep.days)}</p>}
      {st.unused > 0 && <p className="usage-review">{m.unused(st.unused, rep.days, num(st.unused_bytes))}</p>}
      {rows.length > 0 && (
        <div className="usage-scroll">
          <table className="manage-table usage-skills" aria-labelledby="usage-skills">
            <thead>
              <tr>
                <th>{m.colSkill}</th>
                <th>{m.colScope}</th>
                <th className="usage-num">{m.colSessions}</th>
                <th className="usage-num">{m.colCalls}</th>
                <th className="usage-num">{m.colBytes}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((s) => (
                <tr key={`${s.scope}|${s.name}`} className={never(s) ? 'usage-never' : undefined}>
                  <td>
                    <code>{s.name}</code>
                    {never(s) && (
                      <>
                        {' '}
                        <span className="usage-never-tag">{m.never}</span>
                      </>
                    )}
                    {never(s) && st.demote && s.id && s.name.startsWith('learned-') && (
                      <FixBlock command={`cerne skill demote ${s.id}`} label={m.copyDemote(s.name)} />
                    )}
                  </td>
                  <td>{m.scope[s.scope] ?? '—'}</td>
                  <td className="usage-num">{s.sessions}</td>
                  <td className="usage-num">{s.calls}</td>
                  <td className="usage-num">{s.sessions === 0 ? '—' : num(s.bytes)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="muted">{withCode(m.limit)}</p>
    </section>
  )
}
