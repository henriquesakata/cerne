import { describe, expect, it } from 'vitest'
import type { CostFlowRow } from './api'
import { flowLayout, TOTAL_PX, type FlowItem } from './flowLayout'

const row = (model: string, role: string, level: string, weighted: number): CostFlowRow => ({ model, role, level, weighted, cards: 1 })
const total = (rows: CostFlowRow[]) => rows.reduce((n, r) => n + r.weighted, 0)
const sum = (list: { h: number }[]) => list.reduce((n, i) => n + i.h, 0)
const BIG = [
  row('opus', 'main', 'avançado', 300),
  row('opus', 'builder', 'leve', 100),
  row('sonnet', 'builder', 'padrão', 250),
  row('sonnet', 'builder', 'avançado', 150),
  row('sonnet', 'critic', '', 200),
]

describe('flowLayout (F-0836)', () => {
  // F-0836 crit. 2
  it('draws the three columns and both sides on one scale', () => {
    const g = flowLayout(BIG, total(BIG))
    for (const list of [g.models, g.roles, g.levels, g.first, g.second]) expect(sum(list)).toBeCloseTo(TOTAL_PX)
    for (const b of [...g.first, ...g.second]) expect(b.h).toBeCloseTo((b.value / 1000) * TOTAL_PX)
  })

  // F-0836 crit. 2, 6
  it('draws what is under 1 px at 1 px, and shrinks nothing for it', () => {
    const before = flowLayout(BIG, 1000)
    const g = flowLayout([...BIG, row('haiku', 'judge', 'leve', 1)], 1000)
    const h = (list: FlowItem[], key: string) => list.find((i) => i.key === key)!.h
    expect(h(g.models, 'haiku')).toBe(1)
    expect(h(g.roles, 'judge')).toBe(1)
    for (const k of ['opus', 'sonnet']) expect(h(g.models, k)).toBeCloseTo(h(before.models, k))
    for (const k of ['builder', 'critic', 'main']) expect(h(g.roles, k)).toBeCloseTo(h(before.roles, k))
    expect(h(g.levels, 'leve')).toBeCloseTo(h(before.levels, 'leve') + 1)
  })

  // F-0836 crit. 6
  it('leaves a line of text to every item, so no name falls on another', () => {
    const rows = ['a', 'b', 'c', 'd', 'e', 'f'].map((m, i) => row(m, ['judge', 'other', 'unknown'][i % 3], 'leve', i ? 1 : 995))
    const g = flowLayout(rows, 1000)
    for (const list of [g.models, g.roles, g.levels]) {
      const centres = list.map((i) => i.y + i.h / 2)
      centres.slice(1).forEach((c, i) => expect(c - centres[i]).toBeGreaterThanOrEqual(20))
      expect(list[0].y).toBeGreaterThanOrEqual(0)
      expect(list.at(-1)!.y + list.at(-1)!.h).toBeLessThanOrEqual(g.height)
    }
  })

  // F-0836 crit. 7
  it('orders models by cost, roles as the screen does and levels from the most advanced', () => {
    const g = flowLayout([...BIG, row('opus', 'unknown', 'leve', 5), row('opus', 'judge', 'leve', 5), row('opus', 'other', 'leve', 5)], 1015)
    const keys = (list: FlowItem[]) => list.map((i) => i.key)
    expect(keys(g.models)).toEqual(['sonnet', 'opus'])
    expect(keys(g.roles)).toEqual(['builder', 'critic', 'judge', 'main', 'other', 'unknown'])
    expect(keys(g.levels)).toEqual(['avançado', 'padrão', 'leve', ''])
  })

  // F-0836 crit. 2, 8
  it('stacks the bands inside their items, and a model leaves a role where it came in', () => {
    const g = flowLayout(BIG, 1000)
    for (const [bands, from, to] of [
      [g.first, g.models, g.roles],
      [g.second, g.roles, g.levels],
    ] as const)
      for (const b of bands) {
        const a = from.find((i) => i.key === (bands === g.first ? b.model : b.role))!
        const z = to.find((i) => i.key === (bands === g.first ? b.role : b.level))!
        expect(b.y0).toBeGreaterThanOrEqual(a.y - 0.01)
        expect(b.y0 + b.h).toBeLessThanOrEqual(a.y + a.h + 0.01)
        expect(b.y1).toBeGreaterThanOrEqual(z.y - 0.01)
        expect(b.y1 + b.h).toBeLessThanOrEqual(z.y + z.h + 0.01)
      }
    const arrival = g.first.find((b) => b.model === 'sonnet' && b.role === 'builder')!
    const leaving = g.second.filter((b) => b.model === 'sonnet' && b.role === 'builder')
    expect(Math.min(...leaving.map((b) => b.y0))).toBeCloseTo(arrival.y1)
  })
})
