import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'
import type { CostFlowRow, CostsReport } from './api'
import { I18nProvider } from './i18n'
import { yieldingClock } from './yieldingClock'

yieldingClock()

// F-0836: where each model spent, as the Features tab shows it.

const api = vi.hoisted(() => ({ fetchCosts: vi.fn<(q: string) => Promise<CostsReport>>() }))
vi.mock('./api', async (importOriginal) => ({ ...(await importOriginal<typeof import('./api')>()), fetchCosts: api.fetchCosts }))
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

const zero = { input: 0, cache_creation: 0, cache_read: 0, output: 0 }
const SONNET = 'claude-sonnet-5-6'
const OPUS = 'claude-opus-5-6'
const HAIKU = 'claude-haiku-5-5'

const feat = (id: string) => ({
  id, title: `Feature ${id}`, level: 'padrão', state: 'implemented', completed_at: '2026-12-29T12:00:00Z',
  weighted: 100, tokens: { ...zero, input: 50 }, by_role: {}, by_model: {}, by_effort: {}, weighted_by_role: {},
  weighted_by_model: {}, weighted_by_effort: {}, gauntlet_share: 0, has_gauntlet: false, rounds: 0, defeats: 0,
  efforts: [], model_efforts: null, effort_source: 'unknown', vendors: [], time: null,
})
const row = (model: string, role: string, level: string, weighted: number, cards = 1): CostFlowRow => ({ model, role, level, weighted, cards })
const ROWS = [
  row(OPUS, 'main', 'avançado', 5_000_000, 2),
  row(SONNET, 'builder', 'padrão', 3_000_000, 2),
  row(OPUS, 'builder', 'leve', 1_000_000),
  row(SONNET, 'builder', '', 990_000),
  row(HAIKU, 'judge', 'leve', 10_000),
]
const flow = { cards: 2, weighted: 10_000_000, rows: ROWS }
const opt = (v: string) => ({ value: v, n: 1 })

const report = (extra: Record<string, unknown> = {}) =>
  ({
    since: '2026-11-08', until: '2027-01-02', mean: 100, median: 100, features: ['F-0001', 'F-0002', 'F-0003'].map(feat), weeks: [],
    roles: {}, markers: [], min_sample: 8, guard_level: 0.9,
    coverage: { delivered: 3, stamped: 3, epics: 0, level: 3, model: 3, effort: 0, vendor: 3, roles: 3, matched: 3 },
    options: { levels: [], models: [HAIKU, OPUS, SONNET].map(opt), vendors: [], efforts: [] }, unstamped: [],
    role_models: Object.fromEntries(
      ['builder', 'critic', 'judge', 'main'].map((k) => [k, { level: '', entered: 0, excluded: { no_level: 0, other_level: 0, no_split: 0, no_role: 0 }, comparable: false, groups: [] }]),
    ),
    flow, ...extra,
  }) as unknown as CostsReport

const TITLE = 'Onde cada modelo gastou'
async function show(r: CostsReport, hash = '') {
  api.fetchCosts.mockResolvedValue(r)
  window.location.hash = `#/costs${hash}`
  render(<I18nProvider><Costs hash={window.location.hash} /></I18nProvider>)
  return (await screen.findByRole('heading', { name: TITLE })).closest('section') as HTMLElement
}
const bands = (el: HTMLElement) => [...el.querySelectorAll('.flow-band')]
const names = (el: HTMLElement, kind: string) => [...el.querySelectorAll(`.flow-${kind} .flow-name`)].map((n) => n.textContent)
const item = (el: HTMLElement, text: string) => within(el.querySelector('.flow-chart') as HTMLElement).getByText(text, { exact: false }).closest('.flow-item') as HTMLElement
// Intl puts a hard space in "4 mi"
const plain = (e: Element) => e.textContent!.replace(/\u00a0/g, ' ')
const said = (el: HTMLElement) => plain(el.querySelector('.flow-said')!)

beforeEach(() => {
  cleanup()
  api.fetchCosts.mockReset()
  localStorage.setItem('cerne-lang', 'pt-BR')
})
afterEach(() => {
  localStorage.clear()
  window.location.hash = ''
})

describe('CostFlow (F-0836)', () => {
  // F-0836 crit. 1, 5
  it('comes right before the model and effort block, and says which cards entered', async () => {
    const el = await show(report())
    expect(el.nextElementSibling).toHaveTextContent('Modelo e esforço por papel')
    expect(el).toHaveTextContent('2 de 3 cards entraram · 1 sem a divisão por papel e modelo · 10 mi de tokens ponderados')
  })

  // F-0836 crit. 6, 7
  it('names every item with its share, a small one too', async () => {
    const el = await show(report())
    expect(names(el, 'model')).toEqual([`${OPUS} 60%`, `${SONNET} 40%`, `${HAIKU} <1%`])
    expect(names(el, 'role')).toEqual(['Construtor 50%', 'Juiz <1%', 'Fio principal 50%'])
    expect(names(el, 'level')).toEqual(['Avançado 50%', 'Padrão 30%', 'Leve 10%', 'Sem nível 10%'])
  })

  // F-0836 crit. 7
  it('keeps the colour of a model when a filter leaves others out', async () => {
    const colour = (el: HTMLElement) => bands(el).find((b) => b.getAttribute('class')!.includes('costs-seg-3'))
    const el = await show(report())
    expect(el.querySelectorAll('.flow-model .costs-seg-3')).toHaveLength(1)
    expect(colour(el)).toBeTruthy()
    cleanup()
    const only = await show(report({ flow: { cards: 1, weighted: 3_000_000, rows: [ROWS[1]] } }), `?model=${SONNET}`)
    expect(only.querySelectorAll('.flow-model .costs-seg-3')).toHaveLength(1)
    expect(bands(only).every((b) => b.getAttribute('class')!.includes('costs-seg-3'))).toBe(true)
  })

  // F-0836 crit. 7
  it('spends no colour on an unknown model', async () => {
    const rows = [row('unknown', 'main', 'leve', 600), row(OPUS, 'main', 'leve', 400)]
    const options = { levels: [], models: ['unknown', OPUS].map(opt), vendors: [], efforts: [] }
    const el = await show(report({ options, flow: { cards: 1, weighted: 1000, rows } }))
    expect(item(el, 'desconhecido').querySelector('.flow-node')).toHaveClass('costs-seg-unknown')
    expect(item(el, OPUS).querySelector('.flow-node')).toHaveClass('costs-seg-1')
  })

  // F-0836 crit. 6, 12
  it('makes room for the longest model id', async () => {
    const long = 'claude-sonnet-4-5-20250929'
    const el = await show(report({ flow: { cards: 1, weighted: 1000, rows: [row(long, 'main', 'leve', 1000)] } }))
    // the name, a space and its share
    expect((el.querySelector('.flow-scroll') as HTMLElement).style.getPropertyValue('--name')).toBe(`${long.length + 5}ch`)
  })

  // F-0836 crit. 8
  it('lights a band with what goes on from it, from either side and from a name', async () => {
    const el = await show(report())
    const svgs = el.querySelectorAll('.flow-chart svg')
    const on = (i: number) => svgs[i].querySelectorAll('.flow-band.on').length
    // models by cost, roles in order: opus→builder, opus→main, sonnet→builder, haiku→judge
    fireEvent.mouseEnter(svgs[0].querySelectorAll('.flow-band')[2])
    expect([on(0), on(1)]).toEqual([1, 2])
    expect(said(el)).toBe(`${SONNET} → Construtor: 4 mi · 40%`)

    const second = [...svgs[1].querySelectorAll('.flow-band')]
    fireEvent.mouseEnter(second[2]) // sonnet → builder → padrão
    expect([on(0), on(1)]).toEqual([1, 1])
    expect(said(el)).toBe(`${SONNET} → Construtor → Padrão: 3 mi · 30%`)

    fireEvent.mouseEnter(item(el, 'Construtor'))
    expect([on(0), on(1)]).toEqual([2, 3])
    expect(said(el)).toBe('Construtor: 5 mi · 50%')
    fireEvent.mouseEnter(item(el, OPUS))
    expect([on(0), on(1)]).toEqual([2, 2])
    fireEvent.mouseEnter(item(el, 'Leve'))
    expect([on(0), on(1)]).toEqual([0, 2])
    expect(said(el)).toBe('Leve: 1 mi · 10%')

    fireEvent.mouseLeave(el.querySelector('.flow-chart')!)
    expect(el.querySelectorAll('.flow-band.on, .flow-band.off')).toHaveLength(0)
  })

  // F-0836 crit. 9
  it('has a name, and the same numbers in a closed list, the costliest first', async () => {
    const el = await show(report())
    expect(within(el).getByRole('img', { name: /Gráfico de fluxo do custo ponderado/ })).toBeInTheDocument()
    expect(el.querySelector('details')!.open).toBe(false)
    const rows = [...el.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(plain))
    expect(rows).toHaveLength(5)
    expect(rows[0]).toEqual([OPUS, 'Fio principal', 'Avançado', '5 mi', '50%', '2'])
    expect(rows[3]).toEqual([SONNET, 'Construtor', 'Sem nível', '990 mil', '10%', '1'])
    expect(rows[4]).toEqual([HAIKU, 'Juiz', 'Leve', '10 mil', '<1%', '1'])
  })

  // F-0836 crit. 10
  it('says that a filter of model, vendor or effort picks cards, not parts of them', async () => {
    const WHOLE = 'o gráfico mostra cada um inteiro'
    for (const f of [`?model=${OPUS}`, '?vendor=anthropic', '?effort=high']) {
      expect(await show(report(), f)).toHaveTextContent(WHOLE)
      cleanup()
    }
    expect(await show(report(), '?level=leve')).not.toHaveTextContent(WHOLE)
  })

  // F-0836 crit. 4
  it('says its numbers use another sum when the rest of the screen uses the old one', async () => {
    const OTHER = 'Aqui cada modelo tem o seu peso'
    expect(await show(report({ old_sum: true }))).toHaveTextContent(OTHER)
    cleanup()
    expect(await show(report())).not.toHaveTextContent(OTHER)
  })

  // F-0836 crit. 11
  it('with no card split says so, with no chart nor list', async () => {
    const el = await show(report({ flow: { cards: 0, weighted: 0, rows: [] } }))
    expect(el).toHaveTextContent('Nenhum card deste recorte tem a divisão por papel e modelo')
    expect(el.querySelector('.flow-chart, details')).toBeNull()
  })

  // F-0836 crit. 11
  it('is absent with an older server and with no card in the cut', async () => {
    for (const r of [report({ flow: undefined }), report({ features: [] })]) {
      api.fetchCosts.mockResolvedValue(r)
      render(<I18nProvider><Costs hash="#/costs" /></I18nProvider>)
      await screen.findByText(r.features.length ? 'Modelo e esforço por papel' : /Nenhuma feature com custo carimbado/)
      expect(screen.queryByText(TITLE)).toBeNull()
      cleanup()
    }
  })
})
