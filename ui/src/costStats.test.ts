import { describe, expect, it } from 'vitest'
import type { CostFeature } from './api'
import { isPartial, outliers, topShare, weekSpend } from './costStats'

const card = (id: string, weighted: number, extra: Partial<CostFeature> = {}) =>
  ({ id, weighted, level: 'padrão', completed_at: '2026-09-29T12:00:00Z', weighted_by_role: { builder: weighted }, ...extra }) as CostFeature
const many = (n: number, weighted: number, level = 'padrão') => Array.from({ length: n }, (_, i) => card(`${level}-${i}`, weighted, { level }))

describe('topShare', () => {
  // F-0703 crit. 4
  it('soma os 10% mais caros, arredondados, com 10 cards ou mais', () => {
    expect(topShare([...many(9, 100), card('big', 900)])).toEqual({ n: 1, share: 0.5 })
    expect(topShare(many(15, 1))).toEqual({ n: 2, share: 2 / 15 })
    expect(topShare(many(14, 1))).toEqual({ n: 1, share: 1 / 14 })
  })
  // F-0703 crit. 4
  it('é null com menos de 10 cards ou sem gasto', () => {
    expect(topShare(many(9, 100))).toBeNull()
    expect(topShare([])).toBeNull()
    expect(topShare(many(12, 0))).toBeNull()
  })
})

describe('outliers', () => {
  // F-0703 crit. 5
  it('acima de 3 vezes a mediana do próprio nível, do mais caro ao menos, com a fração do gasto', () => {
    const got = outliers([...many(8, 10), card('a', 31), card('b', 200), card('edge', 30), ...many(8, 1000, 'avançado')], 8)
    expect(got.cards.map((f) => f.id)).toEqual(['b', 'a'])
    expect(got.share).toBeCloseTo(231 / 8341)
  })
  // F-0703 crit. 5
  it('um nível abaixo da amostra mínima e um card sem nível não geram sinal', () => {
    expect(outliers([...many(6, 10), card('a', 900)], 8).cards).toEqual([])
    expect(outliers([...many(8, 10, ''), card('a', 900, { level: '' })], 8).cards).toEqual([])
    expect(outliers([], 8)).toEqual({ cards: [], share: 0 })
  })
})

describe('weekSpend', () => {
  // F-0703 crit. 7
  it('soma por semana UTC e por papel; a semana sem entrega no meio aparece com 0', () => {
    const got = weekSpend([
      card('a', 100, { completed_at: '2026-10-04T23:30:00Z' }), // Sunday of W40
      card('b', 300, { completed_at: '2026-10-05T00:30:00+02:00' }), // still Sunday in UTC
      card('c', 50, { completed_at: '2026-10-19T00:00:00Z', weighted_by_role: { critic: 20, builder: 30 } }),
    ])
    expect(got.map((w) => [w.week, w.total, w.median, w.cards.length])).toEqual([
      ['2026-W40', 400, 200, 2],
      ['2026-W41', 0, 0, 0],
      ['2026-W42', 0, 0, 0],
      ['2026-W43', 50, 50, 1],
    ])
    expect(got[0].byRole).toEqual({ builder: 400 })
    expect(got[3].byRole).toEqual({ critic: 20, builder: 30 })
    expect(got[0].start).toBe(Date.parse('2026-09-28T00:00:00Z'))
    expect(got.reduce((s, w) => s + w.total, 0)).toBe(450)
  })
  // F-0703 crit. 7
  it('numera a semana ISO na virada do ano', () => {
    expect(weekSpend([card('a', 1, { completed_at: '2027-01-01T12:00:00Z' })])[0].week).toBe('2026-W53')
    expect(weekSpend([])).toEqual([])
  })
})

describe('isPartial', () => {
  const monday = Date.parse('2026-10-05T00:00:00Z')
  const later = Date.parse('2026-12-01T00:00:00Z')
  // F-0703 crit. 9
  it('em andamento, cortada no começo ou no fim é parcial; inteira não', () => {
    expect(isPartial(monday, '2026-10-05', '2026-10-11', later)).toBe(false)
    expect(isPartial(monday, '2026-10-06', '2026-10-11', later)).toBe(true)
    expect(isPartial(monday, '2026-10-05', '2026-10-10', later)).toBe(true)
    // Sunday of the week itself: nothing is cut, but the week is not over
    expect(isPartial(monday, '2026-10-05', '2026-10-11', Date.parse('2026-10-11T12:00:00Z'))).toBe(true)
  })
})
