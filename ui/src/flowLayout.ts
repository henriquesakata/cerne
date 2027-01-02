import type { CostFlowRow } from './api'
import { ROLE_ORDER } from './costStats'

// The geometry of the cost flow (F-0836), no DOM: model → role → level, one
// pixel scale on both sides.

// The height of the whole cost; the height a name needs, which is the least an
// item takes up, so no name falls on another; the gap between two items.
export const TOTAL_PX = 180
const NAME_PX = 20
const GAP_PX = 4
const MIN_PX = 1

const LEVEL_ORDER = ['avançado', 'padrão', 'leve', '']

export type FlowItem = { key: string; value: number; y: number; h: number }
// A band of the first side has no level: it adds the levels up.
export type FlowBand = { model: string; role: string; level?: string; value: number; h: number; y0: number; y1: number }
export type Flow = { height: number; models: FlowItem[]; roles: FlowItem[]; levels: FlowItem[]; first: FlowBand[]; second: FlowBand[] }

const place = (order: string[], key: string) => (order.indexOf(key) < 0 ? order.length : order.indexOf(key))

const add = <T,>(list: T[], key: (x: T) => string, value: (x: T) => number) => {
  const by = new Map<string, number>()
  for (const x of list) by.set(key(x), (by.get(key(x)) ?? 0) + value(x))
  return by
}

export function flowLayout(rows: CostFlowRow[], total: number): Flow {
  const px = (v: number) => Math.max((v / total) * TOTAL_PX, MIN_PX)
  const keys = (of: (r: CostFlowRow) => string, order: (a: [string, number], b: [string, number]) => number) =>
    [...add(rows, of, (r) => r.weighted)].sort((a, b) => order(a, b) || a[0].localeCompare(b[0]))
  const models = keys((r) => r.model, (a, b) => b[1] - a[1])
  const roles = keys((r) => r.role, (a, b) => place(ROLE_ORDER, a[0]) - place(ROLE_ORDER, b[0]))
  const levels = keys((r) => r.level, (a, b) => place(LEVEL_ORDER, a[0]) - place(LEVEL_ORDER, b[0]))

  const first: FlowBand[] = []
  const second: FlowBand[] = []
  for (const [model] of models)
    for (const [role] of roles) {
      const mine = rows.filter((r) => r.model === model && r.role === role)
      const value = mine.reduce((n, r) => n + r.weighted, 0)
      if (value > 0) first.push({ model, role, value, h: px(value), y0: 0, y1: 0 })
      for (const [level] of levels) {
        const r = mine.find((x) => x.level === level)
        if (r) second.push({ model, role, level, value: r.weighted, h: px(r.weighted), y0: 0, y1: 0 })
      }
    }

  // An item is as tall as the bands on its busier side: the same as its own
  // cost, or a little more when one of them is drawn at the minimum.
  const tall = (bands: FlowBand[], of: (b: FlowBand) => string | undefined) => add(bands, (b) => of(b) ?? '', (b) => b.h)
  const roleIn = tall(first, (b) => b.role)
  const roleOut = tall(second, (b) => b.role)
  const sizes = [
    { list: models, h: tall(first, (b) => b.model) },
    { list: roles, h: new Map(roles.map(([k]) => [k, Math.max(roleIn.get(k)!, roleOut.get(k)!)])) },
    { list: levels, h: tall(second, (b) => b.level) },
  ]
  const slot = (h: number) => Math.max(h, NAME_PX)
  const heights = sizes.map(({ list, h }) => list.reduce((n, [k]) => n + slot(h.get(k)!), GAP_PX * (list.length - 1)))
  const height = Math.max(...heights)
  const columns = sizes.map(({ list, h }, i) => {
    let y = (height - heights[i]) / 2
    return list.map(([key, value]): FlowItem => {
      const own = h.get(key)!
      const item = { key, value, h: own, y: y + (slot(own) - own) / 2 }
      y += slot(own) + GAP_PX
      return item
    })
  })

  // Each side of an item stacks its bands in the order of the lists above.
  const stack = (bands: FlowBand[], items: FlowItem[], of: (b: FlowBand) => string | undefined, end: 'y0' | 'y1') => {
    const at = new Map(items.map((i) => [i.key, i.y]))
    for (const b of bands) {
      const key = of(b) ?? ''
      b[end] = at.get(key)!
      at.set(key, b[end] + b.h)
    }
  }
  stack(first, columns[0], (b) => b.model, 'y0')
  stack(first, columns[1], (b) => b.role, 'y1')
  stack(second, columns[1], (b) => b.role, 'y0')
  const byRole = [...second].sort((a, b) => place(ROLE_ORDER, a.role) - place(ROLE_ORDER, b.role))
  stack(byRole, columns[2], (b) => b.level, 'y1')
  return { height, models: columns[0], roles: columns[1], levels: columns[2], first, second }
}
