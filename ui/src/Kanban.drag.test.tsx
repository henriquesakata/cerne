import { readFileSync } from 'node:fs'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, createEvent, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Kanban, { offscreenRight } from './Kanban'
import type { Feature, StateResponse } from './api'
import { postTransition, transitionBody } from './api'

const feature = (id: string, state: Feature['state']): Feature => ({
  id,
  title: `Feature ${id}`,
  module: '',
  state,
  created_at: '2026-07-25T00:00:00Z',
  updated_at: '2026-07-25T00:00:00Z',
})

let payload: StateResponse
const mkState = (open?: Record<string, number>): StateResponse => ({
  project: { name: 'Demo', modules: [] },
  features: [feature('F-0001', 'candidate'), feature('F-0002', 'implemented'), feature('F-0003', 'approved')],
  decisions: [],
  references: [],
  runbooks: [],
  notes: [],
  ...(open ? { open_clarifications: open } : {}),
})

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchState: vi.fn(async () => payload),
  fetchLint: vi.fn(async () => []),
  postTransition: vi.fn(),
  transitionBody: vi.fn((action: string) => ({ action, sentinel: true })),
}))
const live = vi.hoisted(() => ({ version: 0 }))
vi.mock('./live', () => ({ useLiveVersion: () => live.version }))

const noticeEl = () => document.querySelector('.drag-notice') as HTMLElement
const findNotice = () => waitFor(() => { expect(noticeEl()).not.toBeEmptyDOMElement(); return noticeEl() })
const post = vi.mocked(postTransition)

const dt = () => ({ data: {} as Record<string, string>, dropEffect: 'move', effectAllowed: 'all',
  setData(k: string, v: string) { this.data[k] = v }, getData(k: string) { return this.data[k] ?? '' } })

const cardOf = (id: string) => screen.getAllByText(id).map((e) => e.closest('a.card')).find(Boolean) as HTMLElement
const backlogEl = () => screen.getByRole('heading', { name: /Backlog/ }).closest('details') as HTMLElement
// Todo estado vivo é origem de algum gesto (F-0713): o card sem gesto é um
// rejeitado, à vista com "mostrar encerradas".
const withRejected = () => ({ ...mkState(), features: [...mkState().features, feature('F-0004', 'rejected')] })
const showClosed = () => fireEvent.click(screen.getByLabelText(/fechad|encerrad/i))
const columnOf = (name: string) => screen.getByRole('heading', { name: new RegExp(name) }).closest('section') as HTMLElement

const dialog = () => screen.queryByRole('dialog') as HTMLDialogElement | null
const reasonBox = () => within(dialog()!).getByRole('textbox')
const click = (name: string) => fireEvent.click(within(dialog()!).getByRole('button', { name }))
const giveBack = (reason: string) => {
  fireEvent.change(reasonBox(), { target: { value: reason } })
  click('Devolver')
}

async function drag(id: string, target: HTMLElement) {
  const dataTransfer = dt()
  fireEvent.dragStart(cardOf(id), { dataTransfer })
  fireEvent.dragOver(target, { dataTransfer })
  fireEvent.drop(target, { dataTransfer })
  return dataTransfer
}

// B-0133: a clock that jumps 10 ms per read makes React's Scheduler yield
// after each commit, as on a loaded runner, so passive effects run in a later
// task. A read that waits for neither the data nor the effect fails every run.
beforeEach(() => {
  localStorage.clear()
  // jsdom não implementa o <dialog> modal: o stub abre, fecha e dispara `close`.
  HTMLDialogElement.prototype.showModal = vi.fn(function (this: HTMLDialogElement) { this.open = true })
  HTMLDialogElement.prototype.close = function (this: HTMLDialogElement) {
    if (!this.open) return
    this.open = false
    this.dispatchEvent(new Event('close'))
  }
  payload = mkState()
  let now = performance.now()
  vi.spyOn(performance, 'now').mockImplementation(() => (now += 10))
  post.mockReset()
})
afterEach(() => {
  vi.restoreAllMocks()
  cleanup()
})

describe('Kanban drag (F-0388)', () => {
  it('Backlog -> Aprovadas aprova com o mesmo pedido da pagina', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0001', from: 'candidate', to: 'approved' } })
    render(<Kanban />)
    await screen.findByText('F-0001')
    await drag('F-0001', columnOf('Aprovadas'))
    // pagina chama postTransition(id, { action, by: undefined, reason: undefined })
    await waitFor(() => expect(post).toHaveBeenCalledWith('F-0001', { action: 'approve', sentinel: true }))
    expect(await findNotice()).toHaveTextContent('Candidata → Aprovada')
  })

  it('Pronta -> Concluida aceita', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0002', from: 'implemented', to: 'done' } })
    render(<Kanban />)
    await screen.findByText('F-0002')
    await drag('F-0002', columnOf('Conclu'))
    await waitFor(() => expect(post).toHaveBeenCalledWith('F-0002', { action: 'accept', sentinel: true }))
  })

  // F-0449: a mirrored card whose tracker is down still moves, and the drop says so.
  it('aceite com o tracker fora: o aviso do espelho aparece no aviso do drop', async () => {
    const w = "cerne: mirror F-0002 -> pub: tracker down; run 'cerne mirror sync'"
    post.mockResolvedValue({ ok: true, data: { id: 'F-0002', from: 'implemented', to: 'done', warnings: [w] } })
    render(<Kanban />)
    await screen.findByText('F-0002')
    await drag('F-0002', columnOf('Conclu'))
    await waitFor(() => expect(post).toHaveBeenCalled())
    await waitFor(async () => expect(await findNotice()).toHaveTextContent(w))
  })

  it('esclarecimento aberto: bloqueia no dragover, avisa no drop, sem API', async () => {
    payload = mkState({ 'F-0001': 2 })
    render(<Kanban />)
    await screen.findByText('F-0001')
    const col = columnOf('Aprovadas')
    const dataTransfer = dt()
    fireEvent.dragStart(cardOf('F-0001'), { dataTransfer })
    fireEvent.dragOver(col, { dataTransfer })
    expect(col).toHaveClass('drop-blocked')
    fireEvent.drop(col, { dataTransfer })
    const msg = await screen.findByText(/Responda os 2 esclarecimentos antes de aprovar/)
    expect(msg.closest('.drag-notice')?.querySelector('a')).toHaveAttribute('href', '#/f/F-0001')
    expect(post).not.toHaveBeenCalled()
  })

  it('recusa do servidor: mostra a mensagem do gate com link, sem mover o card', async () => {
    post.mockResolvedValue({ ok: false, error: 'gate: spec vazia' })
    render(<Kanban />)
    await screen.findByText('F-0001')
    await drag('F-0001', columnOf('Aprovadas'))
    const alert = await findNotice()
    expect(alert).toHaveTextContent('gate: spec vazia')
    expect(alert.querySelector('a')).toHaveAttribute('href', '#/f/F-0001')
    expect(columnOf('Aprovadas')).not.toHaveTextContent('F-0001')
  })

  it('recusa do accept tambem mostra a mensagem', async () => {
    post.mockResolvedValue({ ok: false, error: 'humano apenas' })
    render(<Kanban />)
    await screen.findByText('F-0002')
    await drag('F-0002', columnOf('Conclu'))
    expect(await findNotice()).toHaveTextContent('humano apenas')
  })

  it('pares invalidos: dropEffect none e nenhuma chamada', async () => {
    render(<Kanban />)
    await screen.findByText('F-0001')
    for (const [id, col] of [['F-0001', 'Conclu'], ['F-0002', 'Aprovadas'], ['F-0003', 'Aprovadas'], ['F-0003', 'Conclu']] as const) {
      const dataTransfer = dt()
      fireEvent.dragStart(cardOf(id), { dataTransfer })
      fireEvent.dragOver(columnOf(col), { dataTransfer })
      expect(dataTransfer.dropEffect).toBe('none')
      fireEvent.drop(columnOf(col), { dataTransfer })
    }
    expect(post).not.toHaveBeenCalled()
  })

  it('card arrastavel tem aria-description; os demais nao', async () => {
    payload = withRejected()
    render(<Kanban />)
    await screen.findByText('F-0001')
    showClosed()
    expect(cardOf('F-0001')).toHaveAttribute('draggable', 'true')
    expect(cardOf('F-0001').getAttribute('aria-description')).toMatch(/página da feature/)
    expect(cardOf('F-0002')).toHaveAttribute('draggable', 'true')
    expect(cardOf('F-0004')).not.toHaveAttribute('draggable')
  })

  it('o pedido passa pelo transitionBody compartilhado com a pagina', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0001', from: 'candidate', to: 'approved' } })
    render(<Kanban />)
    await screen.findByText('F-0001')
    await drag('F-0001', columnOf('Aprovadas'))
    await waitFor(() => expect(post).toHaveBeenCalled())
    expect(vi.mocked(transitionBody)).toHaveBeenCalledWith('approve', undefined, undefined, 'candidate')
  })

  it('arraste cancelado (dragend sem drop): arraste de card nao arrastavel nao aprova', async () => {
    payload = withRejected()
    render(<Kanban />)
    await screen.findByText('F-0001')
    showClosed()
    fireEvent.dragStart(cardOf('F-0001'), { dataTransfer: dt() })
    fireEvent.dragEnd(cardOf('F-0001'))
    const other = dt()
    fireEvent.dragStart(cardOf('F-0004'), { dataTransfer: other })
    fireEvent.dragOver(columnOf('Aprovadas'), { dataTransfer: other })
    fireEvent.drop(columnOf('Aprovadas'), { dataTransfer: other })
    expect(post).not.toHaveBeenCalled()
  })

  it('drop de card nao arrastavel sem dragend previo tambem nao aprova', async () => {
    payload = withRejected()
    render(<Kanban />)
    await screen.findByText('F-0001')
    showClosed()
    fireEvent.dragStart(cardOf('F-0001'), { dataTransfer: dt() })
    const other = dt()
    fireEvent.dragStart(cardOf('F-0004'), { dataTransfer: other })
    fireEvent.drop(columnOf('Aprovadas'), { dataTransfer: other })
    expect(post).not.toHaveBeenCalled()
  })

  it('drop sem o payload do gesto (arraste externo) nao aprova', async () => {
    render(<Kanban />)
    await screen.findByText('F-0001')
    fireEvent.dragStart(cardOf('F-0001'), { dataTransfer: dt() })
    fireEvent.drop(columnOf('Aprovadas'), { dataTransfer: dt() })
    expect(post).not.toHaveBeenCalled()
  })

  it('drop em coluna recusada e depois outro drop: nao reaproveita o arraste', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0001', from: 'candidate', to: 'approved' } })
    payload = withRejected()
    render(<Kanban />)
    await screen.findByText('F-0001')
    showClosed()
    const a = dt()
    fireEvent.dragStart(cardOf('F-0001'), { dataTransfer: a })
    fireEvent.drop(columnOf('Conclu'), { dataTransfer: a })
    fireEvent.dragEnd(cardOf('F-0001'))
    const b = dt()
    fireEvent.dragStart(cardOf('F-0004'), { dataTransfer: b })
    fireEvent.drop(columnOf('Aprovadas'), { dataTransfer: b })
    expect(post).not.toHaveBeenCalled()
  })

  it('esclarecimento aberto bloqueia so o approve: implemented com pendencia aceita', async () => {
    payload = mkState({ 'F-0002': 3 })
    post.mockResolvedValue({ ok: true, data: { id: 'F-0002', from: 'implemented', to: 'done' } })
    render(<Kanban />)
    await screen.findByText('F-0002')
    await drag('F-0002', columnOf('Conclu'))
    await waitFor(() => expect(post).toHaveBeenCalledWith('F-0002', { action: 'accept', sentinel: true }))
    expect(columnOf('Conclu')).not.toHaveClass('drop-blocked')
  })

  it('rejeicao de rede mostra aviso de recusa', async () => {
    post.mockRejectedValue(new Error('network down'))
    render(<Kanban />)
    await screen.findByText('F-0001')
    await drag('F-0001', columnOf('Aprovadas'))
    expect(await findNotice()).toHaveTextContent('network down')
  })

  it('sem pendencia nao ha drop-blocked; coluna so fica bloqueada durante o arraste', async () => {
    render(<Kanban />)
    await screen.findByText('F-0001')
    const dataTransfer = dt()
    fireEvent.dragStart(cardOf('F-0001'), { dataTransfer })
    fireEvent.dragOver(columnOf('Aprovadas'), { dataTransfer })
    expect(columnOf('Aprovadas')).not.toHaveClass('drop-blocked')
  })

  it('pendencia: dragend limpa o drop-blocked', async () => {
    payload = mkState({ 'F-0001': 1 })
    render(<Kanban />)
    await screen.findByText('F-0001')
    const dataTransfer = dt()
    fireEvent.dragStart(cardOf('F-0001'), { dataTransfer })
    fireEvent.dragOver(columnOf('Aprovadas'), { dataTransfer })
    expect(columnOf('Aprovadas')).toHaveClass('drop-blocked')
    fireEvent.dragEnd(cardOf('F-0001'))
    expect(columnOf('Aprovadas')).not.toHaveClass('drop-blocked')
  })

  it('dragleave para um filho nao limpa o bloqueio', async () => {
    payload = mkState({ 'F-0001': 1 })
    render(<Kanban />)
    await screen.findByText('F-0001')
    const col = columnOf('Aprovadas')
    const dataTransfer = dt()
    fireEvent.dragStart(cardOf('F-0001'), { dataTransfer })
    fireEvent.dragOver(col, { dataTransfer })
    const leave = (to: Element) => {
      const ev = createEvent.dragLeave(col)
      Object.defineProperty(ev, 'relatedTarget', { value: to })
      fireEvent(col, ev)
    }
    leave(col.querySelector('h2')!)
    expect(col).toHaveClass('drop-blocked')
    // F-0415 critério 3: o bloqueio é do card, não do cursor — fica até o dragend.
    leave(document.body)
    expect(col).toHaveClass('drop-blocked')
    fireEvent.dragEnd(cardOf('F-0001'))
    expect(col).not.toHaveClass('drop-blocked')
  })

  it('colunas fechadas e destinos dentro da mesma coluna dao dropEffect none e nao chamam', async () => {
    payload = { ...mkState(), features: [...mkState().features, feature('F-0004', 'rejected')] }
    render(<Kanban />)
    await screen.findByText('F-0001')
    fireEvent.click(screen.getByLabelText(/fechad|encerrad/i))
    for (const [id, target] of [['F-0001', () => screen.getByRole('heading', { name: /Backlog/ }).closest('details')!], ['F-0002', () => columnOf('Prontas')], ['F-0001', () => columnOf('Rejeitadas')]] as const) {
      const dataTransfer = dt()
      fireEvent.dragStart(cardOf(id), { dataTransfer })
      fireEvent.dragOver(target(), { dataTransfer })
      expect(dataTransfer.dropEffect).toBe('none')
      fireEvent.drop(target(), { dataTransfer })
    }
    expect(post).not.toHaveBeenCalled()
  })

  it('aviso some no proximo dragstart', async () => {
    post.mockResolvedValue({ ok: false, error: 'gate: x' })
    render(<Kanban />)
    await screen.findByText('F-0001')
    await drag('F-0001', columnOf('Aprovadas'))
    expect(await findNotice()).toHaveTextContent('gate: x')
    fireEvent.dragStart(cardOf('F-0001'), { dataTransfer: dt() })
    expect(noticeEl()).toBeEmptyDOMElement()
  })

  it('clique em card arrastavel continua navegando', async () => {
    render(<Kanban />)
    await screen.findByText('F-0001')
    expect(fireEvent.click(cardOf('F-0001'))).toBe(true)
    expect(cardOf('F-0001')).toHaveAttribute('href', '#/f/F-0001')
  })
})

describe('destaque de destino (F-0415)', () => {
  const backlog = backlogEl
  const start = (id: string) => {
    const dataTransfer = dt()
    fireEvent.dragStart(cardOf(id), { dataTransfer })
    return dataTransfer
  }
  const leave = (col: HTMLElement, to: Element) => {
    const ev = createEvent.dragLeave(col)
    Object.defineProperty(ev, 'relatedTarget', { value: to })
    fireEvent(col, ev)
  }
  const MARKS = '.drop-ready, .drop-active, .drop-blocked, .drop-off, .card-in-flight, .drop-hint'
  afterEach(() => vi.useRealTimers())

  it('critério 1: o destino fica pronto desde o dragstart, com o texto do resultado', async () => {
    render(<Kanban />)
    await screen.findByText('F-0001')
    start('F-0001')
    expect(columnOf('Aprovadas')).toHaveClass('drop-ready')
    expect(columnOf('Aprovadas')).toHaveTextContent('Solte para aprovar')
    expect(columnOf('Conclu')).not.toHaveClass('drop-ready')
    fireEvent.dragEnd(cardOf('F-0001'))
    start('F-0002')
    expect(columnOf('Conclu')).toHaveClass('drop-ready')
    expect(columnOf('Conclu')).toHaveTextContent('Solte para aceitar')
    expect(columnOf('Aprovadas')).not.toHaveClass('drop-ready')
  })

  it('critério 2: cursor sobre o destino o ativa; filho não é saída; sair volta a pronto', async () => {
    render(<Kanban />)
    await screen.findByText('F-0001')
    const col = columnOf('Aprovadas')
    const dataTransfer = start('F-0001')
    fireEvent.dragOver(col, { dataTransfer })
    expect(col).toHaveClass('drop-active')
    expect(col).not.toHaveClass('drop-ready')
    leave(col, col.querySelector('h2')!)
    expect(col).toHaveClass('drop-active')
    leave(col, document.body)
    expect(col).toHaveClass('drop-ready')
    expect(col).not.toHaveClass('drop-active')
  })

  it('critério 3: pendência bloqueia desde o dragstart, com o motivo, até o dragend', async () => {
    payload = mkState({ 'F-0001': 2 })
    render(<Kanban />)
    await screen.findByText('F-0001')
    const col = columnOf('Aprovadas')
    start('F-0001')
    expect(col).toHaveClass('drop-blocked')
    expect(col).not.toHaveClass('drop-ready')
    expect(col).toHaveTextContent('Responda os 2 esclarecimentos antes de aprovar')
    expect(col).not.toHaveTextContent('Solte para aprovar')
    leave(col, document.body)
    expect(col).toHaveClass('drop-blocked')
    fireEvent.dragEnd(cardOf('F-0001'))
    expect(col).not.toHaveClass('drop-blocked')
  })

  it('critério 4: colunas que não aceitam o card esmaecem, menos a de origem', async () => {
    payload = { ...mkState(), features: [...mkState().features, feature('F-0004', 'rejected')] }
    render(<Kanban />)
    await screen.findByText('F-0001')
    fireEvent.click(screen.getByLabelText(/fechad|encerrad/i))
    start('F-0001')
    for (const name of ['Em desenvolvimento', 'Prontas', 'Conclu', 'Rejeitadas', 'Substitu']) {
      expect(columnOf(name), name).toHaveClass('drop-off')
    }
    expect(backlog()).not.toHaveClass('drop-off')
    expect(columnOf('Aprovadas')).not.toHaveClass('drop-off')
    fireEvent.dragEnd(cardOf('F-0001'))
    start('F-0002')
    expect(backlog()).toHaveClass('drop-off')
    expect(columnOf('Aprovadas')).toHaveClass('drop-off')
    expect(columnOf('Prontas')).not.toHaveClass('drop-off')
    expect(columnOf('Conclu')).not.toHaveClass('drop-off')
  })

  it('critério 5: o fantasma só liga depois que o browser capturou a imagem de arraste', async () => {
    render(<Kanban />)
    await screen.findByText('F-0001')
    vi.useFakeTimers()
    start('F-0001')
    expect(cardOf('F-0001')).not.toHaveClass('card-in-flight')
    act(() => void vi.runAllTimers())
    expect(cardOf('F-0001')).toHaveClass('card-in-flight')
    expect(cardOf('F-0002')).not.toHaveClass('card-in-flight')
  })

  it('critério 6: só os cards arrastáveis têm o cursor de agarrar', async () => {
    payload = withRejected()
    render(<Kanban />)
    await screen.findByText('F-0001')
    showClosed()
    expect(cardOf('F-0001')).toHaveClass('card-draggable')
    expect(cardOf('F-0002')).toHaveClass('card-draggable')
    expect(cardOf('F-0004')).not.toHaveClass('card-draggable')
    expect(readFileSync('src/app.css', 'utf8')).toMatch(/\.card-draggable\s*\{[^}]*cursor:\s*grab/)
  })

  it('critério 7: o fim do gesto (dragend, drop, dragend antes do timer) limpa todas as marcas', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0001', from: 'candidate', to: 'approved' } })
    render(<Kanban />)
    await screen.findByText('F-0001')
    vi.useFakeTimers()
    const col = columnOf('Aprovadas')
    let dataTransfer = start('F-0001')
    act(() => void vi.runAllTimers())
    fireEvent.dragOver(col, { dataTransfer })
    expect(document.querySelectorAll(MARKS).length).toBeGreaterThan(0)
    fireEvent.dragEnd(cardOf('F-0001'))
    expect(document.querySelectorAll(MARKS)).toHaveLength(0)

    dataTransfer = start('F-0001')
    act(() => void vi.runAllTimers())
    fireEvent.dragOver(col, { dataTransfer })
    fireEvent.drop(col, { dataTransfer })
    expect(document.querySelectorAll(MARKS)).toHaveLength(0)

    start('F-0001')
    fireEvent.dragEnd(cardOf('F-0001'))
    act(() => void vi.runAllTimers())
    expect(document.querySelectorAll(MARKS)).toHaveLength(0)
  })

  it('critério 7: o card em voo muda de estado no meio do gesto (live reload) e as marcas somem', async () => {
    live.version = 0
    const { rerender } = render(<Kanban />)
    await screen.findByText('F-0001')
    start('F-0001')
    expect(document.querySelectorAll(MARKS).length).toBeGreaterThan(0)
    // Outro ator aprovou F-0001: o <a> de origem sai do Backlog e o dragend dele
    // nunca chega ao board.
    payload = { ...mkState(), features: [feature('F-0001', 'approved'), ...mkState().features.slice(1)] }
    live.version = 1
    rerender(<Kanban />)
    await waitFor(() => expect(columnOf('Aprovadas')).toHaveTextContent('F-0001'))
    // B-0133: the gesture ends in an effect, after the card shows in its new column.
    await waitFor(() => expect(document.querySelectorAll(MARKS)).toHaveLength(0))
    live.version = 0
  })

  it('critério 8: estados distintos pela forma da borda; transições só sem movimento reduzido', () => {
    const css = readFileSync('src/app.css', 'utf8')
    const media = /@media \(prefers-reduced-motion: no-preference\)\s*\{[\s\S]*?\}\s*\}/g
    const motion = css.match(media) ?? []
    expect(motion.join('\n')).toMatch(/\.column[^{]*\{[^}]*transition/)
    const rest = css.replace(media, '')
    // Todas as regras com exatamente esse seletor, não só a primeira.
    const rule = (sel: string) =>
      [...rest.matchAll(new RegExp(`(?:^|[}\\s])${sel.replace(/\./g, '\\.')}\\s*\\{([^}]*)\\}`, 'g'))].map((m) => m[1]).join('\n')
    expect(rule('.column.drop-ready')).toMatch(/dashed/)
    expect(rule('.column.drop-active')).toMatch(/solid/)
    for (const sel of ['.column', '.column.drop-ready', '.column.drop-active', '.column.drop-off', '.card.card-in-flight']) {
      expect(rule(sel), sel).not.toMatch(/transition/)
    }
  })
})

describe('destino fora da tela (F-0420)', () => {
  type Box = { left: number; width: number }
  // jsdom não faz layout: todo retângulo vem zerado. A spy devolve o do board e
  // o de cada coluna (pelo data-state) e zero para o resto.
  const rect = (b: Box) =>
    ({ left: b.left, right: b.left + b.width, width: b.width, top: 0, bottom: 0, height: 0, x: b.left, y: 0 }) as DOMRect
  let spy: { mockRestore: () => void } | undefined
  const geometry = (board: Box, cols: Partial<Record<Feature['state'], Box>>) => {
    spy?.mockRestore()
    spy = vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
      if (this.classList.contains('board')) return rect(board)
      const s = this.getAttribute('data-state') as Feature['state'] | null
      return rect((s && cols[s]) || { left: 0, width: 0 })
    })
  }
  afterEach(() => {
    spy?.mockRestore()
    spy = undefined
  })
  const NARROW = { left: 0, width: 800 }
  const OFF = { left: 900, width: 208 }
  const edge = () => document.querySelector('.drop-edge') as HTMLElement | null
  const boardEl = () => document.querySelector('.board') as HTMLElement
  const start = (id: string) => {
    const dataTransfer = dt()
    fireEvent.dragStart(cardOf(id), { dataTransfer })
    return dataTransfer
  }

  it('critério 1: destino fora da vista ganha a faixa na borda desde o dragstart', async () => {
    render(<Kanban />)
    await screen.findByText('F-0002')
    geometry(NARROW, { done: OFF, approved: { left: 230, width: 208 } })
    start('F-0002')
    expect(edge()).not.toBeNull()
    expect(edge()).toHaveClass('drop-ready')
    expect(edge()).toHaveTextContent('Concluídas')
    expect(edge()).toHaveTextContent('→')
    expect(edge()).toHaveTextContent('Solte para aceitar')
    fireEvent.dragEnd(cardOf('F-0002'))
    geometry(NARROW, { approved: OFF })
    start('F-0001')
    expect(edge()).toHaveTextContent('Aprovadas')
    expect(edge()).toHaveTextContent('Solte para aprovar')
  })

  it('critério 2: destino com pelo menos metade visível não ganha faixa', async () => {
    render(<Kanban />)
    await screen.findByText('F-0002')
    geometry(NARROW, { done: { left: 400, width: 208 } })
    start('F-0002')
    expect(edge()).toBeNull()
    fireEvent.dragEnd(cardOf('F-0002'))
    // exatamente metade: 104 de 208 dentro do board
    geometry(NARROW, { done: { left: 696, width: 208 } })
    start('F-0002')
    expect(edge()).toBeNull()
  })

  it('critério 2: offscreenRight decide pela metade da largura', () => {
    const board = rect(NARROW)
    expect(offscreenRight(board, rect({ left: 696, width: 208 }))).toBe(false)
    expect(offscreenRight(board, rect({ left: 697, width: 208 }))).toBe(true)
    expect(offscreenRight(board, rect(OFF))).toBe(true)
    // coluna não medida (jsdom, display:none) nunca conta como fora da vista
    expect(offscreenRight(board, rect({ left: 900, width: 0 }))).toBe(false)
    expect(offscreenRight(rect({ left: 0, width: 0 }), rect({ left: 0, width: 0 }))).toBe(false)
    // só a borda direita: uma coluna rolada para fora pela esquerda não ganha seta →
    expect(offscreenRight(board, rect({ left: -300, width: 208 }))).toBe(false)
  })

  it('critério 3: rolar o board durante o gesto mede de novo; sem gesto, nada', async () => {
    render(<Kanban />)
    await screen.findByText('F-0002')
    geometry(NARROW, { done: OFF })
    start('F-0002')
    expect(edge()).not.toBeNull()
    geometry(NARROW, { done: { left: 600, width: 208 } })
    fireEvent.scroll(boardEl())
    expect(edge()).toBeNull()
    geometry(NARROW, { done: OFF })
    fireEvent.scroll(boardEl())
    expect(edge()).not.toBeNull()
    fireEvent.dragEnd(cardOf('F-0002'))
    fireEvent.scroll(boardEl())
    expect(edge()).toBeNull()
  })

  it('critério 4: a faixa repete o destino bloqueado, com o motivo', async () => {
    payload = mkState({ 'F-0001': 2 })
    render(<Kanban />)
    await screen.findByText('F-0001')
    geometry(NARROW, { approved: OFF })
    start('F-0001')
    expect(edge()).toHaveClass('drop-blocked')
    expect(edge()).not.toHaveClass('drop-ready')
    expect(edge()).toHaveTextContent('Responda os 2 esclarecimentos antes de aprovar')
    expect(edge()).not.toHaveTextContent('Solte para aprovar')
  })

  it('critério 5: a faixa não é lugar de soltar nem recebe ponteiro', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0002', from: 'implemented', to: 'done' } })
    render(<Kanban />)
    await screen.findByText('F-0002')
    geometry(NARROW, { done: OFF })
    const dataTransfer = start('F-0002')
    const band = edge()!
    fireEvent.dragOver(band, { dataTransfer })
    expect(document.querySelector('.drop-active')).toBeNull()
    fireEvent.drop(band, { dataTransfer })
    expect(post).not.toHaveBeenCalled()
    const css = readFileSync('src/app.css', 'utf8')
    expect(css).toMatch(/\.drop-edge\s*\{[^}]*pointer-events:\s*none/)
    // só o rótulo tem fundo: o resto da faixa deixa ver os cards e a barra de rolagem
    expect(css.match(/\.drop-edge\s*\{([^}]*)\}/)![1]).not.toMatch(/background|outline|border/)
  })

  it('critério 6: a faixa fica fora do fluxo do board e nada rola', async () => {
    render(<Kanban />)
    await screen.findByText('F-0002')
    geometry(NARROW, { done: OFF })
    start('F-0002')
    const band = edge()!
    expect(boardEl().contains(band)).toBe(false)
    expect(band.parentElement).toHaveClass('board-wrap')
    expect(readFileSync('src/app.css', 'utf8')).toMatch(/\.drop-edge\s*\{[^}]*position:\s*absolute/)
    // jsdom nunca muda scrollLeft: a leitura do código é o que prova que nada rola
    expect(readFileSync('src/Kanban.tsx', 'utf8')).not.toMatch(/\.scroll(To|By|IntoView)?\(|scroll(Left|Top)\s*[-+]?=[^=]/)
  })

  it('critério 7: o fim do gesto tira a faixa (dragend, drop, live reload)', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0002', from: 'implemented', to: 'done' } })
    live.version = 0
    const { rerender } = render(<Kanban />)
    await screen.findByText('F-0002')
    geometry(NARROW, { done: OFF })
    start('F-0002')
    expect(edge()).not.toBeNull()
    fireEvent.dragEnd(cardOf('F-0002'))
    expect(edge()).toBeNull()

    const dataTransfer = start('F-0002')
    expect(edge()).not.toBeNull()
    fireEvent.dragOver(columnOf('Conclu'), { dataTransfer })
    fireEvent.drop(columnOf('Conclu'), { dataTransfer })
    expect(edge()).toBeNull()
    await waitFor(() => expect(post).toHaveBeenCalled())

    start('F-0002')
    expect(edge()).not.toBeNull()
    // Outro ator aceitou F-0002: o <a> de origem sai de Prontas sem dragend.
    payload = { ...mkState(), features: [feature('F-0001', 'candidate'), feature('F-0002', 'done'), feature('F-0003', 'in_development')] }
    live.version = 1
    rerender(<Kanban />)
    await waitFor(() => expect(columnOf('Conclu')).toHaveTextContent('F-0002'))
    // B-0133: the gesture ends in an effect, after the card shows in its new column.
    await waitFor(() => expect(edge()).toBeNull())
    live.version = 0
  })

  it('critério 8: faixa aria-hidden e sem transição', async () => {
    render(<Kanban />)
    await screen.findByText('F-0002')
    geometry(NARROW, { done: OFF })
    start('F-0002')
    expect(edge()).toHaveAttribute('aria-hidden', 'true')
    const rules = [...readFileSync('src/app.css', 'utf8').matchAll(/([^{}]*\.drop-edge[^{}]*)\{([^}]*)\}/g)]
    expect(rules.length).toBeGreaterThan(0)
    for (const [, sel, body] of rules) expect(body, sel.trim()).not.toMatch(/transition/)
  })
})

// F-0499: um card volta um passo depois da entrega, com a razão pedida no soltar.
describe('arrastar para trás (F-0499)', () => {
  const withDone = () => ({ ...mkState(), features: [...mkState().features, feature('F-0005', 'done')] })

  // F-0499 crit. 6
  it('Concluída -> Prontas pede a razão e reverte com ela', async () => {
    payload = withDone()
    post.mockResolvedValue({ ok: true, data: { id: 'F-0005', from: 'done', to: 'implemented' } })
    render(<Kanban />)
    await screen.findByText('F-0005')
    await drag('F-0005', columnOf('Prontas'))
    expect(dialog()).toHaveAccessibleName('F-0005 volta para Pronta')
    expect(post).not.toHaveBeenCalled()
    giveBack('aceito por engano')
    await waitFor(() => expect(post).toHaveBeenCalledWith('F-0005', { action: 'revert', sentinel: true }))
    expect(vi.mocked(transitionBody)).toHaveBeenCalledWith('revert', undefined, 'aceito por engano', 'done')
    expect(dialog()).not.toBeInTheDocument()
    expect(await findNotice()).toHaveTextContent('Concluída → Pronta')
    // sem mudança otimista: o card só muda quando o servidor muda o estado
    expect(columnOf('Conclu')).toHaveTextContent('F-0005')
  })

  // F-0499 crit. 7
  it('Prontas -> Em desenvolvimento pede a razão e reverte com ela', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0002', from: 'implemented', to: 'in_development' } })
    render(<Kanban />)
    await screen.findByText('F-0002')
    await drag('F-0002', columnOf('Em desenvolvimento'))
    giveBack('bug no login')
    await waitFor(() => expect(post).toHaveBeenCalledWith('F-0002', { action: 'revert', sentinel: true }))
    expect(vi.mocked(transitionBody)).toHaveBeenCalledWith('revert', undefined, 'bug no login', 'implemented')
  })

  // F-0499 crit. 8
  it('razão cancelada ou em branco: nenhuma chamada, o card fica', async () => {
    payload = withDone()
    render(<Kanban />)
    await screen.findByText('F-0005')
    await drag('F-0005', columnOf('Prontas'))
    click('Cancelar')
    expect(dialog()).not.toBeInTheDocument()
    await drag('F-0005', columnOf('Prontas'))
    giveBack('   ')
    expect(dialog()).toBeInTheDocument()
    expect(post).not.toHaveBeenCalled()
    expect(columnOf('Conclu')).toHaveTextContent('F-0005')
  })

  // F-0499 crit. 9
  it('a coluna de volta mostra a dica; Pronta ainda aceita; as outras recusam', async () => {
    payload = withDone()
    render(<Kanban />)
    await screen.findByText('F-0005')
    expect(cardOf('F-0005')).toHaveAttribute('draggable', 'true')

    let dataTransfer = dt()
    fireEvent.dragStart(cardOf('F-0005'), { dataTransfer })
    expect(columnOf('Prontas')).toHaveClass('drop-ready')
    expect(columnOf('Prontas')).toHaveTextContent('Solte para devolver')
    for (const name of ['Aprovadas', 'Em desenvolvimento']) {
      expect(columnOf(name), name).toHaveClass('drop-off')
      fireEvent.dragOver(columnOf(name), { dataTransfer })
      expect(dataTransfer.dropEffect, name).toBe('none')
    }
    fireEvent.dragEnd(cardOf('F-0005'))

    dataTransfer = dt()
    fireEvent.dragStart(cardOf('F-0002'), { dataTransfer })
    expect(columnOf('Em desenvolvimento')).toHaveClass('drop-ready')
    expect(columnOf('Em desenvolvimento')).toHaveTextContent('Solte para devolver')
    expect(columnOf('Conclu')).toHaveTextContent('Solte para aceitar')
    expect(columnOf('Aprovadas')).toHaveClass('drop-off')
    fireEvent.dragOver(columnOf('Aprovadas'), { dataTransfer })
    expect(dataTransfer.dropEffect).toBe('none')
    fireEvent.dragEnd(cardOf('F-0002'))
    expect(dialog()).not.toBeInTheDocument()
    expect(post).not.toHaveBeenCalled()
  })
})

// F-0617: um card em desenvolvimento volta para Aprovadas, com a razão pedida no soltar.
describe('Em desenvolvimento volta para Aprovadas (F-0617)', () => {
  const withDev = () => ({ ...mkState(), features: [...mkState().features, feature('F-0006', 'in_development')] })

  // F-0617 crit. 7
  it('Em desenvolvimento -> Aprovadas pede a razão e reverte com ela; cancelar não chama', async () => {
    payload = withDev()
    post.mockResolvedValue({ ok: true, data: { id: 'F-0006', from: 'in_development', to: 'approved' } })
    render(<Kanban />)
    await screen.findByText('F-0006')
    await drag('F-0006', columnOf('Aprovadas'))
    // o diálogo diz para onde o card volta
    expect(dialog()).toHaveAccessibleName('F-0006 volta para Aprovada')
    click('Cancelar')
    expect(post).not.toHaveBeenCalled()
    await drag('F-0006', columnOf('Aprovadas'))
    giveBack('card errado')
    await waitFor(() => expect(post).toHaveBeenCalledWith('F-0006', { action: 'revert', sentinel: true }))
    expect(vi.mocked(transitionBody)).toHaveBeenCalledWith('revert', undefined, 'card errado', 'in_development')
    expect(await findNotice()).toHaveTextContent('Em desenvolvimento → Aprovada')
    // sem mudança otimista: o card só muda quando o servidor muda o estado
    expect(columnOf('Em desenvolvimento')).toHaveTextContent('F-0006')
  })

  // F-0617 crit. 7
  it('motivo em branco mantém o diálogo e diz o que falta', async () => {
    payload = withDev()
    render(<Kanban />)
    await screen.findByText('F-0006')
    await drag('F-0006', columnOf('Aprovadas'))
    giveBack('  ')
    expect(within(dialog()!).getByRole('alert')).toHaveTextContent('Escreva o motivo.')
    expect(post).not.toHaveBeenCalled()
  })

  // F-0617 crit. 8
  it('Backlog -> Aprovadas continua aprovando, sem pedir razão', async () => {
    payload = withDev()
    post.mockResolvedValue({ ok: true, data: { id: 'F-0001', from: 'candidate', to: 'approved' } })
    render(<Kanban />)
    await screen.findByText('F-0006')
    await drag('F-0001', columnOf('Aprovadas'))
    await waitFor(() => expect(post).toHaveBeenCalledWith('F-0001', { action: 'approve', sentinel: true }))
    expect(vi.mocked(transitionBody)).toHaveBeenCalledWith('approve', undefined, undefined, 'candidate')
    expect(dialog()).not.toBeInTheDocument()
  })

  // F-0617 crit. 9
  it('durante o arraste, só Aprovadas recebe o card em desenvolvimento; Pronta não ganha Aprovadas', async () => {
    payload = withDev()
    render(<Kanban />)
    await screen.findByText('F-0006')
    expect(cardOf('F-0006')).toHaveAttribute('draggable', 'true')
    expect(cardOf('F-0006')).toHaveClass('card-draggable')

    let dataTransfer = dt()
    fireEvent.dragStart(cardOf('F-0006'), { dataTransfer })
    expect(columnOf('Aprovadas')).toHaveClass('drop-ready')
    expect(columnOf('Aprovadas')).toHaveTextContent('Solte para devolver')
    expect(columnOf('Em desenvolvimento')).not.toHaveClass('drop-off')
    for (const name of ['Prontas', 'Conclu']) {
      expect(columnOf(name), name).toHaveClass('drop-off')
      fireEvent.dragOver(columnOf(name), { dataTransfer })
      expect(dataTransfer.dropEffect, name).toBe('none')
    }
    const backlog = screen.getByRole('heading', { name: /Backlog/ }).closest('details') as HTMLElement
    expect(backlog).toHaveClass('drop-off')
    fireEvent.dragOver(columnOf('Aprovadas'), { dataTransfer })
    expect(dataTransfer.dropEffect).toBe('move')
    fireEvent.dragEnd(cardOf('F-0006'))

    dataTransfer = dt()
    fireEvent.dragStart(cardOf('F-0002'), { dataTransfer })
    expect(columnOf('Aprovadas')).toHaveClass('drop-off')
    fireEvent.dragOver(columnOf('Aprovadas'), { dataTransfer })
    expect(dataTransfer.dropEffect).toBe('none')
    fireEvent.dragEnd(cardOf('F-0002'))
    expect(dialog()).not.toBeInTheDocument()
    expect(post).not.toHaveBeenCalled()
  })
})

// F-0713: o motivo de voltar um passo é pedido num diálogo do próprio cerne ui.
describe('diálogo do motivo (F-0713)', () => {
  const all = () => ({
    ...mkState(),
    features: [...mkState().features, feature('F-0005', 'done'), feature('F-0006', 'in_development')],
  })
  const GESTURES = [
    ['F-0005', 'Prontas'],
    ['F-0002', 'Em desenvolvimento'],
    ['F-0006', 'Aprovadas'],
  ] as const

  // F-0713 crit. 7
  it('os três gestos de voltar abrem o diálogo só com o campo obrigatório, sem window.prompt', async () => {
    payload = all()
    const prompt = vi.spyOn(window, 'prompt')
    render(<Kanban />)
    await screen.findByText('F-0005')
    for (const [id, col] of GESTURES) {
      await drag(id, columnOf(col))
      expect(within(dialog()!).queryAllByRole('radio')).toHaveLength(0)
      expect(within(dialog()!).getByRole('textbox', { name: 'Motivo (obrigatório)' })).toBeInTheDocument()
      click('Cancelar')
    }
    expect(prompt).not.toHaveBeenCalled()
  })

  // F-0713 crit. 6
  it('Cancelar e Esc fecham o diálogo sem chamar a API', async () => {
    render(<Kanban />)
    await screen.findByText('F-0002')
    for (const leave of [() => click('Cancelar'), () => act(() => dialog()!.close())]) {
      await drag('F-0002', columnOf('Em desenvolvimento'))
      fireEvent.change(reasonBox(), { target: { value: 'quase' } })
      leave()
      expect(dialog()).not.toBeInTheDocument()
    }
    expect(post).not.toHaveBeenCalled()
    // o texto de uma vez não vaza para a seguinte
    await drag('F-0002', columnOf('Em desenvolvimento'))
    expect(reasonBox()).toHaveValue('')
  })

  // F-0713 crit. 4
  it('recusa do servidor aparece no aviso', async () => {
    post.mockResolvedValue({ ok: false, error: 'o card andou' })
    render(<Kanban />)
    await screen.findByText('F-0002')
    await drag('F-0002', columnOf('Em desenvolvimento'))
    giveBack('bug')
    expect(await findNotice()).toHaveTextContent('o card andou')
    expect(noticeEl()).toHaveClass('drag-notice-refused')
  })

  // F-0713 crit. 10
  it('abre modal com o foco no campo e, ao fechar, devolve o foco ao card', async () => {
    render(<Kanban />)
    await screen.findByText('F-0002')
    await drag('F-0002', columnOf('Em desenvolvimento'))
    expect(dialog()!.showModal).toHaveBeenCalled()
    expect(reasonBox()).toHaveFocus()
    click('Cancelar')
    expect(cardOf('F-0002')).toHaveFocus()
  })

  // F-0713 crit. 10: o card confirmado troca de coluna no live reload e é
  // remontado; o foco nele cairia no body.
  it('ao confirmar, o foco vai ao board, que não é remontado', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0002', from: 'implemented', to: 'in_development' } })
    render(<Kanban />)
    await screen.findByText('F-0002')
    await drag('F-0002', columnOf('Em desenvolvimento'))
    giveBack('bug')
    expect(document.querySelector('.board')).toHaveFocus()
    await findNotice()
  })

  it('o live reload que move o card não fecha o diálogo; o pedido leva o estado visto', async () => {
    live.version = 0
    post.mockResolvedValue({ ok: false, error: 'o card andou' })
    const { rerender } = render(<Kanban />)
    await screen.findByText('F-0002')
    await drag('F-0002', columnOf('Em desenvolvimento'))
    fireEvent.change(reasonBox(), { target: { value: 'bug' } })
    payload = { ...mkState(), features: [feature('F-0001', 'candidate'), feature('F-0002', 'done')] }
    live.version = 1
    rerender(<Kanban />)
    await waitFor(() => expect(columnOf('Conclu')).toHaveTextContent('F-0002'))
    expect(reasonBox()).toHaveValue('bug')
    click('Devolver')
    expect(vi.mocked(transitionBody)).toHaveBeenLastCalledWith('revert', undefined, 'bug', 'implemented')
    live.version = 0
  })
})

// F-0713: um card Aprovado volta para o Backlog arrastando.
describe('Aprovadas volta para o Backlog (F-0713)', () => {
  const OPTIONS = [
    'Adiar o desenvolvimento',
    'Rever a spec antes de começar',
    'Falta uma decisão ou informação',
    'Depende de outro card ou entrega',
    'Aprovado por engano',
    'Outro',
  ]
  const open = async () => {
    render(<Kanban />)
    await screen.findByText('F-0003')
    await drag('F-0003', backlogEl())
  }
  const pick = (name: string) => fireEvent.click(within(dialog()!).getByRole('radio', { name }))

  // F-0713 crit. 1
  it('soltar no Backlog, aberto ou recolhido, abre o diálogo sem chamar a API', async () => {
    for (const collapsed of [false, true]) {
      cleanup()
      localStorage.setItem('cerne.kanban.backlogOpen', String(!collapsed))
      await open()
      expect(backlogEl().hasAttribute('open')).toBe(!collapsed)
      expect(dialog()).toHaveAccessibleName('F-0003 volta para Candidata')
    }
    expect(post).not.toHaveBeenCalled()
  })

  // F-0713 crit. 2, 3
  it('o diálogo oferece as seis opções na ordem, nenhuma marcada, e o campo de detalhe', async () => {
    await open()
    const radios = within(dialog()!).getAllByRole('radio') as HTMLInputElement[]
    expect(radios.map((r) => r.closest('label')!.textContent)).toEqual(OPTIONS)
    expect(radios.some((r) => r.checked)).toBe(false)
    expect(within(dialog()!).getByRole('textbox', { name: 'Detalhe (opcional)' })).toBeInTheDocument()
    pick('Outro')
    expect(within(dialog()!).getByRole('textbox', { name: 'Motivo (obrigatório)' })).toBeInTheDocument()
  })

  // F-0713 crit. 4
  it('confirmar envia o revert com a opção, o detalhe e o estado visto, e avisa', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0003', from: 'approved', to: 'candidate' } })
    for (const [option, detail, reason] of [
      ['Adiar o desenvolvimento', '', 'Adiar o desenvolvimento'],
      ['Depende de outro card ou entrega', ' F-0712 ', 'Depende de outro card ou entrega: F-0712'],
      ['Outro', 'o cliente desistiu', 'o cliente desistiu'],
    ]) {
      cleanup()
      await open()
      pick(option)
      giveBack(detail)
      expect(vi.mocked(transitionBody)).toHaveBeenLastCalledWith('revert', undefined, reason, 'approved')
      await waitFor(() => expect(noticeEl()).toHaveTextContent('Aprovada → Candidata'))
    }
    expect(post).toHaveBeenCalledTimes(3)
    expect(post).toHaveBeenCalledWith('F-0003', { action: 'revert', sentinel: true })
  })

  // F-0713 crit. 5
  it('sem opção, ou Outro em branco: o diálogo fica, diz o que falta e não chama', async () => {
    await open()
    click('Devolver')
    expect(within(dialog()!).getByRole('alert')).toHaveTextContent('Escolha um motivo.')
    pick('Outro')
    giveBack('   ')
    expect(within(dialog()!).getByRole('alert')).toHaveTextContent('Escreva o motivo.')
    expect(post).not.toHaveBeenCalled()
  })

  // F-0713 crit. 6, 10
  it('Cancelar não muda nada, e o foco entra na primeira opção e volta ao card', async () => {
    await open()
    expect(within(dialog()!).getByRole('radio', { name: 'Adiar o desenvolvimento' })).toHaveFocus()
    pick('Aprovado por engano')
    click('Cancelar')
    expect(dialog()).not.toBeInTheDocument()
    expect(cardOf('F-0003')).toHaveFocus()
    expect(post).not.toHaveBeenCalled()
  })

  // F-0713 crit. 8
  it('durante o arraste, o Backlog é o destino com a dica; as demais ficam sem gesto', async () => {
    for (const collapsed of [false, true]) {
      cleanup()
      localStorage.setItem('cerne.kanban.backlogOpen', String(!collapsed))
      render(<Kanban />)
      await screen.findByText('F-0003')
      const dataTransfer = dt()
      fireEvent.dragStart(cardOf('F-0003'), { dataTransfer })
      expect(backlogEl()).toHaveClass('drop-ready')
      // a dica vai no <summary>, que é o que a tira recolhida mostra
      expect(backlogEl().querySelector('summary')).toHaveTextContent('Solte para devolver')
      for (const name of ['Em desenvolvimento', 'Prontas', 'Conclu']) {
        expect(columnOf(name), name).toHaveClass('drop-off')
        fireEvent.dragOver(columnOf(name), { dataTransfer })
        expect(dataTransfer.dropEffect, name).toBe('none')
      }
      expect(columnOf('Aprovadas')).not.toHaveClass('drop-off')
      fireEvent.dragOver(backlogEl(), { dataTransfer })
      expect(backlogEl()).toHaveClass('drop-active')
      fireEvent.dragEnd(cardOf('F-0003'))
      expect(backlogEl()).not.toHaveClass('drop-active')
    }
  })

  // F-0713 crit. 8
  it('Backlog -> Aprovadas continua aprovando, e o esclarecimento pendente recusa', async () => {
    post.mockResolvedValue({ ok: true, data: { id: 'F-0001', from: 'candidate', to: 'approved' } })
    render(<Kanban />)
    await screen.findByText('F-0001')
    await drag('F-0001', columnOf('Aprovadas'))
    expect(dialog()).not.toBeInTheDocument()
    expect(post).toHaveBeenCalledWith('F-0001', { action: 'approve', sentinel: true })
    cleanup()
    post.mockClear()
    payload = mkState({ 'F-0001': 1 })
    render(<Kanban />)
    await screen.findByText('F-0001')
    await drag('F-0001', columnOf('Aprovadas'))
    expect(await findNotice()).toHaveTextContent('antes de aprovar')
    expect(post).not.toHaveBeenCalled()
  })
})
