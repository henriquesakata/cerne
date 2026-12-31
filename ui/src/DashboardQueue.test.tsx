import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import SetAsideWrites from './DashboardQueue'
import { I18nProvider } from './i18n'
import type { QueuedWrite } from './api'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  localStorage.removeItem('cerne-lang')
})

const items: QueuedWrite[] = [
  { code: 'q-1', kind: 'worklog', targets: ['W-1'], text: 'found the leak', set_aside: 'the work is closed' },
  { code: 'q-2', kind: 'feedback', targets: ['F-2'], helped: ['N-1'], set_aside: 'not shown' },
]

// F-0806 crit. 11
describe('SetAsideWrites', () => {
  it('shows nothing when there are none', () => {
    const { container } = render(<SetAsideWrites items={undefined} onDone={() => {}} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('shows each request with its text and reason', () => {
    render(<SetAsideWrites items={items} onDone={() => {}} />)
    expect(screen.getByRole('heading', { name: 'Escritas recusadas' })).toBeInTheDocument()
    expect(screen.getByText('Registro no log de W-1')).toBeInTheDocument()
    expect(screen.getByText('found the leak')).toBeInTheDocument()
    expect(screen.getByText(/the work is closed/)).toBeInTheDocument()
    expect(screen.getByText('Resposta sobre as notas de F-2')).toBeInTheDocument()
    expect(screen.getByText('ajudaram: N-1 · ruído: nenhuma')).toBeInTheDocument()
  })

  it('speaks the reader’s locale', () => {
    localStorage.setItem('cerne-lang', 'en')
    render(
      <I18nProvider>
        <SetAsideWrites items={[{ code: 'q-3', kind: 'skip', targets: ['F-1', 'F-2'], text: 'none', set_aside: 'x' }]} onDone={() => {}} />
      </I18nProvider>,
    )
    expect(screen.getByText('Learnings triage of F-1, F-2')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Discard' })).toBeInTheDocument()
  })

  it.each([
    ['Tentar de novo', 'retry'],
    ['Descartar', 'drop'],
  ])('%s posts to the request and reloads', async (label, action) => {
    const fetch = vi.fn((..._: unknown[]) => Promise.resolve({ ok: true, json: () => Promise.resolve({ ok: true }) }))
    vi.stubGlobal('fetch', fetch)
    vi.stubGlobal('confirm', () => true)
    const done = vi.fn()
    render(<SetAsideWrites items={items.slice(0, 1)} onDone={done} />)
    const button = screen.getByRole('button', { name: label })
    expect(button).toHaveAccessibleDescription('Registro no log de W-1')
    fireEvent.click(button)
    await waitFor(() => expect(done).toHaveBeenCalled())
    expect(String(fetch.mock.calls[0][0])).toContain(`/queue/q-1/${action}`)
    expect(fetch.mock.calls[0][1]).toMatchObject({ method: 'POST' })
  })

  it('discards nothing until the person confirms: the text is lost', () => {
    const fetch = vi.fn()
    const confirm = vi.fn((_: string) => false)
    vi.stubGlobal('fetch', fetch)
    vi.stubGlobal('confirm', confirm)
    render(<SetAsideWrites items={items} onDone={() => {}} />)
    fireEvent.click(screen.getAllByRole('button', { name: 'Descartar' })[0])
    expect(confirm).toHaveBeenCalledWith('Descartar “Registro no log de W-1”? O que ele diz se perde.')
    expect(fetch).not.toHaveBeenCalled()
  })

  it('keeps the error on screen, also after the request left the list', async () => {
    vi.stubGlobal('fetch', () => Promise.resolve({ ok: false, status: 422, json: () => Promise.resolve({ error: 'no network' }) }))
    const done = vi.fn()
    const view = render(<SetAsideWrites items={items.slice(0, 1)} onDone={done} />)
    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await screen.findByText(/no network/)
    view.rerender(<SetAsideWrites items={[]} onDone={done} />)
    expect(screen.getByText(/no network/)).toBeInTheDocument()
  })

  it('offers only Discard for a request it cannot read', () => {
    render(<SetAsideWrites items={[{ code: 'q-9', set_aside: 'unreadable: bad file' }]} onDone={() => {}} />)
    expect(screen.queryByRole('button', { name: 'Tentar de novo' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Descartar' })).toBeInTheDocument()
  })

  it('names a kind it does not know as a request it cannot read, without breaking', () => {
    render(<SetAsideWrites items={[{ code: 'q-8', kind: 'other' as QueuedWrite['kind'], set_aside: 'x' }]} onDone={() => {}} />)
    expect(screen.getByText('Pedido que não abre')).toBeInTheDocument()
  })

  it('says that a discarded write was already in the backend', async () => {
    vi.stubGlobal('fetch', () => Promise.resolve({ ok: true, json: () => Promise.resolve({ ok: true, already_written: true }) }))
    vi.stubGlobal('confirm', () => true)
    const view = render(<SetAsideWrites items={items.slice(0, 1)} onDone={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Descartar' }))
    const note = 'Esse pedido já estava gravado no backend: saiu da fila e nada foi descartado.'
    await screen.findByText(note)
    view.rerender(<SetAsideWrites items={[]} onDone={() => {}} />)
    expect(screen.getByText(note)).toBeInTheDocument()
  })
})

// F-0805 crit. 11: a refused combined request says it is both answers, with its
// notes and its reason, and offers both ways out.
describe('SetAsideWrites, a combined answer', () => {
  const both: QueuedWrite = {
    code: 'q-9', kind: 'feedback+skip', targets: ['F-3'], helped: ['N-1'], noise: ['N-2'],
    reason: 'only provenance', set_aside: 'already skipped',
  }
  it.each([
    ['pt-BR', 'Resposta sobre as notas e triagem de aprendizados de F-3', 'ajudaram: N-1 · ruído: N-2 · nada durável: only provenance', 'Tentar de novo', 'Descartar'],
    ['en', 'Answer about the notes and learnings triage of F-3', 'helped: N-1 · noise: N-2 · nothing durable: only provenance', 'Retry', 'Discard'],
  ])('in %s', (lang, what, text, retry, drop) => {
    localStorage.setItem('cerne-lang', lang)
    render(
      <I18nProvider>
        <SetAsideWrites items={[both]} onDone={() => {}} />
      </I18nProvider>,
    )
    expect(screen.getByText(what)).toBeInTheDocument()
    expect(screen.getByText(text)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: retry })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: drop })).toBeInTheDocument()
  })
})
