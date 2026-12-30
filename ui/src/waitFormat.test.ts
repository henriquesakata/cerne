import { describe, expect, it } from 'vitest'
import { fmtMs } from './costFormat'

// F-0805 crit. 7: the same table as internal/cli/statscalls_test.go (waitCases):
// keep the two alike.
const cases: [number, string][] = [
  [0, '0ms'], [999, '999ms'], [1000, '1.0s'], [1449, '1.4s'], [9949, '9.9s'], [9960, '10s'],
  [10_000, '10s'], [12_500, '13s'], [59_000, '59s'], [59_949, '1m0s'], [59_950, '1m0s'], [60_000, '1m0s'],
  [3_599_000, '59m59s'], [3_600_000, '1h0m0s'], [86_399_000, '23h59m59s'], [86_400_000, '1d0h0m0s'],
  [259_199_000, '2d23h59m59s'],
]

describe('fmtMs', () => {
  it.each(cases)('writes %i ms as %s', (ms, want) => {
    expect(fmtMs(ms, 'en')).toBe(want)
  })

  it("writes the decimal mark of the viewer's locale", () => {
    expect(fmtMs(1449, 'pt-BR')).toBe('1,4s')
  })
})
