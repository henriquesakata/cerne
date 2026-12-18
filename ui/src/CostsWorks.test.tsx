import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'
import { formatInstant, readStored, resolvePrefs } from './datetime'
import type { CostsReport, WorkCostsReport } from './api'

// F-0614: a aba Trabalhos da tela de custos lê só o que o fechamento gravou no W-.

const api = vi.hoisted(() => ({
  fetchCosts: vi.fn<(q: string) => Promise<CostsReport>>(),
  fetchWorkCosts: vi.fn<(q: string) => Promise<WorkCostsReport>>(),
}))
vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchCosts: api.fetchCosts,
  fetchWorkCosts: api.fetchWorkCosts,
}))
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

const featuresReport = {
  since: '2026-10-01',
  until: '2026-10-18',
  weights: { input: 1, cache_creation: 1.25, cache_read: 0.1, output: 5 },
  mean: 0,
  median: 0,
  features: [],
  weeks: [],
  roles: {},
  markers: [],
  min_sample: 8,
  guard_level: 0.975,
  coverage: { delivered: 0, stamped: 0, epics: 0, level: 0, model: 0, effort: 0, vendor: 0, roles: 0, matched: 0 },
  options: { levels: [], models: [], vendors: [], efforts: [] },
} as unknown as CostsReport

const work = (id: string, extra: Partial<WorkCostsReport['works'][number]> = {}): WorkCostsReport['works'][number] => ({
  id,
  title: `Investigar ${id}`,
  actor: 'agent:m-1',
  started_at: '2026-10-05T14:00:00Z',
  ended_at: '2026-10-05T15:30:00Z',
  state: 'done',
  refs: [],
  active_seconds: 4500,
  weighted: 2_500_000,
  tokens: 3_000_000,
  ...extra,
})

const report = (extra: Partial<WorkCostsReport> = {}): WorkCostsReport => ({
  since: '2026-10-01',
  until: '2026-10-18',
  works: [
    work('W-0002', { state: 'abandoned', refs: ['F-0001', 'F-0002'], ended_at: '2026-10-07T10:00:00Z', started_at: '2026-10-07T09:00:00Z' }),
    work('W-0001'),
    work('W-0003', { unmeasured: 'no session transcript', weighted: 0, tokens: 0, active_seconds: null }),
  ],
  weighted: 5_000_000,
  tokens: 6_000_000,
  active_seconds: 9000,
  closed: 4,
  measured: 2,
  ...extra,
})

const view = (hash: string, features?: boolean | null) =>
  render(<Costs hash={hash} features={features} />)

beforeEach(() => {
  cleanup()
  api.fetchCosts.mockReset()
  api.fetchCosts.mockResolvedValue(featuresReport)
  api.fetchWorkCosts.mockReset()
  api.fetchWorkCosts.mockResolvedValue(report())
  window.location.hash = ''
})
afterEach(() => localStorage.clear())

// B-0131: plain DOM, not a role query per row. Role queries check every
// match's visibility through getComputedStyle up its ancestors, and over a
// 100-row page that cost seconds on a loaded machine.
const rowIds = () =>
  Array.from((screen.getByRole('table', { name: 'Trabalhos fechados no período' }) as HTMLTableElement).tBodies[0].rows, (tr) => tr.cells[0].textContent)

describe('Custos — aba Trabalhos', () => {
  // F-0614 crit. 5
  it('lista os trabalhos na ordem da resposta, com os campos, o total e a cobertura', async () => {
    view('#/costs?view=work&since=2026-10-01&until=2026-10-18')
    expect(await screen.findByRole('table', { name: 'Trabalhos fechados no período' })).toBeInTheDocument()
    expect(api.fetchWorkCosts).toHaveBeenCalledWith('since=2026-10-01&until=2026-10-18')
    expect(api.fetchCosts).not.toHaveBeenCalled()
    expect(screen.getByRole('tab', { name: 'Trabalhos' })).toHaveAttribute('aria-selected', 'true')
    expect(rowIds()).toEqual(['W-0002 · Investigar W-0002', 'W-0001 · Investigar W-0001', 'W-0003 · Investigar W-0003'].map((s) => expect.stringContaining(s.split(' · ')[0])))
    const row = within(screen.getByRole('table', { name: 'Trabalhos fechados no período' })).getAllByRole('row')[2]
    const cells = within(row).getAllByRole('cell').map((c) => c.textContent ?? '')
    const when = (s: string) => formatInstant(s, 'datetime', resolvePrefs(readStored(), 'pt-BR'))
    expect(cells.join('|')).toContain('Investigar W-0001')
    expect(cells).toContain('agent:m-1')
    expect(cells).toContain(when('2026-10-05T14:00:00Z'))
    expect(cells).toContain(when('2026-10-05T15:30:00Z'))
    expect(cells).toContain('concluído')
    expect(cells).toContain('1h 15min')
    expect(cells).toContain((3_000_000).toLocaleString('pt-BR', { notation: 'compact', maximumFractionDigits: 1 })) // raw tokens
    expect(cells).toContain((2_500_000).toLocaleString('pt-BR', { notation: 'compact', maximumFractionDigits: 1 }))
    expect(screen.getByText('abandonado')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'F-0001' })).toHaveAttribute('href', '#/f/F-0001')
    expect(screen.getByRole('link', { name: 'F-0002' })).toHaveAttribute('href', '#/f/F-0002')
    expect(screen.getByText('não medido: no session transcript')).toBeInTheDocument()
    expect(screen.getByText('4 trabalho(s) fechado(s) no período, 2 com custo')).toBeInTheDocument()
    expect(screen.getByRole('group', { name: 'Total do período' })).toHaveTextContent('2h 30min')
  })

  it('sem nenhum trabalho com refs, a coluna Refs não aparece', async () => {
    api.fetchWorkCosts.mockResolvedValue(report({ works: [work('W-0001'), work('W-0004')] }))
    view('#/costs?view=work')
    const table = await screen.findByRole('table', { name: 'Trabalhos fechados no período' })
    expect(within(table).getByRole('columnheader', { name: 'Título' })).toBeInTheDocument()
    expect(within(table).queryByRole('columnheader', { name: 'Refs' })).toBeNull()
  })

  // F-0614 crit. 6
  it('período sem trabalho com custo diz isso numa linha, sem tabela', async () => {
    api.fetchWorkCosts.mockResolvedValue(report({ works: [], closed: 0, measured: 0, weighted: 0, tokens: 0, active_seconds: 0 }))
    view('#/costs?view=work')
    expect(await screen.findByText('Nenhum trabalho fechado com custo no período.')).toBeInTheDocument()
    expect(screen.queryByRole('table')).toBeNull()
  })

  // F-0614 crit. 5
  it('as abas não misturam os dados e a troca mantém since e until', async () => {
    view('#/costs?since=2026-10-01&until=2026-10-18&level=leve')
    await screen.findByRole('group', { name: 'Filtros' }).catch(() => undefined)
    await waitFor(() => expect(api.fetchCosts).toHaveBeenCalled())
    expect(api.fetchWorkCosts).not.toHaveBeenCalled()
    expect(screen.getByRole('tab', { name: 'Features' })).toHaveAttribute('aria-selected', 'true')
    fireEvent.click(screen.getByRole('tab', { name: 'Trabalhos' }))
    expect(window.location.hash).toBe('#/costs?since=2026-10-01&until=2026-10-18&view=work')
  })

  // F-0614 crit. 5
  it('mudar o período na aba Trabalhos mantém view=work', async () => {
    view('#/costs?view=work&since=2026-10-01&until=2026-10-18')
    const from = await screen.findByLabelText('De')
    fireEvent.change(from, { target: { value: '2026-10-03' } })
    expect(window.location.hash).toContain('view=work')
    expect(window.location.hash).toContain('since=2026-10-03')
    expect(screen.queryByLabelText('Modelo')).toBeNull()
  })

  // F-0614 crit. 12
  it('com o fluxo de features desligado só há trabalhos, sem seletor de aba', async () => {
    view('#/costs', false)
    expect(await screen.findByRole('table', { name: 'Trabalhos fechados no período' })).toBeInTheDocument()
    expect(screen.queryByRole('tablist')).toBeNull()
    expect(api.fetchCosts).not.toHaveBeenCalled()
    cleanup()
    view('#/costs?view=features&level=leve', false)
    expect(await screen.findByRole('table', { name: 'Trabalhos fechados no período' })).toBeInTheDocument()
    expect(screen.queryByRole('tablist')).toBeNull()
  })
})

describe('Custos — fluxo de features ainda desconhecido', () => {
  // F-0614 crit. 12
  it('sem saber se o fluxo está ligado não mostra seletor de aba nem busca os custos de feature', async () => {
    view('#/costs', null)
    expect(screen.getByRole('heading', { name: 'Custos' })).toBeInTheDocument()
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.queryByRole('tablist')).toBeNull()
    expect(api.fetchCosts).not.toHaveBeenCalled()
    expect(api.fetchWorkCosts).not.toHaveBeenCalled()
  })
})

const many = (n: number) =>
  Array.from({ length: n }, (_, i) =>
    work(`W-${String(i + 1).padStart(4, '0')}`, {
      ended_at: new Date(Date.UTC(2026, 9, 1) + i * 3_600_000).toISOString(),
      weighted: (i + 1) * 10,
      tokens: (i + 1) * 20,
    }),
  )
const worksTable = () => screen.getByRole('table', { name: 'Trabalhos fechados no período' })

describe('Custos — aba Trabalhos: ordem e páginas (F-0616)', () => {
  // F-0616 crit. 3
  it('abre com Fim decrescente', async () => {
    view('#/costs?view=work')
    await screen.findByRole('table', { name: 'Trabalhos fechados no período' })
    expect(within(worksTable()).getByRole('columnheader', { name: 'Fim' })).toHaveAttribute('aria-sort', 'descending')
    expect(rowIds().map((s) => String(s).slice(0, 6))).toEqual(['W-0002', 'W-0001', 'W-0003']) // newest end first, ties by id
  })

  // F-0616 crit. 1, 3, 4
  it('Estado e Fim ordenam por valor nas duas direções; o fuso conta', async () => {
    api.fetchWorkCosts.mockResolvedValue(
      report({
        works: [
          work('W-0001', { state: 'done', ended_at: '2026-10-05T09:00:00-03:00' }), // 12:00Z
          work('W-0002', { state: 'abandoned', ended_at: '2026-10-05T10:00:00Z' }),
          work('W-0003', { state: 'done', ended_at: '2026-10-05T10:00:00.5Z' }),
        ],
      }),
    )
    const ids = () => rowIds().map((s) => String(s).slice(0, 6))
    for (const [q, want] of [
      ['sort=end&dir=asc', ['W-0002', 'W-0003', 'W-0001']],
      ['sort=end&dir=desc', ['W-0001', 'W-0003', 'W-0002']],
      ['sort=state&dir=asc', ['W-0002', 'W-0001', 'W-0003']], // abandonado < concluído
      ['sort=state&dir=desc', ['W-0001', 'W-0003', 'W-0002']],
    ] as const) {
      cleanup()
      view(`#/costs?view=work&${q}`)
      await screen.findByRole('table', { name: 'Trabalhos fechados no período' })
      expect(ids()).toEqual(want)
    }
  })

  // F-0616 crit. 1, 4
  it('cada coluna ordena nas duas direções, Refs não ordena e o não medido fica no fim', async () => {
    api.fetchWorkCosts.mockResolvedValue(
      report({
        works: [
          work('W-0001', { weighted: 30, tokens: 5, active_seconds: 10 }),
          work('W-0002', { weighted: 10, tokens: 9, active_seconds: 30, refs: ['F-0001'] }),
          work('W-0003', { unmeasured: 'no session transcript', weighted: 0, tokens: 0, active_seconds: null }),
        ],
      }),
    )
    const ids = () => rowIds().map((s) => String(s).slice(0, 6))
    const open = async (q: string) => {
      cleanup()
      view(`#/costs?view=work&${q}`)
      await screen.findByRole('table', { name: 'Trabalhos fechados no período' })
    }
    await open('sort=weighted&dir=asc')
    expect(ids()).toEqual(['W-0002', 'W-0001', 'W-0003'])
    expect(within(worksTable()).getByRole('columnheader', { name: 'Tokens ponderados' })).toHaveAttribute('aria-sort', 'ascending')
    expect(within(within(worksTable()).getByRole('columnheader', { name: 'Refs' })).queryByRole('button')).toBeNull()
    await open('sort=weighted&dir=desc')
    expect(ids()).toEqual(['W-0001', 'W-0002', 'W-0003'])
    await open('sort=tokens&dir=asc')
    expect(ids()).toEqual(['W-0001', 'W-0002', 'W-0003'])
    await open('sort=active&dir=asc')
    expect(ids()).toEqual(['W-0001', 'W-0002', 'W-0003'])
    await open('sort=active&dir=desc')
    expect(ids()).toEqual(['W-0002', 'W-0001', 'W-0003'])
    await open('sort=id&dir=desc')
    expect(ids()).toEqual(['W-0003', 'W-0002', 'W-0001'])
    for (const name of ['Id', 'Título', 'Estado', 'Tokens ponderados', 'Tokens', 'Tempo ativo', 'Quem', 'Início', 'Fim']) {
      expect(within(worksTable()).getByRole('button', { name })).toBeInTheDocument()
    }
  })

  // F-0616 crit. 1, 6
  it('o clique grava sort e dir na hash: crescente no primeiro, decrescente no segundo', async () => {
    view('#/costs?view=work')
    await screen.findByRole('table', { name: 'Trabalhos fechados no período' })
    fireEvent.click(within(worksTable()).getByRole('button', { name: 'Título' }))
    expect(window.location.hash).toBe('#/costs?view=work&sort=title&dir=asc')
    cleanup()
    view(window.location.hash)
    await screen.findByRole('table', { name: 'Trabalhos fechados no período' })
    fireEvent.click(within(worksTable()).getByRole('button', { name: 'Título' }))
    expect(window.location.hash).toBe('#/costs?view=work&sort=title&dir=desc')
  })

  // F-0616 crit. 5, 6, 7, 8
  it('250 trabalhos: 100 por página, hash restaura a página, totais contam todos', async () => {
    api.fetchWorkCosts.mockResolvedValue(report({ works: many(250), closed: 250, measured: 250 }))
    view('#/costs?view=work&sort=id&dir=asc&page=2')
    await screen.findByRole('table', { name: 'Trabalhos fechados no período' })
    const ids = rowIds().map((s) => String(s).slice(0, 6))
    expect(ids).toHaveLength(100)
    expect([ids[0], ids[99]]).toEqual(['W-0101', 'W-0200'])
    const nav = screen.getByRole('navigation', { name: 'Páginas da tabela' })
    expect(nav).toHaveTextContent('linhas 101–200 de 250')
    expect(within(nav).getByRole('button', { name: 'Página 2' })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByText('250 trabalho(s) fechado(s) no período, 250 com custo')).toBeInTheDocument()
    expect(screen.getByRole('group', { name: 'Total do período' })).toHaveTextContent('2h 30min') // the server's totals, not the page's
    fireEvent.click(within(nav).getByRole('button', { name: 'Próxima' }))
    expect(window.location.hash).toBe('#/costs?view=work&sort=id&dir=asc&page=3')
  })

  // F-0616 crit. 6
  it('mudar o período volta para a página 1; trocar de aba descarta ordem e página', async () => {
    api.fetchWorkCosts.mockResolvedValue(report({ works: many(250), closed: 250, measured: 250 }))
    view('#/costs?view=work&since=2026-10-01&until=2026-10-18&sort=id&dir=asc&page=2')
    fireEvent.change(await screen.findByLabelText('De'), { target: { value: '2026-10-03' } })
    expect(window.location.hash).toBe('#/costs?since=2026-10-03&until=2026-10-18&view=work&sort=id&dir=asc')
    fireEvent.click(screen.getByRole('tab', { name: 'Features' }))
    expect(window.location.hash).toBe('#/costs?since=2026-10-01&until=2026-10-18') // the tab switch reads the hash prop, which this test does not advance
  })

  // F-0616 crit. 6
  it('dir e page inválidos na hash são descartados', async () => {
    view('#/costs?view=work&sort=id&dir=up&page=1')
    await screen.findByRole('table', { name: 'Trabalhos fechados no período' })
    fireEvent.click(within(worksTable()).getByRole('button', { name: 'Título' }))
    expect(window.location.hash).toBe('#/costs?view=work&sort=title&dir=asc')
  })
})
