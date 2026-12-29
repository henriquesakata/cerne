import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'
import { CostDetailPage } from './CostDetail'
import type { CostDetail, CostsReport } from './api'
import { yieldingClock } from './yieldingClock'

yieldingClock()

// F-0687: o bloco Atrito da sessão do detalhe e a coluna Intervenções da lista.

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

const detail = (friction: unknown, interventions: number | null = null, cerne?: unknown): CostDetail =>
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
    interventions,
    report: { counters: { ...zero, input: 50 }, sidechain: zero, messages: 1, sessions: 1, unattributed: zero, friction, cerne },
    round_list: [],
    write_providers: [],
  }) as unknown as CostDetail

beforeEach(() => {
  cleanup()
  api.fetchCosts.mockReset()
  api.fetchCostDetail.mockReset()
  window.location.hash = ''
  localStorage.setItem('cerne-lang', 'pt-BR')
})
afterEach(() => localStorage.clear())

describe('Custos — atrito da sessão do detalhe (F-0687)', () => {
  // F-0687 crit. 4
  it('mostra mensagens digitadas, interrupções, compactações, leituras, arquivos distintos, releituras e os caminhos mais relidos', async () => {
    api.fetchCostDetail.mockResolvedValue(
      detail(
        {
          prompts: 7,
          interrupts: 2,
          compactions: 1,
          reads: 30,
          distinct_files: 20,
          rereads: 10,
          top_rereads: [
            { path: 'internal/cost/cost.go', count: 4 },
            { path: 'ui/src/Costs.tsx', count: 2 },
          ],
        },
        9,
      ),
    )
    render(<CostDetailPage id="F-0001" />)
    expect(await screen.findByRole('heading', { level: 2, name: 'Atrito da sessão' })).toBeInTheDocument()
    const block = screen.getByRole('heading', { level: 2, name: 'Atrito da sessão' }).closest('section') as HTMLElement
    const term = (name: string) => within(block).getByText(name).closest('div') as HTMLElement
    expect(term('Mensagens digitadas')).toHaveTextContent('7')
    expect(term('Interrupções')).toHaveTextContent('2')
    expect(term('Compactações')).toHaveTextContent('1')
    expect(term('Leituras')).toHaveTextContent('30')
    expect(term('Arquivos distintos')).toHaveTextContent('20')
    expect(term('Releituras')).toHaveTextContent('10')
    const top = within(block).getByRole('table', { name: 'Arquivos mais relidos' })
    expect(within(top).getAllByRole('row')).toHaveLength(3) // the header plus one row per path
    expect(within(top).getByRole('columnheader', { name: 'Vezes' })).toBeInTheDocument()
    expect(within(top).getByText('internal/cost/cost.go').closest('tr')).toHaveTextContent(/internal\/cost\/cost\.go\s*4$/)
  })

  // F-0687 crit. 6
  it('sem medida, diz isso e não mostra zero', async () => {
    api.fetchCostDetail.mockResolvedValue(detail(undefined))
    render(<CostDetailPage id="F-0001" />)
    const h = await screen.findByRole('heading', { level: 2, name: 'Atrito da sessão' })
    const block = h.closest('section') as HTMLElement
    expect(within(block).getByText(/^Sem medida: o card foi carimbado antes desta medida/)).toBeInTheDocument()
    expect(within(block).queryByText('Mensagens digitadas')).toBeNull()
  })
})

describe('Custos — atrito do cerne do detalhe (F-0689)', () => {
  const block = async () => {
    const h = await screen.findByRole('heading', { level: 2, name: 'Atrito do cerne' })
    return h.closest('section') as HTMLElement
  }

  // F-0689 crit. 4
  it('mostra chamadas e falhas por classe, os 5 comandos que mais falharam, os bytes por hook e o aviso de medida parcial', async () => {
    api.fetchCostDetail.mockResolvedValue(
      detail(undefined, null, {
        calls: 40,
        failed: 12,
        failed_by_class: { 'unknown-flag': 8, 'unknown-command': 4 },
        failed_by_command: { 'feature new': 4, show: 3, status: 2, lint: 1, push: 1, pull: 1 },
        hook_bytes: { 'session-start': 2048, gate: 300 },
        source: 'local-logs',
        sessions_without_log: 2,
      }),
    )
    render(<CostDetailPage id="F-0001" />)
    const sec = await block()
    const term = (name: string) => within(sec).getByText(name, { selector: 'dt' }).closest('div') as HTMLElement
    expect(term('Chamadas')).toHaveTextContent('40')
    expect(term('Falhas')).toHaveTextContent('12')
    const classes = within(sec).getByRole('table', { name: 'Falhas por classe' })
    expect(within(classes).getByText('unknown-flag').closest('tr')).toHaveTextContent(/unknown-flag\s*8$/)
    const cmds = within(sec).getByRole('table', { name: 'Comandos que mais falharam' })
    expect(within(cmds).getAllByRole('row')).toHaveLength(7) // the header, the 5 most failed and the rest
    expect(within(cmds).getByText('feature new').closest('tr')).toHaveTextContent(/feature new\s*4$/)
    expect(within(cmds).queryByText('push')).toBeNull()
    // the rest row keeps the column adding up to the failures: push, the 6th
    expect(within(cmds).getByText('mais 1 comando').closest('tr')).toHaveTextContent(/mais 1 comando\s*1$/)
    const hooks = within(sec).getByRole('table', { name: 'Texto injetado por hook' })
    expect(within(hooks).getByText('session-start').closest('tr')).toHaveTextContent(/session-start\s*2 KB$/)
    expect(within(sec).getByText(/^Medida parcial: .*registros desta máquina.*2 sessões do card sem registro/)).toBeInTheDocument()
  })

  // F-0689 crit. 4, 6: a palavra de topo desconhecida chega com o comando vazio
  it('rotula o comando vazio como comando desconhecido', async () => {
    api.fetchCostDetail.mockResolvedValue(
      detail(undefined, null, { calls: 2, failed: 2, failed_by_command: { '': 2 }, source: 'local-logs', sessions_without_log: 0 }),
    )
    render(<CostDetailPage id="F-0001" />)
    const cmds = within(await block()).getByRole('table', { name: 'Comandos que mais falharam' })
    expect(within(cmds).getByText('comando desconhecido').closest('tr')).toHaveTextContent(/comando desconhecido\s*2$/)
  })

  // F-0689 crit. 3, 4: a medida zerada de um card cujas sessões não têm registro mostra o zero e o aviso
  it('com zero chamadas e sessões sem registro, mostra o zero medido e o aviso de medida parcial', async () => {
    api.fetchCostDetail.mockResolvedValue(detail(undefined, null, { calls: 0, failed: 0, source: 'local-logs', sessions_without_log: 2 }))
    render(<CostDetailPage id="F-0001" />)
    const sec = await block()
    expect(within(sec).getByText('Chamadas').closest('div')).toHaveTextContent('0')
    expect(within(sec).getByText(/^Medida parcial: .*2 sessões do card sem registro/)).toBeInTheDocument()
    expect(within(sec).queryByText(/^Sem medida/)).toBeNull()
  })

  // F-0692 crit. 5
  it('F-0692 crit. 5: mostra as notas entregues e usadas, e diz sem medida quando faltam', async () => {
    api.fetchCostDetail.mockResolvedValue(
      detail(undefined, null, { calls: 1, failed: 0, source: 'local-logs', sessions_without_log: 0, notes_delivered: 6, notes_used: 2 }),
    )
    const { unmount } = render(<CostDetailPage id="F-0001" />)
    const sec = await block()
    expect(within(sec).getByText('Notas entregues').closest('div')).toHaveTextContent('6')
    expect(within(sec).getByText('Notas usadas depois').closest('div')).toHaveTextContent('2')
    unmount()
    api.fetchCostDetail.mockResolvedValue(detail(undefined, null, { calls: 1, failed: 0, source: 'local-logs', sessions_without_log: 0, notes_delivered: 6 }))
    render(<CostDetailPage id="F-0001" />)
    const used = within(await block()).getByText('Notas usadas depois').closest('div') as HTMLElement
    expect(used).toHaveTextContent('sem medida')
    expect(used).not.toHaveTextContent('0')
  })

  // F-0692 crit. 5
  it('F-0692 crit. 5: sem registro de entregas, a linha das notas diz sem medida e não mostra zero', async () => {
    api.fetchCostDetail.mockResolvedValue(detail(undefined, null, { calls: 1, failed: 0, source: 'local-logs', sessions_without_log: 0 }))
    render(<CostDetailPage id="F-0001" />)
    const sec = await block()
    expect(within(sec).getByText(/^Notas: sem medida/)).toBeInTheDocument()
    expect(within(sec).queryByText('Notas entregues')).toBeNull()
  })

  // F-0689 crit. 5
  it('sem medida, diz isso e não mostra zero', async () => {
    api.fetchCostDetail.mockResolvedValue(detail(undefined))
    render(<CostDetailPage id="F-0001" />)
    const sec = await block()
    expect(within(sec).getByText(/^Sem medida: o card não tem os registros/)).toBeInTheDocument()
    expect(within(sec).queryByText('Chamadas')).toBeNull()
  })

  // F-0689 crit. 4, 5: a medida sem falhas nem hooks mostra o que tem, sem tabela vazia nem aviso
  it('sem falhas e sem hooks, mostra as chamadas e nenhuma tabela', async () => {
    api.fetchCostDetail.mockResolvedValue(detail(undefined, null, { calls: 3, failed: 0, source: 'local-logs', sessions_without_log: 0 }))
    render(<CostDetailPage id="F-0001" />)
    const sec = await block()
    expect(within(sec).getByText('Chamadas').closest('div')).toHaveTextContent('3')
    expect(within(sec).queryByRole('table')).toBeNull()
    expect(within(sec).queryByText(/^Medida parcial/)).toBeNull()
  })
})

const listReport = (): CostsReport =>
  ({
    since: '2026-09-28',
    until: '2026-10-18',
    weights: { input: 1, cache_creation: 1.25, cache_read: 0.1, output: 5 },
    mean: 100,
    median: 100,
    features: [
      { ...detail(undefined, 4), id: 'F-0001', completed_at: '2026-09-29T12:00:00Z' },
      { ...detail(undefined, null), id: 'F-0002', completed_at: '2026-09-30T12:00:00Z' },
      { ...detail(undefined, 0), id: 'F-0003', completed_at: '2026-10-01T12:00:00Z' },
    ],
    weeks: [{ week: '2026-W40', start: '2026-09-28T00:00:00Z', median: 100, mean: 100, n: 3 }],
    roles: { builder: 100 },
    markers: [],
    min_sample: 8,
    guard_level: 0.975,
    coverage: { delivered: 3, stamped: 3, epics: 0, level: 3, model: 3, effort: 0, vendor: 3, roles: 3, matched: 3 },
    options: { levels: [], models: [], vendors: [], efforts: [] },
  }) as unknown as CostsReport

describe('Custos — coluna Intervenções (F-0687)', () => {
  // F-0687 crit. 5, 6
  it('mostra por card as intervenções, traço sem medida e zero medido, e ordena', async () => {
    api.fetchCosts.mockResolvedValue(listReport())
    render(<Costs hash="#/costs?sort=interventions&dir=desc" />)
    const table = await screen.findByRole('table', { name: 'Features do período' })
    expect(within(table).getByRole('button', { name: 'Intervenções' })).toBeInTheDocument()
    const cell = (id: string) => {
      const row = within(table).getByText(id).closest('tr') as HTMLElement
      const i = within(table).getAllByRole('columnheader').findIndex((h) => within(h).queryByRole('button', { name: 'Intervenções' }))
      return within(row).getAllByRole('cell')[i - 0] as HTMLElement
    }
    expect(cell('F-0001')).toHaveTextContent('4')
    expect(cell('F-0002')).toHaveTextContent('—')
    expect(cell('F-0003')).toHaveTextContent('0')
    const ids = () => within(table).getAllByRole('row').slice(1).map((r) => within(r).getAllByRole('cell')[0].textContent)
    expect(ids()).toEqual(['F-0001', 'F-0003', 'F-0002']) // desc: 4, 0, sem medida por último
    cleanup()
    render(<Costs hash="#/costs?sort=interventions&dir=asc" />)
    const asc = await screen.findByRole('table', { name: 'Features do período' })
    expect(within(asc).getAllByRole('row').slice(1).map((r) => within(r).getAllByRole('cell')[0].textContent)).toEqual(['F-0003', 'F-0001', 'F-0002'])
  })
})

describe('Custos — tempo e tamanho por comando do cerne (F-0781)', () => {
  const show = async (cerne: Record<string, unknown>) => {
    api.fetchCostDetail.mockResolvedValue(
      detail(undefined, null, { calls: 5, failed: 0, source: 'local-logs', sessions_without_log: 0, ...cerne }),
    )
    render(<CostDetailPage id="F-0001" />)
    const h = await screen.findByRole('heading', { level: 2, name: 'Atrito do cerne' })
    return h.closest('section') as HTMLElement
  }
  const cells = (table: HTMLElement) =>
    within(table)
      .getAllByRole('row')
      .map((r) => Array.from(r.children, (c) => c.textContent))

  // F-0781 crit. 8
  it('lista os comandos do que mais demorou ao que menos demorou, com os dois totais', async () => {
    const sec = await show({
      by_command: {
        show: { calls: 3, ms: 900, bytes: 2048 },
        lint: { calls: 1, ms: 12500, bytes: 82944 },
        cost: { calls: 1, ms: 95400, bytes: 1024 },
        push: { calls: 1, ms: 71300, bytes: 1024 },
        status: { calls: 1 },
      },
      total: { ms: 180100, bytes: 87040 },
      unmeasured: 1,
    })
    expect(cells(within(sec).getByRole('table', { name: 'Tempo e tamanho por comando' }))).toEqual([
      ['Comando', 'Chamadas', 'Tempo', 'Tamanho'],
      ['cost', '1', '1min 35s', '1 KB'],
      ['push', '1', '1min 11s', '1 KB'],
      ['lint', '1', '12,5s', '81 KB'],
      ['show', '3', '900ms', '2 KB'],
      ['status', '1', 'sem medida', 'sem medida'],
      ['Total', '7', '3min', '85 KB'],
    ])
    expect(sec).toHaveTextContent('1 chamada sem medida ficou de fora dos totais.')
    expect(sec).toHaveTextContent(/o que o comando escreveu/)
  })

  // F-0781 crit. 6, 8
  it('só com chamadas antigas, diz sem medida e nunca zero', async () => {
    const sec = await show({ by_command: { show: { calls: 2 } }, unmeasured: 2 })
    expect(cells(within(sec).getByRole('table', { name: 'Tempo e tamanho por comando' })).slice(1)).toEqual([
      ['show', '2', 'sem medida', 'sem medida'],
      ['Total', '2', 'sem medida', 'sem medida'],
    ])
    expect(sec).toHaveTextContent('2 chamadas sem medida ficaram de fora dos totais.')
  })

  // F-0781 crit. 6, 7
  it('com um carimbo de antes da medida, diz sem medida sem tabela', async () => {
    const sec = await show({})
    expect(within(sec).getByText('Tempo e tamanho por comando: sem medida.')).toBeInTheDocument()
    expect(within(sec).queryByRole('table', { name: 'Tempo e tamanho por comando' })).toBeNull()
  })
})
