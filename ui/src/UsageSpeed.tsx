import { useState, type ReactNode } from 'react'
import { type CallRow, type CallTimes, type UsageReport } from './api'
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

const verdict = (text: string, state: string) => <span className={TONE[state]}>{text}</span>

// The words and formats the sections below share.
function useSpeedText() {
  const { t, lang } = useT()
  return {
    m: t.usage.speed,
    time: (ms?: number) => (ms === undefined ? '—' : fmtMs(ms, lang)),
    command: (name: string) => (name === '' ? t.costs.cerne.unknownCommand : <code>{name}</code>),
    hookName: (name: string) => t.usage.hooks.names[name] ?? name,
  }
}

// Each table scrolls inside its own box, so the page never scrolls sideways.
// The last texts columns are words, the others numbers.
function WaitTable({ name, heads, rows, texts = 0 }: { name: string; heads: string[]; rows: Row[]; texts?: number }) {
  return (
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
              {r.cells.map((v, i) => (
                <td key={heads[i + 1]} className={i < r.cells.length - texts ? 'usage-num' : 'usage-verdict'}>
                  {v}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

// What got worse than an earlier release, read from the whole log.
function Worse({ s }: { s: CallTimes }) {
  const { m, time, command } = useSpeedText()
  return (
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
        <p>{s.commands.some((r) => r.compare !== 'few') ? m.noWorse : m.cannotCompare}</p>
      )}
    </>
  )
}

function OffTarget({ s }: { s: CallTimes }) {
  const { m, time, command, hookName } = useSpeedText()
  const judged: { r: CallRow; key: string; label: ReactNode }[] = [
    ...s.commands.map((r) => ({ r, key: r.name, label: command(r.name) })),
    ...s.hooks.map((r) => ({ r, key: `hook ${r.name}`, label: m.hook(hookName(r.name)) })),
  ]
  const off = judged.filter((x) => x.r.target === 'off')
  const few = judged.filter((x) => x.r.target === 'few').length
  return (
    <>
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
    </>
  )
}

function NotNeeded({ s }: { s: CallTimes }) {
  const { m } = useSpeedText()
  const noEffect = s.no_effect.reduce((n, c) => n + c.count, 0)
  return (
    <>
      <h3>{m.unneeded}</h3>
      {noEffect + s.reads_in_a_row === 0 ? (
        <p>{m.noUnneeded}</p>
      ) : (
        <ul>
          {noEffect > 0 && <li>{m.noEffect(noEffect, s.no_effect.map((c) => `${c.cmd} ${c.count}`).join(', '))}</li>}
          {s.reads_in_a_row > 0 && <li>{m.inARow(s.reads_in_a_row)}</li>}
        </ul>
      )}
    </>
  )
}

// The numbers of each command and of each hook, the same columns for both.
function WaitRows({ s }: { s: CallTimes }) {
  const { m, time, command, hookName } = useSpeedText()
  const [all, setAll] = useState(false)
  const heads = [m.colCalls, m.colMedian, 'p90', m.colSum, m.colOwn, 'git', m.colNet, m.colLock, m.colIndex, m.colTarget]
  const cells = (r: CallRow) => [
    r.calls,
    ...[r.median_ms, r.p90_ms, r.sum_ms, r.own_median_ms, r.git_ms, r.net_ms, r.lock_ms, r.index_ms].map(time),
    verdict(m.target[r.target], r.target),
  ]
  return (
    <>
      {s.commands.length > 0 && (
        <>
          <h3>{m.byCommand}</h3>
          <WaitTable
            name={m.byCommand}
            heads={[m.colCommand, ...heads, m.colCompare]}
            rows={(all ? s.commands : s.commands.slice(0, TOP_COMMANDS)).map((r) => ({
              key: r.name,
              head: command(r.name),
              cells: [...cells(r), verdict(m.compare[r.compare ?? 'few'], r.compare ?? 'few')],
            }))}
            texts={2}
          />
          {s.commands.length > TOP_COMMANDS && (
            <button type="button" className="queue-btn" aria-expanded={all} onClick={() => setAll(!all)}>
              {all ? m.showTop(TOP_COMMANDS) : m.showAll(s.commands.length)}
            </button>
          )}
          <p className="muted">{m.legend}</p>
        </>
      )}
      {s.unmeasured > 0 && <p className="muted">{m.unmeasured(s.unmeasured)}</p>}
      {s.hooks.length > 0 && (
        <>
          <h3>{m.byHook}</h3>
          <WaitTable
            name={m.byHook}
            heads={[m.colHook, ...heads]}
            rows={s.hooks.map((r) => ({ key: r.name, head: hookName(r.name), cells: cells(r) }))}
            texts={1}
          />
          <p className="muted">{m.hookLegend}</p>
        </>
      )}
    </>
  )
}

function Weeks({ s }: { s: CallTimes }) {
  const { m, time } = useSpeedText()
  const day = useDay()
  if (s.weeks.length === 0) return null
  return (
    <>
      <h3>{m.byWeek}</h3>
      <WaitTable
        name={m.byWeek}
        heads={[m.colWeek, m.colWait, m.colCards, m.colPerCard]}
        rows={s.weeks.map((w) => ({
          key: w.week,
          head: day(w.week) + (w.open ? ` (${m.openWeek})` : ''),
          cells: [time(w.wait_ms), w.cards, time(w.per_card_ms)],
        }))}
      />
      <p className="muted">{m.weekLegend}</p>
    </>
  )
}

// Where the agents wait on cerne (F-0805), the same calculation as
// `cerne stats --calls`: what needs action first, then the numbers.
export default function SpeedBlock({ rep }: { rep: UsageReport }) {
  const { m, time } = useSpeedText()
  const instant = useInstant()
  const s = rep.call_times
  if (!s) return null // an older cerne sends none
  const rows = [...s.commands, ...s.hooks]
  return (
    <Detail id="usage-speed" title={m.title} count={s.worse.length + rows.filter((r) => r.target === 'off').length}>
      <p className="muted">{s.log_since === null ? m.noLog : m.since(instant(s.log_since, 'datetime'))}</p>
      {s.queue && <p>{m.queue(s.queue.written, time(s.queue.median_wait_ms), time(s.queue.p90_wait_ms), s.queue.retried, s.queue.set_aside)}</p>}
      {(rows.length > 0 || s.worse.length > 0) && <Worse s={s} />}
      {rows.length === 0 ? (
        <p className="muted">{m.none}</p>
      ) : (
        <>
          <OffTarget s={s} />
          <NotNeeded s={s} />
          <WaitRows s={s} />
          <Weeks s={s} />
        </>
      )}
    </Detail>
  )
}
