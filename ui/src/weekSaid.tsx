import type { ReactNode } from 'react'
import { useT } from './i18n'
import type { WeekChange } from './weekChange'

const WEEK_MS = 7 * 24 * 60 * 60 * 1000

// running: the week that starts then is not over on the report's last day. No
// clock of this machine.
export const running = (start: number, until: string) => start + WEEK_MS > Date.parse(`${until}T12:00:00Z`)

// useSaid writes a change of week as the chart's sentence (F-0817). value is the
// newest week's number with what it counts, before the compared one alone. dated
// is a week called by its day; again is a second measure of the same two weeks.
export function useSaid() {
  const { t } = useT()
  const m = t.dashboard.change
  return (c: WeekChange, value: (v: number) => string, before: (v: number) => string, { dated = false, again = false, points = false } = {}): ReactNode => {
    if (c.why) return m.cannot[c.why]
    const was = before(c.before.value)
    const by = c.delta === null ? '' : (c.delta > 0 ? m.more : m.less)(points ? m.points(Math.abs(c.delta)) : `${Math.abs(c.delta)}%`)
    const week = c.before.label
    const rest = again
      ? c.delta === null
        ? m.againZero(was)
        : c.delta === 0
          ? m.againSame(was)
          : `${by} (${was})`
      : c.delta === null
        ? m.zero(week, dated, was)
        : c.delta === 0
          ? m.same(week, dated, was)
          : m.than(by, week, dated, was)
    const head = again ? '' : `${m.head(c.now.label, dated, !!c.now.running)}: `
    const said = `${head}${value(c.now.value)}${c.delta === null ? (again ? ', ' : '; ') : ', '}${rest}`
    if (!c.verdict) return `${said}.`
    return (
      <>
        {said}: <strong className={c.verdict === 'worse' ? 'worse' : undefined}>{m.verdict[c.verdict]}</strong>.
      </>
    )
  }
}
