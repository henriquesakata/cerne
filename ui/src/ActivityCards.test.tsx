import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Activity from './Activity'
import type { Handoff, Work, WorkActivity, WorkReport } from './api'

const api = vi.hoisted(() => ({
  fetchWorkReport: vi.fn<() => Promise<WorkReport>>(),
  fetchHandoffs: vi.fn<() => Promise<Handoff[]>>(),
}))
vi.mock('./api', () => api)
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

const NOW = Date.parse('2027-01-02T12:00:00Z')
const ago = (min: number) => new Date(NOW - min * 60000).toISOString()
const DAY = 1440

const work = (id: string, over: Partial<Work> = {}): Work => ({
  id,
  title: `Título de ${id}`,
  state: 'active',
  actor: 'agent:m-1',
  created_at: ago(3 * 60),
  updated_at: ago(60),
  ...over,
})
const card = (id: string, state: WorkActivity['cards'][number]['state']) => ({ id, title: `Card ${id}`, state })
const idle: WorkActivity = { cards: [], working: false }

async function show(list: [Work, WorkActivity?][]) {
  api.fetchWorkReport.mockResolvedValue({
    works: list.map(([w]) => w),
    activity: Object.fromEntries(list.filter(([, a]) => a).map(([w, a]) => [w.id, a as WorkActivity])),
  })
  render(<Activity />)
  await act(async () => {})
}
const cardOf = (id: string) => screen.getByText(id, { selector: '.card-id' }).closest('article') as HTMLElement

beforeEach(() => {
  vi.useFakeTimers({ now: NOW })
  api.fetchWorkReport.mockReset()
  api.fetchHandoffs.mockReset()
  api.fetchHandoffs.mockResolvedValue([])
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  Object.defineProperty(document, 'visibilityState', { value: 'visible', configurable: true })
})

describe('Activity — summary (F-0835)', () => {
  // F-0835 crit. 1
  it('adds the groups up, a card of two works once, and leaves out the empty ones', async () => {
    await show([
      [work('W-0001'), { ...idle, working: true, last_signal: ago(2), cards: [card('F-0001', 'done'), card('F-0002', 'in_development')] }],
      [work('W-0002'), { ...idle, last_signal: ago(3 * DAY), cards: [card('F-0001', 'done'), card('F-0003', 'approved'), card('F-0004', 'candidate')] }],
    ])
    const sum = screen.getByRole('region', { name: 'Resumo dos trabalhos ativos' })
    expect(within(sum).getByText('1 de 4 feitos')).toBeInTheDocument()
    expect(within(sum).getByText('1 em andamento')).toBeInTheDocument()
    expect(within(sum).getByText('2 em aberto')).toBeInTheDocument()
    expect(within(sum).queryByText(/aceite/)).toBeNull()
    expect(within(sum).getByText('1 trabalhando')).toBeInTheDocument()
    expect(within(sum).getByText('1 sem sinal há 2 h ou mais')).toBeInTheDocument()
    expect(within(sum).queryByText(/nesta máquina/)).toBeNull()
    // F-0835 crit. 10: the chart says its numbers.
    expect(within(sum).getByRole('img', { name: 'Cards por situação: 1 feito, 1 em andamento, 2 em aberto' })).toBeInTheDocument()
  })

  it('draws no chart without a card, and no summary without a work', async () => {
    await show([[work('W-0001'), idle]])
    expect(screen.queryByRole('img')).toBeNull()
    expect(screen.getByText('1 sem sinal nesta máquina')).toBeInTheDocument()
    cleanup()
    await show([])
    expect(screen.queryByRole('region', { name: 'Resumo dos trabalhos ativos' })).toBeNull()
    expect(screen.getByText('Nenhuma atividade em andamento.')).toBeInTheDocument()
  })
})

describe('Activity — one card per work (F-0835)', () => {
  // F-0835 crit. 2
  it('titles the card with the goal and keeps the work title on it', async () => {
    await show([
      [work('W-0001', { goal: 'Ver quem trabalha em quê' }), idle],
      [work('W-0002'), idle],
    ])
    const goal = screen.getByRole('heading', { name: 'Ver quem trabalha em quê' })
    expect(goal).toHaveAttribute('title', 'Título de W-0001')
    expect(cardOf('W-0001')).toHaveTextContent('agent:m-1')
    expect(cardOf('W-0001')).toHaveTextContent('aberto há 3 h')
    expect(screen.getByRole('heading', { name: 'Título de W-0002' })).not.toHaveAttribute('title')
  })

  // F-0835 crit. 3
  it('shows one block per card in the order of the groups, and lists them with links', async () => {
    await show([
      [
        work('W-0001', { refs: ['F-0001', 'N-0007', 'W-0009'] }),
        {
          ...idle,
          cards: [
            ...[1, 2, 3, 4, 5, 6, 7].map((n) => card(`F-010${n}`, n % 2 ? 'approved' : 'candidate')),
            card('F-0002', 'in_development'),
            card('T-0001', 'implemented'),
            card('F-0001', 'done'),
          ],
        },
      ],
    ])
    const c = within(cardOf('W-0001'))
    const bar = c.getByRole('img', { name: 'Cards por situação: 1 feito, 1 espera aceite, 1 em andamento, 7 em aberto' })
    expect([...bar.children].map((b) => b.className.replace('act-seg act-seg-', ''))).toEqual(['done', 'accept', 'doing', ...Array(7).fill('open')])
    expect(c.getByRole('link', { name: 'F-0002 Card F-0002' })).toHaveAttribute('href', '#/f/F-0002')
    expect(c.getByRole('link', { name: 'T-0001 Card T-0001' })).toHaveAttribute('href', '#/f/T-0001')
    expect(c.getByText('F-0105')).toBeVisible()
    expect(c.queryByText('F-0106')).toBeNull()
    expect(c.getByText('e mais 2')).toBeInTheDocument()
    // The done ones open in one click.
    expect(c.getByText('F-0001')).not.toBeVisible()
    fireEvent.click(c.getByText('1 de 10 feitos'))
    expect(c.getByText('F-0001')).toBeVisible()
    // The other ids cited stay.
    expect(c.getByRole('link', { name: 'N-0007' })).toHaveAttribute('href', '#/n/N-0007')
    expect(c.getByText('W-0009').closest('a')).toBeNull()
  })

  it('a work with no card has no bar nor lines, and an empty line is not shown', async () => {
    await show([
      [work('W-0001'), idle],
      [work('W-0002'), { ...idle, cards: [card('F-0001', 'approved')] }],
    ])
    expect(within(cardOf('W-0001')).queryByRole('img')).toBeNull()
    expect(cardOf('W-0001')).not.toHaveTextContent(/feitos|Em aberto|Também cita/)
    expect(cardOf('W-0002')).toHaveTextContent('0 de 1 feito')
    expect(cardOf('W-0002')).toHaveTextContent('Em aberto')
    expect(cardOf('W-0002')).not.toHaveTextContent(/Em andamento|Esperam aceite/)
  })

  // F-0835 crit. 4, 8
  it('says the three situations and puts who works first, then the newest signal', async () => {
    await show([
      [work('W-0001'), idle],
      [work('W-0002'), { ...idle, last_signal: ago(3 * DAY) }],
      [work('W-0003'), { ...idle, last_signal: ago(2 * DAY) }],
      [work('W-0004'), { ...idle, working: true, last_signal: ago(20) }],
      [work('W-0005'), { ...idle, working: true, last_signal: ago(2) }],
      [work('W-0006', { state: 'done' })],
    ])
    expect(screen.getAllByRole('article').map((a) => a.querySelector('.card-id')?.textContent)).toEqual(['W-0005', 'W-0004', 'W-0003', 'W-0002', 'W-0001'])
    expect(screen.getByText('Trabalhando · sinal há 2 min')).toBeInTheDocument() // exact: no period after the unit
    expect(cardOf('W-0003')).toHaveTextContent('Sem sinal há 2 dias')
    expect(cardOf('W-0001')).toHaveTextContent('Sem sinal nesta máquina')
    expect(screen.getByText('Encerradas recentes')).toBeInTheDocument()
    expect(screen.getByText('W-0006').closest('li')).toHaveTextContent('Concluída')
  })

  // F-0835 crit. 6
  it('shows the last step, whole after a click', async () => {
    await show([
      [work('W-0001'), { ...idle, last_entry: { utc: ago(30), text: 'Suíte verde; falta o PR.' } }],
      [work('W-0002'), idle],
    ])
    const step = within(cardOf('W-0001')).getByRole('button', { name: /Suíte verde; falta o PR\./ })
    expect(cardOf('W-0001').querySelector('time')).toHaveAttribute('datetime', ago(30))
    expect(step).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(step)
    expect(step).toHaveAttribute('aria-expanded', 'true')
    expect(cardOf('W-0002')).not.toHaveTextContent('Último passo')
  })

  // F-0835 crit. 7: the server decides, whatever the list of handoffs says.
  it('shows the pending handoff the server gives, and no other', async () => {
    const pending = (id: string, from_work: string) => ({ id, from_work, state: 'pending' }) as Handoff
    api.fetchHandoffs.mockResolvedValue([pending('HO-0001', 'W-0001'), pending('HO-0002', 'W-0002')])
    await show([
      [work('W-0001'), { ...idle, handoff: 'HO-0001' }],
      [work('W-0002'), idle],
    ])
    expect(screen.getByRole('link', { name: 'passagem HO-0001 pendente' })).toHaveAttribute('href', '#/handoffs/HO-0001')
    expect(screen.queryByText(/HO-0002/)).toBeNull()
  })
})

// F-0835 crit. 9
describe('Activity — the age does not stand still (F-0835)', () => {
  const tick = () => act(async () => vi.advanceTimersByTime(60_000))

  // F-0835 crit. 9
  it('asks again when the tab comes back', async () => {
    await show([[work('W-0001'), idle]])
    Object.defineProperty(document, 'visibilityState', { value: 'hidden', configurable: true })
    await act(async () => void document.dispatchEvent(new Event('visibilitychange')))
    expect(api.fetchWorkReport).toHaveBeenCalledTimes(1)
    Object.defineProperty(document, 'visibilityState', { value: 'visible', configurable: true })
    await act(async () => void document.dispatchEvent(new Event('visibilitychange')))
    expect(api.fetchWorkReport).toHaveBeenCalledTimes(2)
  })

  // F-0835 crit. 4
  it('stops saying "working" once the signal is 2 h old, even with the server gone', async () => {
    await show([[work('W-0001'), { ...idle, working: true, last_signal: ago(5) }]])
    expect(cardOf('W-0001')).toHaveTextContent('Trabalhando')
    api.fetchWorkReport.mockRejectedValue(new Error('down'))
    await act(async () => vi.advanceTimersByTime(118 * 60_000))
    expect(cardOf('W-0001')).not.toHaveTextContent('Trabalhando')
    expect(cardOf('W-0001')).toHaveTextContent('Sem sinal')
  })

  it('asks again every 60 s while the tab is visible, and keeps the content on a failure', async () => {
    await show([[work('W-0001'), { ...idle, working: true, last_signal: ago(2) }]])
    expect(api.fetchWorkReport).toHaveBeenCalledTimes(1)
    await tick()
    expect(api.fetchWorkReport).toHaveBeenCalledTimes(2)

    api.fetchWorkReport.mockRejectedValueOnce(new Error('offline'))
    await tick()
    expect(screen.getByRole('status')).toHaveTextContent('Não foi possível atualizar: offline')
    expect(cardOf('W-0001')).toHaveTextContent('Título de W-0001')

    Object.defineProperty(document, 'visibilityState', { value: 'hidden', configurable: true })
    await tick()
    await tick()
    expect(api.fetchWorkReport).toHaveBeenCalledTimes(3)
  })
})
