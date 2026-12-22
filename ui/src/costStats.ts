// The numbers of #/costs that come from the report's own cards (F-0703): pure
// functions, no DOM.

import type { CostFeature, CostTiming } from './api'

export const ROLE_ORDER = ['builder', 'critic', 'judge', 'main', 'other', 'unknown']

// roleSeg is a role's colour class: fixed by the role, not by which roles the
// period happens to have. A role the list does not know takes a spare colour.
export function roleSeg(role: string): string {
  if (role === 'unknown') return 'costs-seg-unknown'
  const i = ROLE_ORDER.indexOf(role)
  return `costs-seg-${i < 0 ? 6 : i + 1}`
}

// agentSeconds: a thread principal mais os subagentes (B-0120) — a mesma base dos
// tokens da linha, que já somam o subagente; tempo de agente, não de relógio.
export const agentSeconds = (tm: CostTiming) => tm.active_seconds + (tm.sidechain_time?.active_seconds ?? 0)

const sum = (values: number[]) => values.reduce((a, b) => a + b, 0)

export function median(values: number[]): number {
  if (values.length === 0) return 0
  const s = [...values].sort((a, b) => a - b)
  const mid = s.length >> 1
  return s.length % 2 ? s[mid] : (s[mid - 1] + s[mid]) / 2
}

export const spend = (features: CostFeature[]) => sum(features.map((f) => f.weighted))

export const costliest = (features: CostFeature[]) => [...features].sort((a, b) => b.weighted - a.weighted || a.id.localeCompare(b.id))

// TOP_MIN: below it a "top 10%" is a single card dressed up as a share.
const TOP_MIN = 10

export function topShare(features: CostFeature[]): { n: number; share: number } | null {
  const total = spend(features)
  if (features.length < TOP_MIN || total === 0) return null
  const n = Math.max(1, Math.round(features.length * 0.1))
  return { n, share: spend(costliest(features).slice(0, n)) / total }
}

// OUTLIER is how many times its level's median a card costs to stand out.
const OUTLIER = 3

// outliers compares a card with its own level only; a card with no level and a
// level under the minimum sample say nothing.
export function outliers(features: CostFeature[], minSample: number): { cards: CostFeature[]; share: number } {
  const byLevel = new Map<string, number[]>()
  for (const f of features) if (f.level) byLevel.set(f.level, [...(byLevel.get(f.level) ?? []), f.weighted])
  const cut = new Map([...byLevel].filter(([, v]) => v.length >= minSample).map(([level, v]) => [level, OUTLIER * median(v)]))
  const cards = costliest(features.filter((f) => f.weighted > (cut.get(f.level) ?? Infinity)))
  return { cards, share: cards.length ? spend(cards) / spend(features) : 0 }
}

const DAY_MS = 24 * 60 * 60 * 1000
const WEEK_MS = 7 * DAY_MS

export type Week = { week: string; start: number; total: number; median: number; byRole: Record<string, number>; cards: CostFeature[] }

// monday is 00:00 UTC of the instant's ISO week, the server's rule for r.weeks.
const monday = (ms: number) => {
  const day = Math.floor(ms / DAY_MS) * DAY_MS
  return day - ((new Date(day).getUTCDay() + 6) % 7) * DAY_MS
}

// isoWeek names a week by its Thursday: "2026-W40".
function isoWeek(start: number): string {
  const thursday = new Date(start + 3 * DAY_MS)
  const year = thursday.getUTCFullYear()
  const n = 1 + Math.floor((thursday.getTime() - Date.UTC(year, 0, 1)) / WEEK_MS)
  return `${year}-W${String(n).padStart(2, '0')}`
}

// weekSpend runs from the first delivery's week to the last's, so a week with
// no delivery in between shows as zero and never closes the gap.
export function weekSpend(features: CostFeature[]): Week[] {
  const dated = features.filter((f) => f.completed_at).map((f) => ({ f, start: monday(Date.parse(f.completed_at!)) }))
  if (dated.length === 0) return []
  const starts = dated.map((d) => d.start)
  const first = Math.min(...starts)
  const length = (Math.max(...starts) - first) / WEEK_MS + 1
  return Array.from({ length }, (_, i) => {
    const start = first + i * WEEK_MS
    const cards = dated.filter((d) => d.start === start).map((d) => d.f)
    const byRole: Record<string, number> = {}
    for (const f of cards) for (const [role, v] of Object.entries(f.weighted_by_role)) byRole[role] = (byRole[role] ?? 0) + v
    return { week: isoWeek(start), start, total: spend(cards), median: median(cards.map((f) => f.weighted)), byRole, cards }
  })
}

// isPartial: the period cuts the week, or the week is not over yet.
export function isPartial(start: number, since: string, until: string, now: number): boolean {
  return start < Date.parse(`${since}T00:00:00Z`) || start + WEEK_MS > Math.min(Date.parse(`${until}T00:00:00Z`) + DAY_MS, now)
}
