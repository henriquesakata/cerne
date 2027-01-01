import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Kanban from './Kanban'
import { I18nProvider } from './i18n'
import { DATE_LOCALE_KEY } from './datetime'
import type { ActiveWorkItem, CardHandoff, Feature, HoldMark, StateResponse } from './api'

const feature = (id: string, extra: Partial<Feature> = {}): Feature => ({
  id,
  title: `Feature ${id}`,
  module: '',
  state: 'approved',
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
  ...extra,
})

const hoursAgo = (h: number) => new Date(Date.now() - h * 3600_000).toISOString()
const mark = (extra: Partial<HoldMark> = {}): HoldMark => ({
  reason: 'esperar o fim do piloto',
  by: 'henrique',
  for: 'person',
  at: hoursAgo(3),
  ...extra,
})
const handoff: CardHandoff = { id: 'HO-0061', at: hoursAgo(5), next: 'medir de novo' }
const work: ActiveWorkItem = { id: 'W-1204', actor: 'm-9994', session: 'fedd3bd2' }

let payload: StateResponse
const state = (features: Feature[], extra: Partial<StateResponse> = {}): StateResponse => ({
  project: { name: 'Demo', modules: [] },
  features,
  decisions: [],
  references: [],
  runbooks: [],
  notes: [],
  ...extra,
})

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchState: vi.fn(async () => payload),
  fetchLint: vi.fn(async () => []),
}))
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

const show = (p: StateResponse, lang: 'pt-BR' | 'en' = 'pt-BR', dates: string = lang === 'en' ? 'en-US' : lang) => {
  localStorage.setItem('cerne-lang', lang)
  localStorage.setItem(DATE_LOCALE_KEY, dates)
  payload = p
  render(
    <I18nProvider>
      <Kanban />
    </I18nProvider>,
  )
}
const cardOf = (id: string) => screen.getAllByText(id)[0].closest('a') as HTMLElement
const clockOf = (id: string) =>
  waitFor(() => {
    const el = cardOf(id).querySelector<HTMLElement>('.wait-clock')
    expect(el).toBeInTheDocument()
    return el as HTMLElement
  })
const tipOf = (id: string) => cardOf(id).querySelector('.planned-tip') as HTMLElement

beforeEach(() => {
  cleanup()
  localStorage.clear()
})

// F-0811 crit. 6
describe('Kanban: clock of a marked card', () => {
  it.each(['candidate', 'approved', 'in_development'] as const)(
    'shows in the %s column, opens without navigating and keeps the card draggable',
    async (st) => {
      show(state([feature('F-0001', { state: st })], { hold_marks: { 'F-0001': mark({ until: '2999-03-04' }) } }))
      const clock = await clockOf('F-0001')
      expect(clock).toHaveAttribute('aria-hidden', 'true')
      expect(clock).not.toHaveAttribute('tabindex')
      expect(clock.querySelector('svg')).toBeInTheDocument()
      expect(cardOf('F-0001').querySelector('button')).toBeNull()
      expect(tipOf('F-0001')).not.toHaveClass('planned-tip-open')
      // false: the handler called preventDefault, the link does not navigate.
      expect(fireEvent.click(clock)).toBe(false)
      expect(tipOf('F-0001')).toHaveClass('planned-tip-open')
      for (const want of ['esperar o fim do piloto', 'data alvo 4 de mar. de 2999', 'posta por henrique · há 3 horas']) {
        expect(tipOf('F-0001')).toHaveTextContent(want)
        expect(cardOf('F-0001')).toHaveAccessibleName(expect.stringContaining(want))
        expect(clock.getAttribute('title')).toContain(want)
      }
      fireEvent.click(clock)
      expect(tipOf('F-0001')).not.toHaveClass('planned-tip-open')
      const setData = vi.fn()
      fireEvent.dragStart(clock, { dataTransfer: { setData, getData: () => '' } })
      expect(setData).toHaveBeenCalledWith('text/plain', JSON.stringify({ id: 'F-0001', from: st }))
    },
  )

  // F-0811 crit. 6; F-0814 crit. 5: an agent's id says nothing to a reader, and
  // a person's shell signs "local" or "human", which names nobody.
  it.each([
    [{ by: 'local' }, 'pt-BR', 'posta por uma pessoa · há 3 horas'],
    [{ by: 'human' }, 'pt-BR', 'posta por uma pessoa · há 3 horas'],
    [{ by: 'human' }, 'en', 'set by a person · 3 hours ago'],
    [{ by: 'agent:m-1' }, 'pt-BR', 'posta por um agente a pedido de uma pessoa · há 3 horas'],
    [{ by: 'agent' }, 'pt-BR', 'posta por um agente a pedido de uma pessoa · há 3 horas'],
    [{ by: 'agent:m-1', for: 'agent' }, 'pt-BR', 'posta por um agente · há 3 horas'],
    [{ by: 'agent:m-1' }, 'en', 'set by an agent because a person asked · 3 hours ago'],
    [{ by: 'agentina' }, 'pt-BR', 'posta por agentina · há 3 horas'],
  ] as const)('F-0814 crit. 5: says who put the mark: %o in %s', async (who, lang, want) => {
    show(state([feature('F-0001')], { hold_marks: { 'F-0001': mark({ ...who }) } }), lang)
    await clockOf('F-0001')
    expect(tipOf('F-0001')).toHaveTextContent(want)
    expect(tipOf('F-0001')).not.toHaveTextContent('m-1')
  })

  it('says nobody wrote a reason, in English', async () => {
    show(state([feature('F-0001')], { hold_marks: { 'F-0001': mark({ reason: undefined }) } }), 'en')
    await clockOf('F-0001')
    expect(tipOf('F-0001')).toHaveTextContent('On hold: nobody wrote a reason')
  })

  it('takes the place of the marked badge; an unsaid card keeps its badge and has no clock', async () => {
    show(
      state([feature('F-0001', { state: 'candidate' }), feature('F-0002', { state: 'candidate' })], {
        on_hold: { 'F-0001': 'marked', 'F-0002': 'unsaid' },
        hold_marks: { 'F-0001': mark() },
      }),
    )
    await clockOf('F-0001')
    expect(cardOf('F-0001')).not.toHaveTextContent('Em espera:Em espera')
    expect(cardOf('F-0001').querySelector('.card-meta > .badge')).toBeNull()
    expect(cardOf('F-0002')).toHaveTextContent('Aguarda liberação')
    expect(cardOf('F-0002').querySelector('.wait-clock')).toBeNull()
  })

  it('shows on a card of the epic board too', async () => {
    show(state([feature('E-0001'), feature('F-0002', { parent: 'E-0001' })], { hold_marks: { 'F-0002': mark() } }))
    await screen.findByText('F-0002')
    fireEvent.click(screen.getByLabelText('Agrupar por épico'))
    await clockOf('F-0002')
  })
})

// F-0811 crit. 7
describe('Kanban: clock of a pending handoff', () => {
  it('shows the handoff id and next step instead of the dot and of the work badge', async () => {
    const handed = { ...work, handoff: { id: 'HO-0061', at: handoff.at } }
    show(
      state([feature('F-0001'), feature('F-0002', { state: 'in_development' })], {
        active_work: { 'F-0001': [handed], 'F-0002': [handed] },
        pending_handoffs: { 'F-0001': handoff, 'F-0002': handoff },
      }),
    )
    for (const id of ['F-0001', 'F-0002']) {
      const clock = await clockOf(id)
      for (const want of ['passagem HO-0061 há 5 horas, ninguém pegou ainda', 'Próximo passo: medir de novo']) {
        expect(tipOf(id)).toHaveTextContent(want)
        expect(clock.getAttribute('title')).toContain(want)
      }
      expect(cardOf(id).querySelector('.planned-dot, .badge-work')).toBeNull()
      // The handed work is the handoff itself: not said twice.
      expect(tipOf(id)).not.toHaveTextContent('Aguardando agente')
    }
  })

  it('a mark alone keeps the work badge: someone may be working on it', async () => {
    show(
      state([feature('F-0001', { state: 'in_development' })], {
        active_work: { 'F-0001': [work] },
        hold_marks: { 'F-0001': mark() },
      }),
    )
    await clockOf('F-0001')
    expect(cardOf('F-0001').querySelector('.badge-work')).toBeInTheDocument()
  })
})

// F-0811 crit. 8
describe('Kanban: one corner symbol', () => {
  it('the clock wins over the dot, and the text says mark, handoff, then who planned it', async () => {
    show(
      state([feature('F-0001')], {
        active_work: { 'F-0001': [work] },
        hold_marks: { 'F-0001': mark() },
        pending_handoffs: { 'F-0001': handoff },
      }),
    )
    await clockOf('F-0001')
    expect(cardOf('F-0001').querySelectorAll('.wait-clock, .planned-dot')).toHaveLength(1)
    const text = tipOf('F-0001').textContent ?? ''
    const at = ['Em espera', 'HO-0061', 'Planejado por agente'].map((s) => text.indexOf(s))
    expect(at[0]).toBeGreaterThanOrEqual(0)
    expect(at[1]).toBeGreaterThan(at[0])
    expect(at[2]).toBeGreaterThan(at[1])
    expect(text).toContain('W-1204')
  })
})

// F-0827
describe('Kanban: an approved card in the queue of a handoff', () => {
  const queue: CardHandoff = { ...handoff, queue: true }

  // F-0827 crit. 1, 2: with no work of the card, as when the origin is closed.
  it.each([
    ['pt-BR', 'na fila da passagem HO-0061, feita há 5 horas, ninguém pegou ainda', 'Próximo passo da fila: medir de novo'],
    ['en', 'in the queue of handoff HO-0061, made 5 hours ago, nobody has taken it yet', "The queue's next step: medir de novo"],
  ] as const)('shows the dot and speaks of the queue (%s)', async (lang, first, then) => {
    show(state([feature('F-0001')], { pending_handoffs: { 'F-0001': queue } }), lang)
    const dot = await waitFor(() => {
      const el = cardOf('F-0001').querySelector<HTMLElement>('.planned-dot')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    expect(cardOf('F-0001').querySelector('.wait-clock, svg.clock')).toBeNull()
    expect(dot.getAttribute('title')).toBe(`${first}\n${then}`)
    expect(cardOf('F-0001')).toHaveAccessibleName(expect.stringContaining(`${first} ${then}`))
    expect(fireEvent.click(dot)).toBe(false)
    expect(tipOf('F-0001')).toHaveClass('planned-tip-open')
    expect(tipOf('F-0001')).toHaveTextContent(`${first} ${then}`)
    // The id does not break in a narrow card.
    expect(tipOf('F-0001').querySelector('code')).toHaveTextContent('HO-0061')
  })

  // F-0827 crit. 1: the handed work, still open, is not said twice.
  it('shows the dot with the origin work open', async () => {
    show(
      state([feature('F-0001')], {
        active_work: { 'F-0001': [{ ...work, handoff: { id: 'HO-0061', at: handoff.at } }] },
        pending_handoffs: { 'F-0001': queue },
      }),
    )
    await waitFor(() => expect(cardOf('F-0001').querySelector('.planned-dot')).toBeInTheDocument())
    expect(tipOf('F-0001')).not.toHaveTextContent('Aguardando agente')
  })

  // F-0827 crit. 4: the card waits for something of its own.
  it('keeps the clock on a marked card of the queue', async () => {
    show(state([feature('F-0001')], { hold_marks: { 'F-0001': mark() }, pending_handoffs: { 'F-0001': queue } }))
    await clockOf('F-0001')
    expect(cardOf('F-0001').querySelector('.planned-dot')).toBeNull()
    expect(tipOf('F-0001')).toHaveTextContent('Em espera: esperar o fim do piloto')
    expect(tipOf('F-0001')).toHaveTextContent('Próximo passo: medir de novo passagem HO-0061 há 5 horas, ninguém pegou ainda')
  })
})

// F-0811 crit. 10
describe('Kanban: a date that passed', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllEnvs()
  })

  // Each instant is a day away from UTC's: a comparison in UTC gets it wrong.
  it.each([
    ['America/Sao_Paulo', '2027-01-11T02:30:00Z', '2027-01-09', '2027-01-10', '2027-01-11'],
    ['Pacific/Kiritimati', '2027-01-09T12:00:00Z', '2027-01-09', '2027-01-10', '2027-01-11'],
  ])('compares with the local day (%s)', async (tz, now, yesterday, today, tomorrow) => {
    vi.stubEnv('TZ', tz)
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(now))
    show(
      state([feature('F-0001'), feature('F-0002'), feature('F-0003')], {
        hold_marks: {
          'F-0001': mark({ until: yesterday }),
          'F-0002': mark({ until: today }),
          'F-0003': mark({ until: tomorrow }),
        },
      }),
    )
    const late = await clockOf('F-0001')
    expect(late).toHaveClass('wait-clock-overdue')
    expect(tipOf('F-0001')).toHaveTextContent('a data passou')
    expect(tipOf('F-0001')).toHaveTextContent('data alvo 9 de jan. de 2027')
    for (const id of ['F-0002', 'F-0003']) {
      const clock = await clockOf(id)
      expect(clock).not.toHaveClass('wait-clock-overdue')
      expect(tipOf(id)).not.toHaveTextContent('a data passou')
      // The shape differs, not only a colour.
      expect(late.querySelector('svg')!.innerHTML).not.toBe(clock.querySelector('svg')!.innerHTML)
    }
  })

  it('says it in English', async () => {
    show(state([feature('F-0001')], { hold_marks: { 'F-0001': mark({ until: '2000-01-01' }) } }), 'en')
    await clockOf('F-0001')
    expect(tipOf('F-0001')).toHaveTextContent('the date has passed')
    expect(tipOf('F-0001')).toHaveTextContent('target date Jan 1, 2000')
  })
})

// F-0814 crit. 4
describe('Kanban: the target date follows the screen language', () => {
  afterEach(() => vi.unstubAllEnvs())

  // The date preference says otherwise, and each zone is a day away from UTC's.
  it.each([
    ['America/Sao_Paulo', 'pt-BR', 'en-US', 'data alvo 9 de fev. de 2999'],
    ['Pacific/Kiritimati', 'pt-BR', 'en-US', 'data alvo 9 de fev. de 2999'],
    ['America/Sao_Paulo', 'en', 'pt-BR', 'target date Feb 9, 2999'],
    ['Pacific/Kiritimati', 'en', 'pt-BR', 'target date Feb 9, 2999'],
  ] as const)('%s, screen in %s, dates in %s', async (tz, lang, prefs, want) => {
    vi.stubEnv('TZ', tz)
    show(state([feature('F-0001')], { hold_marks: { 'F-0001': mark({ until: '2999-02-09' }) } }), lang, prefs)
    const clock = await clockOf('F-0001')
    expect(tipOf('F-0001')).toHaveTextContent(want)
    expect(cardOf('F-0001')).toHaveAccessibleName(expect.stringContaining(want))
    expect(clock.getAttribute('title')).toContain(want)
  })
})
