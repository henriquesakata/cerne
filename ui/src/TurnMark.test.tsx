import { readFileSync } from 'node:fs'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Backlog from './Backlog'
import FeaturePage from './FeaturePage'
import Kanban from './Kanban'
import { I18nProvider } from './i18n'
import type { Feature, FeatureDetail, PersonTurn, StateResponse } from './api'

const feature = (id: string, extra: Partial<Feature> = {}): Feature => ({
  id,
  title: `Feature ${id}`,
  module: '',
  state: 'candidate',
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
  ...extra,
})

let board: StateResponse
const state = (features: Feature[], extra: Partial<StateResponse> = {}): StateResponse => ({
  project: { name: 'Demo', modules: [] },
  features,
  decisions: [],
  references: [],
  runbooks: [],
  notes: [],
  ...extra,
})
let page: FeatureDetail
const detail = (extra: Partial<FeatureDetail> = {}): FeatureDetail => ({
  feature: feature('F-0001'),
  docs: { spec: '', plan: '', result: '' },
  docs_real: { spec: false, plan: false, result: false },
  docs_updated: { spec: null, plan: null, result: null },
  artifacts: [],
  informed_by: [],
  children: [],
  errata: '',
  spec_changed_after_approval: false,
  roast_rounds: [],
  ...extra,
})

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchState: vi.fn(async () => board),
  fetchLint: vi.fn(async () => []),
  fetchFeature: vi.fn(async () => page),
  fetchLLMMode: vi.fn(async () => 'byo-key'),
  fetchLLMOptions: vi.fn(async () => ({ mode: 'byo-key', models: [], defaultModel: '', providers: [], preferredProvider: '', imageProviders: [] })),
  fetchPendings: vi.fn(async () => []),
  fetchFeatureAgents: vi.fn(async () => ({ sessions: [] })),
  fetchSettings: vi.fn(async () => ({ settings: [], files: {} })),
}))
vi.mock('./live', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./live')>()),
  useLiveVersion: () => 0,
}))

const show = (ui: React.ReactElement, lang: 'pt-BR' | 'en' = 'pt-BR') => {
  localStorage.setItem('cerne-lang', lang)
  render(<I18nProvider>{ui}</I18nProvider>)
}

const impact: PersonTurn = {
  case: 'approve',
  code: 'impact',
  critic: { reversible: 'no', structural: 'yes', why: 'apaga <b>dados</b> sem cópia' },
}
const question: PersonTurn = { case: 'answer', code: 'question', questions: ['qual <i>arquivo</i>?'] }

const cardOf = (id: string) => screen.getAllByText(id)[0].closest('a') as HTMLElement
const handOf = (id: string) =>
  waitFor(() => {
    const el = cardOf(id).querySelector<HTMLElement>('.turn-mark')
    expect(el).toBeInTheDocument()
    return el as HTMLElement
  })
const tipOf = (id: string) => cardOf(id).querySelector('.planned-tip') as HTMLElement
const lines = (id: string) => [...tipOf(id).querySelectorAll('.wait-line')].map((l) => l.textContent)

beforeEach(() => {
  cleanup()
  localStorage.clear()
})

// F-0831 crit. 8
describe('the card that waits for a person', () => {
  it('has its own symbol, which opens the text without following the card', async () => {
    board = state([feature('F-0001')], { person_turns: { 'F-0001': impact } })
    show(<Kanban />)
    const hand = await handOf('F-0001')
    expect(hand).toHaveAttribute('aria-hidden', 'true')
    expect(hand).not.toHaveAttribute('tabindex')
    expect(hand.querySelector('svg')).toBeInTheDocument()
    expect(hand.textContent).not.toContain('👤')
    expect(cardOf('F-0001').querySelector('.wait-clock, .check-mark, .planned-dot')).toBeNull()
    expect(hand).not.toHaveClass('turn-mark-read')
    expect(fireEvent.click(hand)).toBe(false)
    expect(tipOf('F-0001')).toHaveClass('planned-tip-open')
    expect(hand).toHaveClass('turn-mark-read') // it stands still while the text is in view
    const want = [
      'Espera a sua aprovação: o crítico respondeu que a mudança não pode ser desfeita e altera a arquitetura ou a estrutura do projeto',
      'Motivo do crítico: apaga <b>dados</b> sem cópia',
    ]
    expect(lines('F-0001')).toEqual(want)
    for (const line of want) {
      expect(cardOf('F-0001')).toHaveAccessibleName(expect.stringContaining(line))
      expect(hand.getAttribute('title')).toContain(line)
    }
    expect(tipOf('F-0001').querySelector('b')).toBeNull() // the agent's words are text
    fireEvent.click(hand)
    expect(tipOf('F-0001')).not.toHaveClass('planned-tip-open')
    expect(hand).not.toHaveClass('turn-mark-read')
  })

  it.each<[string, PersonTurn, string, string]>([
    ['an agent idea', { case: 'approve', code: 'agent-origin' }, 'a ideia foi de um agente', 'the idea was an agent’s'],
    ['many requests', { case: 'approve', code: 'many-requests' }, 'o crítico pediu mudanças três vezes ou mais', 'the critic asked for changes three times or more'],
    ['split rounds', { case: 'approve', code: 'verdicts-disagree' }, 'uma rodada aprovou este texto e outra pediu mudanças', 'one round approved this text and another asked for changes'],
    ['a ready spec', { case: 'approve', code: 'ready' }, 'a spec está pronta', 'the spec is ready'],
    ['a tracker card', { case: 'approve', code: 'tracker', statuses: ['Approved', 'Doing'] }, 'mova a issue PROJ-7 para Approved ou Doing', 'move issue PROJ-7 to Approved or Doing'],
    ['a disputed bug', { case: 'approve', code: 'bug-disputed' }, 'as conferências independentes não decidiram', 'the independent checks did not settle it'],
    ['an undone approval', { case: 'approve', code: 'approval-undone' }, 'a aprovação foi desfeita', 'the approval was undone'],
    ['a stale approval', { case: 'approve', code: 'ready', stale: true }, 'a spec mudou desde a aprovação', 'the spec changed since approval'],
    ['a stale agent idea', { case: 'approve', code: 'agent-origin', stale: true }, 'a spec mudou desde a aprovação; a ideia foi de um agente', 'the spec changed since approval; the idea was an agent’s'],
  ])('words %s in both languages', async (_, turn, pt, en) => {
    const mirror = { tracker: 'jira', id: 'PROJ-7', url: 'https://example.com' } as Feature['mirror']
    for (const [lang, want] of [
      ['pt-BR', `Espera a sua aprovação: ${pt}`],
      ['en', `Waiting for your approval: ${en}`],
    ] as const) {
      cleanup()
      board = state([feature('F-0001', { mirror })], { person_turns: { 'F-0001': turn } })
      show(<Kanban />, lang)
      await handOf('F-0001')
      expect(lines('F-0001')).toEqual([want])
    }
  })

  // F-0831 crit. 9: a linked bug waits for its issue even when the tracker has
  // no approving status, and the sentence leaves no gap.
  it.each<[string, string[] | undefined, string, string, string]>([
    ['no approving status', undefined, 'PROJ-7', 'nenhum status da issue PROJ-7 aprova o card', 'no status of issue PROJ-7 approves the card'],
    ['no issue id', ['Approved'], '', 'mova a issue ligada para Approved', 'move the linked issue to Approved'],
    ['neither', undefined, '', 'nenhum status da issue ligada aprova o card', 'no status of the linked issue approves the card'],
  ])('words a tracker turn with %s', async (_, statuses, id, pt, en) => {
    const mirror = { tracker: 'jira', id, url: 'https://example.com' } as Feature['mirror']
    for (const [lang, want] of [
      ['pt-BR', `Espera a sua aprovação: ${pt}`],
      ['en', `Waiting for your approval: ${en}`],
    ] as const) {
      cleanup()
      board = state([feature('B-0001', { mirror })], { person_turns: { 'B-0001': { case: 'approve', code: 'tracker', statuses } } })
      show(<Kanban />, lang)
      await handOf('B-0001')
      expect(lines('B-0001')).toEqual([want])
    }
  })

  it('asks for an answer, with the question as the agent wrote it', async () => {
    board = state([feature('F-0001')], { person_turns: { 'F-0001': question } })
    show(<Kanban />)
    await handOf('F-0001')
    expect(lines('F-0001')).toEqual(['Espera a sua resposta', 'qual <i>arquivo</i>?'])
    expect(tipOf('F-0001').querySelector('i')).toBeNull()
  })

  // F-0831 crit. 10
  it('is the one symbol of the corner: the glass first, then the hand, the clock, the dot', async () => {
    const handoff = { id: 'HO-0061', at: new Date(Date.now() - 3600_000).toISOString() }
    const running = [{ kind: 'spec_review' as const, at: new Date().toISOString() }]
    board = state(
      [feature('F-0001'), feature('F-0002'), feature('F-0003', { state: 'approved' })],
      {
        person_turns: { 'F-0001': question, 'F-0002': question, 'F-0003': { case: 'approve', code: 'ready', stale: true } },
        running_checks: { 'F-0001': running },
        pending_handoffs: { 'F-0001': handoff, 'F-0002': handoff },
        active_work: { 'F-0003': [{ id: 'W-1', actor: 'm-1' }] },
      },
    )
    show(<Kanban />)
    await handOf('F-0002')
    const symbols = (id: string) => [...cardOf(id).querySelectorAll('.check-mark, .turn-mark, .wait-clock, .planned-dot')].map((e) => e.classList[0])
    expect([symbols('F-0001'), symbols('F-0002'), symbols('F-0003')]).toEqual([['check-mark'], ['turn-mark'], ['turn-mark']])
    const all = lines('F-0001')
    expect(all[0]).toContain('crítico está lendo')
    expect(all.slice(1, 3)).toEqual(['Espera a sua resposta', 'qual <i>arquivo</i>?'])
    expect(all[3]).toContain('HO-0061')
    // Approved with an agent holding it: the turn first, then who planned it.
    expect(lines('F-0003')[0]).toContain('Espera a sua aprovação')
    expect(lines('F-0003').at(-1)).toContain('W-1')
  })

  // F-0831 crit. 8, 10: grouped by epic, a card with children is only the
  // heading of its lane, which is where its symbol goes.
  it('shows on the heading of the lane when the board is grouped by epic', async () => {
    board = state(
      [feature('E-0001'), feature('T-0001', { parent: 'E-0001' }), feature('E-0002'), feature('T-0002', { parent: 'E-0002' })],
      {
        person_turns: { 'E-0001': impact, 'E-0002': question },
        running_checks: { 'E-0002': [{ kind: 'spec_review', at: new Date().toISOString() }] },
      },
    )
    show(<Kanban />)
    fireEvent.click(await screen.findByLabelText(/agrupar por épico/i))
    const heading = (id: string) => screen.getByRole('link', { name: new RegExp(`^${id} — `) })
    const mark = (id: string, symbol: string) => heading(id).closest('h2')!.querySelector(symbol) as HTMLElement
    const hand = mark('E-0001', '.turn-mark')
    expect(hand).toBeInTheDocument()
    expect(heading('E-0001')).toHaveAccessibleName(expect.stringContaining('Espera a sua aprovação: o crítico respondeu'))
    expect(fireEvent.click(hand)).toBe(false)
    expect(hand).toHaveClass('turn-mark-read')
    expect(mark('E-0001', '.planned-tip')).toHaveClass('planned-tip-open')
    // The glass comes first there too, and the child takes nothing from its parent.
    expect(mark('E-0002', '.check-mark')).toBeInTheDocument()
    expect(mark('E-0002', '.turn-mark')).toBeNull()
    expect(cardOf('T-0001').querySelector('.turn-mark')).toBeNull()
  })

  // F-0831 crit. 11
  it('has the same symbol and click on the Backlog row', async () => {
    board = state([feature('F-0001')], { person_turns: { 'F-0001': question } })
    show(<Backlog />)
    const hand = await handOf('F-0001')
    expect(fireEvent.click(hand)).toBe(false)
    expect(tipOf('F-0001')).toHaveClass('planned-tip-open')
    expect(lines('F-0001')).toEqual(['Espera a sua resposta', 'qual <i>arquivo</i>?'])
  })

  // F-0831 crit. 11
  it('says on the card page, beside the approve button, why it is the person’s', async () => {
    window.location.hash = '#/f/F-0001'
    page = detail({ turn: { case: 'approve', code: 'agent-origin', critic: impact.critic } })
    show(<FeaturePage id="F-0001" />)
    const approve = await screen.findByRole('button', { name: 'Aprovar' })
    const note = approve.closest('section')!.querySelector('.feature-turn') as HTMLElement
    for (const want of [
      'Espera a sua aprovação: a ideia foi de um agente',
      'A mudança pode ser desfeita depois? Não',
      'Altera a arquitetura ou a estrutura do projeto? Sim',
      'Motivo do crítico: apaga <b>dados</b> sem cópia',
    ]) {
      expect(note).toHaveTextContent(want)
    }
    expect(note.querySelector('b')).toBeNull()
  })

  // F-0831 crit. 11: with the two answers written out, the sentence does not
  // say them again, and the approve button is described by the whole note.
  it.each([
    ['pt-BR', 'Aprovar', 'Espera a sua aprovação: o que o crítico respondeu pede uma pessoa', 'não pode ser desfeita'],
    ['en', 'Approve', 'Waiting for your approval: what the critic answered calls for a person', 'cannot be undone'],
  ] as const)('says each answer once on the page (%s)', async (lang, button, head, again) => {
    window.location.hash = '#/f/F-0001'
    page = detail({ turn: impact })
    show(<FeaturePage id="F-0001" />, lang)
    const approve = await screen.findByRole('button', { name: button })
    const note = document.querySelector('.feature-turn') as HTMLElement
    const said = [...note.querySelectorAll('p')].map((p) => p.textContent)
    expect(said).toHaveLength(4)
    expect(said[0]).toBe(head)
    expect(note).not.toHaveTextContent(again)
    expect([...note.querySelectorAll('strong')].map((a) => a.textContent)).toEqual(lang === 'en' ? ['No', 'Yes'] : ['Não', 'Sim'])
    expect(approve).toHaveAccessibleDescription(expect.stringContaining(head))
    expect(approve).toHaveAccessibleDescription(expect.stringContaining('apaga <b>dados</b> sem cópia'))
  })

  // F-0831 crit. 11: a person's round may answer one question only, and the
  // screen never answers the other for the critic.
  it.each([
    ['only that it cannot be undone', { reversible: 'no', structural: '' }, 'não pode ser desfeita', ['A mudança pode ser desfeita depois? Não'], 'Altera a arquitetura'],
    ['only that it alters the structure', { reversible: '', structural: 'yes' }, 'altera a arquitetura ou a estrutura do projeto', ['Altera a arquitetura ou a estrutura do projeto? Sim'], 'pode ser desfeita'],
  ] as const)('shows %s', async (_, answers, sentence, shown, hidden) => {
    const turn: PersonTurn = { case: 'approve', code: 'impact', critic: { ...answers, why: 'um motivo' } }
    window.location.hash = '#/f/F-0001'
    page = detail({ turn })
    show(<FeaturePage id="F-0001" />)
    await screen.findByText(/Motivo do crítico: um motivo/)
    const note = document.querySelector('.feature-turn') as HTMLElement
    for (const want of shown) expect(note).toHaveTextContent(want)
    expect(note).not.toHaveTextContent(hidden)
    cleanup()
    board = state([feature('F-0001')], { person_turns: { 'F-0001': turn } })
    show(<Kanban />)
    await handOf('F-0001')
    expect(lines('F-0001')).toEqual([`Espera a sua aprovação: o crítico respondeu que a mudança ${sentence}`, 'Motivo do crítico: um motivo'])
  })
})

// F-0831: the same two questions in the same words on every screen, and never
// the agent's shorthand "structural".
describe('the words of the impact', () => {
  it.each([
    ['pt-BR', /^O crítico respondeu que a mudança não pode ser desfeita, ou que altera a arquitetura ou a estrutura do projeto/, /não diz se a mudança pode ser desfeita e se altera a arquitetura ou a estrutura do projeto/],
    ['en', /^The critic answered that the change cannot be undone, or that it alters the architecture or the project's structure/, /does not say whether the change can be undone and whether it alters the architecture or the project's structure/],
  ] as const)('are the same in the impediments (%s)', async (lang, impact, unanswered) => {
    window.location.hash = '#/f/F-0001'
    page = detail({
      approve_readiness: [
        { code: 'impact', hard: false, message: '' },
        { code: 'impact-unanswered', hard: false, message: '' },
      ],
    })
    show(<FeaturePage id="F-0001" />, lang)
    expect(await screen.findByText(impact)).toBeInTheDocument()
    expect(screen.getByText(unanswered)).toBeInTheDocument()
  })

  it('never say structural, nor on the gates.approve setting', () => {
    const words = readFileSync('src/i18n.tsx', 'utf8')
    expect(words.match(/(é|for|is|are|be|not) (structural|estrutural)/g)).toBeNull()
    expect(words.match(/pode ser desfeita e não altera a arquitetura nem a estrutura do projeto/g)).toHaveLength(2)
    expect(words.match(/can be undone and does not alter the architecture or the project's structure/g)).toHaveLength(2)
  })
})

// F-0831 crit. 8: how it moves, and when it does not.
describe('the blink of the hand', () => {
  const css = readFileSync('src/app.css', 'utf8')
  const moving = css.slice(css.indexOf('/* F-0831: the blink'), css.indexOf('/* F-0831: end'))

  it('runs only without reduced motion, at most once a second, and not while read', () => {
    expect(moving).toMatch(/@media \(prefers-reduced-motion: no-preference\)/)
    const period = /animation: turn-blink ([\d.]+)s steps\(1, end\) infinite/.exec(moving)
    expect(Number(period?.[1])).toBeGreaterThanOrEqual(1)
    expect(moving).toMatch(/\.card:focus-visible \.hand \+ \.hand, h2:has\(a:focus-visible\) \.hand \+ \.hand, \.turn-mark-read \.hand \+ \.hand \{ animation: none; \}/)
    expect(css.match(/turn-blink/g)).toHaveLength(2) // declared and used once, inside the block
  })

  it('opens its text on a lane as it was written, not in the capitals of the heading', () => {
    expect(css).toMatch(/\.epic-lane > h2 \.planned-tip-open, \.epic-lane > h2:has\(a:focus-visible\) \.planned-tip \{[^}]*text-transform: none;/)
  })

  it('stands out still: an inked tile, by shape and contrast', () => {
    expect(css).toMatch(/\.hand \+ \.hand, \.wait-glyph \.hand \{[^}]*background: var\(--fg\);[^}]*color: var\(--surface\)/s)
  })

  // The tile goes and comes whole over a hand in ink: the symbol never fades
  // into what looks like a disabled button, and only opacity moves.
  it('shows a hand in full ink in both halves', async () => {
    expect(moving).toMatch(/@keyframes turn-blink \{ 50% \{ opacity: 0; \} \}/)
    board = state([feature('F-0001')], { person_turns: { 'F-0001': question } })
    show(<Kanban />)
    expect((await handOf('F-0001')).querySelectorAll('svg.hand')).toHaveLength(2)
  })
})
