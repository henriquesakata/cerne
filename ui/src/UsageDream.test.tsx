import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import type { DreamReport } from './api'
import DreamBlock from './UsageDream'

afterEach(cleanup)

const pass = (extra: Partial<DreamReport['passes'][number]> = {}): DreamReport['passes'][number] => ({
  at: '2026-12-23T14:25:55Z',
  type: 'sessions',
  version: '0.22.0',
  mode: 'delegation',
  read: 61,
  received: 13,
  queued: 10,
  personal: 2,
  dropped: { 'unknown-session': 1 },
  accepted: 9,
  rejected: 0,
  open: 1,
  cost: { state: 'measured', on: 'W-0007', weighted: 900_000, tokens: 1_200_000 },
  ...extra,
})

const report: DreamReport = {
  passes: [
    pass(),
    pass({ type: 'notes', version: '', read: 172, received: 36, queued: 36, personal: 0, dropped: {}, accepted: 0, open: 36, cost: { state: 'unmeasured', weighted: 0, tokens: 0 } }),
  ],
  rates: [
    { kind: 'new', accepted: 5, rejected: 1, open: 0, rate: 5 / 6 },
    { kind: 'errata', accepted: 4, rejected: 0, open: 0, rate: null },
  ],
  reasons: [{ n: 3, kind: 'new', reason: 'vaga demais' }],
  per_accepted: 100_000,
  cost_left_out: 1,
}

const compact = (n: number) => n.toLocaleString('pt-BR', { notation: 'compact', maximumFractionDigits: 1 })
const rows = (name: string) => Array.from((screen.getByRole('table', { name }) as HTMLTableElement).tBodies[0].rows, (tr) => tr.textContent ?? '')

describe('Uso dos agentes — bloco Dreaming', () => {
  // F-0731 crit. 7, 13
  it('mostra cada passada, com o que leu, recebeu, enfileirou, descartou e foi decidido', () => {
    render(<DreamBlock dream={report} />)
    const [sessions, notes] = rows('Passadas do dreaming')
    for (const want of ['sessões', '0.22.0', '61', '13', '10', '+2 pessoais', 'sessão desconhecida: 1', '9 aceitas', '1 aberta', compact(900_000)]) expect(sessions).toContain(want)
    for (const want of ['notas', '172', '36 abertas', 'não medido']) expect(notes).toContain(want)
  })

  // F-0801 crit. 16
  it('diz qual das duas revisões das notas foi', () => {
    render(<DreamBlock dream={{ ...report, passes: [pass({ type: 'notes_due', read: 12, dropped: { 'not-a-change-of-place': 2 } })] }} />)
    const [short] = rows('Passadas do dreaming')
    for (const want of ['notas (curta)', '12', 'não muda o lugar da nota: 2']) expect(short).toContain(want)
  })

  // F-0731 crit. 8
  it('a taxa de aceite só aparece com 5 decididas, e os motivos escritos aparecem', () => {
    render(<DreamBlock dream={report} />)
    const [first, second] = rows('Aceite por tipo de proposta')
    expect(first).toContain('83%')
    expect(second).not.toContain('%')
    expect(screen.getByText('vaga demais')).toBeInTheDocument()
  })

  // F-0731 crit. 9
  it('o custo por proposta aceita diz quantas passadas ficaram de fora', () => {
    const { container } = render(<DreamBlock dream={report} />)
    expect(container.textContent).toContain(`Custo por proposta aceita: ${compact(100_000)} tokens ponderados`)
    expect(container.textContent).toContain('1 passada(s) sem custo próprio medido ficaram de fora')
  })

  it('passada medida sem proposta aceita não vira custo não medido', () => {
    const { container } = render(<DreamBlock dream={{ ...report, passes: [pass({ accepted: 0 })], per_accepted: null, cost_left_out: 0 }} />)
    expect(container.textContent).toContain('nenhuma passada com custo medido teve proposta aceita')
  })

  it('diz onde está o custo que não é da passada', () => {
    render(<DreamBlock dream={{ ...report, passes: [pass({ cost: { state: 'card', on: 'F-0001', weighted: 0, tokens: 0 } }), pass({ cost: { state: 'shared', on: 'W-0002', weighted: 0, tokens: 0 } })] }} />)
    const [card, shared] = rows('Passadas do dreaming')
    expect(card).toContain('contado em F-0001')
    expect(shared).toContain('dentro de W-0002')
  })

  // F-0731 crit. 12
  it('sem dreaming, não há bloco; com rodadas fora do período, ele diz isso', () => {
    const { container } = render(<DreamBlock dream={null} />)
    expect(container).toBeEmptyDOMElement()
    cleanup()
    render(<DreamBlock dream={{ passes: [], rates: [], reasons: [], per_accepted: null, cost_left_out: 0 }} />)
    expect(within(document.body).getByText('Nenhuma passada no período.')).toBeInTheDocument()
  })
})

describe('a dreaming model with no weights (F-0776)', () => {
  // F-0776 crit. 3
  it('is named', () => {
    render(<DreamBlock dream={{ ...report, models_without_weights: ['model-a'] }} />)
    expect(document.body.textContent).toContain('model-a (pesos antigos: sem preço no catálogo)')
  })
})
