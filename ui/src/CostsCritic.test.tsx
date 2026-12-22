import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'
import { CostDetailPage } from './CostDetail'
import type { CostDetail, CostsReport } from './api'
import { I18nProvider } from './i18n'
import { yieldingClock } from './yieldingClock'

yieldingClock()

// F-0688: the server counts the critic's findings; the screen only draws them,
// and a card with no record reads "sem registro", never 0.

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

const critic = (majors: number) => ({ passes: 1, majors, fixed: majors, refuted: 0, limits: 0 })

const report = (extra: Record<string, unknown> = {}) =>
  ({
    since: '2026-09-28',
    until: '2026-10-18',
    weights: { input: 1, cache_creation: 1.25, cache_read: 0.1, output: 5 },
    mean: 100,
    median: 100,
    features: [feat('F-0001', { critic: critic(3) }), feat('F-0002', { critic: null })],
    weeks: [{ week: '2026-W40', start: '2026-09-28T00:00:00Z', median: 100, mean: 100, n: 2 }],
    roles: { builder: 100 },
    markers: [],
    min_sample: 8,
    guard_level: 0.975,
    coverage: { delivered: 2, stamped: 2, epics: 0, level: 2, model: 2, effort: 0, vendor: 2, roles: 2, matched: 2 },
    options: { levels: [], models: [], vendors: [], efforts: [] },
    ...extra,
  }) as unknown as CostsReport

const detail = (extra: Record<string, unknown>) =>
  ({
    ...feat('F-0001'),
    report: { counters: { ...zero, input: 50 }, sidechain: zero, messages: 1, sessions: 1, unattributed: zero },
    round_list: [],
    write_providers: [],
    ...extra,
  }) as unknown as CostDetail

beforeEach(() => {
  cleanup()
  api.fetchCosts.mockReset()
  api.fetchCostDetail.mockReset()
  window.location.hash = ''
  localStorage.setItem('cerne-lang', 'pt-BR')
})
afterEach(() => localStorage.clear())

describe('Custos — achados do crítico (F-0688)', () => {
  // F-0688 crit. 2, 5
  it('a coluna mostra o total de graves e "sem registro" sem passada, nunca 0', async () => {
    api.fetchCosts.mockResolvedValue(report())
    render(<Costs hash="#/costs" />)
    const table = await screen.findByRole('table', { name: 'Features do período' })
    const idx = within(table)
      .getAllByRole('columnheader')
      .findIndex((h) => /Achados do crítico/.test(h.textContent ?? ''))
    expect(idx).toBeGreaterThan(-1)
    const cell = (id: string) => within(within(table).getByText(id).closest('tr') as HTMLElement).getAllByRole('cell')
    expect(cell('F-0001')[idx]).toHaveTextContent(/^3$/)
    expect(cell('F-0002')[idx]).toHaveTextContent(/^sem registro$/)
  })

  // F-0688 crit. 3, 5
  it('o detalhe lista cada passada com os textos sob cada disposição', async () => {
    api.fetchCostDetail.mockResolvedValue(
      detail({
        critic: { passes: 2, majors: 3, fixed: 1, refuted: 1, limits: 1 },
        critic_passes: [
          { n: 1, majors: 2, fixed: ['falta o teste de borda'], refuted: ['x.go:10 não é nulo'], limits: [] },
          { n: 2, majors: 1, fixed: [], refuted: [], limits: ['custo alto demais'] },
        ],
      }),
    )
    render(<CostDetailPage id="F-0001" />)
    const list = await screen.findByRole('list', { name: 'Passadas do crítico' })
    const [one, two] = within(list).getAllByRole('listitem', { name: /Passada/ })
    expect(one).toHaveTextContent('Passada 1')
    expect(one).toHaveTextContent('Corrigidos')
    expect(one).toHaveTextContent('falta o teste de borda')
    expect(one).toHaveTextContent('Refutados')
    expect(one).toHaveTextContent('x.go:10 não é nulo')
    expect(one).not.toHaveTextContent('Aceitos como limite')
    expect(two).toHaveTextContent('Aceitos como limite')
    expect(two).toHaveTextContent(/Passada 2 — 1 grave(?!s)/) // singular for one
    expect(two).toHaveTextContent('custo alto demais')
  })

  // F-0688 crit. 3
  it('uma disposição nula num servidor mais antigo não derruba o detalhe', async () => {
    api.fetchCostDetail.mockResolvedValue(
      detail({
        critic: { passes: 1, majors: 1, fixed: 1, refuted: 0, limits: 0 },
        critic_passes: [{ n: 1, majors: 1, fixed: ['um'], refuted: null, limits: null }],
      }),
    )
    render(<CostDetailPage id="F-0001" />)
    expect(await screen.findByText('um')).toBeInTheDocument()
  })

  // F-0688 crit. 3, 5
  it('o detalhe de um card sem passada diz "sem registro"', async () => {
    api.fetchCostDetail.mockResolvedValue(detail({ critic: null, critic_passes: [] }))
    render(<CostDetailPage id="F-0001" />)
    const h = await screen.findByRole('heading', { name: 'Passadas do crítico' })
    expect(h.closest('section')).toHaveTextContent('sem registro')
  })

  // F-0688 crit. 4
  it('a composição mostra a mediana de graves por nível e por componente, com N', async () => {
    api.fetchCosts.mockResolvedValue(
      report({
        critic_by_level: [
          { value: 'leve', n: 2, majors: 4, median: 2 },
          { value: 'unknown', n: 1, majors: 1, median: 1 },
        ],
        critic_by_component: [
          { value: 'app', n: 2, majors: 4, median: 2 },
          { value: 'unknown', n: 1, majors: 1, median: 1 },
          { value: 'zeta', n: 2, majors: 9, median: 4.5 },
        ],
      }),
    )
    render(<Costs hash="#/costs" />)
    const byLevel = await screen.findByRole('table', { name: 'Graves por nível' })
    expect(within(byLevel).getByText('leve').closest('tr')).toHaveTextContent(/2\s*4\s*2$/)
    expect(within(byLevel).getByText('sem nível')).toBeInTheDocument()
    const byComp = screen.getByRole('table', { name: 'Graves por componente' })
    expect(within(byComp).getByText('app').closest('tr')).toHaveTextContent(/2\s*4\s*2$/)
    expect(within(byComp).getByText('sem componente')).toBeInTheDocument()
    // Where the critic finds the most comes first, the cut with no component last,
    // and a half median reads in the viewer's locale.
    expect(within(byComp).getAllByRole('row').slice(1).map((r) => within(r).getByRole('rowheader').textContent)).toEqual(['zeta', 'app', 'sem componente'])
    expect(within(byComp).getByText('zeta').closest('tr')).toHaveTextContent(/4,5$/)
    expect(within(byLevel).getAllByRole('columnheader').map((h) => h.textContent)).toEqual(['Nível', 'N', 'Graves', 'Mediana'])
    expect(within(byLevel).getByRole('columnheader', { name: 'Nível' })).toBeInTheDocument()
    expect(within(byComp).getByRole('columnheader', { name: 'Componente' })).toBeInTheDocument()
  })

  // F-0688 crit. 4
  it('a seção abre com a soma dos graves e a divisão por disposição, em cima do que está na lista', async () => {
    const c = (majors: number, fixed: number, refuted: number, limits: number) => ({ passes: 1, majors, fixed, refuted, limits })
    api.fetchCosts.mockResolvedValue(
      report({
        features: [
          feat('F-0001', { critic: c(3, 2, 1, 0) }),
          feat('F-0002', { critic: c(1, 0, 0, 1) }),
          feat('F-0003', { critic: null }),
        ],
        critic_by_level: [{ value: 'leve', n: 2, majors: 4, median: 2 }],
      }),
    )
    const { unmount } = render(<Costs hash="#/costs" />)
    expect(
      await screen.findByText('4 graves em 2 cards com registro: 2 corrigidos, 1 refutado, 1 aceito como limite. 1 card sem registro.'),
    ).toBeInTheDocument()
    unmount()
    api.fetchCosts.mockResolvedValue(
      report({ features: [feat('F-0001', { critic: c(1, 1, 0, 0) })], critic_by_level: [{ value: 'leve', n: 1, majors: 1, median: 1 }] }),
    )
    render(<Costs hash="#/costs" />)
    expect(await screen.findByText('1 grave em 1 card com registro: 1 corrigido, 0 refutados, 0 aceitos como limite.')).toBeInTheDocument()
  })

  // F-0688 crit. 4
  it('a linha de resumo fala inglês, com singular e plural', async () => {
    localStorage.setItem('cerne-lang', 'en')
    const c = (majors: number, fixed: number, refuted: number, limits: number) => ({ passes: 1, majors, fixed, refuted, limits })
    api.fetchCosts.mockResolvedValue(
      report({
        features: [feat('F-0001', { critic: c(1, 1, 0, 0) }), feat('F-0002', { critic: null })],
        critic_by_level: [{ value: 'leve', n: 1, majors: 1, median: 1 }],
      }),
    )
    render(
      <I18nProvider>
        <Costs hash="#/costs" />
      </I18nProvider>,
    )
    expect(await screen.findByText('1 major in 1 card with a record: 1 fixed, 0 refuted, 0 accepted as a limit. 1 card with no record.')).toBeInTheDocument()
  })

  // F-0688 crit. 5
  it('sem nenhum card com registro, a seção do crítico não aparece', async () => {
    api.fetchCosts.mockResolvedValue(
      report({ features: [feat('F-0001', { critic: null }), feat('F-0002', { critic: null })], critic_by_level: [], critic_by_component: [] }),
    )
    render(<Costs hash="#/costs" />)
    expect(await screen.findByText('Feature F-0001')).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Achados do crítico' })).toBeNull()
    expect(screen.queryByText(/com registro:/)).toBeNull()
  })
})
