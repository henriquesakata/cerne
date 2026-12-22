// The numbers of #/costs that come from the report's own cards (F-0703): pure
// functions, no DOM.

import type { CostCounters, CostFeature, CostTiming, CostToolUse } from './api'

export const ROLE_ORDER = ['builder', 'critic', 'judge', 'main', 'other', 'unknown']

// roleSeg is a role's colour class: fixed by the role, not by which roles the
// period happens to have. A role the list does not know takes a spare colour.
export function roleSeg(role: string): string {
  if (role === 'unknown') return 'costs-seg-unknown'
  const i = ROLE_ORDER.indexOf(role)
  return `costs-seg-${i < 0 ? 6 : i + 1}`
}

// The theme's segment colours, --cost-seg-1 to 7.
const SEG_COLOURS = 7

// modelSeg gives each model a colour class from its name, so the period's other
// models do not move it; unknown is not a model and takes the neutral one.
// ponytail: two names on one colour are told apart in name order, so the second
// can take the first's colour in a period without the first; a stored or
// configured colour per model if that confuses anyone.
export function modelSeg(models: string[]): (model: string) => string {
  const colours = new Map<string, number>()
  const taken = new Set<number>()
  for (const model of [...new Set(models)].filter((m) => m !== 'unknown').sort()) {
    let i = [...model].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 0) % SEG_COLOURS
    while (taken.has(i) && taken.size < SEG_COLOURS) i = (i + 1) % SEG_COLOURS
    taken.add(i)
    colours.set(model, i + 1)
  }
  return (model) => `costs-seg-${colours.get(model) ?? 'unknown'}`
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

// Week is one UTC ISO week of dated items; byRole sums their parts, by role for
// the cards and by model for the works (F-0706), and cards holds the items.
export type Week<T = CostFeature> = { week: string; start: number; total: number; median: number; byRole: Record<string, number>; cards: T[] }

// WeekOf says where an item's week and parts come from.
export type WeekOf<T> = { date: (item: T) => string | null | undefined; parts: (item: T) => Record<string, number> }

const CARD_WEEK: WeekOf<CostFeature> = { date: (f) => f.completed_at, parts: (f) => f.weighted_by_role }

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
export function weekSpend(features: CostFeature[]): Week[]
export function weekSpend<T extends { weighted: number }>(items: T[], of: WeekOf<T>): Week<T>[]
export function weekSpend<T extends { weighted: number }>(items: T[], of = CARD_WEEK as unknown as WeekOf<T>): Week<T>[] {
  const dated = items.flatMap((item) => {
    const at = of.date(item)
    return at ? [{ item, start: monday(Date.parse(at)) }] : []
  })
  if (dated.length === 0) return []
  const starts = dated.map((d) => d.start)
  const first = Math.min(...starts)
  const length = (Math.max(...starts) - first) / WEEK_MS + 1
  return Array.from({ length }, (_, i) => {
    const start = first + i * WEEK_MS
    const cards = dated.filter((d) => d.start === start).map((d) => d.item)
    const byRole: Record<string, number> = {}
    for (const item of cards) for (const [part, v] of Object.entries(of.parts(item))) byRole[part] = (byRole[part] ?? 0) + v
    const costs = cards.map((c) => c.weighted)
    return { week: isoWeek(start), start, total: sum(costs), median: median(costs), byRole, cards }
  })
}

// isPartial: the period cuts the week, or the week is not over yet.
export function isPartial(start: number, since: string, until: string, now: number): boolean {
  return start < Date.parse(`${since}T00:00:00Z`) || start + WEEK_MS > Math.min(Date.parse(`${until}T00:00:00Z`) + DAY_MS, now)
}

export type LevelPosition = { small: number } | { rank: number; total: number; median: number; ratio: number | null; inGroup: boolean }

// levelPosition places a card among its level's cards (F-0704): the rank is one
// plus those that cost more, so a tie shares it. A card outside the group is
// compared with it without counting in it.
export function levelPosition(card: { id: string; weighted: number }, group: CostFeature[], minSample: number): LevelPosition {
  if (group.length === 0 || group.length < minSample) return { small: group.length }
  const mid = median(group.map((f) => f.weighted))
  return {
    rank: 1 + group.filter((f) => f.weighted > card.weighted).length,
    total: group.length,
    median: mid,
    ratio: mid > 0 ? card.weighted / mid : null,
    inGroup: group.some((f) => f.id === card.id),
  }
}

// costBins cuts the group into bands of equal width on a log scale, wide enough
// to hold the card too; a cost of 0 has no logarithm and falls in the first.
export function costBins(values: number[], mark: number, n = 20): { lo: number; hi: number; counts: number[]; at: (v: number) => number } {
  const positive = [...values, mark].filter((v) => v > 0)
  const lo = positive.length ? Math.min(...positive) : 1
  const hi = positive.length ? Math.max(...positive) : 1
  const span = Math.log(hi / lo)
  const at = (v: number) => (v <= lo || span === 0 ? 0 : Math.min(n - 1, Math.floor((Math.log(v / lo) / span) * n)))
  const counts = Array<number>(n).fill(0)
  for (const v of values) counts[at(v)]++
  return { lo, hi, counts, at }
}

export type Slice = { key: string; value: number }

const largest = (m: Record<string, number>): Slice[] =>
  Object.entries(m)
    .map(([key, value]) => ({ key, value }))
    .sort((a, b) => b.value - a.value || a.key.localeCompare(b.key))

// tokenTypes is the weighted cost by counter; without the weights (they come
// with the list) there is nothing to say.
export function tokenTypes(tokens: CostCounters, weights: CostCounters | null | undefined): Slice[] | null {
  if (!weights) return null
  return largest(Object.fromEntries((Object.keys(tokens) as (keyof CostCounters)[]).map((k) => [k, tokens[k] * (weights[k] ?? 0)])))
}

// activityTime adds the subagents to the main thread; time no activity names
// goes to "outros", so the sum is always the agent time.
export function activityTime(time: CostTiming | null | undefined): Slice[] | null {
  if (!time) return null
  const by: Record<string, number> = { ...time.by_activity }
  for (const [k, v] of Object.entries(time.sidechain_time?.by_activity ?? {})) by[k] = (by[k] ?? 0) + v
  const rest = agentSeconds(time) - sum(Object.values(by))
  if (rest > 0) by.outros = (by.outros ?? 0) + rest
  return largest(by).filter((s) => s.value > 0)
}

export type ToolSum = { name: string; calls: number; failed: number }

const TOP_CALLED = 5

// topTools adds the roles up: the 5 most called tools, and the rest in one.
export function topTools(tools: CostToolUse | undefined): { top: ToolSum[]; rest: (ToolSum & { n: number }) | null } | null {
  const by = new Map<string, ToolSum>()
  for (const role of Object.values(tools?.by_role ?? {}))
    for (const [name, s] of Object.entries(role)) {
      const t = by.get(name) ?? { name, calls: 0, failed: 0 }
      by.set(name, { name, calls: t.calls + s.calls, failed: t.failed + (s.failed ?? 0) })
    }
  if (by.size === 0) return null
  const all = [...by.values()].sort((a, b) => b.calls - a.calls || a.name.localeCompare(b.name))
  const left = all.slice(TOP_CALLED)
  const rest = left.length ? { name: '', n: left.length, calls: sum(left.map((t) => t.calls)), failed: sum(left.map((t) => t.failed)) } : null
  return { top: all.slice(0, TOP_CALLED), rest }
}
