import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'
import { formatInstant, readStored, resolvePrefs } from './datetime'
import type { CostsReport, WorkCostsReport } from './api'
import { I18nProvider } from './i18n'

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
  models: ['claude-opus-5-5', 'claude-sonnet-5'],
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
    const listed = within(screen.getByRole('table', { name: 'Trabalhos fechados no período' })) // the costliest bars link them too (F-0706)
    expect(listed.getByRole('link', { name: 'F-0001' })).toHaveAttribute('href', '#/f/F-0001')
    expect(listed.getByRole('link', { name: 'F-0002' })).toHaveAttribute('href', '#/f/F-0002')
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

// F-0706: indicadores e gráficos acima da tabela.
const split = () => {
  const measured = [
    work('W-0001', { ended_at: '2026-10-06T10:00:00Z', weighted: 6_000_000, refs: ['F-0001', 'W-0009'], weighted_by_model: { 'claude-opus-5-5': 5_000_000, 'claude-sonnet-5': 1_000_000 } }),
    work('W-0002', { ended_at: '2026-10-13T10:00:00Z', weighted: 3_000_000, weighted_by_model: { 'claude-opus-5-5': 3_000_000 } }),
    work('W-0003', { ended_at: '2026-10-13T11:00:00Z', weighted: 1_000_000, weighted_by_model: null }),
  ]
  const unmeasured = work('W-0004', { unmeasured: 'no session transcript', weighted: 0, tokens: 0, active_seconds: null, weighted_by_model: null })
  return report({ until: '2026-10-14', works: [...measured, unmeasured], weighted: 10_000_000, closed: 6, measured: 3 })
}

// Intl separates a number from its unit with a no-break space.
const flat = (el: Element) => el.textContent!.replace(/\s/g, ' ')
const lines = (name: string) => within(screen.getByRole('list', { name })).getAllByRole('listitem').map(flat)
const WEEKS = 'Gasto de cada semana de fechamento'
const kpis = () => [...screen.getByRole('group', { name: 'Total do período' }).children].map((d) => flat(d.querySelector('dt')!) + '=' + flat(d.querySelector('dd')!))
const load = async (r: WorkCostsReport, features?: boolean) => {
  api.fetchWorkCosts.mockResolvedValue(r)
  view('#/costs?view=work', features)
  await screen.findByRole('group', { name: 'Total do período' })
}

describe('Custos — aba Trabalhos: indicadores e gráficos (F-0706)', () => {
  // F-0706 crit. 1
  it('mostra cobertura, indicadores, semana, mais caros, modelos e detalhes, nessa ordem', async () => {
    await load(split())
    const parts = [
      screen.getByText('6 trabalho(s) fechado(s) no período, 3 com custo'),
      screen.getByRole('group', { name: 'Total do período' }),
      screen.getByRole('heading', { name: 'Gasto por semana de fechamento (UTC) e por modelo' }),
      screen.getByRole('heading', { name: 'Trabalhos mais caros' }),
      screen.getByRole('heading', { name: 'Gasto por modelo' }),
      screen.getByRole('table', { name: 'Trabalhos fechados no período' }),
    ]
    parts.slice(1).forEach((el, i) => expect(parts[i].compareDocumentPosition(el)).toBe(Node.DOCUMENT_POSITION_FOLLOWING))
  })

  // F-0706 crit. 2, 9
  it('quatro indicadores sobre os medidos; a cobertura diz quantos ficaram sem medida', async () => {
    await load(split())
    expect(kpis()).toEqual(['Tokens ponderados=10 mi', 'Mediana por trabalho=3 mi', 'Parte do mais caro=60%', 'Tempo ativo=2h 30min'])
    expect(flat(screen.getByText('6 trabalho(s) fechado(s) no período, 3 com custo'))).toContain('· 3 sem medida')
  })

  // F-0706 crit. 3, 4, 9, 13
  it('colunas por semana de fechamento e modelo, com o total em cima, a parcial por texto e nome acessível', async () => {
    await load(split())
    const chart = screen.getByRole('img', { name: /Gasto por semana de fechamento \(UTC\) e por modelo/ })
    expect(chart.getAttribute('aria-label')!.replace(/\s/g, ' ')).toBe('Gasto por semana de fechamento (UTC) e por modelo: 10 mi em 2 semanas')
    expect([...chart.querySelectorAll('.costs-week-total')].map(flat)).toEqual(['6 mi', '4 mi']) // they add up to the spend
    expect(lines(WEEKS)).toEqual([
      'W41: 6 mi — claude-opus-5-5 5 mi, claude-sonnet-5 1 mi',
      'W42 (parcial): 4 mi — claude-opus-5-5 3 mi, desconhecido 1 mi',
    ])
    expect(lines('Modelos no gasto semanal')).toEqual(['claude-opus-5-5', 'claude-sonnet-5', 'desconhecido'])
  })

  // F-0706 crit. 5, 9, 13
  it('os 5 trabalhos mais caros, com id, título, valor, parte e os cards ligados', async () => {
    await load(split())
    expect(lines('Trabalhos mais caros')).toEqual([
      'W-0001 Investigar W-0001F-0001, W-00096 mi · 60%',
      'W-0002 Investigar W-00023 mi · 30%',
      'W-0003 Investigar W-00031 mi · 10%',
    ])
    const top = within(screen.getByRole('list', { name: 'Trabalhos mais caros' }))
    expect(top.getByRole('link', { name: 'F-0001' })).toHaveAttribute('href', '#/f/F-0001')
    expect(top.getAllByRole('link')).toHaveLength(1) // a W- has no page: text, never a dead link
    cleanup()
    const long = 'Investigar um título longo demais para uma linha do gráfico '.repeat(4).trim()
    const works = many(8)
    works[7].title = long
    await load(report({ works, weighted: 360, closed: 8, measured: 8 }))
    expect(lines('Trabalhos mais caros')).toHaveLength(5)
    expect(screen.getByTitle(`W-0008 ${long}`)).toBeInTheDocument()
  })

  // F-0706 crit. 6, 13
  it('gasto por modelo com valor, parte e a mesma cor do gráfico semanal', async () => {
    await load(split())
    expect(lines('Gasto por modelo')).toEqual(['claude-opus-5-58 mi · 80%', 'claude-sonnet-51 mi · 10%', 'desconhecido1 mi · 10%'])
    const bars = [...screen.getByRole('list', { name: 'Gasto por modelo' }).querySelectorAll('.usage-bar-fill')]
    const legend = [...screen.getByRole('list', { name: 'Modelos no gasto semanal' }).querySelectorAll('.costs-swatch')]
    const seg = (el: Element) => [...el.classList].find((c) => c.startsWith('costs-seg-'))
    expect(bars.map(seg)).toEqual(legend.map(seg))
    expect(new Set(bars.map(seg)).size).toBe(3)
  })
  // F-0706 crit. 6
  it('um modelo tem a mesma cor com e sem os outros no período', async () => {
    const models = ['claude-fable-5-1', 'claude-sonnet-5-6']
    const colour = (r: HTMLElement) => [...within(r).getByText('claude-sonnet-5-6').closest('li')!.querySelector('.costs-swatch')!.classList].find((c) => c.startsWith('costs-seg-'))
    const legend = () => screen.getByRole('list', { name: 'Modelos no gasto semanal' })
    const one = (by: Record<string, number>) => report({ works: [work('W-0001', { weighted: 2, weighted_by_model: by })], weighted: 2, closed: 1, measured: 1, models })
    await load(one({ 'claude-sonnet-5-6': 1, 'claude-fable-5-1': 1 }))
    const together = colour(legend())
    cleanup()
    await load(one({ 'claude-sonnet-5-6': 2 }))
    expect(colour(legend())).toBe(together)
  })

  // F-0706 crit. 7
  it('servidor antigo: semana sem divisão e o bloco por modelo diz que não há medida', async () => {
    await load(report({ works: [work('W-0001'), work('W-0002')], closed: 2 }))
    expect(screen.getByRole('heading', { name: 'Gasto por semana de fechamento (UTC)' })).toBeInTheDocument()
    expect(lines(WEEKS)).toEqual(['W41: 5 mi'])
    expect(screen.getByRole('img', { name: /Gasto por semana/ }).querySelectorAll('rect')).toHaveLength(1)
    expect(screen.queryByRole('list', { name: 'Modelos no gasto semanal' })).toBeNull()
    expect(screen.queryByRole('list', { name: 'Gasto por modelo' })).toBeNull()
    expect(screen.getByRole('heading', { name: 'Gasto por modelo' }).parentElement).toHaveTextContent('Sem medida por modelo.')
  })

  // F-0706 crit. 11
  it('um só trabalho medido: uma coluna, uma barra em cada lista', async () => {
    await load(report({ works: [work('W-0001', { weighted_by_model: { 'claude-opus-5-5': 2_500_000 } })], weighted: 2_500_000, closed: 1, measured: 1 }))
    expect(screen.getByRole('img', { name: /em 1 semana$/ }).querySelectorAll('rect')).toHaveLength(1)
    expect(lines('Trabalhos mais caros')).toHaveLength(1)
    expect(lines('Gasto por modelo')).toEqual(['claude-opus-5-52,5 mi · 100%'])
  })
})

describe('Custos — aba Trabalhos: sem medida (F-0706)', () => {
  const none = 'trabalho(s) fechado(s) no período, nenhum com custo medido. O custo é gravado ao fechar o trabalho; os fechados antes desse registro ficam sem medida.'
  // F-0706 crit. 9, 10
  it('fechados sem nenhum custo medido: uma frase no lugar dos indicadores e gráficos; a tabela diz os motivos', async () => {
    api.fetchWorkCosts.mockResolvedValue(
      report({ works: [work('W-0003', { unmeasured: 'no session transcript', weighted: 0, tokens: 0, active_seconds: null })], weighted: 0, tokens: 0, active_seconds: 0, closed: 25, measured: 0 }),
    )
    view('#/costs?view=work')
    expect(await screen.findByText(`25 ${none}`)).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'Total do período' })).toBeNull()
    expect(screen.queryByRole('img')).toBeNull()
    expect(screen.queryByRole('list', { name: 'Trabalhos mais caros' })).toBeNull()
    expect(screen.queryByText(/25 com custo|, 0 com custo/)).toBeNull() // said once
    expect(screen.getByText('não medido: no session transcript')).toBeInTheDocument()
  })

  // F-0706 crit. 10
  it('fechados sem nenhum registro de custo: a mesma frase, sem tabela e sem "nenhum fechado"', async () => {
    api.fetchWorkCosts.mockResolvedValue(report({ works: [], weighted: 0, tokens: 0, active_seconds: 0, closed: 25, measured: 0 }))
    view('#/costs?view=work')
    expect(await screen.findByText(`25 ${none}`)).toBeInTheDocument()
    expect(screen.queryByRole('table')).toBeNull()
    expect(screen.queryByText('Nenhum trabalho fechado com custo no período.')).toBeNull()
  })
})

describe('Custos — aba Trabalhos: a tabela em detalhe (F-0706)', () => {
  const details = () => screen.getByRole('table', { name: 'Trabalhos fechados no período' }).closest('details')!
  const open = async (hash: string) => {
    cleanup()
    view(hash)
    await screen.findByRole('table', { name: 'Trabalhos fechados no período' })
  }
  // F-0706 crit. 2, 8, 12
  it('fica fechada por padrão, com a contagem no rótulo e os tokens brutos dentro', async () => {
    await open('#/costs?view=work')
    expect(details().open).toBe(false)
    expect(details().querySelector('summary')).toHaveTextContent('Trabalhos com registro de custo3')
    expect(flat(details())).toContain('Tokens brutos no período: 6 mi')
    expect(flat(screen.getByRole('group', { name: 'Total do período' }))).not.toContain('brutos')
  })
  // F-0706 crit. 8
  it('uma hash com sort ou page abre o detalhe', async () => {
    for (const q of ['sort=id', 'page=2']) {
      await open(`#/costs?view=work&${q}`)
      expect(details().open).toBe(true)
    }
  })
})

describe('Custos — aba Trabalhos com o fluxo de features desligado (F-0706)', () => {
  // F-0706 crit. 14
  it.each(['pt-BR', 'en'] as const)('mesmo conteúdo, sem citar cards nem a aba Features (%s)', async (lang) => {
    localStorage.setItem('cerne-lang', lang)
    for (const r of [split(), report({ works: [], closed: 2, measured: 0 }), report({ works: [], closed: 0, measured: 0 })]) {
      cleanup()
      api.fetchWorkCosts.mockResolvedValue(r)
      render(
        <I18nProvider>
          <Costs hash="#/costs" features={false} />
        </I18nProvider>,
      )
      await waitFor(() => expect(document.querySelector('.costs-context')).not.toBeNull())
      expect(document.querySelector('main')!.textContent).not.toMatch(/card|feature/i)
      expect(screen.queryByRole('tablist')).toBeNull()
      // the accessible names say no more than the text
      for (const el of document.querySelectorAll('[aria-label]')) expect(el.getAttribute('aria-label')).not.toMatch(/card|feature/i)
    }
  })
  // F-0706 crit. 14
  it('um trabalho com refs continua com o link', async () => {
    await load(split(), false)
    expect(within(screen.getByRole('list', { name: 'Trabalhos mais caros' })).getByRole('link', { name: 'F-0001' })).toHaveAttribute('href', '#/f/F-0001')
  })
})

describe('Custos — trabalhos de dreaming', () => {
  const rows = [
    work('W-0001'),
    work('W-0007', { dream: 'notes', weighted: 1_000_000, tokens: 1_100_000, active_seconds: 60 }),
    work('', { title: '', dream: 'sessions', weighted: 500_000, tokens: 600_000, active_seconds: null, weighted_by_model: { 'm-1': 500_000 } }),
  ]
  const withDreams = () => api.fetchWorkCosts.mockResolvedValue(report({ works: rows, closed: 2, measured: 2, weighted: 4_000_000, tokens: 4_700_000 }))
  const table = () => screen.findByRole('table', { name: 'Trabalhos fechados no período' })
  const compact = (n: number) => n.toLocaleString('pt-BR', { notation: 'compact', maximumFractionDigits: 1 })

  // F-0731 crit. 6
  it('marca o trabalho de dreaming e lista a passada de API sem id', async () => {
    withDreams()
    view('#/costs?view=work')
    const t = await table()
    expect(t.textContent).toContain('dreaming: notas')
    expect(t.textContent).toContain('dreaming: sessões')
    expect(rowIds()).toContain('—')
    expect(rowIds()).toHaveLength(3)
  })

  // F-0731 crit. 6
  it('o filtro vai para a hash e o total segue o filtro', async () => {
    withDreams()
    view('#/costs?view=work')
    await table()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Só dreaming' }))
    expect(window.location.hash).toBe('#/costs?view=work&dream=1')
    cleanup()
    view('#/costs?view=work&dream=1')
    await table()
    expect(rowIds()).toHaveLength(2)
    expect(rowIds()).not.toContain('W-0001')
    const totals = screen.getByRole('group', { name: 'Total do período' })
    expect(totals.textContent).toContain(compact(1_500_000))
    expect(screen.getByText('2 registro(s) com dreaming no período, 2 com custo')).toBeInTheDocument()
  })

  // F-0731 crit. 6
  it('com passada de API entre as linhas, a cobertura não a chama de trabalho fechado', async () => {
    withDreams()
    view('#/costs?view=work')
    await table()
    expect(screen.getByText('2 trabalho(s) fechado(s) ou passada(s) de API no período, 2 com custo')).toBeInTheDocument()
  })

  it('sem passada de dreaming, o filtro não aparece', async () => {
    view('#/costs?view=work')
    await table()
    expect(screen.queryByRole('checkbox', { name: 'Só dreaming' })).toBeNull()
  })
})

describe('Custos — modelo da passada de API e trabalho compartilhado', () => {
  const table = () => screen.findByRole('table', { name: 'Trabalhos fechados no período' })

  // F-0731 crit. 6
  it('a linha de API mostra o modelo, e o trabalho compartilhado diz que não é só dreaming', async () => {
    api.fetchWorkCosts.mockResolvedValue(
      report({
        works: [work('W-0007', { dream: 'notes', dream_shared: true }), work('', { title: '', dream: 'sessions', model: 'claude-x-1', weighted_by_model: { 'claude-x-1': 1 } })],
        closed: 2,
        measured: 2,
      }),
    )
    view('#/costs?view=work&dream=1')
    const t = await table()
    expect(t.textContent).toContain('dreaming: notas e outro trabalho')
    expect(t.querySelector('.costs-title')!.parentElement!.parentElement!.textContent).toContain('claude-x-1')
    expect(screen.getByText('2 registro(s) com dreaming no período, 2 com custo')).toBeInTheDocument()
  })
})

describe('the works tab names a model with no weights (F-0776)', () => {
  // F-0776 crit. 3
  it('lists it with the old weights', async () => {
    localStorage.setItem('cerne-lang', 'pt-BR')
    api.fetchWorkCosts.mockResolvedValue(
      report({ model_weights: [{ model: 'model-a', input: 1, cache_creation: 1.25, cache_read: 0.1, output: 5, old: true }] }),
    )
    view('#/costs?view=work')
    const table = await screen.findByRole('table', { name: 'Pesos por modelo', hidden: true })
    expect(table.textContent).toContain('model-a (pesos antigos: sem preço no catálogo)')
  })
})
