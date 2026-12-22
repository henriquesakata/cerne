import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'
import { CostDetailPage } from './CostDetail'
import type { CostDetail, CostsReport } from './api'
import { yieldingClock } from './yieldingClock'

yieldingClock()

// F-0685: o bloco Ferramentas do detalhe e do período, das âncoras `## Custo`.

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

const many: Record<string, { calls: number }> = {}
for (let i = 0; i < 12; i++) many[`tool${String(i).padStart(2, '0')}`] = { calls: 20 - i }

const detail = (tools: unknown): CostDetail =>
  ({
    id: 'F-0001',
    title: 'Primeira',
    level: 'leve',
    state: 'implemented',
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
    report: { counters: { ...zero, input: 50 }, sidechain: zero, messages: 1, sessions: 1, unattributed: zero, tools },
    round_list: [],
    write_providers: [],
  }) as unknown as CostDetail

const rowOf = (table: HTMLElement, name: string) => within(table).getByText(name).closest('tr') as HTMLElement

beforeEach(() => {
  cleanup()
  api.fetchCosts.mockReset()
  api.fetchCostDetail.mockReset()
  window.location.hash = ''
  localStorage.setItem('cerne-lang', 'pt-BR')
})
afterEach(() => localStorage.clear())

describe('Custos — ferramentas do detalhe (F-0685)', () => {
  // F-0685 crit. 4
  it('por papel, as 10 mais chamadas com chamadas, falhas e volume; o resto numa linha; os subagentes por tipo', async () => {
    api.fetchCostDetail.mockResolvedValue(
      detail({
        by_role: {
          main: many,
          builder: { Bash: { calls: 9, failed: 2, bytes: 2048 }, mcp__plug__shot: { calls: 1, bytes: 10, images: 3 } },
        },
        subagents: { dev: { count: 2, calls: 9 }, subagent: { count: 1, calls: 0 } },
      }),
    )
    render(<CostDetailPage id="F-0001" />)
    expect(await screen.findByRole('heading', { level: 2, name: 'Ferramentas' })).toBeInTheDocument()
    // cada tabela diz, à vista, de que papel é
    expect(screen.getByRole('heading', { level: 3, name: 'TL (main)' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 3, name: 'construtor' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 3, name: 'Subagentes por tipo' })).toBeInTheDocument()
    const main = screen.getByRole('table', { name: 'Ferramentas de TL (main)' })
    expect(within(main).getAllByRole('row')).toHaveLength(1 + 10 + 1) // header, 10 tools, "outras"
    expect(within(main).queryByText('tool10')).toBeNull()
    expect(rowOf(main, 'tool00')).toHaveTextContent(/tool00.*20/)
    expect(
      within(main)
        .getByText(/outras 2 ferramentas/)
        .closest('tr'),
    ).toHaveTextContent(/outras 2 ferramentas.*19/) // 10 + 9
    const builder = screen.getByRole('table', { name: 'Ferramentas de construtor' })
    expect(rowOf(builder, 'Bash')).toHaveTextContent(/Bash.*9.*2.*2 KB/)
    expect(rowOf(builder, 'mcp__plug__shot')).toHaveTextContent(/mcp__plug__shot.*1.*0.*10 B.*3 imagens/)
    expect(within(rowOf(builder, 'Bash')).getByText('Bash').tagName).toBe('CODE')
    const subs = screen.getByRole('table', { name: 'Subagentes por tipo' })
    expect(rowOf(subs, 'dev')).toHaveTextContent(/dev.*2.*9/)
    expect(rowOf(subs, 'subagent')).toHaveTextContent(/subagent.*1.*0/)
  })

  // F-0685 crit. 6
  it('sem medida, diz isso e não mostra zero', async () => {
    api.fetchCostDetail.mockResolvedValue(detail(undefined))
    render(<CostDetailPage id="F-0001" />)
    // The session friction block says the same sentence for its own measure: look inside the tools section.
    const tools = (await screen.findByRole('heading', { level: 2, name: 'Ferramentas' })).closest('section') as HTMLElement
    expect(within(tools).getByText(/^Sem medida: o card foi carimbado antes/)).toBeInTheDocument()
    expect(screen.queryByRole('table', { name: /Ferramentas de/ })).toBeNull()
  })
})

const periodReport = (tools: unknown): CostsReport =>
  ({
    since: '2026-09-28',
    until: '2026-10-18',
    weights: { input: 1, cache_creation: 1.25, cache_read: 0.1, output: 5 },
    mean: 100,
    median: 100,
    features: [
      { ...detail(undefined), completed_at: '2026-09-29T12:00:00Z' },
      { ...detail(undefined), id: 'F-0002', completed_at: '2026-09-30T12:00:00Z' },
    ],
    weeks: [{ week: '2026-W40', start: '2026-09-28T00:00:00Z', median: 100, mean: 100, n: 2 }],
    roles: { builder: 100 },
    markers: [],
    min_sample: 8,
    guard_level: 0.975,
    coverage: { delivered: 2, stamped: 2, epics: 0, level: 2, model: 2, effort: 0, vendor: 2, roles: 2, matched: 2 },
    options: { levels: [], models: [], vendors: [], efforts: [] },
    tools,
  }) as unknown as CostsReport

describe('Custos — ferramentas do período (F-0685)', () => {
  // F-0685 crit. 5
  it('soma as mais chamadas dos cards do filtro e diz quantos ficaram sem medida', async () => {
    api.fetchCosts.mockResolvedValue(
      periodReport({
        measured: 1,
        not_measured: 1,
        top: [
          { name: 'Bash', calls: 8, failed: 1, bytes: 3072, images: 0 },
          { name: 'Read', calls: 2, failed: 0, bytes: 10, images: 0 },
        ],
      }),
    )
    render(<Costs hash="#/costs" />)
    const table = await screen.findByRole('table', { name: 'Ferramentas do período' })
    expect(rowOf(table, 'Bash')).toHaveTextContent(/Bash.*8.*1.*3 KB/)
    expect(screen.getByText(/1 de 2 features sem medida de ferramentas/)).toBeInTheDocument()
  })

  // F-0685 crit. 6
  it('nenhum card com medida: diz que não há medida, sem tabela de zeros', async () => {
    api.fetchCosts.mockResolvedValue(periodReport({ measured: 0, not_measured: 2, top: [] }))
    render(<Costs hash="#/costs" />)
    expect(await screen.findByText(/^Sem medida: nenhuma das/)).toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'Ferramentas do período' })).toBeNull()
  })
})
