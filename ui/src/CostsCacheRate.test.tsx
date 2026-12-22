import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'
import { CostDetailPage } from './CostDetail'
import type { CostDetail, CostsReport } from './api'
import { yieldingClock } from './yieldingClock'

yieldingClock()

// F-0686: the server computes the cache rate; the screen only draws it in %.

const api = vi.hoisted(() => ({
  fetchCosts: vi.fn<(q: string) => Promise<CostsReport>>(),
  fetchCostDetail: vi.fn<(id: string) => Promise<CostDetail>>(),
}))
vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchCosts: api.fetchCosts,
  fetchCostDetail: api.fetchCostDetail,
}))
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

const zero = { input: 0, cache_creation: 0, cache_read: 0, output: 0 }

const feat = (id: string, extra: Record<string, unknown> = {}) => ({
  id,
  title: `Feature ${id}`,
  level: 'leve',
  state: 'implemented',
  completed_at: '2026-09-29T12:00:00Z',
  weighted: 100,
  tokens: { ...zero, input: 50 },
  by_role: { builder: { ...zero, input: 50 } },
  by_model: { 'claude-opus-5-5': { ...zero, input: 50 } },
  by_effort: {},
  weighted_by_role: { builder: 100 },
  weighted_by_model: { 'claude-opus-5-5': 100 },
  weighted_by_effort: { unknown: 100 },
  gauntlet_share: 0,
  has_gauntlet: false,
  rounds: 0,
  defeats: 0,
  efforts: [],
  model_efforts: null,
  effort_source: 'unknown',
  vendors: ['anthropic'],
  time: null,
  ...extra,
})

const detail = (extra: Record<string, unknown>) =>
  ({
    ...feat('F-0001'),
    report: { counters: { ...zero, input: 50 }, sidechain: zero, messages: 1, sessions: 1, unattributed: zero },
    round_list: [],
    write_providers: [],
    ...extra,
  }) as unknown as CostDetail

const periodReport = (median: number | null) =>
  ({
    since: '2026-09-28',
    until: '2026-10-18',
    weights: { input: 1, cache_creation: 1.25, cache_read: 0.1, output: 5 },
    mean: 100,
    median: 100,
    features: [feat('F-0001', { cache_rate: 0.73 }), feat('F-0002', { cache_rate: null })],
    weeks: [{ week: '2026-W40', start: '2026-09-28T00:00:00Z', median: 100, mean: 100, n: 2 }],
    roles: { builder: 100 },
    markers: [],
    min_sample: 8,
    guard_level: 0.975,
    coverage: { delivered: 2, stamped: 2, epics: 0, level: 2, model: 2, effort: 0, vendor: 2, roles: 2, matched: 2 },
    options: { levels: [], models: [], vendors: [], efforts: [] },
    cache_rate_median: median,
  }) as unknown as CostsReport

beforeEach(() => {
  cleanup()
  api.fetchCosts.mockReset()
  api.fetchCostDetail.mockReset()
  window.location.hash = ''
  localStorage.setItem('cerne-lang', 'pt-BR')
})
afterEach(() => localStorage.clear())

describe('Custos — taxa de cache (F-0686)', () => {
  // F-0686 crit. 1, 4
  it('a coluna mostra a taxa em porcentagem inteira e "—" sem denominador, nunca 0%', async () => {
    api.fetchCosts.mockResolvedValue(periodReport(0.73))
    render(<Costs hash="#/costs" />)
    const table = await screen.findByRole('table', { name: 'Features do período' })
    expect(within(table).getByRole('columnheader', { name: /cache/ })).toBeInTheDocument()
    const idx = within(table)
      .getAllByRole('columnheader')
      .findIndex((h) => /cache/.test(h.textContent ?? ''))
    const cell = (id: string) => within(within(table).getByText(id).closest('tr') as HTMLElement).getAllByRole('cell')
    expect(cell('F-0001')[idx]).toHaveTextContent(/^73%$/)
    expect(cell('F-0002')[idx]).toHaveTextContent(/^—$/)
  })

  // F-0686 crit. 3, 4
  it('a mediana aparece no resumo, ao lado da mediana de peso; sem nenhuma taxa, "—"', async () => {
    api.fetchCosts.mockResolvedValue(periodReport(0.73))
    const { unmount } = render(<Costs hash="#/costs" />)
    const label = await screen.findByText('Lido do cache (mediana)')
    expect(label.closest('dl')).toContainElement(screen.getByText('Mediana por card'))
    expect(label.nextElementSibling).toHaveTextContent('73%')
    unmount()
    api.fetchCosts.mockResolvedValue(periodReport(null))
    render(<Costs hash="#/costs" />)
    expect((await screen.findByText('Lido do cache (mediana)')).nextElementSibling).toHaveTextContent('—')
  })

  // F-0686 crit. 2, 4
  it('o detalhe mostra a taxa total, por modelo e por papel', async () => {
    api.fetchCostDetail.mockResolvedValue(
      detail({
        cache_rate: 0.9,
        cache_rate_by_model: { 'claude-opus-5-5': 0.75 },
        cache_rate_by_role: { builder: 0.5 },
      }),
    )
    render(<CostDetailPage id="F-0001" />)
    const total = (await screen.findAllByText('Lido do cache'))[0]
    expect(total.nextElementSibling).toHaveTextContent('90%')
    const byRole = screen.getByRole('table', { name: 'Por papel' })
    expect(within(byRole).getByText('construtor').closest('tr')).toHaveTextContent('50%')
    const byModel = screen.getByRole('table', { name: 'Por modelo' })
    expect(within(byModel).getByText('claude-opus-5-5').closest('tr')).toHaveTextContent('75%')
  })

  // F-0686 crit. 2
  it('uma âncora sem divisão por papel mostra a taxa do total na linha desconhecida', async () => {
    api.fetchCostDetail.mockResolvedValue(
      detail({
        by_role: {},
        weighted_by_role: { unknown: 100 },
        cache_rate: 0.9,
        cache_rate_by_model: { 'claude-opus-5-5': 0.9 },
        cache_rate_by_role: {},
      }),
    )
    render(<CostDetailPage id="F-0001" />)
    const byRole = await screen.findByRole('table', { name: 'Por papel' })
    const rows = within(byRole).getAllByRole('row')
    expect(rows[1]).toHaveTextContent('90%')
  })

  // F-0686 crit. 4
  it('o detalhe sem denominador mostra "—" no total', async () => {
    api.fetchCostDetail.mockResolvedValue(detail({ cache_rate: null, cache_rate_by_model: {}, cache_rate_by_role: {} }))
    render(<CostDetailPage id="F-0001" />)
    const total = (await screen.findAllByText('Lido do cache'))[0]
    expect(total.nextElementSibling).toHaveTextContent('—')
  })
})
