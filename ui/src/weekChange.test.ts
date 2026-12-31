import { describe, expect, it } from 'vitest'
import { weekChange, type WeekPoint } from './weekChange'

const p = (label: string, value: number | null, extra: Partial<WeekPoint> = {}): WeekPoint => ({ label, value, ...extra })
const labels = (c: ReturnType<typeof weekChange>) => (c.why ? c.why : `${c.before.label}>${c.now.label} ${c.delta} ${c.verdict}`)

describe('a total of the week', () => {
  const total = (...points: WeekPoint[]) => labels(weekChange(points, { type: 'total' }))

  // F-0817 crit. 7, 8, 11
  it('compares the last two weeks that are over, never the running one, and says no better or worse', () => {
    expect(total(p('W1', 100), p('W2', 104), p('W3', 9, { running: true }))).toBe('W1>W2 4 null')
    expect(total(p('W1', 100), p('W2', 40))).toBe('W1>W2 -60 null')
  })

  // F-0817 crit. 8
  it('does not count the weeks before the first with a value, and counts a zero after it', () => {
    expect(total(p('W1', 0), p('W2', 0), p('W3', 5), p('W4', 3, { running: true }))).toBe('oneWeek')
    expect(total(p('W1', 0), p('W2', 5), p('W3', 0))).toBe('W2>W3 -100 null')
    expect(total(p('W1', 0), p('W2', 0))).toBe('oneWeek')
  })

  // F-0817 crit. 12
  it('has no percentage over a zero, and zero against zero is the same', () => {
    expect(total(p('W1', 3), p('W2', 0), p('W3', 4))).toBe('W2>W3 null null')
    expect(total(p('W1', 3), p('W2', 0), p('W3', 0))).toBe('W2>W3 0 null')
  })
})

describe('a value per card or a share', () => {
  const card = (points: WeekPoint[], good: 'down' | 'up' = 'down') => labels(weekChange(points, { type: 'perCard', good, minSample: 8 }))
  const w = (label: string, value: number, n = 8, running = false) => p(label, value, { n, running })

  // F-0817 crit. 9
  it('compares the two newest weeks with the sample, the running one too', () => {
    expect(card([w('W1', 4), w('W2', 2, 3), w('W3', 2, 9, true)])).toBe('W1>W3 -50 better')
    expect(card([w('W1', 4), w('W2', 2), w('W3', 9, 7, true)])).toBe('W1>W2 -50 better')
  })

  // F-0817 crit. 11
  it('says better or worse from a difference of 10% of the week compared, before rounding', () => {
    expect(card([w('W1', 2), w('W2', 1.8)])).toBe('W1>W2 -10 better')
    expect(card([w('W1', 1000), w('W2', 904)])).toBe('W1>W2 -10 null')
    expect(card([w('W1', 1000), w('W2', 1100)])).toBe('W1>W2 10 worse')
    expect(card([w('W1', 2), w('W2', 2.5)], 'up')).toBe('W1>W2 25 better')
    expect(card([w('W1', 2), w('W2', 1.5)], 'up')).toBe('W1>W2 -25 worse')
  })

  // F-0817 crit. 7, 11, 12
  it('writes a share in points and judges it by the relative difference', () => {
    const share = (a: number, b: number) => labels(weekChange([w('W1', a), w('W2', b)], { type: 'perCard', good: 'down', minSample: 8, points: true }))
    expect(share(0.27, 0.19)).toBe('W1>W2 -8 better')
    expect(share(0.5, 0.53)).toBe('W1>W2 3 null')
    expect(share(0.05, 0.054)).toBe('W1>W2 0 null')
    expect(share(0, 0.2)).toBe('W1>W2 null null')
    expect(share(0, 0)).toBe('W1>W2 0 null')
  })

  // F-0817 crit. 12
  it('says why it cannot compare: too few cards, or only one week', () => {
    expect(card([w('W1', 4, 7), w('W2', 2, 9)])).toBe('fewCards')
    expect(card([w('W1', 4)])).toBe('oneWeek')
    expect(card([])).toBe('fewCards')
  })
})

describe('the situation at the end of the week', () => {
  const state = (...points: WeekPoint[]) => labels(weekChange(points, { type: 'state' }))

  // F-0817 crit. 10, 11
  it('compares the newest week with the one before, with no better or worse', () => {
    expect(state(p('a', 10), p('b', 40), p('c', 50, { running: true }))).toBe('b>c 25 null')
  })

  // F-0817 crit. 10, 12
  it('compares the newest measure with the one before it, and says when there is none', () => {
    expect(state(p('a', 10), p('b', null), p('c', 12), p('d', null))).toBe('a>c 20 null')
    expect(state(p('a', 10), p('b', null))).toBe('unmeasured')
    expect(state(p('a', 10))).toBe('oneWeek')
    expect(state(p('a', 10), p('b', 10))).toBe('a>b 0 null')
  })
})
