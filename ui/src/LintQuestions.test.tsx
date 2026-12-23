import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Lint from './Lint'
import {
  answerClarification,
  fetchFeature,
  fetchLintStatus,
  keepEntity,
  postLint,
  postTransition,
  type FeatureDetail,
  type LintFinding,
} from './api'

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchLintStatus: vi.fn(),
  fetchFeature: vi.fn(),
  keepEntity: vi.fn(async () => ({ ok: true })),
  postLint: vi.fn(async () => ({ ok: true })),
  postTransition: vi.fn(async () => ({ ok: true, data: { id: 'F-0001', from: 'implemented', to: 'done' } })),
  answerClarification: vi.fn(async () => ({ ok: true })),
}))
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

// As the server does: right after a write the cached pass comes back stale.
const show = (findings: LintFinding[]) =>
  vi
    .mocked(fetchLintStatus)
    .mockReset()
    .mockResolvedValueOnce({ findings, stale: false })
    .mockResolvedValue({ findings, stale: true })

const note = (n: number, extra: Partial<LintFinding> = {}): LintFinding => ({
  rule: 'stale-note',
  entity: `N-000${n}`,
  detail: `only informs concluded work (F-${n}) — retire it or confirm it is still durable`,
  owner: 'person',
  answers: ['keep', 'retire'],
  targets: [{ id: `N-000${n}`, title: `Nota ${n}` }],
  ...extra,
})

const ready: LintFinding = {
  rule: 'stale-ready',
  entity: 'F-0001',
  detail: 'implemented (Ready) for 20 days',
  owner: 'person',
  answers: ['accept', 'send-back'],
  targets: [{ id: 'F-0001', title: 'Card pronto' }],
}

const stale: LintFinding = {
  rule: 'spec-changed-after-approval',
  entity: 'F-0002',
  file: 'content/features/F-0002/spec.md',
  detail: 'spec changed since its approval',
  owner: 'person',
  answers: ['reapprove', 'backlog'],
  targets: [{ id: 'F-0002', title: 'Card mudado' }],
}

const doubt = (q: string): LintFinding => ({
  rule: 'open-clarification',
  entity: 'F-0003',
  file: 'content/features/F-0003/spec.md',
  detail: `open clarification: ${q}`,
  owner: 'person',
  answers: ['answer'],
  targets: [{ id: 'F-0003', title: 'Card em dúvida' }],
})

const spec = [
  '# Spec',
  '[ESCLARECER: qual banco? | sqlite | postgres (recomendada)]',
  '[ESCLARECER: qual nome?]',
  '[ESCLARECER: qual porta? | 80 | 443]',
].join('\n\n')

const detail = (docs: Partial<FeatureDetail['docs']>, extra = {}) =>
  ({ feature: {}, docs: { spec: '', plan: '', result: '', ...docs }, ...extra }) as unknown as FeatureDetail

const asks = () => screen.queryByRole('region', { name: /^Só você decide/ })
const rows = () => (asks() ? within(asks()!).getAllByRole('listitem') : [])

beforeEach(() => {
  cleanup()
  vi.clearAllMocks()
})

// F-0726 crit. 5: up to 5 of the person's findings on top, one question each.
describe('Lint — perguntas do dono', () => {
  it('não mostra o bloco quando nada é da pessoa', async () => {
    show([{ rule: 'broken-link', file: 'spec.md', detail: 'quebrado', owner: 'agent' }])
    render(<Lint />)
    expect(await screen.findByText('quebrado')).toBeInTheDocument()
    expect(asks()).toBeNull()
  })

  it('mostra 3, com o título ligado à página e os botões nomeados', async () => {
    show([note(1), note(2), note(3)])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(3))
    const row = rows()[0]
    expect(row).toHaveTextContent('Esta nota ainda vale?')
    expect(within(row).getByRole('link', { name: /Nota 1/ })).toHaveAttribute('href', '#/n/N-0001')
    for (const name of ['Manter', 'Aposentar', 'Adiar']) {
      expect(within(row).getByRole('button', { name })).toBeEnabled()
    }
  })

  it('mostra no máximo 5, o que trava o agente primeiro', async () => {
    show([1, 2, 3, 4, 5, 6, 7, 8].map((n) => note(n)).concat(ready))
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(5))
    expect(rows()[0]).toHaveTextContent('Card pronto')
  })

  // F-0726 crit. 6, 7
  it('responder ou adiar traz o seguinte, e o adiado segue na lista', async () => {
    show([1, 2, 3, 4, 5, 6, 7].map((n) => note(n)))
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(5))
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Manter' }))
    await waitFor(() => expect(rows()[0]).toHaveTextContent('Nota 2'))
    expect(keepEntity).toHaveBeenCalledWith('notes', 'N-0001')
    expect(rows()).toHaveLength(5)
    expect(screen.queryByText(/concluded work \(F-1\)/)).toBeNull()

    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Adiar' }))
    await waitFor(() => expect(rows()[0]).toHaveTextContent('Nota 3'))
    expect(postLint).toHaveBeenCalledWith('lint/defer', {
      rule: 'stale-note',
      entity: 'N-0002',
      file: undefined,
      detail: 'only informs concluded work (F-2) — retire it or confirm it is still durable',
    })
    expect(screen.getByText(/concluded work \(F-2\)/)).toBeInTheDocument()
  })

  it('não repete no topo o que já foi adiado', async () => {
    show([note(1, { deferred: true }), note(2)])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(1))
    expect(rows()[0]).toHaveTextContent('Nota 2')
  })

  it('aposentar pede o motivo digitado; o erro deixa a pergunta com o porquê', async () => {
    vi.mocked(postLint).mockResolvedValueOnce({ ok: false, error: 'note N-0001 is not active' })
    show([note(1)])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(1))
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Aposentar' }))
    const confirm = within(rows()[0]).getByRole('button', { name: 'Confirmar aposentar' })
    expect(confirm).toBeDisabled()
    const reason = within(rows()[0]).getByRole('textbox', { name: 'Motivo (obrigatório)' })
    expect(reason).toHaveValue('')
    fireEvent.change(reason, { target: { value: 'já não vale' } })
    fireEvent.click(confirm)
    expect(await screen.findByRole('alert')).toHaveTextContent('note N-0001 is not active')
    expect(rows()).toHaveLength(1)
    expect(within(rows()[0]).getByRole('textbox')).toHaveValue('já não vale')
    expect(postLint).toHaveBeenCalledWith('notes/N-0001/retire', { reason: 'já não vale' })
  })

  // F-0726 crit. 6: the Ready card, through the card page's own path.
  it('aceita com confirmação, com link para o result', async () => {
    show([ready])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(1))
    expect(within(rows()[0]).getByRole('link', { name: 'Ler o result' })).toHaveAttribute('href', '#/f/F-0001')
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Aceitar' }))
    expect(postTransition).not.toHaveBeenCalled()
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Confirmar aceite (final)' }))
    await waitFor(() => expect(asks()).toBeNull())
    expect(postTransition).toHaveBeenCalledWith('F-0001', { action: 'accept', from: 'implemented' })
  })

  it('devolve com o motivo, e o aceite recusado fica com o texto do servidor', async () => {
    vi.mocked(postTransition).mockResolvedValueOnce({ ok: false, error: 'human gate: ask a human' })
    show([ready])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(1))
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Aceitar' }))
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Confirmar aceite (final)' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('human gate: ask a human')
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Devolver' }))
    fireEvent.change(within(rows()[0]).getByRole('textbox'), { target: { value: 'falta o teste' } })
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Confirmar devolver' }))
    await waitFor(() => expect(asks()).toBeNull())
    expect(postTransition).toHaveBeenLastCalledWith('F-0001', {
      action: 'revert',
      reason: 'falta o teste',
      from: 'implemented',
    })
  })

  // F-0726 crit. 6: re-approve only after what changed is on screen.
  it('reaprovar só depois de abrir o que mudou', async () => {
    vi.mocked(fetchFeature).mockResolvedValue(
      detail({}, { approval_delta: { approved: 'antes', current: 'depois', digest: 'h1' } }),
    )
    show([stale])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(1))
    const reapprove = within(rows()[0]).getByRole('button', { name: 'Reaprovar' })
    expect(reapprove).toBeDisabled()
    const open = within(rows()[0]).getByRole('button', { name: 'Ver o que mudou' })
    expect(open).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(open)
    expect(await screen.findByText('+ depois')).toBeInTheDocument()
    expect(screen.getByText('- antes')).toBeInTheDocument()
    fireEvent.click(reapprove)
    await waitFor(() =>
      expect(postTransition).toHaveBeenCalledWith('F-0002', { action: 'approve', from: 'approved', seen_spec: 'h1' }),
    )
  })

  it('spec sem mudança a mostrar: diz isso, e nenhuma resposta abre', async () => {
    vi.mocked(fetchFeature).mockResolvedValue(detail({}))
    show([stale])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(1))
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Ver o que mudou' }))
    expect(await screen.findByText('A spec está igual à aprovada: nada a decidir. Atualize a página.')).toBeInTheDocument()
    expect(within(rows()[0]).getByRole('button', { name: 'Voltar ao Backlog' })).toBeDisabled()
  })

  it('voltar ao Backlog usa os motivos da página do card, só depois de ver o que mudou', async () => {
    vi.mocked(fetchFeature).mockResolvedValue(
      detail({}, { approval_delta: { approved: 'antes', current: 'depois', digest: 'h1' } }),
    )
    show([stale])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(1))
    expect(within(rows()[0]).getByRole('button', { name: 'Voltar ao Backlog' })).toBeDisabled()
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Ver o que mudou' }))
    await screen.findByText('+ depois')
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Voltar ao Backlog' }))
    fireEvent.click(within(rows()[0]).getByRole('radio', { name: 'Adiar o desenvolvimento' }))
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Confirmar voltar ao backlog' }))
    await waitFor(() =>
      expect(postTransition).toHaveBeenCalledWith('F-0002', {
        action: 'revert',
        reason: 'Adiar o desenvolvimento',
        from: 'approved',
      }),
    )
  })

  // F-0726 crit. 6: each open question of a spec is its own line.
  it('três dúvidas da mesma spec são três perguntas, com opções e resposta livre', async () => {
    vi.mocked(fetchFeature).mockResolvedValue(detail({ spec }))
    show([doubt('qual banco?'), doubt('qual nome?'), doubt('qual porta?')])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(3))
    const bank = rows()[0]
    const options = await within(bank).findAllByRole('button', { name: /sqlite|postgres/ })
    expect(options[0]).toHaveTextContent('postgres')
    expect(options[0]).toHaveAccessibleName(/Recomendada/)
    expect(within(bank).getByRole('button', { name: 'Outra resposta' })).toBeInTheDocument()
    // no options: the free answer is open
    const name = rows()[1]
    fireEvent.change(await within(name).findByRole('textbox'), { target: { value: 'cerne' } })
    fireEvent.click(within(name).getByRole('button', { name: 'Responder' }))
    await waitFor(() => expect(rows()).toHaveLength(2))
    expect(answerClarification).toHaveBeenCalledWith(
      'F-0003',
      'content/features/F-0003/spec.md',
      spec,
      '[ESCLARECER: qual nome?]',
      spec.indexOf('[ESCLARECER: qual nome?]'),
      'cerne',
    )
  })

  // F-0726 crit. 6: what is approved is what was read.
  it('não reaprova uma spec que mudou depois de mostrada', async () => {
    const delta = (current: string, digest: string) =>
      detail({}, { approval_delta: { approved: 'antes', current, digest } })
    vi.mocked(fetchFeature).mockResolvedValueOnce(delta('depois', 'h1')).mockResolvedValue(delta('outra coisa', 'h2'))
    show([stale])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(1))
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Ver o que mudou' }))
    await screen.findByText('+ depois')
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Reaprovar' }))
    expect(await screen.findByText('+ outra coisa')).toBeInTheDocument()
    expect(within(rows()[0]).getByRole('alert')).toHaveTextContent('A spec mudou de novo')
    expect(postTransition).not.toHaveBeenCalled()
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Reaprovar' }))
    await waitFor(() =>
      expect(postTransition).toHaveBeenCalledWith('F-0002', { action: 'approve', from: 'approved', seen_spec: 'h2' }),
    )
  })

  // F-0726 crit. 6: the server has the last word on what is still open.
  it('um achado respondido que o lint atual ainda acusa volta', async () => {
    vi.mocked(fetchLintStatus)
      .mockReset()
      .mockImplementation(async () => ({ findings: [note(1)], stale: false }))
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(1))
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Manter' }))
    await waitFor(() => expect(fetchLintStatus).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(rows()).toHaveLength(1))
    expect(screen.getByText('1 problema(s)')).toBeInTheDocument()
  })

  it('duas dúvidas com a mesma pergunta são duas: responder uma deixa a outra', async () => {
    vi.mocked(fetchFeature).mockResolvedValue(detail({ spec: '[ESCLARECER: qual?]\n\n[ESCLARECER: qual?]' }))
    show([doubt('qual?'), doubt('qual?')])
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(2))
    fireEvent.change(await within(rows()[0]).findByRole('textbox'), { target: { value: 'um' } })
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Responder' }))
    await waitFor(() => expect(rows()).toHaveLength(1))
    expect(screen.getAllByText('open clarification: qual?')).toHaveLength(1)
  })

  // F-0726 crit. 5: how many there are, why each one, and the app's buttons.
  it('diz quantas são, o porquê de cada uma e usa os botões das outras telas', async () => {
    show([1, 2, 3, 4, 5, 6, 7, 8].map((n) => note(n)))
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(5))
    expect(asks()!.querySelector('h2')).toHaveTextContent('Só você decide 5 de 8')
    const row = rows()[0]
    expect(within(row).getByText('only informs concluded work (F-1)')).toBeInTheDocument()
    for (const name of ['Manter', 'Aposentar', 'Adiar']) {
      expect(within(row).getByRole('button', { name })).toHaveClass('queue-btn')
    }
    fireEvent.click(within(row).getByRole('button', { name: 'Aposentar' }))
    const confirm = within(row).getByRole('button', { name: 'Confirmar aposentar' })
    expect(confirm).toHaveClass('queue-btn-primary')
    expect(confirm.parentElement).toHaveClass('dream-actions')
    expect(within(row).getByRole('button', { name: 'Cancelar' })).toHaveClass('queue-btn')
  })

  // F-0726 crit. 6: a load that left before the answer cannot undo it.
  it('um lint pedido antes da resposta não faz a linha voltar', async () => {
    let landFirst: () => void = () => {}
    const both = { findings: [note(1), note(2)], stale: false }
    vi.mocked(fetchLintStatus)
      .mockReset()
      .mockResolvedValueOnce(both)
      // The reload after the first answer: still in flight at the second one.
      .mockImplementationOnce(
        () => new Promise((r) => (landFirst = () => r({ findings: [note(2)], stale: false }))),
      )
      .mockImplementation(() => new Promise(() => {}))
    render(<Lint />)
    await waitFor(() => expect(rows()).toHaveLength(2))
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Manter' }))
    await waitFor(() => expect(rows()).toHaveLength(1))
    fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Manter' }))
    await waitFor(() => expect(rows()).toHaveLength(0))
    await act(async () => landFirst())
    expect(rows()).toHaveLength(0)
  })
})

