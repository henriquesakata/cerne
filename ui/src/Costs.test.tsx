import { useEffect, useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'
import { CostDetailPage } from './CostDetail'
import type { CostDetail, CostFeature, CostsReport, ProcessMarker, ProcessSide } from './api'
import { I18nProvider } from './i18n'
import { formatInstant, readStored, resolvePrefs } from './datetime'
import { yieldingClock } from './yieldingClock'

// B-0134: every test here runs on a clock that makes React's Scheduler yield.
yieldingClock()

// Área Custos (F-0391): os números vêm prontos do servidor; a tela filtra
// pela hash, desenha e nunca inventa um valor.

const api = vi.hoisted(() => ({
  fetchCosts: vi.fn<(q: string) => Promise<CostsReport>>(),
  fetchCostDetail: vi.fn<(id: string) => Promise<CostDetail>>(),
}))
vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchCosts: api.fetchCosts,
  fetchCostDetail: api.fetchCostDetail,
}))
// Versão ao vivo controlável (F-0300): a tela re-busca quando ela muda.
const live = vi.hoisted(() => ({ version: 0 }))
vi.mock('./live', () => ({ useLiveVersion: () => live.version }))

const zero = { input: 0, cache_creation: 0, cache_read: 0, output: 0 }
const feat = (id: string, weighted: number, extra: Partial<CostFeature> = {}): CostFeature => ({
  id,
  weighted_flat: weighted,
  title: `Feature ${id}`,
  level: 'padrão',
  state: 'implemented',
  completed_at: '2026-09-29T12:00:00Z',
  weighted,
  tokens: { ...zero, input: weighted },
  by_role: { builder: { ...zero, input: weighted } },
  by_model: { 'claude-opus-5-5': { ...zero, input: weighted } },
  weighted_by_role: { builder: weighted },
  weighted_by_model: { 'claude-opus-5-5': weighted },
  by_effort: {},
  weighted_by_effort: { unknown: weighted },
  gauntlet_share: 0,
  has_gauntlet: true,
  rounds: 1,
  defeats: 0,
  efforts: [],
  model_efforts: null,
  effort_source: 'unknown',
  vendors: ['anthropic'],
  time: null,
  ...extra,
})

const side = (n: number): ProcessSide => ({
  from: '2026-09-04T00:00:00Z',
  to: '2026-10-02T00:00:00Z',
  delivered: n,
  excluded_no_cost: 0,
  excluded_epic: 0,
  excluded_no_gauntlet: 0,
  n,
  median: 300,
  p25: 100,
  p75: 600,
  raw_median: { input: 1, cache_creation: 2, cache_read: 3, output: 4 },
  unattributed_median: 0,
  coverage: 1,
  with_gauntlet: n,
  returned_share: 0,
  escaped_share: null,
})

const marker: ProcessMarker = {
  id: 'D-0001',
  title: 'Modelo novo do dev',
  at: '2026-10-02T12:00:00Z',
  before: side(3),
  after: side(1),
  verdict: 'inconclusivo',
  code: 'small_sample',
  reason: 'small sample',
  guarded: false,
}

const report = (extra: Partial<CostsReport> = {}): CostsReport => ({
  since: '2026-09-28',
  until: '2026-10-18',
  mean: 475,
  median: 400,
  features: [
    feat('F-0001', 100, {
      level: 'leve',
      gauntlet_share: 0.5,
      rounds: 2,
      defeats: 1,
      efforts: ['high'],
      effort_source: 'declared',
      weighted_by_role: { builder: 50, critic: 30, judge: 20 },
    }),
    feat('F-0002', 200, { weighted_by_role: { main: 100, builder: 100 } }),
    feat('F-0003', 600, {
      level: 'avançado',
      completed_at: '2026-10-07T12:00:00Z',
      by_role: null,
      weighted_by_role: { unknown: 600 },
      gauntlet_share: null,
      has_gauntlet: false,
      rounds: 0,
      by_model: { 'gpt-5': zero },
      vendors: [],
    }),
    feat('F-0006', 1000, { level: '', completed_at: '2026-10-13T12:00:00Z', weighted_by_role: { builder: 700, other: 200, unknown: 100 } }),
  ],
  weeks: [
    { week: '2026-W40', start: '2026-09-28T00:00:00Z', median: 150, mean: 150, n: 2 },
    { week: '2026-W41', start: '2026-10-05T00:00:00Z', median: 600, mean: 600, n: 1 },
    { week: '2026-W42', start: '2026-10-12T00:00:00Z', median: 1000, mean: 1000, n: 1 },
  ],
  roles: { builder: 850, critic: 30, judge: 20, main: 100, other: 200, unknown: 700 },
  markers: [marker],
  min_sample: 8,
  guard_level: 0.975,
  coverage: { delivered: 6, stamped: 4, epics: 1, level: 3, model: 4, effort: 2, vendor: 3, roles: 3, matched: 4 },
  options: {
    levels: [
      { value: 'leve', n: 1 },
      { value: 'padrão', n: 1 },
      { value: 'avançado', n: 1 },
      { value: 'unknown', n: 1 },
    ],
    models: [
      { value: 'claude-opus-5-5', n: 3 },
      { value: 'gpt-5', n: 1 },
    ],
    vendors: [
      { value: 'anthropic', n: 3 },
      { value: 'openai', n: 1 },
    ],
    efforts: [
      { value: 'high', n: 1 },
      { value: 'unknown', n: 3 },
    ],
  },
  ...extra,
})

// B-0131: plain DOM, not a role query per row. Role queries check every
// match's visibility through getComputedStyle up its ancestors, and over a
// 100-row page that cost seconds on a loaded machine.
const rowIds = () =>
  Array.from((screen.getByRole('table', { name: 'Features do período' }) as HTMLTableElement).tBodies[0].rows, (tr) => tr.cells[0].textContent)

beforeEach(() => {
  cleanup()
  api.fetchCosts.mockReset()
  api.fetchCosts.mockResolvedValue(report())
  api.fetchCostDetail.mockReset()
  live.version = 0
  window.location.hash = ''
})

afterEach(() => localStorage.clear())

describe('Custos — topo e pesos (crit. 1)', () => {
  it('mostra média, mediana, n, a cobertura e os pesos', async () => {
    render(<Costs hash="#/costs" />)
    const top = await screen.findByRole('group', { name: 'Resumo' })
    expect(within(top).getByText('média 475')).toBeInTheDocument()
    expect(within(top).getByText('Mediana por card').nextSibling).toHaveTextContent('400')
    expect(within(top).getByText('4 cards')).toBeInTheDocument()
    expect(screen.getByText(/4 de 6 entregue\(s\) no período com custo carimbado · 1 épico\(s\) fora/)).toBeInTheDocument()
    expect(api.fetchCosts).toHaveBeenCalledWith('')
    // No markdown "##" in prose: it wrapped mid-heading (TL, PR #68).
    expect(screen.getByText(/lido das seções Custo dos results; somente leitura\.$/)).toBeInTheDocument()
    expect(document.body.textContent).not.toMatch(/##/)
  })
})

describe('Custos — semanas (crit. 2)', () => {
  it('desenha a mediana por semana com o n', async () => {
    const { container } = render(<Costs hash="#/costs" />)
    const chart = await screen.findByRole('img', { name: /Mediana semanal do custo por feature, 3 semana\(s\); mudanças D-0001/ })
    expect(chart.querySelectorAll('circle')).toHaveLength(3)
    expect(within(chart).getByText('n=2')).toBeInTheDocument()
    expect(container.querySelector('svg title')?.textContent).toBe('2026-W40: mediana 150, n=2')
  })

  it('com menos de 3 semanas, avisa e mostra os números em tabela', async () => {
    api.fetchCosts.mockResolvedValue(report({ weeks: report().weeks.slice(0, 2) }))
    render(<Costs hash="#/costs" />)
    expect(await screen.findByText(/Menos de 3 semanas com dado/)).toBeInTheDocument()
    expect(screen.queryByRole('img', { name: /Mediana semanal/ })).toBeNull()
    expect(screen.getByRole('table', { name: 'Mediana semanal do custo por feature' })).toBeInTheDocument()
  })

  it('compara duas semanas escolhidas: mediana, média, n e a variação em %', async () => {
    render(<Costs hash="#/costs" />)
    const a = await screen.findByLabelText('Semana A')
    fireEvent.change(a, { target: { value: '2026-W40' } })
    fireEvent.change(screen.getByLabelText('Semana B'), { target: { value: '2026-W42' } })
    const table = screen.getByRole('table', { name: 'Comparar semanas' })
    const row = (name: string) => within(table).getByRole('row', { name: new RegExp(`^${name}`) })
    expect(row('Mediana')).toHaveTextContent(/150.*1\s?mil.*\+567%/)
    expect(row('Média')).toHaveTextContent(/\+567%/)
    expect(row('Features')).toHaveTextContent(/2.*1.*−50%/)
  })
})

describe('Custos — composição por papel (crit. 3)', () => {
  it('mostra a fração de cada papel, com TL (main), other e unknown', async () => {
    render(<Costs hash="#/costs" />)
    const legend = await screen.findByRole('list', { name: 'Composição por papel' })
    expect(within(legend).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      'construtor 45% · 850',
      'crítico 2% · 30',
      'juiz 1% · 20',
      'TL (main) 5% · 100',
      'outro 11% · 200',
      'desconhecido 37% · 700',
    ])
    expect(screen.getByText(/3 de 4 com divisão por papel/)).toBeInTheDocument()
  })
})

// F-0424 crit. 6: segment colours come from theme tokens (classes styled in
// app.css), and "unknown" is the neutral one wherever it falls in the bar.
function unknownSegment(bar: Element, legend: HTMLElement) {
  const items = within(legend).getAllByRole('listitem')
  const i = items.findIndex((li) => li.textContent?.startsWith('desconhecido'))
  return { rect: bar.querySelectorAll('rect')[i], swatch: items[i].querySelector('.costs-swatch') }
}

function expectNoLiteralColour(container: HTMLElement) {
  for (const el of container.querySelectorAll('.costs-bar rect, .costs-swatch')) {
    expect(el.getAttribute('fill')).toBeNull()
    expect(el.getAttribute('style') ?? '').not.toMatch(/#|rgb/)
  }
}

describe('Custos — cor da composição (F-0424 crit. 6)', () => {
  it('desconhecido no fim da barra de papéis usa o token neutro', async () => {
    const { container } = render(<Costs hash="#/costs" />)
    const legend = await screen.findByRole('list', { name: 'Composição por papel' })
    const bar = screen.getByRole('img', { name: /Composição do custo por papel/ })
    const { rect, swatch } = unknownSegment(bar, legend)
    expect(rect).toHaveClass('costs-seg-unknown')
    expect(swatch).toHaveClass('costs-seg-unknown')
    expect(bar.querySelector('rect')).toHaveClass('costs-seg-1')
    expectNoLiteralColour(container)
  })

  it('desconhecido como único segmento do detalhe continua neutro', async () => {
    api.fetchCostDetail.mockResolvedValue({ ...detail, by_model: {}, weighted_by_model: { unknown: 100 } })
    const { container } = render(<CostDetailPage id="F-0001" />)
    const legend = await screen.findByRole('list', { name: 'Por modelo' })
    const { rect, swatch } = unknownSegment(screen.getByRole('img', { name: /Por modelo/ }), legend)
    expect(rect).toHaveClass('costs-seg-unknown')
    expect(swatch).toHaveClass('costs-seg-unknown')
    expectNoLiteralColour(container)
  })
})

const lastPoint = () => {
  const chart = screen.getByRole('img', { name: /Mediana semanal/ })
  const points = chart.querySelectorAll('circle')
  const [, , width] = chart.getAttribute('viewBox')!.split(' ').map(Number)
  return { cx: Number(points[points.length - 1].getAttribute('cx')), r: Number(points[points.length - 1].getAttribute('r')), width }
}

describe('Custos — semana em andamento (F-0703)', () => {
  // F-0703 crit. 3
  it('com o período terminando numa segunda-feira, o último ponto fica inteiro dentro do gráfico', async () => {
    api.fetchCosts.mockResolvedValue(report({ until: '2026-10-12' })) // Monday of 2026-W42
    render(<Costs hash="#/costs" />)
    await screen.findByRole('img', { name: /Mediana semanal/ })
    const { cx, r, width } = lastPoint()
    expect(cx + r).toBeLessThanOrEqual(width - 16)
  })
})

describe('Custos — cor por papel (F-0703)', () => {
  // F-0703 crit. 2, 7
  it('um papel ausente não troca a cor dos outros', async () => {
    api.fetchCosts.mockResolvedValue(report({ roles: { builder: 10, judge: 5, main: 5, unknown: 1 } }))
    render(<Costs hash="#/costs" />)
    const legend = await screen.findByRole('list', { name: 'Composição por papel' })
    expect(Array.from(legend.querySelectorAll('.costs-swatch'), (s) => s.classList[1])).toEqual([
      'costs-seg-1',
      'costs-seg-3',
      'costs-seg-4',
      'costs-seg-unknown',
    ])
  })
})

// Routed follows the hash like App does, so a click that writes the hash re-renders the screen.
function Routed() {
  const [h, setH] = useState(window.location.hash)
  useEffect(() => {
    const f = () => setH(window.location.hash)
    window.addEventListener('hashchange', f)
    return () => window.removeEventListener('hashchange', f)
  }, [])
  return <Costs hash={h} />
}

describe('Custos — tabela (crit. 4)', () => {
  // F-0616 adjusts the expected order only: the table now opens newest delivery first, not in the API order.
  it('lista as colunas e ordena por qualquer uma; a linha abre o detalhe', async () => {
    window.location.hash = '#/costs'
    render(<Routed />)
    await screen.findByRole('table', { name: 'Features do período' })
    expect(rowIds()).toEqual(['F-0006', 'F-0003', 'F-0001', 'F-0002'])
    const first = within(screen.getByRole('table', { name: 'Features do período' })).getAllByRole('row')[3]
    expect(first).toHaveTextContent(/F-0001.*Feature F-0001.*leve.*100.*50%.*claude-opus-5-5.*2.*sim/)
    expect(within(first).getByRole('link', { name: 'F-0001' })).toHaveAttribute('href', '#/costs/F-0001')
    fireEvent.click(screen.getByRole('button', { name: 'Custo ponderado' }))
    await waitFor(() => expect(rowIds()).toEqual(['F-0001', 'F-0002', 'F-0003', 'F-0006']))
    fireEvent.click(screen.getByRole('button', { name: 'Custo ponderado' }))
    await waitFor(() => expect(rowIds()).toEqual(['F-0006', 'F-0003', 'F-0002', 'F-0001']))
    expect(screen.getByRole('columnheader', { name: 'Custo ponderado' })).toHaveAttribute('aria-sort', 'descending')
    fireEvent.click(screen.getByRole('button', { name: 'Fração do Gauntlet' }))
    await waitFor(() => expect(rowIds()).toEqual(['F-0002', 'F-0006', 'F-0001', 'F-0003']))
  })
})

const manyFeatures = (n: number) =>
  Array.from({ length: n }, (_, i) =>
    feat(`F-${String(i + 1).padStart(4, '0')}`, (i + 1) * 10, {
      completed_at: new Date(Date.UTC(2026, 8, 1) + i * 3_600_000 * 6).toISOString(),
    }),
  )
const featTable = () => screen.getByRole('table', { name: 'Features do período' })

describe('Custos — ordem, entrega e páginas (F-0616)', () => {
  // F-0616 crit. 2
  it('a coluna Entrega mostra a data pela preferência do app e traço sem data', async () => {
    const f = report().features
    api.fetchCosts.mockResolvedValue(report({ features: [...f.slice(0, 3), { ...f[3], completed_at: undefined }] }))
    render(<Costs hash="#/costs" />)
    await screen.findByRole('table', { name: 'Features do período' })
    const prefs = resolvePrefs(readStored(), 'pt-BR')
    const rows = within(featTable()).getAllByRole('row').slice(1)
    // Entrega sits right after the cost numbers (impeccable pass): read it under its own header
    const col = within(featTable()).getAllByRole('columnheader').findIndex((th) => th.textContent === 'Entrega')
    const delivered = (id: string) => within(rows.find((r) => r.textContent?.startsWith(id))!).getAllByRole('cell')[col].textContent
    expect(delivered('F-0003')).toBe(formatInstant('2026-10-07T12:00:00Z', 'date', prefs))
    expect(delivered('F-0003')).not.toMatch(/:/)
    expect(delivered('F-0006')).toBe('—')
    expect(within(featTable()).getByRole('columnheader', { name: 'Entrega' })).toBeInTheDocument()
  })

  // F-0616 crit. 3
  it('abre com Entrega decrescente', async () => {
    render(<Costs hash="#/costs" />)
    await screen.findByRole('table', { name: 'Features do período' })
    expect(within(featTable()).getByRole('columnheader', { name: 'Entrega' })).toHaveAttribute('aria-sort', 'descending')
  })

  // F-0616 crit. 3, 4
  it('Entrega compara instantes, não texto: fuso e fração contam; vazia fica no fim', async () => {
    api.fetchCosts.mockResolvedValue(
      report({
        features: [
          feat('F-0001', 1, { completed_at: '2026-10-05T09:00:00-03:00' }), // 12:00Z
          feat('F-0002', 1, { completed_at: '2026-10-05T10:00:00Z' }),
          feat('F-0003', 1, { completed_at: '2026-10-05T10:00:00.5Z' }),
          feat('F-0004', 1, { completed_at: '' }),
        ],
      }),
    )
    render(<Costs hash="#/costs" />)
    await screen.findByRole('table', { name: 'Features do período' })
    expect(rowIds()).toEqual(['F-0001', 'F-0003', 'F-0002', 'F-0004'])
    cleanup()
    render(<Costs hash="#/costs?sort=delivered&dir=asc" />)
    await screen.findByRole('table', { name: 'Features do período' })
    expect(rowIds()).toEqual(['F-0002', 'F-0003', 'F-0001', 'F-0004'])
  })

  // F-0616 crit. 4
  it('tempo e fração do Gauntlet ausentes ficam no fim nas duas direções', async () => {
    api.fetchCosts.mockResolvedValue(
      report({
        features: [
          feat('F-0001', 1, { time: null, gauntlet_share: 0.1 }),
          feat('F-0002', 1, { time: { active_seconds: 50, wall_seconds: 0, human_wait_seconds: 0, by_phase: {}, by_activity: {} }, gauntlet_share: null }),
          feat('F-0003', 1, { time: { active_seconds: 20, wall_seconds: 0, human_wait_seconds: 0, by_phase: {}, by_activity: {} }, gauntlet_share: 0.9 }),
        ],
      }),
    )
    for (const [q, want] of [
      ['sort=active&dir=asc', ['F-0003', 'F-0002', 'F-0001']],
      ['sort=active&dir=desc', ['F-0002', 'F-0003', 'F-0001']],
      ['sort=gauntlet&dir=asc', ['F-0001', 'F-0003', 'F-0002']],
      ['sort=gauntlet&dir=desc', ['F-0003', 'F-0001', 'F-0002']],
    ] as const) {
      cleanup()
      render(<Costs hash={`#/costs?${q}`} />)
      await screen.findByRole('table', { name: 'Features do período' })
      expect(rowIds()).toEqual(want)
    }
  })

  // F-0616 crit. 5, 6, 7, 8
  it('250 features: 100 por página, hash restaura a página, composição e totais contam todas', async () => {
    api.fetchCosts.mockResolvedValue(report({ features: manyFeatures(250) }))
    render(<Costs hash="#/costs?sort=id&dir=asc&page=2" />)
    await screen.findByRole('table', { name: 'Features do período' })
    const ids = rowIds() as string[]
    expect(ids).toHaveLength(100)
    expect([ids[0], ids[99]]).toEqual(['F-0101', 'F-0200'])
    const nav = screen.getByRole('navigation', { name: 'Páginas da tabela' })
    expect(nav).toHaveTextContent('linhas 101–200 de 250')
    expect(within(nav).getByRole('button', { name: 'Página 2' })).toHaveAttribute('aria-current', 'page')
    expect(within(screen.getByRole('group', { name: 'Resumo' })).getByText('250 cards')).toBeInTheDocument() // the count is over all features
    expect(screen.getByRole('list', { name: 'Composição por papel' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /^D-0001 · .* · Modelo novo do dev$/ })).toBeInTheDocument()
    expect(api.fetchCosts).toHaveBeenCalledWith('') // sort and page never reach the server
    fireEvent.click(within(nav).getByRole('button', { name: 'Anterior' }))
    expect(window.location.hash).toBe('#/costs?sort=id&dir=asc')
  })

  // F-0616 crit. 6
  it('uma hash com ordem e página abre a mesma ordem; trocar o filtro volta à página 1', async () => {
    api.fetchCosts.mockResolvedValue(report({ features: manyFeatures(250) }))
    render(<Costs hash="#/costs?sort=weighted&dir=desc&page=3" />)
    await screen.findByRole('table', { name: 'Features do período' })
    expect(rowIds()).toHaveLength(50)
    expect(within(featTable()).getByRole('columnheader', { name: 'Custo ponderado' })).toHaveAttribute('aria-sort', 'descending')
    fireEvent.change(screen.getByLabelText('Vendor'), { target: { value: 'anthropic' } })
    expect(window.location.hash).toBe('#/costs?vendor=anthropic&sort=weighted&dir=desc')
  })
})

describe('Custos — mudanças (crit. 6)', () => {
  it('o marcador no gráfico abre o antes × depois, e a tela diz como registrar uma mudança', async () => {
    render(<Costs hash="#/costs" />)
    const chart = await screen.findByRole('img', { name: /Mediana semanal/ })
    // The line in the chart is a mouse shortcut, hidden from assistive tech;
    // the Changes buttons are the accessible path (critic, PR #68).
    const line = chart.querySelector('g.costs-marker') as SVGGElement
    expect(line).toHaveAttribute('aria-hidden', 'true')
    expect(line).not.toHaveAttribute('tabindex')
    expect(within(chart).queryByRole('button')).toBeNull()
    fireEvent.click(line)
    const panel = screen.getByRole('region', { name: /D-0001/ })
    expect(within(panel).getByText('inconclusivo')).toBeInTheDocument()
    expect(within(panel).getByText(/amostra pequena \(n=3 antes, n=1 depois; 8 por lado necessárias\)/)).toBeInTheDocument()
    expect(within(panel).getByText(/n=3 de 3 entregue\(s\)/)).toBeInTheDocument()
    expect(screen.getByText('cerne decision new "…" --facet process --component metric')).toBeInTheDocument()
    fireEvent.click(within(panel).getByRole('button', { name: 'Fechar' }))
    expect(screen.queryByRole('region', { name: /D-0001/ })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: /^D-0001 · .* · Modelo novo do dev$/ }))
    expect(screen.getByRole('region', { name: /D-0001/ })).toBeInTheDocument()
  })
})

describe('Custos — filtros (crit. 7)', () => {
  it('cada filtro mostra a cobertura e só oferece valores presentes', async () => {
    render(<Costs hash="#/costs" />)
    const vendor = await screen.findByLabelText('Vendor')
    expect(within(vendor).getAllByRole('option').map((o) => o.textContent)).toEqual(['todos', 'Anthropic (3)', 'OpenAI (1)'])
    expect(within(screen.getByLabelText('Esforço do modelo')).getAllByRole('option').map((o) => o.textContent)).toEqual([
      'todos',
      'high (1)',
      'desconhecido (3)',
    ])
    expect(screen.getByLabelText('Nível do agente')).toBeInTheDocument()
    expect(screen.getByText('vendor conhecido em 3 de 4, pelos modelos do custo (claude-* → Anthropic)')).toBeInTheDocument()
    // F-0812 crit. 5, 6, 7
    // F-0427: level and effort name their owner and source, so they stop reading as synonyms.
    expect(
      screen.getByText('esforço de raciocínio do modelo, medido nos transcripts ou declarado no result, em 2 de 4'),
    ).toBeInTheDocument()
    expect(screen.getByText('capacidade de modelo sugerida na spec para implementar, em 3 de 4')).toBeInTheDocument()
    expect(screen.getByText(/modelo registrado em 4 de 4/)).toBeInTheDocument()
  })

  it('o filtro vai para a hash e a hash vai para a busca', async () => {
    const { rerender } = render(<Costs hash="#/costs" />)
    fireEvent.change(await screen.findByLabelText('Vendor'), { target: { value: 'openai' } })
    expect(window.location.hash).toBe('#/costs?vendor=openai')
    fireEvent.change(screen.getByLabelText('De'), { target: { value: '2026-09-01' } })
    expect(window.location.hash).toBe('#/costs?since=2026-09-01')
    rerender(<Costs hash="#/costs?since=2026-09-01&vendor=openai&effort=high&bogus=1" />)
    await waitFor(() => expect(api.fetchCosts).toHaveBeenLastCalledWith('since=2026-09-01&vendor=openai&effort=high'))
    // B-0134: the new filters are a new subject; the form comes back with its data.
    expect(await screen.findByLabelText('Vendor')).toHaveValue('openai')
  })

  it('nada passa pelos filtros: diz isso, sem número inventado', async () => {
    api.fetchCosts.mockResolvedValue(
      report({ features: [], weeks: [], roles: {}, mean: 0, median: 0, coverage: { ...report().coverage, matched: 0 } }),
    )
    render(<Costs hash="#/costs?vendor=openai" />)
    expect(await screen.findByText('Nenhuma feature com custo carimbado passa pelos filtros.')).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'Resumo' })).toBeNull()
  })
})

describe('Custos — vazio (crit. 8)', () => {
  it('re-busca quando o backend avança (live)', async () => {
    const { rerender } = render(<Costs hash="#/costs?level=leve" />)
    await screen.findByRole('table', { name: 'Features do período' })
    expect(api.fetchCosts).toHaveBeenCalledTimes(1)
    live.version = 1
    rerender(<Costs hash="#/costs?level=leve" />)
    await waitFor(() => expect(api.fetchCosts).toHaveBeenCalledTimes(2))
    expect(api.fetchCosts).toHaveBeenLastCalledWith('level=leve')
  })

  it('sem custo registrado, explica como ele nasce', async () => {
    api.fetchCosts.mockResolvedValue(
      report({ features: [], weeks: [], roles: {}, markers: [], mean: 0, median: 0, coverage: { ...report().coverage, stamped: 0, matched: 0 } }),
    )
    render(<Costs hash="#/costs" />)
    expect(await screen.findByText('Nenhuma feature entregue no período tem custo registrado.')).toBeInTheDocument()
    expect(screen.getByText('cerne cost F-NNNN --stamp')).toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'Features do período' })).toBeNull()
  })
})

describe('Custos — inglês (crit. 9)', () => {
  // F-0812 crit. 5, 6
  it('rótulos em inglês', async () => {
    localStorage.setItem('cerne-lang', 'en')
    render(
      <I18nProvider>
        <Costs hash="#/costs" />
      </I18nProvider>,
    )
    expect(await screen.findByRole('heading', { level: 1, name: 'Costs' })).toBeInTheDocument()
    expect(screen.getByText(/read from the Custo sections of the results; read-only\.$/)).toBeInTheDocument()
    // B-0134: the title renders before the report arrives; the coverage waits for it.
    expect(await screen.findByText(/4 of 6 delivered in the period with a stamped cost/)).toBeInTheDocument()
    expect(screen.getByRole('table', { name: 'Features in the period' })).toBeInTheDocument()
    expect(screen.getByRole('list', { name: 'Composition by role' })).toHaveTextContent('builder 45% · 850')
    expect(within(screen.getByLabelText('Agent level')).getAllByRole('option').map((o) => o.textContent)).toEqual([
      'all',
      'light (1)',
      'standard (1)',
      'advanced (1)',
      'unknown (1)',
    ])
    expect(screen.getByLabelText('Model effort')).toBeInTheDocument()
    expect(screen.getByText('model capability the spec suggests for the work, in 3 of 4')).toBeInTheDocument()
    expect(
      screen.getByText("the model's reasoning effort, measured in the transcripts or declared in the result, in 2 of 4"),
    ).toBeInTheDocument()
  })
})

const detail: CostDetail = {
  ...feat('F-0001', 100, {
    title: 'Primeira',
    level: 'leve',
    gauntlet_share: 0.5,
    rounds: 2,
    defeats: 1,
    efforts: ['high'],
    effort_source: 'declared',
    by_role: { builder: { ...zero, input: 50 }, critic: { ...zero, output: 6 }, judge: { ...zero, output: 4 } },
    weighted_by_role: { builder: 50, critic: 30, judge: 20 },
    tokens: { ...zero, input: 50, output: 10 },
  }),
  report: {
    source: 'stamp',
    counters: { ...zero, input: 50, output: 10 },
    sidechain: { ...zero, input: 40 },
    messages: 3,
    sessions: 1,
    unattributed: { ...zero, input: 7 },
  },
  round_list: [
    { n: 1, outcome: 'loss' },
    { n: 2, outcome: 'win' },
  ],
  write_providers: ['openai'],
}

describe('Custos — detalhe da feature (crit. 5)', () => {
  // F-0812 crit. 5
  it('custo por papel e por modelo, em gráfico e em números, e as rodadas', async () => {
    api.fetchCostDetail.mockResolvedValue(detail)
    render(<CostDetailPage id="F-0001" />)
    expect(await screen.findByRole('heading', { level: 1, name: /F-0001.*Primeira/ })).toBeInTheDocument()
    expect(api.fetchCostDetail).toHaveBeenCalledWith('F-0001')
    const roles = screen.getByRole('table', { name: 'Por papel' })
    expect(within(roles).getByRole('row', { name: /^crítico/ })).toHaveTextContent(/crítico.*0.*0.*0.*6.*30.*30%/)
    expect(within(roles).getByRole('row', { name: /^Total/ })).toHaveTextContent(/Total.*50.*0.*0.*10.*100/)
    expect(screen.getByRole('img', { name: /Por papel/ })).toBeInTheDocument()
    expect(screen.getByRole('table', { name: 'Por modelo' })).toHaveTextContent('claude-opus-5-5')
    expect(screen.getByText(/Subagentes \(já incluídos\)/).parentElement).toHaveTextContent('40')
    expect(screen.getAllByRole('listitem').map((li) => li.textContent)).toEqual(
      expect.arrayContaining(['Rodada 1 — derrota', 'Rodada 2 — vitória']),
    )
    expect(screen.getByText(/Nível do agente: leve · Esforço do modelo: high \(declarado\)/)).toBeInTheDocument()
    // The drafting LLM is not a vendor of the cost: its own labelled line.
    expect(screen.getByText(/Vendor: Anthropic/)).toBeInTheDocument()
    expect(screen.getByText('Provedor das escritas').parentElement).toHaveTextContent('openai')
    expect(screen.getByRole('link', { name: '← Custos' })).toHaveAttribute('href', '#/costs')
  })

  it('sem divisão por modelo, a linha desconhecido leva o custo inteiro', async () => {
    api.fetchCostDetail.mockResolvedValue({ ...detail, by_model: {}, weighted_by_model: { unknown: 100 } })
    render(<CostDetailPage id="F-0001" />)
    const models = await screen.findByRole('table', { name: 'Por modelo' })
    expect(within(models).getByRole('row', { name: /^desconhecido/ })).toHaveTextContent(/desconhecido.*50.*0.*0.*10.*100.*100%/)
  })

  // B-0024: the transcripts record the effort of every message; measured, it
  // is the model's effort, heaviest first, with its own breakdown.
  it('esforço medido nos transcripts: metadados e divisão por esforço', async () => {
    api.fetchCostDetail.mockResolvedValue({
      ...detail,
      efforts: ['xhigh', 'medium'],
      model_efforts: { 'claude-sonnet-5-5': ['medium'], 'claude-opus-5-5': ['high', 'xhigh'] },
      effort_source: 'measured',
      weighted_by_model: { 'claude-sonnet-5-5': 20, 'claude-opus-5-5': 80 },
      by_effort: { xhigh: { ...zero, input: 30, output: 10 }, medium: { ...zero, input: 20 } },
      weighted_by_effort: { xhigh: 80, medium: 20 },
    })
    render(<CostDetailPage id="F-0001" />)
    // Each model with the efforts it ran at, the heaviest model first.
    expect(
      await screen.findByText(/Esforço do modelo: claude-opus-5-5 high\/xhigh, claude-sonnet-5-5 medium \(medido\)/),
    ).toBeInTheDocument()
    const efforts = screen.getByRole('table', { name: 'Por esforço' })
    expect(within(efforts).getByRole('row', { name: /^xhigh/ })).toHaveTextContent(/xhigh.*30.*0.*0.*10.*80.*80%/)
    expect(within(efforts).getByRole('row', { name: /^medium/ })).toHaveTextContent(/medium.*20.*0.*0.*0.*20.*20%/)
  })

  it('sem esforço declarado, a linha de metadados diz desconhecido, nos dois idiomas', async () => {
    api.fetchCostDetail.mockResolvedValue({ ...detail, efforts: [], effort_source: 'unknown' })
    const { unmount } = render(<CostDetailPage id="F-0001" />)
    expect(await screen.findByText(/Nível do agente: leve · Esforço do modelo: desconhecido ·/)).toBeInTheDocument()
    unmount()
    localStorage.setItem('cerne-lang', 'en')
    api.fetchCostDetail.mockResolvedValue(detail)
    render(
      <I18nProvider>
        <CostDetailPage id="F-0001" />
      </I18nProvider>,
    )
    expect(await screen.findByText(/Agent level: light · Model effort: high \(declared\)/)).toBeInTheDocument()
  })

  it('sem rodada, diz isso sem markdown', async () => {
    api.fetchCostDetail.mockResolvedValue({ ...detail, round_list: [] })
    render(<CostDetailPage id="F-0001" />)
    // F-0704 crit. 9: with no pass either, the review is one sentence.
    expect(await screen.findByText('Sem passada do crítico e sem rodada do Gauntlet registradas.')).toBeInTheDocument()
  })

  it('sem data de conclusão, mostra — em vez de uma data', async () => {
    const { completed_at, ...undated } = detail
    void completed_at
    api.fetchCostDetail.mockResolvedValue(undated)
    render(<CostDetailPage id="F-0001" />)
    expect(await screen.findByText(/^concluída em — · 1 sessão/)).toBeInTheDocument()
  })

  it('id desconhecido ou sem custo: mostra o erro do servidor', async () => {
    api.fetchCostDetail.mockRejectedValue(new Error("no cost stamped for F-0004: run 'cerne cost F-0004 --stamp' once it is implemented"))
    render(<CostDetailPage id="F-0004" />)
    expect(await screen.findByText(/cerne cost F-0004 --stamp/)).toBeInTheDocument()
  })
})

// F-0528: o tempo ativo do agente vem pronto da âncora; sem ele, "sem medida" — nunca zero.
const timing = {
  active_seconds: 4320,
  wall_seconds: 2700,
  human_wait_seconds: 90,
  by_phase: { plano: 1200, implementação: 3120 },
  by_activity: { código: 3120, pesquisa: 1200 },
  sidechain_time: { active_seconds: 600, by_activity: { pesquisa: 600 } },
}

describe('Custos — tempo ativo (F-0528 crit. 12, 14)', () => {
  // B-0120: a coluna soma a thread principal e os subagentes, a mesma base dos tokens.
  it('a coluna de tempo de agente aparece, ordena e mostra — com "sem medida" quando não há', async () => {
    api.fetchCosts.mockResolvedValue(
      report({
        features: [
          feat('F-0001', 100, { time: { ...timing, active_seconds: 600 } }),
          feat('F-0002', 200, { time: timing }),
          feat('F-0003', 300),
        ],
      }),
    )
    window.location.hash = '#/costs'
    render(<Routed />)
    await screen.findByRole('table', { name: 'Features do período' })
    const table = within(screen.getByRole('table', { name: 'Features do período' }))
    const rows = table.getAllByRole('row').slice(1)
    expect(rows[0]).toHaveTextContent(/F-0001.*100.*20min/)
    expect(rows[1]).toHaveTextContent(/F-0002.*200.*1h 22min/)
    expect(within(rows[2]).getAllByTitle('sem medida')[0]).toHaveTextContent('—') // a coluna de intervenções (F-0687) também diz sem medida
    fireEvent.click(screen.getByRole('button', { name: 'Tempo de agente' }))
    await waitFor(() => expect(rowIds()).toEqual(['F-0001', 'F-0002', 'F-0003']))
    fireEvent.click(screen.getByRole('button', { name: 'Tempo de agente' }))
    await waitFor(() => expect(rowIds()).toEqual(['F-0002', 'F-0001', 'F-0003']))
  })

  // B-0120
  it('feature feita só por subagente mostra o tempo do subagente, não 0s, e o título separa as partes', async () => {
    const onlySub = { ...timing, active_seconds: 0, wall_seconds: 0, human_wait_seconds: 0, by_phase: {}, by_activity: {} }
    api.fetchCosts.mockResolvedValue(
      report({
        features: [
          feat('F-0591', 100, { time: { ...onlySub, sidechain_time: { active_seconds: 6377, by_activity: {} } } }),
          feat('F-0002', 200, { time: { ...timing, active_seconds: 60, sidechain_time: undefined } }),
        ],
      }),
    )
    window.location.hash = '#/costs?sort=id&dir=desc' // F-0616: the default order is now by delivery, so pin the API's
    render(<Routed />)
    await screen.findByRole('table', { name: 'Features do período' })
    const rows = within(screen.getByRole('table', { name: 'Features do período' })).getAllByRole('row').slice(1)
    expect(within(rows[0]).getByTitle('principal 0s · subagentes 1h 46min')).toHaveTextContent('1h 46min')
    expect(within(rows[1]).getByTitle('principal 1min · subagentes 0s')).toHaveTextContent('1min')
    fireEvent.click(screen.getByRole('button', { name: 'Tempo de agente' }))
    await waitFor(() => expect(rowIds()).toEqual(['F-0002', 'F-0591']))
  })

  it('o detalhe mostra o tempo por fase e por atividade, em pt-BR e em inglês', async () => {
    api.fetchCostDetail.mockResolvedValue({ ...detail, time: timing })
    const { unmount } = render(<CostDetailPage id="F-0001" />)
    const phases = await screen.findByRole('table', { name: 'Tempo por fase' })
    expect(within(phases).getByRole('row', { name: /^implementação/ })).toHaveTextContent('52min')
    const acts = screen.getByRole('table', { name: 'Tempo por atividade' })
    expect(within(acts).getByRole('row', { name: /^código/ })).toHaveTextContent('52min')
    expect(screen.getByText(/Tempo ativo: 1h 12min · relógio: 45min · espera \(pessoa, outra sessão ou aviso\): 2min/)).toBeInTheDocument()
    unmount()
    localStorage.setItem('cerne-lang', 'en')
    render(
      <I18nProvider>
        <CostDetailPage id="F-0001" />
      </I18nProvider>,
    )
    const en = await screen.findByRole('table', { name: 'Time by phase' })
    expect(within(en).getByRole('row', { name: /^implementation/ })).toHaveTextContent('52min')
    expect(within(screen.getByRole('table', { name: 'Time by activity' })).getByRole('row', { name: /^research/ })).toHaveTextContent('20min')
  })

  it('o detalhe sem medida diz isso, sem tabela de tempo', async () => {
    api.fetchCostDetail.mockResolvedValue(detail)
    render(<CostDetailPage id="F-0001" />)
    expect(await screen.findByText('Tempo ativo: sem medida.')).toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'Tempo por fase' })).toBeNull()
  })
})

// F-0703: the order of the page, the indicators, the signals and the closed details.
const card = (summary: string | RegExp) => screen.getByText(summary, { selector: 'summary, summary *' }).closest('details')!
const indicator = (label: string) =>
  Array.from(within(screen.getByRole('group', { name: 'Resumo' })).getByText(label).parentElement!.querySelectorAll('dd'), (d) =>
    d.textContent!.replace(/\s/g, ' '),
  )
const cardsDetail = () => screen.getByRole('heading', { name: 'Features do período' }).closest('details')!
const unstamped = [
  { id: 'F-0900', title: 'Sem carimbo' },
  { id: 'F-0901', title: 'Outro sem carimbo' },
]
// eight light cards at 10 and one at 900, over 3 times the level's median
const curve = () =>
  report({
    features: [...Array.from({ length: 8 }, (_, i) => feat(`F-010${i}`, 10, { level: 'leve' })), feat('F-0200', 900, { level: 'leve' })],
    unstamped,
  })

describe('Custos — ordem da página (F-0703)', () => {
  // F-0703 crit. 1, 2
  it('período, indicadores, onde olhar, os dois gráficos de hoje, os novos e os detalhes', async () => {
    render(<Costs hash="#/costs" />)
    const heading = (name: string) => screen.getByRole('heading', { name })
    await screen.findByRole('group', { name: 'Resumo' })
    const order = [
      screen.getByRole('tablist'),
      screen.getByLabelText('De'),
      screen.getByRole('group', { name: 'Resumo' }),
      heading('Onde olhar'),
      heading('Mediana semanal do custo por feature'),
      heading('Composição por papel'),
      heading('Cada card, por semana de entrega'),
      heading('Gasto por semana e por papel'),
      heading('Cards mais caros'),
      heading('Detalhes'),
      heading('Features do período'),
      heading('Mudanças'),
    ]
    for (let i = 1; i < order.length; i++) {
      expect(order[i - 1].compareDocumentPosition(order[i]) & Node.DOCUMENT_POSITION_FOLLOWING, `bloco ${i}`).toBeTruthy()
    }
    // the two charts of before stay side by side, outside any detail
    for (const name of [/Mediana semanal/, /Composição do custo por papel/]) {
      const chart = screen.getByRole('img', { name })
      expect(chart.closest('details')).toBeNull()
      expect(chart.closest('.costs-analysis')).not.toBeNull()
    }
    expect(document.querySelectorAll('details[open]')).toHaveLength(0)
  })

  // F-0703 crit. 4
  it('quatro indicadores; com menos de 10 cards a fatia dos mais caros é traço', async () => {
    render(<Costs hash="#/costs" />)
    await screen.findByRole('group', { name: 'Resumo' })
    expect(screen.getByRole('group', { name: 'Resumo' }).querySelectorAll('dt')).toHaveLength(4)
    expect(indicator('Gasto no período')).toEqual(['1,9 mil', '4 cards'])
    expect(indicator('Mediana por card')).toEqual(['400', 'média 475'])
    expect(indicator('Nos 10% mais caros')).toEqual(['—'])
    expect(indicator('Lido do cache (mediana)')).toEqual(['—'])
    cleanup()
    api.fetchCosts.mockResolvedValue(report({ features: manyFeatures(10), cache_rate_median: 0.98 }))
    render(<Costs hash="#/costs" />)
    await screen.findByRole('group', { name: 'Resumo' })
    expect(indicator('Nos 10% mais caros')).toEqual(['18%', '1 card'])
    expect(indicator('Lido do cache (mediana)')).toEqual(['98%'])
  })

  // F-0703 crit. 5, 6, 10
  it('onde olhar: os cards fora da curva e as entregas sem custo, cada um com a sua lista', async () => {
    api.fetchCosts.mockResolvedValue(curve())
    render(<Costs hash="#/costs" />)
    await screen.findByRole('group', { name: 'Resumo' })
    const out = card('1 card acima de 3× a mediana do nível: 92% do gasto')
    expect(out).not.toHaveAttribute('open')
    expect(within(out).getByRole('link', { name: 'F-0200 Feature F-0200', hidden: true })).toHaveAttribute('href', '#/costs/F-0200')
    const none = card('2 entregas sem custo registrado')
    expect(none).toHaveTextContent('Segue só o período, não os filtros.')
    expect(none).toHaveTextContent('cerne cost F-NNNN --stamp')
    expect(within(none).getByRole('link', { name: 'F-0900', hidden: true })).toHaveAttribute('href', '#/f/F-0900')
    expect(none).toHaveTextContent('Outro sem carimbo')
    const dot = screen.getByRole('img', { name: /Cada card.*1 fora da curva/ }).querySelector('circle[data-id="F-0200"]')
    expect(dot).toHaveClass('out')
  })

  // F-0703 crit. 5
  it('um nível abaixo da amostra mínima não gera sinal; sem sinal, uma frase', async () => {
    api.fetchCosts.mockResolvedValue({ ...curve(), min_sample: 10, unstamped: [] })
    render(<Costs hash="#/costs" />)
    expect(await screen.findByText('Nenhum sinal neste período.')).toBeInTheDocument()
    expect(screen.queryByText(/a mediana do nível:/)).toBeNull()
    expect(screen.queryByText(/sem custo registrado/)).toBeNull()
  })

  // F-0703 crit. 13
  it('um servidor antigo, sem o campo unstamped, não mostra o sinal nem quebra', async () => {
    const { unstamped: _, ...old } = curve()
    api.fetchCosts.mockResolvedValue(old)
    render(<Costs hash="#/costs" />)
    await screen.findByText(/a mediana do nível:/)
    expect(screen.queryByText(/sem custo registrado/)).toBeNull()
  })

  // F-0703 crit. 10
  it('o período fica à vista; os outros filtros ficam fechados, com o número de ativos, e abertos quando há algum', async () => {
    render(<Costs hash="#/costs" />)
    const vendor = await screen.findByLabelText('Vendor')
    const filters = vendor.closest('details')!
    expect(filters).not.toHaveAttribute('open')
    expect(filters.querySelector('summary')).toHaveTextContent('Filtros0')
    for (const name of ['De', 'Até']) expect(screen.getByLabelText(name).closest('details')).toBeNull()
    cleanup()
    render(<Costs hash="#/costs?vendor=anthropic&level=leve&since=2026-09-28" />)
    const open = (await screen.findByLabelText('Vendor')).closest('details')!
    expect(open).toHaveAttribute('open')
    expect(open.querySelector('summary')).toHaveTextContent('Filtros2')
  })

  // F-0703 crit. 10
  it('um filtro que não casa com card nenhum não esconde as entregas sem custo, que seguem só o período', async () => {
    api.fetchCosts.mockResolvedValue(report({ features: [], unstamped: [{ id: 'F-0009', title: 'Sem carimbo' }] }))
    render(<Costs hash="#/costs?vendor=openai" />)
    expect(await screen.findByText(/^1 entrega sem custo/)).toBeInTheDocument()
    cleanup()
    api.fetchCosts.mockResolvedValue(report({ features: [], unstamped: [] }))
    render(<Costs hash="#/costs?vendor=openai" />)
    await screen.findByLabelText('Vendor')
    expect(screen.queryByText('Onde olhar')).toBeNull()
  })

  // F-0703 crit. 11
  it('as tabelas e listas de hoje ficam em detalhes fechados, com a contagem', async () => {
    api.fetchCosts.mockResolvedValue(
      report({
        features: report().features.map((f, i) => (i < 2 ? { ...f, critic: { passes: 1, majors: 1, fixed: 1, refuted: 0, limits: 0 } } : f)),
        critic_by_level: [{ value: 'leve', n: 1, majors: 1, median: 1 }],
        tools: { measured: 3, not_measured: 1, top: [{ name: 'Bash', calls: 1, failed: 0, bytes: 1, images: 0 }] },
      }),
    )
    render(<Costs hash="#/costs" />)
    await screen.findByRole('group', { name: 'Resumo' })
    for (const [title, count] of [
      ['Semanas e comparação', '3'],
      ['Features do período', '4'],
      ['Achados do crítico', '2'],
      ['Ferramentas do período', '3 de 4'],
      ['Mudanças', '1'],
    ]) {
      const d = card(title)
      expect(d, title).not.toHaveAttribute('open')
      expect(d.querySelector('summary .column-count'), title).toHaveTextContent(count)
    }
    const weeks = card('Semanas e comparação')
    expect(within(weeks).getByRole('table', { name: 'Comparar semanas', hidden: true })).toBeInTheDocument()
    expect(weeks.closest('section')!.querySelector('svg')).not.toBeNull() // right under the weekly chart
  })

  // F-0703 crit. 11
  it.each(['sort=id', 'page=2'])('uma hash com %s abre o detalhe dos cards, que segue aberto ao voltar à página 1', async (q) => {
    api.fetchCosts.mockResolvedValue(report({ features: manyFeatures(150) }))
    const { rerender } = render(<Costs hash={`#/costs?${q}`} />)
    await screen.findByRole('group', { name: 'Resumo' })
    expect(cardsDetail()).toHaveAttribute('open')
    rerender(<Costs hash="#/costs" />)
    expect(cardsDetail()).toHaveAttribute('open')
  })

  // F-0703 crit. 12
  it('clicar numa linha de mudança abre o detalhe de mudanças com o quadro à vista', async () => {
    const scroll = vi.fn()
    Element.prototype.scrollIntoView = scroll
    render(<Costs hash="#/costs" />)
    const chart = await screen.findByRole('img', { name: /Mediana semanal/ })
    fireEvent.click(chart.querySelector('g.costs-marker')!)
    const panel = screen.getByRole('region', { name: /D-0001/ })
    expect(panel.closest('details')).toHaveAttribute('open')
    expect(scroll).toHaveBeenCalledTimes(1)
    // closed by hand, the same line opens it again
    panel.closest('details')!.removeAttribute('open')
    fireEvent.click(chart.querySelector('g.costs-marker')!)
    expect(panel.closest('details')).toHaveAttribute('open')
    delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView
  })

  // F-0703 crit. 8, 15
  it('cada gráfico novo tem nome acessível', async () => {
    render(<Costs hash="#/costs" />)
    await screen.findByRole('group', { name: 'Resumo' })
    expect(screen.getByRole('img', { name: /Cada card por semana de entrega: 4 cards/ })).toBeInTheDocument()
    expect(screen.getByRole('img', { name: /Gasto por semana e por papel: 1,9\smil/ })).toBeInTheDocument()
    for (const name of ['Cards mais caros', 'Mediana por nível', 'Gasto por modelo']) {
      expect(screen.getByRole('list', { name })).toBeInTheDocument()
    }
  })
})

describe('the weights by model (F-0776)', () => {
  // F-0776 crit. 7, 9
  it('lists each model with its own weights, and the one with no price on the old ones', async () => {
    localStorage.setItem('cerne-lang', 'pt-BR')
    api.fetchCosts.mockResolvedValue(
      report({
        roles_old_sum: true,
        model_weights: [
          { model: 'claude-sonnet-5-5', input: 0.5, cache_creation: 0.625, cache_creation_1h: 1, cache_read: 0.025, output: 2.5 },
          { model: 'gpt-5', input: 1, cache_creation: 1.25, cache_read: 0.1, output: 5, old: true },
        ],
      }),
    )
    render(<Costs hash="#/costs" />)
    const rows = within(await screen.findByRole('table', { name: 'Pesos por modelo', hidden: true })).getAllByRole('row', { hidden: true })
    expect(rows.map((r) => Array.from(r.children, (c) => c.textContent))).toEqual([
      ['Modelo', 'entrada', 'escrita de cache', 'escrita de cache de 1 h', 'leitura de cache', 'saída'],
      ['claude-sonnet-5-5', '0,5', '0,625', '1', '0,025', '2,5'],
      ['gpt-5 (pesos antigos: sem preço no catálogo)', '1', '1,25', '1,25', '0,1', '5'],
    ])
    // Both blocks drawn by role say it: the composition and the spend by week.
    expect(screen.getAllByText(/Conta antiga/)).toHaveLength(2)
  })
})

describe('a list in the old sum (F-0776)', () => {
  // F-0776 crit. 6
  it('says every number of the page is in the old sum', async () => {
    localStorage.setItem('cerne-lang', 'pt-BR')
    api.fetchCosts.mockResolvedValue(report({ old_sum: true }))
    render(<Costs hash="#/costs" />)
    expect(await screen.findByText(/todos os números daqui estão na conta antiga/)).toBeInTheDocument()
  })
})
