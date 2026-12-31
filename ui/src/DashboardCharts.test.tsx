import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import type { DashboardBase, DashboardCards, DashboardColumn, DashboardReport } from './api'
import { DashboardGraphs, DashboardIndicators } from './DashboardCharts'
import { I18nProvider } from './i18n'
import { fmtSpan } from './costFormat'

afterEach(() => {
  cleanup()
  localStorage.removeItem('cerne-lang')
})

const ind = (value: number | null, previous: number | null, n = 30, previous_n: number | null = previous === null ? null : 30) => ({ value, previous, n, previous_n })
const col = (start: string, total: number, parts: Record<string, number> = {}): DashboardColumn => ({ start, total, parts })

const cards: DashboardCards = {
  delivered: [col('2026-04-27', 2, { feature: 1, bug: 1 }), col('2026-05-04', 3, { epic: 1, task: 2 })],
  spend: [col('2026-04-27', 3e6, { builder: 2e6, review: 1e6 }), col('2026-05-04', 1e6, { main: 1e6 })],
  cost_weeks: [
    { week: '2026-W18', start: '2026-04-27T00:00:00Z', median: 4e6, n: 30, delivered: 30 },
    { week: '2026-W19', start: '2026-05-04T00:00:00Z', median: 2e6, n: 20, delivered: 20 },
  ],
  rework_weeks: [
    { week: '2026-W18', start: '2026-04-27T00:00:00Z', n: 4, median: 0, share: 0.25 },
    { week: '2026-W19', start: '2026-05-04T00:00:00Z', n: 2, median: 0, share: 0 },
  ],
  changes: [
    { id: 'D-0001', title: 'Old change', at: '2026-01-01T00:00:00Z', verdict: 'inconclusivo', code: 'small_sample', guarded: true, before: null, after: 1e6 },
    { id: 'D-0002', title: 'Builder model', at: '2026-02-01T00:00:00Z', verdict: 'melhorou', code: 'cost', guarded: true, before: 2e6, after: 1.48e6 },
    { id: 'D-0003', title: 'Noise', at: '2026-03-01T00:00:00Z', verdict: 'inconclusivo', code: 'within_noise', guarded: true, before: 2e6, after: 1.9e6, old_sum: true },
    { id: 'D-0004', title: 'Cheaper, worse', at: '2026-04-01T00:00:00Z', verdict: 'piorou', code: 'quality_guard', guarded: true, before: 2e6, after: 1e6 },
  ],
  models: [{ model: 'model-a', weighted: 3e6 }, { model: 'unknown', weighted: 1e6 }],
  top_cards: [{ id: 'F-0001', title: 'Big one', weighted: 3e6 }],
}

const report = (extra: Partial<DashboardReport> = {}): DashboardReport => ({
  days: 28,
  since: '2026-04-09',
  until: '2026-05-06',
  previous_since: '2026-03-12',
  previous_until: '2026-04-08',
  min_sample: 8,
  bucket: 'week',
  indicators: {
    deliveries: ind(291, 289),
    spend: ind(985e6, 797e6, 269, 254),
    cost_median: ind(1.98e6, 1.75e6),
    lead_median_seconds: ind(7200, 7416),
    defeat_share: ind(0.14, 0.141),
  },
  cards,
  base: null,
  ...extra,
})

const empty: DashboardBase = {
  live_total: 0, created: [], closed_works: [], themes: [], kinds: [], searches: null, notes: [], use_since: null,
  work_spend: [], top_works: [], changes: [], agents: [], skills: [], runbooks: [], gaps: [],
  attention: { unreviewed_notes: 0, stalled_runs: [], unanswered: 0, rarely_queried: false },
}
const base: DashboardBase = {
  ...empty,
  live_total: 240,
  created: [col('2026-04-27', 4, { note: 3, reference: 1 }), col('2026-05-04', 2, { research: 2 })],
  closed_works: [col('2026-04-27', 5, { work: 5 }), col('2026-05-04', 1, { work: 1 })],
  themes: [{ component: 'billing', n: 18, new: 7 }],
  kinds: [{ kind: 'note', n: 190 }, { kind: 'runbook', n: 50 }],
  searches: { total: 10, read: 4, unread: 3, no_result: 2, no_session: 1, pending: 0 },
  notes: [{ id: 'N-0001', title: 'Retry rule', count: 12, used: 3 }],
  use_since: '2026-04-01T00:00:00Z',
  work_spend: [col('2026-04-27', 1e6, { work: 1e6 }), col('2026-05-04', 2e6, { work: 2e6 })],
  top_works: [{ id: 'W-0001', title: 'Investigate', weighted: 2e6 }],
  changes: [{ id: 'D-0009', title: 'Change', at: '2026-05-01T00:00:00Z' }],
  agents: [{ agent: 'main', calls: 200, failed: 11 }],
  skills: [{ name: 'triage', calls: 4 }],
  runbooks: [{ id: 'RB-0001', title: 'Restart', runs: 5, deviated: 1 }],
  gaps: [{ query: 'queue retry', count: 3 }],
}
const off = (b: DashboardBase = base) =>
  report({
    cards: null,
    base: b,
    indicators: {
      new_knowledge: ind(90, 30),
      searches: ind(150, null),
      search_read_share: ind(41 / 120, null, 120),
      works_closed: ind(12, 10),
      work_spend: ind(4e6, null, 7),
    },
  })

const item = (label: string) => screen.getByText(label).closest('li')!

describe('indicators', () => {
  // F-0708 crit. 3, 4, 5
  it('shows the five numbers, each with its change in words or sign', () => {
    render(<DashboardIndicators rep={report()} />)
    expect(screen.getAllByRole('listitem')).toHaveLength(5)
    expect(item('entregas')).toHaveTextContent('291')
    expect(item('entregas')).toHaveTextContent('+1% · antes 289')
    expect(item('tokens ponderados')).toHaveTextContent('985 mi')
    expect(item('tokens ponderados')).toHaveTextContent('269 cards com custo')
    expect(item('tokens ponderados')).toHaveTextContent('+24%')
    expect(item('custo mediano por card')).toHaveTextContent('+13%')
    expect(item('do pedido à entrega, mediana')).toHaveTextContent('2 h')
    expect(item('do pedido à entrega, mediana')).toHaveTextContent('−3%')
    expect(item('dos cards perderam rodada no Gauntlet')).toHaveTextContent('14%')
    expect(item('dos cards perderam rodada no Gauntlet')).toHaveTextContent('estável')
  })

  // F-0708 crit. 4
  it('marks only a worse cost per card, time or defeat share', () => {
    render(<DashboardIndicators rep={report()} />)
    expect(item('custo mediano por card').querySelector('.worse')).toHaveTextContent('piorou')
    for (const label of ['entregas', 'tokens ponderados', 'do pedido à entrega, mediana']) expect(item(label).querySelector('.worse')).toBeNull()
  })

  // F-0708 crit. 4
  it('says there are too few cards to compare a median or a share', () => {
    const rep = report()
    rep.indicators.cost_median = ind(2, 1, 7, 30)
    rep.indicators.defeat_share = ind(0.5, 0.1, 30, 3)
    rep.indicators.deliveries = ind(3, 1, 3, 1)
    render(<DashboardIndicators rep={rep} />)
    expect(item('custo mediano por card')).toHaveTextContent('poucos cards para comparar')
    expect(item('dos cards perderam rodada no Gauntlet')).toHaveTextContent('poucos cards para comparar')
    expect(item('entregas')).toHaveTextContent('+200%')
  })

  // F-0708 crit. 4
  it('says too few cards when only the cost is missing before, and no earlier period when there was none', () => {
    const rep = report()
    rep.indicators.cost_median = ind(2, null, 30, 0)
    rep.indicators.spend = ind(60, null, 30, 0)
    rep.indicators.lead_median_seconds = ind(null, 5, 0, 30)
    rep.indicators.defeat_share = ind(0.5, null)
    render(<DashboardIndicators rep={rep} />)
    for (const label of ['custo mediano por card', 'tokens ponderados', 'do pedido à entrega, mediana']) expect(item(label)).toHaveTextContent('poucos cards para comparar')
    expect(item('dos cards perderam rodada no Gauntlet')).toHaveTextContent('sem período anterior para comparar')
  })

  // F-0708 crit. 17
  it('has no defeat share without the Gauntlet', () => {
    const rep = report()
    delete rep.indicators.defeat_share
    render(<DashboardIndicators rep={rep} />)
    expect(screen.getAllByRole('listitem')).toHaveLength(4)
  })

  // F-0708 crit. 25
  it('shows the knowledge numbers, with no card in sight and no previous period said', () => {
    const { container } = render(<DashboardIndicators rep={off()} />)
    expect(item('conhecimentos na base')).toHaveTextContent('240')
    expect(item('conhecimentos na base')).toHaveTextContent('90 criados no período')
    expect(item('conhecimentos na base')).toHaveTextContent('+200% · antes 30 criados')
    expect(item('buscas e perguntas dos agentes')).toHaveTextContent('150')
    expect(item('buscas e perguntas dos agentes')).toHaveTextContent('sem período anterior para comparar')
    expect(item('buscas que levaram a uma leitura')).toHaveTextContent('41 de 120 buscas no cerne, de qualquer pessoa')
    expect(item('trabalhos fechados')).toHaveTextContent('+20%')
    expect(item('gasto dos trabalhos')).toHaveTextContent('7 trabalhos com custo')
    expect(container.textContent).not.toMatch(/card|épico|Gauntlet|aprov/i)
  })

  // F-0708 crit. 5
  it.each([
    [20, '<1 min'],
    [2040, '34 min'],
    [7200, '2 h'],
    [5400, '1,5 h'],
    [259200, '3 d'],
    [0, '0 min'],
  ])('writes %i seconds as %s', (sec, text) => {
    expect(fmtSpan(sec, 'pt-BR')).toBe(text)
  })
})

const chart = (title: string) => screen.getByRole('link', { name: title }).closest('section')!

describe('charts of the feature flow', () => {
  // F-0708 crit. 8, 16
  it('leaves a week with no delivery without a share, and hides a chart with no rework at all', () => {
    const week = (w: number, day: string, share: number) => ({ week: `2026-W${w}`, start: `${day}T00:00:00Z`, n: 2, median: 0, share })
    render(<DashboardGraphs rep={report({ cards: { ...cards, rework_weeks: [week(17, '2026-04-20', 0.5), week(19, '2026-05-04', 0)] } })} />)
    expect(within(chart('Estamos refazendo trabalho?')).getByText(/^W18: sem entrega$/)).toBeInTheDocument()
    cleanup()
    render(<DashboardGraphs rep={report({ cards: { ...cards, rework_weeks: [week(17, '2026-04-20', 0), week(19, '2026-05-04', 0)] } })} />)
    expect(screen.queryByRole('link', { name: 'Estamos refazendo trabalho?' })).toBeNull()
  })

  // F-0708 crit. 2, 10, 22
  it('charts the rework over the weeks of the other charts, and never adds the shares up', () => {
    const starts = ['2026-03-16', '2026-03-23', '2026-03-30', '2026-04-06', '2026-04-13', '2026-04-20', '2026-04-27', '2026-05-04']
    render(<DashboardGraphs rep={report({ cards: { ...cards, delivered: starts.map((s) => col(s, 1, { feature: 1 })), rework_weeks: cards.rework_weeks.slice(0, 1).concat({ week: '2026-W17', start: '2026-04-20T00:00:00Z', n: 2, median: 0, share: 0.5 }) } })} />)
    const r = chart('Estamos refazendo trabalho?')
    expect(within(r).getAllByRole('listitem')).toHaveLength(8)
    expect(within(r).getByText('W19 (parcial): sem entrega')).toBeInTheDocument()
    expect(within(r).getByRole('img')).toHaveAccessibleName('Estamos refazendo trabalho? 8 semana(s)')
  })

  // F-0708 crit. 10, 16
  it('keeps the rework in weeks when a young project has its columns in days', () => {
    render(<DashboardGraphs rep={report({ bucket: 'day', cards: { ...cards, delivered: [col('2026-05-05', 1), col('2026-05-06', 1)] } })} />)
    const r = chart('Estamos refazendo trabalho?')
    expect(within(r).getByText('W18: 25%')).toBeInTheDocument()
    expect(within(r).getByText('W19 (parcial): 0%')).toBeInTheDocument()
    expect(within(r).getByRole('img')).toHaveAccessibleName('Estamos refazendo trabalho? 2 semana(s)')
  })

  // F-0708 crit. 6, 7, 8, 9, 22, 23
  it('titles each chart with a link to its detail and names what it shows', () => {
    render(<DashboardGraphs rep={report()} />)
    const links: [string, string][] = [
      ['Evolução do consumo', '#/costs'],
      ['Quanto entregamos?', '#/history'],
      ['Para onde foi o gasto?', '#/costs'],
      ['Estamos refazendo trabalho?', '#/costs'],
      ['Quais modelos gastam?', '#/costs'],
      ['Cards mais caros', '#/costs'],
    ]
    for (const [title, href] of links) expect(screen.getByRole('link', { name: title })).toHaveAttribute('href', href)
    expect(screen.queryByRole('table')).toBeNull()
  })

  // F-0708 crit. 6, 7, 22
  it('stacks the columns by type and role, with legends, totals and values without a mouse', () => {
    render(<DashboardGraphs rep={report()} />)
    const d = chart('Quanto entregamos?')
    for (const name of ['features', 'bugs', 'épicos', 'tarefas']) expect(within(d).getAllByText(name, { exact: false }).length).toBeGreaterThan(0)
    expect(d.querySelectorAll('rect.costs-seg-2')).toHaveLength(1)
    expect([...d.querySelectorAll('.costs-week-total')].map((n) => n.textContent)).toEqual(['2', '3'])
    expect(within(d).getByText(/W19.*parcial.*3 — épicos 1, tarefas 2/)).toBeInTheDocument()
    const s = chart('Para onde foi o gasto?')
    expect([...s.querySelectorAll('.costs-legend li')].map((n) => n.textContent)).toEqual(['construção', 'revisão', 'sessão principal'])
  })

  // F-0708 crit. 8
  it('draws the whole history with the changes and says what each of the last three did', () => {
    render(<DashboardGraphs rep={report()} />)
    const e = chart('Evolução do consumo')
    expect(e.querySelectorAll('circle')).toHaveLength(2)
    expect(e.querySelectorAll('line[stroke-dasharray]')).toHaveLength(4)
    const changes = within(e).getAllByRole('link').filter((a) => a.getAttribute('href')!.includes('marker='))
    expect(changes.map((a) => a.getAttribute('href'))).toEqual(['#/costs?marker=D-0004', '#/costs?marker=D-0003', '#/costs?marker=D-0002'])
    // F-0776 crit. 6: each change says when its own medians are in the old sum
    expect(changes[1]).toHaveTextContent(/ · conta antiga$/)
    expect(changes[2]).not.toHaveTextContent('conta antiga')
    expect(changes[2]).toHaveTextContent(/D-0002 · Builder model · 01\/02\/2026 · custo por card caiu 26%/)
    expect(changes[1]).toHaveTextContent('ainda não dá para dizer')
    expect(changes[0]).toHaveTextContent('qualidade piorou')
    expect(changes[0]).not.toHaveTextContent('custo por card caiu')
    expect(within(chart('Estamos refazendo trabalho?')).getByText(/W18.*25%/)).toBeInTheDocument()
  })

  // F-0708 crit. 8
  it('does not let a cheaper card read as proven while its quality guards are pending', () => {
    const changes = cards.changes.map((c) => ({ ...c, guarded: false }))
    render(<DashboardGraphs rep={report({ cards: { ...cards, changes } })} />)
    expect(screen.getByRole('link', { name: /D-0002/ })).toHaveTextContent('custo por card caiu 26%; qualidade ainda sem medida completa')
    expect(screen.getByRole('link', { name: /D-0004/ })).not.toHaveTextContent('medida completa')
    cleanup()
    render(<DashboardGraphs rep={report()} />)
    expect(screen.getByRole('link', { name: /D-0002/ })).not.toHaveTextContent('medida completa')
  })

  // F-0708 crit. 10
  it.each(['2026-05-04', '2026-05-10'])('names the running week partial on %s, in the drawing and in the list', (until) => {
    render(<DashboardGraphs rep={report({ until })} />)
    const e = chart('Evolução do consumo')
    expect(within(e).getAllByText('parcial')).toHaveLength(1)
    expect(within(e).getByText(/^2026-W19 \(parcial\): mediana/)).toBeInTheDocument()
  })

  // F-0708 crit. 8, 10
  it('joins the weeks that follow each other, writes their values and names the running week partial', () => {
    const week = (w: number, day: string, median: number) => ({ week: `2026-W${w}`, start: `${day}T00:00:00Z`, median, n: 9, delivered: 9 })
    render(
      <DashboardGraphs
        rep={report({ cards: { ...cards, changes: [], cost_weeks: [week(15, '2026-04-06', 4e6), week(16, '2026-04-13', 3e6), week(18, '2026-04-27', 1e6), week(19, '2026-05-04', 2e6)] } })}
      />,
    )
    const svg = chart('Evolução do consumo').querySelector('svg')!
    const text = (n: Element) => n.textContent!.replace(/\u00a0/g, ' ')
    // week 17 delivered nothing: the line stops there instead of inventing it
    expect(svg.querySelectorAll('path.series-line')).toHaveLength(2)
    expect([...svg.querySelectorAll('.costs-week-total')].map(text)).toEqual(['4 mi', '3 mi', '1 mi', '2 mi'])
    expect([...svg.querySelectorAll('.tick-label')].map(text)).toEqual(['0', '2 mi', '4 mi'])
    expect(within(svg as unknown as HTMLElement).getAllByText('parcial')).toHaveLength(1)
    expect(svg.textContent).toContain('W19')
  })

  // F-0708 crit. 22
  it('leaves out a total that a taller neighbour would cover, and never the tallest or the values in text', () => {
    // 26 weeks: a label is wider than three columns
    const monday = (i: number) => new Date(Date.parse('2025-11-10T00:00:00Z') + i * 7 * 864e5).toISOString().slice(0, 10)
    const cols = Array.from({ length: 26 }, (_, i) => col(monday(i), i === 24 ? 90 : i === 25 ? 40 : i < 5 ? 0 : 10, { feature: i === 24 ? 90 : i === 25 ? 40 : i < 5 ? 0 : 10 }))
    render(<DashboardGraphs rep={report({ cards: { ...cards, delivered: cols } })} />)
    const d = chart('Quanto entregamos?')
    const totals = [...d.querySelectorAll('.costs-week-total')].map((n) => n.textContent)
    expect(totals).toContain('90')
    expect(totals).not.toContain('40')
    expect(totals).not.toContain('0')
    expect(within(d).getByText(/W19 \(parcial\): 40/)).toBeInTheDocument()
  })

  // F-0708 crit. 23
  it('opens a drawing wider than its card on the latest week', () => {
    const wide = vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(900)
    const { container } = render(<DashboardGraphs rep={report()} />)
    const boxes = [...container.querySelectorAll('.dash-process-scroll')]
    expect(boxes.length).toBeGreaterThan(1)
    for (const box of boxes) expect(box.scrollLeft).toBe(900)
    wide.mockRestore()
  })

  // F-0708 crit. 9
  it('bars the models with their share and links the costliest cards', () => {
    render(<DashboardGraphs rep={report()} />)
    expect(within(chart('Quais modelos gastam?')).getByText('75% · 3 mi')).toBeInTheDocument()
    expect(within(chart('Cards mais caros')).getByRole('link', { name: 'F-0001 Big one' })).toHaveAttribute('href', '#/costs/F-0001')
  })

  // F-0708 crit. 10
  it('marks the running day as partial when the columns are days', () => {
    render(<DashboardGraphs rep={report({ bucket: 'day', cards: { ...cards, delivered: [col('2026-05-05', 1, { feature: 1 }), col('2026-05-06', 1, { feature: 1 })] } })} />)
    const d = chart('Quanto entregamos?')
    expect(within(d).getByText(/^05\/06 \(parcial\): 1/)).toBeInTheDocument()
    expect(within(d).getByText(/^05\/05: 1/)).toBeInTheDocument()
  })

  // F-0708 crit. 16
  it('hides a column chart with under two valued columns and a bar list with no item', () => {
    render(
      <DashboardGraphs
        rep={report({ cards: { ...cards, delivered: [col('2026-04-27', 0), col('2026-05-04', 3, { feature: 3 })], cost_weeks: cards.cost_weeks.slice(1), models: [] } })}
      />,
    )
    for (const title of ['Quanto entregamos?', 'Evolução do consumo', 'Quais modelos gastam?']) expect(screen.queryByRole('link', { name: title })).toBeNull()
    expect(chart('Cards mais caros')).toBeInTheDocument()
  })

  // F-0708 crit. 16
  it('says what will show up when nothing can be drawn yet', () => {
    render(<DashboardGraphs rep={report({ cards: { delivered: [], spend: [], cost_weeks: [], rework_weeks: [], changes: [], models: [], top_cards: [] } })} />)
    expect(screen.getByText(/Os gráficos aparecem aqui/)).toBeInTheDocument()
    expect(document.querySelector('.dash-card')).toBeNull()
  })
})

describe('charts of a project with no feature flow', () => {
  // F-0708 crit. 26, 27
  it('draws growth, works, themes and kinds, with runbooks and unanswered questions first', () => {
    render(<DashboardGraphs rep={off()} />)
    expect(screen.getAllByRole('heading').map((h) => h.textContent)).toEqual([
      'A base está crescendo?',
      'Quanto trabalho foi feito?',
      'Sobre o que sabemos mais?',
      'O que há na base?',
      'Runbooks mais executados',
      'Perguntas sem resposta',
      'O que as buscas deram?',
      'Notas mais entregues',
      'Gasto dos trabalhos',
      'Trabalhos mais caros',
      'O que os agentes fazem?',
      'Skills mais chamadas',
    ])
    expect(within(chart('Sobre o que sabemos mais?')).getByRole('link', { name: 'billing' })).toHaveAttribute('href', '#/search/billing')
    expect(within(chart('Sobre o que sabemos mais?')).getByText('18 · 7 novos')).toBeInTheDocument()
    expect(within(chart('Runbooks mais executados')).getByText('5 · 1 com desvio')).toBeInTheDocument()
    expect(within(chart('Notas mais entregues')).getByText('12 · 3 usadas')).toBeInTheDocument()
    expect(within(chart('O que os agentes fazem?')).getByText('200 · 11 falhas')).toBeInTheDocument()
    expect(within(chart('O que as buscas deram?')).getByText('acharam e ninguém leu')).toBeInTheDocument()
    const w = chart('Gasto dos trabalhos')
    expect(w.querySelectorAll('line[stroke-dasharray]')).toHaveLength(1)
    expect(within(w).getByText(/D-0009/, { selector: 'text' })).toBeInTheDocument()
    expect(within(w).getByRole('img')).toHaveAccessibleName(/D-0009/)
  })

  // F-0708 crit. 22, 27
  it('gives close changes a line of their own each', () => {
    const changes = ['D-0009', 'D-0010', 'D-0011'].map((id, i) => ({ id, title: id, at: `2026-05-0${i + 1}T00:00:00Z` }))
    render(<DashboardGraphs rep={off({ ...base, changes })} />)
    const ys = [...chart('Gasto dos trabalhos').querySelectorAll('.costs-mark text')].map((n) => n.getAttribute('y'))
    expect(new Set(ys).size).toBe(3)
  })

  // F-0708 crit. 17, 27
  it('shows only the blocks that have data, and never speaks of cards', () => {
    render(<DashboardGraphs rep={off({ ...empty, kinds: [{ kind: 'note', n: 1 }] })} />)
    expect(screen.getAllByRole('heading').map((h) => h.textContent)).toEqual(['O que há na base?'])
    expect(document.body.textContent).not.toMatch(/card|épico|Gauntlet|aprov/i)
  })

  // F-0708 crit. 22
  it('speaks English too', () => {
    localStorage.setItem('cerne-lang', 'en')
    render(
      <I18nProvider>
        <DashboardGraphs rep={off()} />
        <DashboardIndicators rep={off()} />
      </I18nProvider>,
    )
    expect(screen.getByRole('link', { name: 'Is the base growing?' })).toBeInTheDocument()
    expect(screen.getByText('searches and questions by agents')).toBeInTheDocument()
    expect(screen.getByText('41 of 120 cerne searches, by anyone')).toBeInTheDocument()
  })
})

// weeks in a row, the last one (2026-05-04) running under the default `until`
const costWeeks = (ns: number[]) =>
  ns.map((n, i) => {
    const start = new Date(Date.parse('2026-05-04T00:00:00Z') - (ns.length - 1 - i) * 7 * 864e5)
    return { week: `2026-W${50 - (ns.length - 1 - i)}`, start: start.toISOString(), median: (i + 1) * 1e6, n, delivered: n }
  })
const drawEvolution = (ns: number[], extra: Partial<DashboardReport> = {}) => {
  cleanup()
  const graphs = <DashboardGraphs rep={report({ cards: { ...cards, changes: [], cost_weeks: costWeeks(ns) }, ...extra })} />
  // without the provider the page speaks pt-BR
  const { container } = render(localStorage.getItem('cerne-lang') ? <I18nProvider>{graphs}</I18nProvider> : graphs)
  return container.querySelector<HTMLElement>('section.dash-span-full')!
}
const dots = (e: Element) => [...e.querySelectorAll('circle')]
const hollow = (e: Element) => dots(e).map((c) => c.classList.contains('few'))
// the lines under each week's name, dot by dot
const under = (e: Element) =>
  dots(e).map((c) => [...c.parentElement!.querySelectorAll('text:not(.costs-week-total)')].slice(1).map((t) => t.textContent))

describe('a week with few cards', () => {
  // F-0786 crit. 1, 3
  it('is drawn hollow with its count under it, below the minimum sample only', () => {
    const e = drawEvolution([1, 7, 8, 9], { until: '2026-05-20' })
    expect(hollow(e)).toEqual([true, true, false, false])
    expect(under(e)).toEqual([['1 card'], ['7 cards'], [], []])
    expect([...e.querySelectorAll('text.few')].map((n) => n.textContent)).toEqual(['1 card', '7 cards'])
  })

  // F-0786 crit. 1
  it('joins the count to the running mark on one line where it fits, and stacks it where it does not', () => {
    expect(under(drawEvolution([30, 5]))).toEqual([[], ['parcial · 5 cards']])
    const narrow = drawEvolution(Array.from({ length: 19 }, (_, i) => (i === 18 ? 5 : 30)))
    expect(under(narrow).at(-1)).toEqual(['parcial', '5 cards'])
    const height = (e: Element) => Number(e.querySelector('svg')!.getAttribute('viewBox')!.split(' ')[3])
    const tall = height(narrow)
    expect(tall).toBe(height(drawEvolution(Array(19).fill(30))) + 14)
  })

  // F-0786 crit. 2, 6
  it('stays hollow and says so in the tooltip and the list when there is no room for its label', () => {
    const e = drawEvolution(Array.from({ length: 30 }, (_, i) => (i === 28 ? 5 : 30)))
    expect(hollow(e)[28]).toBe(true)
    expect(under(e)[28]).toEqual([])
    expect(dots(e)[28].querySelector('title')!.textContent).toMatch(/, n=5, poucos cards$/)
    const items = within(e).getAllByRole('listitem').map((li) => li.textContent)
    expect(items.filter((t) => t!.endsWith(', poucos cards'))).toEqual([items[28]])
  })

  // F-0786 crit. 5
  it('changes neither the line, the scale nor the values', () => {
    const drawing = (e: Element) => ({
      dots: dots(e).map((c) => [c.getAttribute('cx'), c.getAttribute('cy'), c.getAttribute('r')]),
      lines: [...e.querySelectorAll('path.series-line')].map((p) => p.getAttribute('d')),
      texts: [...e.querySelectorAll('.tick-label, .costs-week-total')].map((t) => [t.textContent, t.getAttribute('y')]),
    })
    const few = drawing(drawEvolution([2, 5]))
    expect(few).toEqual(drawing(drawEvolution([30, 30])))
  })

  // F-0786 crit. 8
  it('speaks English', () => {
    localStorage.setItem('cerne-lang', 'en')
    const e = drawEvolution([1, 5])
    expect(under(e)).toEqual([['1 card'], ['partial · 5 cards']])
    expect(within(e).getAllByRole('listitem')[1]).toHaveTextContent(/, n=5, few cards$/)
  })
})

const said = (e: Element) => e.querySelector('.dash-said')?.textContent?.replace(/\u00a0/g, ' ')

describe('the note of the spend evolution', () => {
  const note = (ns: number[]) => drawEvolution(ns).querySelector('.dash-note')!.textContent!.replace(/\u00a0/g, ' ')

  // F-0786 crit. 4, F-0817 crit. 15
  it('leaves the quoted week to the sentence when two weeks can be compared', () => {
    expect(note([30, 8, 5])).toMatch(/^Custo mediano por card em cada semana, de [\d/]+ a [\d/]+\.$/)
    expect(said(drawEvolution([30, 8, 5]))).toBe('W49: 2 mi por card, 100% a mais que na W48 (1 mi): pior.')
    expect(said(drawEvolution([30, 30]))).toBe('W50, até hoje: 2 mi por card, 100% a mais que na W49 (1 mi): pior.')
  })

  // F-0817 crit. 12, 15
  it('keeps the quoted week and adds that it cannot compare yet', () => {
    expect(said(drawEvolution([30, 5]))).toBe('Ainda não dá para comparar: poucos cards.')
    expect(note([30, 5])).toMatch(/; última semana com 8 cards ou mais: 1 mi \(W49\)\.$/)
  })

  // F-0817 crit. 15: today's note first, then the notice; a sentence comes first
  it('puts the notice after the quoted week, and a sentence before the note', () => {
    const follows = (ns: number[]) => {
      const e = drawEvolution(ns)
      return !!(e.querySelector('.dash-note')!.compareDocumentPosition(e.querySelector('.dash-said')!) & Node.DOCUMENT_POSITION_FOLLOWING)
    }
    expect(follows([30, 5])).toBe(true)
    expect(follows([30, 30])).toBe(false)
  })

  // F-0786 crit. 4
  it('quotes the latest week with its count when none has the sample', () => {
    expect(note([7, 5])).toMatch(/; última: 2 mi \(W50, 5 cards\)\.$/)
    expect(note([7, 1])).toMatch(/; última: 2 mi \(W50, 1 card\)\.$/)
  })

  // F-0786 crit. 4, 8
  it('says it in English', () => {
    localStorage.setItem('cerne-lang', 'en')
    expect(note([8, 5])).toMatch(/; latest week with 8 cards or more: 1M \(W49\)\.$/)
    expect(note([7, 5])).toMatch(/; latest: 2M \(W50, 5 cards\)\.$/)
  })
})

describe('a model with no weights on the dashboard (F-0776)', () => {
  // F-0776 crit. 3
  it('marks the works spend block, which links to Costs', () => {
    render(<DashboardGraphs rep={off({ ...base, unpriced: true })} />)
    expect(screen.getByText(/Há modelo sem pesos no catálogo/)).toBeInTheDocument()
  })
})

describe('the dashboard with a delivery in the old sum (F-0776)', () => {
  // F-0776 crit. 6
  it('says so once, above the blocks', () => {
    render(<DashboardGraphs rep={report({ cards: { ...cards, old_sum: true } })} />)
    expect(screen.getAllByText(/Há entrega sem divisão por modelo/)).toHaveLength(1)
  })
})

const sentence = (title: string) => said(chart(title))

describe('the sentence of what changed (F-0817)', () => {
  const days = ['2026-04-13', '2026-04-20', '2026-04-27', '2026-05-04'] // the last one running
  const cols = (...totals: number[]) => totals.map((v, i) => col(days[i], v))
  const rework = (share: number, n: number, w: number, day: string) => ({ week: `2026-W${w}`, start: `${day}T00:00:00Z`, n, median: 0, share })
  const flow: DashboardCards = {
    ...cards,
    delivered: cols(3, 10, 12, 1),
    spend: cols(0, 364e6, 378e6, 900e6),
    rework_weeks: [rework(0.27, 30, 17, '2026-04-20'), rework(0.1, 3, 18, '2026-04-27'), rework(0.19, 9, 19, '2026-05-04')],
  }

  // F-0817 crit. 7, 8, 11, 16
  it('compares the last two weeks over on a total, with no better or worse', () => {
    render(<DashboardGraphs rep={report({ cards: flow })} />)
    expect(sentence('Quanto entregamos?')).toBe('W18: 12 entregas, 20% a mais que na W17 (10).')
    expect(sentence('Para onde foi o gasto?')).toBe('W18: 378 mi, 4% a mais que na W17 (364 mi).')
  })

  // F-0817 crit. 7, 9, 11
  it('compares a share and a value per card on the weeks with the sample, in points for the share', () => {
    render(<DashboardGraphs rep={report({ cards: flow })} />)
    expect(sentence('Estamos refazendo trabalho?')).toBe('W19, até hoje: 19% das entregas, 8 pontos a menos que na W17 (27%): melhor.')
    expect(sentence('Evolução do consumo')).toBe('W19, até hoje: 2 mi por card, 50% a menos que na W18 (4 mi): melhor.')
  })

  // F-0817 crit. 12
  it('says why it cannot compare, and when nothing moved or there was nothing', () => {
    render(<DashboardGraphs rep={report({ cards: { ...flow, delivered: cols(0, 0, 3, 1), spend: cols(5, 5, 5, 0), rework_weeks: cards.rework_weeks } })} />)
    expect(sentence('Quanto entregamos?')).toBe('Ainda não dá para comparar: só uma semana.')
    expect(sentence('Estamos refazendo trabalho?')).toBe('Ainda não dá para comparar: poucos cards.')
    expect(sentence('Para onde foi o gasto?')).toBe('W18: 5, igual à W17 (5).')
    cleanup()
    render(<DashboardGraphs rep={report({ cards: { ...flow, delivered: cols(3, 0, 4, 0) } })} />)
    expect(sentence('Quanto entregamos?')).toBe('W18: 4 entregas; na W17: 0.')
  })

  // F-0817 crit. 11: the word stands out, and only the worse one is alerted
  it('marks the verdict in the sentence, which still reads as one text', () => {
    render(<DashboardGraphs rep={report({ cards: flow })} />)
    const word = (title: string) => chart(title).querySelector('.dash-said strong')
    expect(word('Evolução do consumo')).toHaveTextContent('melhor')
    expect(word('Evolução do consumo')).not.toHaveClass('worse')
    expect(word('Quanto entregamos?')).toBeNull()
    cleanup()
    expect(drawEvolution([30, 30]).querySelector('.dash-said strong.worse')).toHaveTextContent('pior')
  })

  // F-0817 crit. 13
  it('names no cause and no trend', () => {
    const { container } = render(<DashboardGraphs rep={report({ cards: flow })} />)
    for (const p of container.querySelectorAll('.dash-said')) expect(p.textContent).not.toMatch(/porque|por causa|tendência|devido/i)
  })

  // F-0817 crit. 14
  it('says nothing under the charts drawn in days, and still does under those in weeks', () => {
    render(<DashboardGraphs rep={report({ bucket: 'day', cards: flow })} />)
    expect(sentence('Quanto entregamos?')).toBeUndefined()
    expect(sentence('Para onde foi o gasto?')).toBeUndefined()
    expect(sentence('Estamos refazendo trabalho?')).toMatch(/^W19, até hoje/)
    expect(sentence('Evolução do consumo')).toMatch(/^W19, até hoje/)
  })

  // F-0817 crit. 7
  it('has it on the charts of a project with no feature flow', () => {
    render(<DashboardGraphs rep={off({ ...base, created: cols(1, 4, 6, 1), closed_works: cols(2, 2, 1, 0), work_spend: cols(0, 2e6, 1e6, 9e6), changes: [] })} />)
    expect(sentence('A base está crescendo?')).toBe('W18: 6 criados, 50% a mais que na W17 (4).')
    expect(sentence('Quanto trabalho foi feito?')).toBe('W18: 1 trabalho encerrado, 50% a menos que na W17 (2).')
    expect(sentence('Gasto dos trabalhos')).toBe('W18: 1 mi, 50% a menos que na W17 (2 mi).')
  })

  // F-0817 crit. 16
  it('speaks English', () => {
    localStorage.setItem('cerne-lang', 'en')
    render(
      <I18nProvider>
        <DashboardGraphs rep={report({ cards: flow })} />
      </I18nProvider>,
    )
    expect(sentence('How much did we deliver?')).toBe('W18: 12 deliveries, 20% more than in W17 (10).')
    expect(sentence('Are we redoing work?')).toBe('W19, so far: 19% of deliveries, 8 points less than in W17 (27%): better.')
  })
})
