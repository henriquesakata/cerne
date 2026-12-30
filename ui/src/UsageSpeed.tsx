import { useState, type ReactNode } from 'react'
import { type CallRow, type UsageReport } from './api'
import { fmtMs } from './costFormat'
import { useInstant, useT } from './i18n'
import { useDay } from './UsageCharts'
import Detail from './UsageDetail'

// A project's log names over a hundred commands: the ones waited on longest
// come first, the rest on demand.
const TOP_COMMANDS = 10

type Row = { key: string; head: ReactNode; cells: ReactNode[] }

// A verdict that asks for action stands out; one that cannot be told yet recedes.
const TONE: Record<string, string | undefined> = { off: 'usage-zero', worse: 'usage-zero', few: 'muted' }

// Where the agents wait on cerne (F-0805), the same calculation as
// `cerne stats --calls`: what needs action first, then the numbers. Each table
// scrolls inside its own box, so the page never scrolls sideways.
export default function SpeedBlock({ rep }: { rep: UsageReport }) {
  const { t, lang } = useT()
  const instant = useInstant()
  const day = useDay()
  const [all, setAll] = useState(false)
  const s = rep.call_times
  if (!s) return null // an older cerne sends none
  const m = t.usage.speed
  const time = (ms?: number) => (ms === undefined ? '—' : fmtMs(ms, lang))
  const command = (name: string) => (name === '' ? t.costs.cerne.unknownCommand : <code>{name}</code>)
  const hookName = (name: string) => t.usage.hooks.names[name] ?? name
  const judged = [
    ...s.commands.map((r) => ({ r, key: r.name, label: command(r.name) })),
    ...s.hooks.map((r) => ({ r, key: `hook ${r.name}`, label: m.hook(hookName(r.name)) as ReactNode })),
  ]
  const off = judged.filter((x) => x.r.target === 'off')
  const few = judged.filter((x) => x.r.target === 'few').length
  const compared = s.commands.some((r) => r.compare !== 'few')
  const unneeded = s.no_effect.reduce((n, c) => n + c.count, 0)
  const num = (v: ReactNode, key: string) => (
    <td key={key} className="usage-num">
      {v}
    </td>
  )
  const table = (name: string, heads: string[], rows: Row[], texts = 0) => (
    <div className="usage-scroll" tabIndex={0} role="group" aria-label={name}>
      <table className="manage-table usage-wait" aria-label={name}>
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
          {rows.map((r) => (
            <tr key={r.key}>
              <th scope="row">{r.head}</th>
              {r.cells.map((v, i) => (i < r.cells.length - texts ? num(v, heads[i + 1]) : <td key={heads[i + 1]} className="usage-verdict">{v}</td>))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
  const verdict = (text: string, state: string) => <span className={TONE[state]}>{text}</span>
  const spent = (r: CallRow) => [
    r.calls,
    time(r.median_ms),
    time(r.p90_ms),
    time(r.sum_ms),
    time(r.own_median_ms),
    time(r.git_ms),
    time(r.net_ms),
    time(r.lock_ms),
    time(r.index_ms),
    verdict(m.target[r.target], r.target),
  ]
  const spentHeads = [m.colCalls, m.colMedian, 'p90', m.colSum, m.colOwn, 'git', m.colNet, m.colLock, m.colIndex, m.colTarget]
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
                  {command(w.cmd)}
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
              {off.map(({ r, key, label }) => (
                <li key={key}>
                  {label}
                  {m.offText(time(r.judged_own_ms ?? 0), r.over ?? 0, r.judged ?? 0, time(1000))}
                </li>
              ))}
            </ul>
          ) : (
            few < judged.length && <p>{m.noOff}</p>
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
                [m.colCommand, ...spentHeads, m.colCompare],
                (all ? s.commands : s.commands.slice(0, TOP_COMMANDS)).map((r) => ({
                  key: r.name,
                  head: command(r.name),
                  cells: [...spent(r), verdict(m.compare[r.compare ?? 'few'], r.compare ?? 'few')],
                })),
                2,
              )}
              {s.commands.length > TOP_COMMANDS && (
                <button type="button" className="queue-btn" aria-expanded={all} onClick={() => setAll(!all)}>
                  {all ? m.showTop(TOP_COMMANDS) : m.showAll(s.commands.length)}
                </button>
              )}
              <p className="muted">{m.legend}</p>
              {s.unmeasured > 0 && <p className="muted">{m.unmeasured(s.unmeasured)}</p>}
            </>
          )}
          {s.hooks.length > 0 && (
            <>
              <h3>{m.byHook}</h3>
              {table(
                m.byHook,
                [m.colHook, ...spentHeads],
                s.hooks.map((r) => ({ key: r.name, head: hookName(r.name), cells: spent(r) })),
                1,
              )}
              <p className="muted">{m.hookLegend}</p>
            </>
          )}
          {s.weeks.length > 0 && (
            <>
              <h3>{m.byWeek}</h3>
              {table(
                m.byWeek,
                [m.colWeek, m.colWait, m.colCards, m.colPerCard],
                s.weeks.map((w) => ({
                  key: w.week,
                  head: day(w.week) + (w.open ? ` (${m.openWeek})` : ''),
                  cells: [time(w.wait_ms), w.cards, time(w.per_card_ms)],
                })),
              )}
              <p className="muted">{m.weekLegend}</p>
            </>
          )}
        </>
      )}
    </Detail>
  )
}
