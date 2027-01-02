import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'
import { CostDetailPage } from './CostDetail'
import type { CostDetail, CostsReport, RoleComparison, RoleGroup } from './api'
import { I18nProvider } from './i18n'
import { yieldingClock } from './yieldingClock'

yieldingClock()

// F-0829: what each model and effort cost in each role.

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
const SONNET = 'claude-sonnet-5-6-20260915'
const OPUS = 'claude-opus-5-5'

const feat = (id: string, extra: Record<string, unknown> = {}) => ({
  id, title: `Feature ${id}`, level: 'padrão', state: 'implemented', completed_at: '2026-09-29T12:00:00Z',
  weighted: 100, tokens: { ...zero, input: 50 }, by_role: { builder: { ...zero, input: 50 } },
  by_model: { [OPUS]: { ...zero, input: 50 } }, by_effort: {}, weighted_by_role: { builder: 100 },
  weighted_by_model: { [OPUS]: 100 }, weighted_by_effort: { unknown: 100 }, gauntlet_share: 0,
  has_gauntlet: false, rounds: 0, defeats: 0, efforts: [], model_efforts: null, effort_source: 'unknown',
  vendors: ['anthropic'], time: null, ...extra,
})

const pair = (model: string, effort: string, weighted: number, share: number, role = 'builder') => ({ role, model, effort, weighted, share })

const group = (model: string, effort: string, n: number, extra: Partial<RoleGroup> = {}): RoleGroup => ({
  model, effort, n, small: n < 8, median: 2_900_000, sum: 26_000_000,
  time: { median: 7800, n }, rework: { with: 3, of: 9 }, critic: { with: 1, of: 4 }, judge: { with: 2, of: 5 },
  cards: [{ id: 'F-0001', title: 'Um card', weighted: 1_900_000, agent_seconds: 3600, rework: 1, pairs: [pair(model, effort, 1_900_000, 1)] }],
  ...extra,
})

const comparison = (groups: RoleGroup[], extra: Partial<RoleComparison> = {}): RoleComparison => ({
  level: 'padrão', entered: 12, excluded: { no_level: 0, other_level: 30, no_split: 46, no_role: 2 },
  comparable: false, groups, ...extra,
})

const roles = (builder: RoleComparison, judge = comparison([], { level: '', entered: 0, excluded: { no_level: 1, other_level: 0, no_split: 1, no_role: 1 } })) => ({
  builder, critic: judge, judge, main: comparison([group(OPUS, 'high', 8)]),
})

const report = (extra: Record<string, unknown> = {}) =>
  ({
    since: '2026-08-05', until: '2026-09-29', mean: 100, median: 100, features: [feat('F-0001')], weeks: [],
    roles: { builder: 100 }, markers: [], min_sample: 8, guard_level: 0.9,
    coverage: { delivered: 1, stamped: 1, epics: 0, level: 1, model: 1, effort: 0, vendor: 1, roles: 1, matched: 1 },
    options: { levels: [], models: [], vendors: [], efforts: [] }, unstamped: [],
    role_models: roles(comparison([group(SONNET, 'medium', 9), group(OPUS, 'low', 3)])),
    ...extra,
  }) as unknown as CostsReport

beforeEach(() => {
  cleanup()
  api.fetchCosts.mockReset()
  api.fetchCostDetail.mockReset()
  window.location.hash = ''
  localStorage.setItem('cerne-lang', 'pt-BR')
})
afterEach(() => localStorage.clear())

const TITLE = 'Modelo e esforço por papel'
const show = async (r: CostsReport, hash = '#/costs') => {
  api.fetchCosts.mockResolvedValue(r)
  window.location.hash = hash
  const view = render(<I18nProvider><Costs hash={hash} /></I18nProvider>)
  await screen.findByRole('heading', { name: 'Custos' })
  await screen.findByText('Mediana por card')
  return view
}
const block = () => screen.getByRole('heading', { name: TITLE }).closest('section')!

describe('Custos — modelo e esforço por papel (F-0829)', () => {
  // F-0829 crit. 1, 11, 12
  it('vem depois dos gráficos e antes dos detalhes, com o construtor escolhido e os gráficos nomeados', async () => {
    await show(report())
    const h = screen.getByRole('heading', { name: TITLE })
    const details = screen.getByRole('heading', { name: 'Detalhes' })
    const spend = screen.getByRole('heading', { name: /Gasto por semana/ })
    expect(spend.compareDocumentPosition(h) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(h.compareDocumentPosition(details) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    const b = within(block())
    expect(b.getByRole('button', { name: 'Construtor' })).toHaveAttribute('aria-pressed', 'true')
    for (const name of ['Crítico', 'Juiz', 'Fio principal']) expect(b.getByRole('button', { name })).toHaveAttribute('aria-pressed', 'false')
    for (const name of ['Custo mediano no papel', 'Retrabalho do card inteiro, não só do papel', 'Mediana do tempo de agente do card, não do papel'])
      expect(b.getByRole('list', { name })).toBeInTheDocument()
    expect(block()).toHaveTextContent('Nível padrão')
    expect(block()).toHaveTextContent('12 de 90 cards entraram · 30 de outro nível · 46 sem divisão por papel e modelo · 2 sem construtor')
  })

  // F-0829 crit. 5, 6, 7, 9
  it('mostra valor, soma, cards, retrabalho, tempo, crítico e juiz de cada grupo, e o que ainda não dá para dizer', async () => {
    await show(report())
    const rows = (name: string) => within(within(block()).getByRole('list', { name })).getAllByRole('listitem')
    const [big, small] = rows('Custo mediano no papel')
    expect(big).toHaveTextContent(`${SONNET} · medium`)
    expect(big).toHaveTextContent('2,9 mi · soma 26 mi · 9 cards')
    expect(big).not.toHaveTextContent('poucos cards')
    expect(small).toHaveTextContent(`${OPUS} · low`)
    expect(small).toHaveTextContent(`${OPUS} · low poucos cards`)
    expect(small).toHaveClass('usage-bar-dim')
    expect(rows('Retrabalho do card inteiro, não só do papel')[0]).toHaveTextContent('3 de 9')
    expect(rows('Mediana do tempo de agente do card, não do papel')[0]).toHaveTextContent('2h 10min')
    expect(block()).toHaveTextContent('achado grave do crítico em 1 de 4')
    expect(block()).toHaveTextContent('derrota do juiz em 2 de 5')
    const notYet = within(block()).getByText(/^Ainda não dá para comparar/)
    expect(notYet.compareDocumentPosition(big) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(block()).toHaveTextContent('não foram sorteados')
  })

  // F-0829 crit. 6, 7
  it('sem medida diz "não medido", conta o tempo medido em menos cards e não avisa quando dá para comparar', async () => {
    const g = group(SONNET, 'medium', 9, { time: { median: 60, n: 7 }, rework: null, critic: null, judge: null })
    const mixed = group('', '', 2, { time: null })
    const unknown = group(OPUS, 'unknown', 2)
    await show(report({ role_models: roles(comparison([g, mixed, unknown], { comparable: true })) }))
    expect(block()).toHaveTextContent('1min (7 de 9 cards medidos)')
    expect(block()).toHaveTextContent('achado grave do crítico: não medido')
    expect(block()).toHaveTextContent('derrota do juiz: não medido')
    const rework = within(within(block()).getByRole('list', { name: /^Retrabalho/ })).getAllByRole('listitem')
    expect(rework[0]).toHaveTextContent('não medido')
    expect(rework[0]).not.toHaveTextContent('0 de')
    expect(block()).toHaveTextContent('misto')
    expect(block()).toHaveTextContent('misto, nenhuma combinação fez 80% do custo do papel · 2 cards')
    expect(block()).toHaveTextContent(`${OPUS} · esforço desconhecido`)
    expect(block()).not.toHaveTextContent('Ainda não dá para comparar')
  })

  // F-0829 crit. 10
  it('abre o grupo e lista os cards com link, custo, tempo, retrabalho e todos os pares', async () => {
    const three = group(SONNET, 'medium', 1, {
      cards: [{ id: 'F-0007', title: 'Três pares', weighted: 2_900_000, agent_seconds: null, rework: null, pairs: [pair(SONNET, 'medium', 2_400_000, 0.83), pair(OPUS, 'low', 300_000, 0.1), pair(OPUS, 'high', 200_000, 0.07)] }],
    })
    await show(report({ role_models: roles(comparison([three])) }))
    const details = block().querySelector('details')!
    expect(details.open).toBe(false)
    fireEvent.click(details.querySelector('summary')!)
    const card = within(details).getByRole('link', { name: 'F-0007 Três pares' })
    expect(card).toHaveAttribute('href', '#/costs/F-0007')
    const li = card.closest('li')!
    for (const text of ['2,9 mi', 'tempo de agente não medido', 'retrabalho não medido', `83%, ${OPUS} · low 10%, ${OPUS} · high 7%`])
      expect(li).toHaveTextContent(text)
  })

  // F-0829 crit. 11
  it('troca o papel pela hash sem buscar de novo, e um papel desconhecido vale o construtor', async () => {
    const r = report()
    const view = await show(r, '#/costs?role=dev')
    expect(within(block()).getByRole('button', { name: 'Construtor' })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(within(block()).getByRole('button', { name: 'Fio principal' }))
    expect(window.location.hash).toBe('#/costs?role=main')
    view.rerender(<I18nProvider><Costs hash={window.location.hash} /></I18nProvider>)
    expect(within(block()).getByRole('button', { name: 'Fio principal' })).toHaveAttribute('aria-pressed', 'true')
    expect(block()).toHaveTextContent(`${OPUS} · high`)
    expect(api.fetchCosts).toHaveBeenCalledTimes(1)
    expect(api.fetchCosts).toHaveBeenCalledWith('')
  })

  // F-0829 crit. 4, 12
  it('sem card medido diz isso sem citar nível, e no filtro "desconhecido" não há nível', async () => {
    await show(report(), '#/costs?role=judge')
    expect(block()).toHaveTextContent('Nenhum card medido neste papel')
    expect(block()).toHaveTextContent('1 sem nível · 1 sem divisão por papel e modelo · 1 sem juiz')
    expect(block()).not.toHaveTextContent('outro nível')
    expect(block()).not.toHaveTextContent(/Nível /)
    expect(within(block()).queryByRole('list')).not.toBeInTheDocument()
    cleanup()
    await show(report({ role_models: roles(comparison([], { level: '', entered: 0 })) }), '#/costs?level=unknown')
    expect(block()).toHaveTextContent('não há nível para comparar')
    expect(within(block()).queryByRole('list')).not.toBeInTheDocument()
  })

  // F-0829 crit. 8
  it('um card que entrou é dito no singular', async () => {
    await show(report({ role_models: roles(comparison([group(OPUS, 'low', 1)], { entered: 1 })) }))
    expect(block()).toHaveTextContent('1 de 79 cards entrou ·')
  })

  // F-0829 crit. 5
  it('avisa que usa outra conta quando o resto da tela está na soma antiga', async () => {
    await show(report({ old_sum: true }))
    expect(block()).toHaveTextContent('Aqui cada modelo tem o seu peso; outros números desta tela usam a conta antiga, igual para todos.')
  })

  // F-0829 crit. 13
  it('com um servidor antigo o bloco não aparece e a tela segue', async () => {
    await show(report({ role_models: undefined }))
    expect(screen.queryByRole('heading', { name: TITLE })).not.toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Detalhes' })).toBeInTheDocument()
  })
})

const detail = (combos: object[] | undefined) =>
  ({
    ...feat('F-0001'), combos,
    report: { counters: { ...zero, input: 50 }, sidechain: zero, messages: 1, sessions: 1, unattributed: zero },
    round_list: [], write_providers: [],
  }) as unknown as CostDetail

const page = async (d: CostDetail) => {
  api.fetchCostDetail.mockResolvedValue(d)
  api.fetchCosts.mockResolvedValue(report())
  render(<I18nProvider><CostDetailPage id="F-0001" /></I18nProvider>)
  await screen.findByRole('heading', { name: /F-0001/ })
}

describe('Custo do card — quem trabalhou nele (F-0829)', () => {
  // F-0829 crit. 15, 12
  it('uma barra por combinação, agrupadas por papel, depois das três barras', async () => {
    await page(detail([
      pair(SONNET, 'medium', 1_900_000, 0.66), pair(OPUS, 'low', 700_000, 0.24), pair(OPUS, 'high', 300_000, 0.1),
      pair(OPUS, 'unknown', 900_000, 1, 'critic'), pair('', '', 1_500_000, 1, 'main'),
    ]))
    const section = screen.getByRole('heading', { name: 'Quem trabalhou neste card' }).closest('section')!
    expect(screen.getAllByRole('heading', { name: 'Por esforço' })[0].compareDocumentPosition(section) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    const rows = (name: string) => within(within(section).getByRole('list', { name })).getAllByRole('listitem')
    expect(rows('construtor')).toHaveLength(3)
    expect(rows('construtor')[0]).toHaveTextContent(`${SONNET} · medium`)
    expect(rows('construtor')[0]).toHaveTextContent('1,9 mi · 66%')
    expect(rows('construtor')[2]).toHaveTextContent(`${OPUS} · high`)
    expect(rows('crítico')[0]).toHaveTextContent(`${OPUS} · esforço desconhecido`)
    expect(rows('TL (main)')[0]).toHaveTextContent('não medido')
    expect(section).not.toHaveTextContent('outras')
  })

  // F-0829 crit. 15
  it('os papéis têm aqui os mesmos nomes das barras por papel', async () => {
    const roles = ['builder', 'critic', 'judge', 'main', 'other']
    const by = <T,>(v: T) => Object.fromEntries(roles.map((k) => [k, v]))
    await page({ ...detail(roles.map((k) => pair(OPUS, 'high', 100, 1, k))), by_role: by(zero), weighted_by_role: by(100) } as unknown as CostDetail)
    const section = screen.getByRole('heading', { name: 'Quem trabalhou neste card' }).closest('section')!
    const names = within(section).getAllByRole('heading', { level: 3 }).map((h) => h.textContent)
    expect(names).toHaveLength(roles.length)
    const byRole = screen.getAllByRole('heading', { name: 'Por papel' })[0].closest('section')!
    for (const name of names) expect(within(byRole).getByText(name!)).toBeInTheDocument()
  })

  // F-0829 crit. 15
  it('carimbo sem papel: uma barra "não medido" no papel desconhecido', async () => {
    await page(detail([pair('', '', 1_500_000, 1, 'unknown')]))
    const section = screen.getByRole('heading', { name: 'Quem trabalhou neste card' }).closest('section')!
    expect(within(within(section).getByRole('list', { name: 'desconhecido' })).getByRole('listitem')).toHaveTextContent('não medido')
  })

  // F-0829 crit. 15
  it('a linha sem modelo diz que está na conta antiga, e a frase dos pesos só vale com algum modelo', async () => {
    const old = (combos: object[]) => ({ ...detail(combos), old_sum: ['roles'] }) as unknown as CostDetail
    const section = () => screen.getByRole('heading', { name: 'Quem trabalhou neste card' }).closest('section')!
    await page(old([pair('', '', 1_500_000, 1, 'main')]))
    expect(section()).toHaveTextContent('1,5 mi · 100% · conta antiga')
    expect(section()).not.toHaveTextContent('cada modelo tem o seu peso')
    cleanup()
    await page(old([pair(OPUS, 'high', 900_000, 1), pair('', '', 1_500_000, 1, 'main')]))
    expect(section()).toHaveTextContent('cada modelo tem o seu peso')
    expect(within(section()).getByRole('list', { name: 'construtor' })).not.toHaveTextContent('conta antiga')
    expect(within(section()).getByRole('list', { name: 'TL (main)' })).toHaveTextContent('conta antiga')
  })

  // F-0829 crit. 13
  it('servidor antigo: sem o gráfico, o resto igual', async () => {
    await page(detail(undefined))
    expect(screen.queryByRole('heading', { name: 'Quem trabalhou neste card' })).not.toBeInTheDocument()
    expect(screen.getAllByRole('heading', { name: 'Por esforço' })[0]).toBeInTheDocument()
  })
})
