import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'

vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

const side = (n: number, median: number) => ({
  from: '2026-10-05T00:00:00Z', to: '2026-11-02T00:00:00Z', delivered: n, excluded_no_cost: 0, excluded_epic: 0, excluded_no_gauntlet: 0,
  n, median, p25: median, p75: median, raw_median: { input: 1, cache_creation: 1, cache_read: 1, output: 1 }, unattributed_median: 0,
  coverage: 1, with_gauntlet: n, returned_share: 0, escaped_share: 0,
})
const marker = (id: string) => ({
  id, title: `Mudança ${id}`, at: '2026-05-01T00:00:00Z', before: side(30, 4e6), after: side(30, 3e6), verdict: 'melhorou', code: 'cost',
  reason: '', guarded: true, cost: 'melhorou', returned: 'ok', escaped: 'ok', cost_ratio_ci: [0.6, 0.9], returned_diff_ci: [0, 0], escaped_diff_ci: [0, 0],
})
const panel = {
  rework: { n: 3, excluded_no_cycle: 0, weeks: [], levels: [], facets: [], top_weeks: 8, top: [] },
  weeks: [{ week: '2026-W10', start: '2026-03-02T00:00:00Z', median: 4e6, n: 2, delivered: 2 }],
  markers: [marker('D-0001')], excluded_no_cost: 5, excluded_epic: 0, excluded_no_gauntlet: 0, min_sample: 8, guard_level: 0.975,
}
// A period with nothing stamped: the history below does not depend on it.
const costs = {
  since: '2026-11-01', until: '2026-12-22', weights: { input: 1, cache_creation: 1, cache_read: 1, output: 1 }, mean: 0, median: 0,
  features: [], weeks: [], roles: {}, markers: [], min_sample: 8, guard_level: 0.975,
  coverage: { delivered: 0, stamped: 0, epics: 0, level: 0, model: 0, effort: 0, vendor: 0, roles: 0, matched: 0 },
  options: { levels: [], models: [], vendors: [], efforts: [] }, tools: { measured: 0, not_measured: 0, top: [] },
  cache_rate_median: null, critic_by_level: [], critic_by_component: [], unstamped: [],
}

const calls: string[] = []
function stub() {
  calls.length = 0
  vi.stubGlobal('fetch', (url: string) => {
    calls.push(String(url))
    const body = String(url).includes('/process-perf') ? panel : costs
    return Promise.resolve({ ok: true, json: () => Promise.resolve(body) })
  })
}
const panelCalls = () => calls.filter((u) => u.endsWith('/process-perf')).length

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const detail = (name: string) => screen.getByRole('heading', { name }).closest('details')!
const open = (name: string) => {
  const d = detail(name)
  d.open = true
  fireEvent(d, new Event('toggle'))
}

describe('the process panel in the Features tab of #/costs', () => {
  // F-0708 crit. 15
  it('keeps the series, the changes and the rework closed, and fetches on the first opening', async () => {
    stub()
    render(<Costs hash="#/costs" />)
    for (const name of ['Série do processo', 'Antes e depois de cada mudança', 'Retrabalho do ciclo']) {
      await screen.findByRole('heading', { name })
      expect(detail(name).open).toBe(false)
    }
    expect(panelCalls()).toBe(0)
    open('Antes e depois de cada mudança')
    expect(await screen.findByText(/5 entregue\(s\) sem custo carimbado/)).toBeInTheDocument()
    open('Série do processo')
    expect(screen.getByText('2026-W10')).toBeInTheDocument()
    open('Retrabalho do ciclo')
    expect(screen.getByText('Nenhuma entrega com eventos de ciclo ainda.')).toBeInTheDocument()
    expect(panelCalls()).toBe(1)
  })

  // F-0786 crit. 7
  it('marks in the series the weeks under the minimum sample', async () => {
    stub()
    render(<Costs hash="#/costs" />)
    await screen.findByRole('heading', { name: 'Série do processo' })
    open('Série do processo')
    await screen.findByText('2026-W10')
    const svg = detail('Série do processo').querySelector('svg')!
    expect(svg.querySelector('circle')).toHaveClass('few')
    expect(svg.textContent).toContain('2 cards')
    expect(svg.querySelector('title')!.textContent).toMatch(/, n=2, poucos cards$/)
  })

  // F-0708 crit. 8
  it('opens the before and after of the change in the hash, in or out of the period', async () => {
    stub()
    render(<Costs hash="#/costs?marker=D-0001" />)
    expect(await screen.findByRole('region', { name: 'D-0001 — Mudança D-0001' })).toBeInTheDocument()
  })

  // F-0708 crit. 8
  it.each(['#/costs?marker=D-9999', '#/costs?marker=nope'])('opens nothing for %s', async (hash) => {
    stub()
    render(<Costs hash={hash} />)
    await screen.findByRole('heading', { name: 'Série do processo' })
    await new Promise((r) => setTimeout(r, 0))
    expect(screen.queryByRole('region')).toBeNull()
    expect(screen.queryByRole('alert')).toBeNull()
  })
})
