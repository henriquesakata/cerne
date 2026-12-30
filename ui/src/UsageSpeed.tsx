import { type CallRow, type UsageReport } from './api'
import { fmtMs } from './costFormat'
import { useInstant, useT } from './i18n'
import Detail from './UsageDetail'

// Where the agents wait on cerne (F-0805), the same calculation as
// `cerne stats --calls`: what needs action first, then the numbers. Each table
// scrolls inside its own box, so the page never scrolls sideways.
export default function SpeedBlock({ rep }: { rep: UsageReport }) {
  const { t, lang } = useT()
  const instant = useInstant()
  const s = rep.call_times
  if (!s) return null // an older cerne sends none
  const m = t.usage.speed
  const time = (ms?: number) => (ms === undefined ? '—' : fmtMs(ms, lang))
  const day = new Intl.DateTimeFormat(lang, { day: '2-digit', month: '2-digit', year: 'numeric', timeZone: 'UTC' })
  const off = s.commands.filter((r) => r.target === 'off')
  const few = s.commands.filter((r) => r.target === 'few').length
  const compared = s.commands.some((r) => r.compare !== 'few')
  const unneeded = s.no_effect.reduce((n, c) => n + c.count, 0)
  const num = (v: string | number, key: string) => (
    <td key={key} className="usage-num">
      {v}
    </td>
  )
  const table = (name: string, heads: string[], rows: [string, ...(string | number)[]][], texts = 0) => (
    <div className="usage-scroll" tabIndex={0} role="group" aria-label={name}>
      <table className="manage-table" aria-label={name}>
        <thead>
          <tr>
            {heads.map((h, i) => (
              <th key={h} scope="col" className={i > 0 && i < heads.length - texts ? 'usage-num' : undefined}>
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map(([first, ...rest]) => (
            <tr key={first}>
              <th scope="row">{first}</th>
              {rest.map((v, i) => (i < rest.length - texts ? num(v, heads[i + 1]) : <td key={heads[i + 1]}>{v}</td>))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
  const spent = (r: CallRow) => [r.name, r.calls, time(r.median_ms), time(r.p90_ms), time(r.sum_ms)] as [string, ...(string | number)[]]
  return (
    <Detail id="usage-speed" title={m.title} count={s.worse.length + off.length}>
      <p className="muted">{s.log_since === null ? m.noLog : m.since(instant(s.log_since, 'datetime'))}</p>
      {s.commands.length + s.hooks.length === 0 ? (
        <p className="muted">{m.none}</p>
      ) : (
        <>
          <h3>{m.worse}</h3>
          {s.worse.length > 0 ? (
            <ul>
              {s.worse.map((w) => (
                <li key={w.cmd}>
                  <code>{w.cmd}</code>
                  {m.worseText(time(w.own_before_ms), time(w.own_after_ms), time(w.cpu_before_ms), time(w.cpu_after_ms), w.before_version)}{' '}
                  {m.grew(m.parts[w.part] ?? w.part, time(w.part_before_ms), time(w.part_after_ms))}
                </li>
              ))}
            </ul>
          ) : (
            <p>{compared ? m.noWorse : m.cannotCompare}</p>
          )}
          <h3>{m.off}</h3>
          {off.length > 0 ? (
            <ul>
              {off.map((r) => (
                <li key={r.name}>
                  <code>{r.name}</code>
                  {m.offText(time(r.judged_own_ms ?? 0), r.over ?? 0, r.judged ?? 0, time(1000))}
                </li>
              ))}
            </ul>
          ) : (
            few < s.commands.length && <p>{m.noOff}</p>
          )}
          {few > 0 && <p className="muted">{m.few(few)}</p>}
          <h3>{m.unneeded}</h3>
          {unneeded + s.reads_in_a_row === 0 ? (
            <p>{m.noUnneeded}</p>
          ) : (
            <ul>
              {unneeded > 0 && <li>{m.noEffect(unneeded, s.no_effect.map((c) => `${c.cmd} ${c.count}`).join(', '))}</li>}
              {s.reads_in_a_row > 0 && <li>{m.inARow(s.reads_in_a_row)}</li>}
            </ul>
          )}
          {s.commands.length > 0 && (
            <>
              <h3>{m.byCommand}</h3>
              {table(
                m.byCommand,
                [m.colCommand, m.colCalls, m.colMedian, 'p90', m.colSum, m.colOwn, 'git', m.colNet, m.colLock, m.colIndex, m.colTarget, m.colCompare],
                s.commands.map((r) => [
                  ...spent(r),
                  time(r.own_median_ms),
                  time(r.git_ms),
                  time(r.net_ms),
                  time(r.lock_ms),
                  time(r.index_ms),
                  m.target[r.target ?? 'few'],
                  m.compare[r.compare ?? 'few'],
                ]),
                2,
              )}
              <p className="muted">{m.legend}</p>
            </>
          )}
          {s.hooks.length > 0 && (
            <>
              <h3>{m.byHook}</h3>
              {table(
                m.byHook,
                [m.colHook, m.colCalls, m.colMedian, 'p90', m.colSum],
                s.hooks.map((r) => spent({ ...r, name: t.usage.hooks.names[r.name] ?? r.name })),
              )}
            </>
          )}
          {s.weeks.length > 0 && (
            <>
              <h3>{m.byWeek}</h3>
              {table(
                m.byWeek,
                [m.colWeek, m.colWait, m.colCards, m.colPerCard],
                s.weeks.map((w) => [
                  day.format(new Date(w.week)) + (w.open ? ` (${m.openWeek})` : ''),
                  time(w.wait_ms),
                  w.cards,
                  time(w.per_card_ms),
                ]),
              )}
            </>
          )}
        </>
      )}
    </Detail>
  )
}
