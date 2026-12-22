import { describe, expect, it } from 'vitest'
import type { CostFeature } from './api'
import { activityTime, agentSeconds, costBins, isPartial, levelPosition, outliers, modelSeg, tokenTypes, topShare, topTools, weekSpend } from './costStats'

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

// F-0706 crit. 3
it('weekSpend soma qualquer item datado, pela data e pelas partes que o chamador dá', () => {
  const items = [
    { weighted: 30, ended: '2026-10-05T10:00:00Z', split: { a: 10, b: 20 } as Record<string, number> },
    { weighted: 5, ended: '2026-10-12T10:00:00Z', split: {} },
  ]
  const got = weekSpend(items, { date: (w) => w.ended, parts: (w) => w.split })
  expect(got.map((w) => [w.week, w.total, w.byRole, w.cards.length])).toEqual([
    ['2026-W41', 30, { a: 10, b: 20 }, 1],
    ['2026-W42', 5, {}, 1],
  ])
})

// F-0706 crit. 6
it('modelSeg fixa a cor pelo nome do modelo, sem repetir entre os presentes; desconhecido é neutro', () => {
  const names = ['claude-opus-5-5', 'claude-sonnet-5', 'claude-opus-5', 'gpt-5.6-terra', 'unknown']
  const all = modelSeg(names)
  const colours = names.slice(0, 4).map(all)
  expect(new Set(colours).size).toBe(4)
  for (const c of colours) expect(c).toMatch(/^costs-seg-[1-7]$/)
  expect(all('unknown')).toBe('costs-seg-unknown')
  // alone or in company, in any order, a model keeps its colour
  for (const n of names) expect(modelSeg([n])(n)).toBe(all(n))
  expect(modelSeg([...names].reverse())('claude-sonnet-5')).toBe(all('claude-sonnet-5'))
  // two names that fall on one colour are told apart, the first in name order keeping it
  const [a, b] = ['m0', 'm7']
  expect(modelSeg([a])(a)).toBe(modelSeg([b])(b))
  expect(modelSeg([b, a])(a)).toBe(modelSeg([a])(a))
  expect(modelSeg([b, a])(b)).not.toBe(modelSeg([a])(a))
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

const peer = (id: string, weighted: number) => ({ id, weighted }) as CostFeature
const zeroTok = { input: 0, cache_creation: 0, cache_read: 0, output: 0 }

describe('levelPosition', () => {
  const group = [peer('a', 100), peer('b', 200), peer('c', 300), peer('d', 900), peer('e', 900)]
  // F-0704 crit. 3, 4
  it('posição do mais caro, total, mediana e razão; empate divide a posição', () => {
    expect(levelPosition({ id: 'd', weighted: 900 }, group, 3)).toEqual({ rank: 1, total: 5, median: 300, ratio: 3, inGroup: true })
    expect(levelPosition({ id: 'c', weighted: 300 }, group, 3)).toMatchObject({ rank: 3, total: 5 })
  })
  // F-0704 crit. 4
  it('card fora do grupo é comparado sem contar nele', () => {
    expect(levelPosition({ id: 'z', weighted: 600 }, group, 3)).toEqual({ rank: 3, total: 5, median: 300, ratio: 2, inGroup: false })
  })
  // F-0704 crit. 5, 10
  it('grupo abaixo da amostra mínima devolve o motivo; mediana zero não tem razão', () => {
    expect(levelPosition({ id: 'a', weighted: 100 }, group, 6)).toEqual({ small: 5 })
    expect(levelPosition({ id: 'a', weighted: 0 }, [peer('a', 0), peer('b', 0)], 2)).toMatchObject({ ratio: null })
  })
})

describe('costBins', () => {
  // F-0704 crit. 4
  it('faixas iguais em escala logarítmica cuja soma é o grupo; custo zero cai na primeira', () => {
    const b = costBins([0, 100, 1000, 10_000], 100, 4)
    expect([b.lo, b.hi]).toEqual([100, 10_000])
    expect(b.counts).toEqual([2, 0, 1, 1])
    expect(b.at(100)).toBe(0)
    expect(b.at(10_000)).toBe(3)
  })
  // F-0704 crit. 4
  it('a faixa se estende até o card fora do grupo', () => {
    const b = costBins([100, 200], 10_000, 4)
    expect(b.hi).toBe(10_000)
    expect(b.at(10_000)).toBe(3)
    expect(b.counts.reduce((a, c) => a + c, 0)).toBe(2)
  })
})

describe('tokenTypes', () => {
  // F-0704 crit. 6
  it('contagem vezes peso, do maior ao menor; a soma é o ponderado', () => {
    const slices = tokenTypes(
      { input: 10, cache_creation: 40, cache_read: 1000, output: 30 },
      { input: 1, cache_creation: 1.25, cache_read: 0.1, output: 5 },
    )!
    expect(slices.map((s) => [s.key, s.value])).toEqual([
      ['output', 150],
      ['cache_read', 100],
      ['cache_creation', 50],
      ['input', 10],
    ])
    expect(slices.reduce((a, s) => a + s.value, 0)).toBe(310)
  })
  // F-0704 crit. 6
  it('um tipo medido em zero continua na lista', () => {
    const one = { input: 1, cache_creation: 1, cache_read: 1, output: 1 }
    expect(tokenTypes({ ...zeroTok, input: 10 }, one)!.map((s) => s.value)).toEqual([10, 0, 0, 0])
  })
  // F-0704 crit. 10
  it('sem pesos, sem medida', () => {
    expect(tokenTypes({ ...zeroTok, input: 10 }, undefined)).toBeNull()
  })
})

describe('activityTime', () => {
  const tm = {
    active_seconds: 100,
    wall_seconds: 100,
    human_wait_seconds: 0,
    by_phase: {},
    by_activity: { código: 70, pesquisa: 30 },
    sidechain_time: { active_seconds: 60, by_activity: { pesquisa: 50 } },
  }
  // F-0704 crit. 7
  it('principal mais subagentes, a soma é o tempo de agente', () => {
    const slices = activityTime(tm)!
    expect(slices).toEqual([
      { key: 'pesquisa', value: 80 },
      { key: 'código', value: 70 },
      { key: 'outros', value: 10 },
    ])
    expect(slices.reduce((a, s) => a + s.value, 0)).toBe(agentSeconds(tm))
  })
  // F-0704 crit. 10
  it('sem medida, nulo e não zero', () => {
    expect(activityTime(null)).toBeNull()
  })
})

describe('topTools', () => {
  // F-0704 crit. 8
  it('soma os papéis, 5 maiores e o resto em outras, fechando o total', () => {
    const t = topTools({
      by_role: {
        main: { a: { calls: 10, failed: 1 }, b: { calls: 8 }, c: { calls: 6 } },
        builder: { a: { calls: 5, failed: 2 }, d: { calls: 4 }, e: { calls: 3 }, f: { calls: 2, failed: 1 }, g: { calls: 1 } },
      },
    })!
    expect(t.top.map((x) => [x.name, x.calls, x.failed])).toEqual([
      ['a', 15, 3],
      ['b', 8, 0],
      ['c', 6, 0],
      ['d', 4, 0],
      ['e', 3, 0],
    ])
    expect(t.rest).toEqual({ name: '', n: 2, calls: 3, failed: 1 })
  })
  // F-0704 crit. 10
  it('sem medida, nulo', () => {
    expect(topTools(undefined)).toBeNull()
    expect(topTools({ by_role: {} })).toBeNull()
  })
})
