// What changed from a week to another, for the sentence under a weekly chart of
// the Dashboard (F-0817). Pure: the text of it is in i18n.

export type WeekPoint = { label: string; value: number | null; n?: number; running?: boolean }

export type WeekChange =
  | { why: 'fewCards' | 'oneWeek' | 'unmeasured' }
  | { why?: undefined; now: WeekPoint & { value: number }; before: WeekPoint & { value: number }; delta: number | null; verdict: 'better' | 'worse' | null }

const FLOOR = 0.1 // of the compared week's value: less than that is neither better nor worse

type Rule = {
  // a sum of the week; a value per card or a share; the situation at its end
  type: 'total' | 'perCard' | 'state'
  good?: 'down' | 'up'
  minSample?: number
  points?: boolean // a share: the difference is in percentage points
}

// comparable is the weeks that can stand beside each other, oldest first, and
// why there may not be two of them.
function comparable(points: WeekPoint[], { type, minSample = 0 }: Rule) {
  const valued = (w: WeekPoint): w is WeekPoint & { value: number } => w.value !== null
  if (type === 'total') {
    // a running week would read as a fall; before the first value there is no series
    const first = points.findIndex((w) => !!w.value)
    const weeks = first < 0 ? [] : points.slice(first).filter((w) => !w.running)
    return { weeks: weeks.filter(valued), why: 'oneWeek' as const }
  }
  if (type === 'state') return { weeks: points.filter(valued), why: points.length < 2 ? ('oneWeek' as const) : ('unmeasured' as const) }
  const answered = points.filter((w) => w.n !== 0)
  return { weeks: answered.filter(valued).filter((w) => (w.n ?? 0) >= minSample), why: answered.length === 1 ? ('oneWeek' as const) : ('fewCards' as const) }
}

export function weekChange(points: WeekPoint[], rule: Rule): WeekChange {
  const { weeks, why } = comparable(points, rule)
  if (weeks.length < 2) return { why }
  const [before, now] = weeks.slice(-2)
  const diff = now.value - before.value
  if (before.value === 0) return { now, before, delta: diff === 0 ? 0 : null, verdict: null }
  const relative = diff / before.value
  const delta = Math.sign(diff) * Math.round(Math.abs(rule.points ? diff : relative) * 100)
  // the epsilon keeps 2 to 1.8, which floats make 9.999…%, at its 10%
  const counts = delta !== 0 && !!rule.good && Math.abs(relative) >= FLOOR - 1e-9
  const verdict = !counts ? null : diff < 0 === (rule.good === 'down') ? 'better' : 'worse'
  return { now, before, delta, verdict }
}
