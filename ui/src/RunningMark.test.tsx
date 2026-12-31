import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Kanban from './Kanban'
import { I18nProvider } from './i18n'
import { muteRunningStarts } from './notifications'
import type { ActiveWorkItem, Feature, LifecycleEvent, RunningCheck, StateResponse } from './api'

const T0 = Date.parse('2026-12-31T12:00:00Z')
const MIN = 60_000

const feature = (id: string, extra: Partial<Feature> = {}): Feature => ({
  id,
  title: `Feature ${id}`,
  module: '',
  state: 'candidate',
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
  ...extra,
})

const ago = (min: number) => new Date(T0 - min * MIN).toISOString()
const check = (min: number): RunningCheck => ({ kind: 'bug_check', at: ago(min) })
const read = (min: number): RunningCheck => ({ kind: 'spec_review', at: ago(min) })
const work: ActiveWorkItem = { id: 'W-1204', actor: 'm-9994', session: 'fedd3bd2' }
const mark = { reason: 'esperar o piloto', by: 'henrique', for: 'person' as const, at: ago(180) }
const handoff = { id: 'HO-0061', at: ago(300), next: 'medir de novo' }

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

const show = (p: StateResponse, lang: 'pt-BR' | 'en' = 'pt-BR') => {
  localStorage.setItem('cerne-lang', lang)
  payload = p
  render(
    <I18nProvider>
      <Kanban />
    </I18nProvider>,
  )
}
const cardOf = (id: string) => screen.getAllByText(id)[0].closest('a') as HTMLElement
const markOf = (id: string) =>
  waitFor(() => {
    const el = cardOf(id).querySelector<HTMLElement>('.check-mark')
    expect(el).toBeInTheDocument()
    return el as HTMLElement
  })
const tipOf = (id: string) => cardOf(id).querySelector('.planned-tip') as HTMLElement
const corner = (id: string) => cardOf(id).querySelectorAll('.check-mark, .wait-clock, .planned-dot')

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  vi.setSystemTime(T0)
  cleanup()
  localStorage.clear()
})
afterEach(() => vi.useRealTimers())

// F-0821 crit. 3
describe('Kanban: the magnifying glass', () => {
  it.each(['candidate', 'approved', 'in_development'] as const)(
    'shows in the %s column, opens without navigating and keeps the card draggable',
    async (st) => {
      show(state([feature('B-0001', { state: st })], { running_checks: { 'B-0001': [check(5)] } }))
      const glass = await markOf('B-0001')
      expect(glass).toHaveAttribute('aria-hidden', 'true')
      expect(glass).not.toHaveAttribute('tabindex')
      expect(glass).not.toHaveClass('check-mark-lost')
      expect(glass.querySelector('svg.glass')).toBeInTheDocument()
      expect(cardOf('B-0001').querySelector('button')).toBeNull()
      expect(tipOf('B-0001')).not.toHaveClass('planned-tip-open')
      expect(fireEvent.click(glass)).toBe(false)
      expect(tipOf('B-0001')).toHaveClass('planned-tip-open')
      const want = 'Um agente está conferindo se o bug existe · começou há 5 minutos'
      expect(tipOf('B-0001')).toHaveTextContent(want)
      expect(cardOf('B-0001')).toHaveAccessibleName(expect.stringContaining(want))
      expect(glass.getAttribute('title')).toContain(want)
      fireEvent.click(glass)
      expect(tipOf('B-0001')).not.toHaveClass('planned-tip-open')
      const setData = vi.fn()
      fireEvent.dragStart(glass, { dataTransfer: { setData, getData: () => '' } })
      expect(setData).toHaveBeenCalledWith('text/plain', JSON.stringify({ id: 'B-0001', from: st }))
    },
  )

  it('says a critic is reading the spec, in English', async () => {
    show(state([feature('F-0001')], { running_checks: { 'F-0001': [read(0)] } }), 'en')
    await markOf('F-0001')
    expect(tipOf('F-0001')).toHaveTextContent('A critic is reading the spec · started now')
  })
})

// F-0821 crit. 5
describe('Kanban: no answer', () => {
  it.each([
    [59, false],
    [60, true],
  ])('at %s min is another shape: %s', async (min, lost) => {
    show(state([feature('B-0001')], { running_checks: { 'B-0001': [check(min)] } }))
    const el = await markOf('B-0001')
    expect(el.classList.contains('check-mark-lost')).toBe(lost)
    expect(!!el.querySelector('svg.lost')).toBe(lost)
    expect(!!el.querySelector('svg.glass')).toBe(!lost)
  })

  it('writes what stopped answering', async () => {
    show(state([feature('F-0001')], { running_checks: { 'F-0001': [read(61)] } }))
    await markOf('F-0001')
    expect(tipOf('F-0001')).toHaveTextContent('Leitura da spec: sem resposta há 1 hora; o agente pode ter parado')
  })

  it('turns at 1 h and goes at 4 h on an open screen', async () => {
    show(state([feature('B-0001')], { running_checks: { 'B-0001': [check(59)] } }))
    await markOf('B-0001')
    await act(() => vi.advanceTimersByTimeAsync(2 * MIN))
    expect(cardOf('B-0001').querySelector('.check-mark-lost')).toBeInTheDocument()
    await act(() => vi.advanceTimersByTimeAsync(180 * MIN))
    expect(corner('B-0001')).toHaveLength(0)
    expect(tipOf('B-0001')).toBeNull()
  })
})

// F-0821 crit. 4, 6
describe('Kanban: one corner symbol with a check in progress', () => {
  const waits = {
    'clock': { hold_marks: { 'F-0001': mark } },
    'dot': { active_work: { 'F-0001': [work] } },
    'handoff': { pending_handoffs: { 'F-0001': handoff } },
  }
  const st = (name: string) => (name === 'dot' ? 'approved' : 'candidate')

  it.each(Object.keys(waits))('wins over the %s until 4 h, and the text keeps both', async (name) => {
    for (const [min, lost] of [
      [30, false],
      [90, true],
    ] as const) {
      cleanup()
      show(
        state([feature('F-0001', { state: st(name) })], {
          ...waits[name as keyof typeof waits],
          running_checks: { 'F-0001': [read(min)] },
        }),
      )
      const el = await markOf('F-0001')
      expect(el.classList.contains('check-mark-lost')).toBe(lost)
      expect(corner('F-0001')).toHaveLength(1)
      const text = tipOf('F-0001').textContent ?? ''
      const other = text.indexOf({ clock: 'Em espera', dot: 'W-1204', handoff: 'HO-0061' }[name]!)
      expect(other).toBeGreaterThan(text.indexOf(lost ? 'Leitura da spec' : 'Um crítico'))
    }
    cleanup()
    show(
      state([feature('F-0001', { state: st(name) })], {
        ...waits[name as keyof typeof waits],
        running_checks: { 'F-0001': [read(240)] },
      }),
    )
    await waitFor(() => expect(corner('F-0001')).toHaveLength(1))
    expect(cardOf('F-0001').querySelector('.check-mark')).toBeNull()
  })

  it('writes both on a bug, with the shape of the one started last', async () => {
    show(state([feature('B-0001')], { running_checks: { 'B-0001': [check(90), read(5)] } }))
    const el = await markOf('B-0001')
    expect(el).not.toHaveClass('check-mark-lost')
    expect(tipOf('B-0001')).toHaveTextContent('Conferência do bug: sem resposta há 1 hora')
    expect(tipOf('B-0001')).toHaveTextContent('Um crítico está lendo a spec')
    // The line the reader sees first, in full ink, is the symbol's own.
    expect(tipOf('B-0001').querySelector('.wait-line')).toHaveTextContent('Um crítico está lendo a spec')
  })

  it('keeps the work badge as it was', async () => {
    show(
      state([feature('F-0001', { state: 'in_development' })], {
        active_work: { 'F-0001': [work] },
        running_checks: { 'F-0001': [read(5)] },
      }),
    )
    await markOf('F-0001')
    expect(cardOf('F-0001').querySelector('.badge-work')).toBeInTheDocument()
  })
})

// F-0821 crit. 13
describe('bell', () => {
  it('leaves the start events out and keeps the answers', () => {
    const ev = (type: string): LifecycleEvent => ({ id: type, at: ago(1), entity_id: 'F-0001', type, actor: 'agent' })
    const kept = muteRunningStarts(
      ['feature.bug_check_started', 'feature.spec_review_started', 'feature.bug_checked', 'feature.spec_reviewed'].map(ev),
    )
    expect(kept.map((e) => e.type)).toEqual(['feature.bug_checked', 'feature.spec_reviewed'])
  })
})
