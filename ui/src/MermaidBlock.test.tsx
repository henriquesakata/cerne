import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Markdown from './Markdown'

const state = vi.hoisted(() => ({ loaded: false, initialize: vi.fn(), render: vi.fn() }))
vi.mock('mermaid', () => {
  state.loaded = true
  return { default: { initialize: state.initialize, render: state.render } }
})

// The fake draws the source back, so a test can tell the diagrams apart.
const draw = async (id: string, source: string) => {
  if (source.includes('oops')) throw new Error('Parse error on line 2')
  const acc = /accTitle: (.*)/.exec(source)?.[1]
  const title = acc ? `<title id="chart-title-${id}">${acc}</title>` : ''
  const name = source.trim().split('\n').pop()!.trim()
  return { svg: `<svg id="${id}" viewBox="0 0 900 300" data-testid="svg">${title}<text>${name}</text></svg>` }
}

const fence = (body: string, lang = 'mermaid') => '```' + lang + '\n' + body + '\n```'

// Lets the pause after the last change pass, and the render with it.
async function settle(ms = 1000) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
    await vi.dynamicImportSettled()
  })
}

const svgs = () => screen.queryAllByTestId('svg')

// jsdom has no modal <dialog>: open, close and the `close` event are stubbed.
HTMLDialogElement.prototype.showModal = function (this: HTMLDialogElement) {
  this.open = true
}
HTMLDialogElement.prototype.close = function (this: HTMLDialogElement) {
  this.open = false
  this.dispatchEvent(new Event('close'))
}

beforeEach(() => {
  // Only the block's own pause is faked: test-setup waits on setImmediate.
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  state.initialize.mockReset()
  state.render.mockReset().mockImplementation(draw)
  document.documentElement.dataset.theme = 'light'
  return () => {
    vi.useRealTimers()
  }
})

describe('mermaid block in a document (F-0761)', () => {
  // F-0761 crit. 7: first in the file, before anything imports the library.
  it('does not import the library without a mermaid block, and shows the code while it loads', async () => {
    const { rerender, container } = render(<Markdown>{fence('const a = 1', 'js')}</Markdown>)
    await settle()
    expect(state.loaded).toBe(false)
    rerender(<Markdown>{fence('graph TD\n  A-->B')}</Markdown>)
    expect(container.querySelector('pre code')).toHaveTextContent('A-->B')
    await settle()
    expect(state.loaded).toBe(true)
  })

  // F-0761 crit. 1
  it('draws a mermaid block and leaves other blocks as code', async () => {
    const { container } = render(
      <Markdown>{[fence('graph TD\n  A-->B'), fence('const a = 1', 'js'), fence('plain', '')].join('\n\n')}</Markdown>,
    )
    await settle()
    expect(svgs()).toHaveLength(1)
    expect(container.querySelectorAll('pre')).toHaveLength(2)
    expect(container.querySelector('pre code')).toHaveTextContent('const a = 1')
  })

  // F-0761 crit. 6
  it('draws every diagram of the document with its own content', async () => {
    render(<Markdown>{[fence('graph TD\n  one'), fence('sequenceDiagram\n  two')].join('\n\n')}</Markdown>)
    await settle()
    expect(svgs().map((s) => s.textContent)).toEqual(['one', 'two'])
    expect(new Set(svgs().map((s) => s.id)).size).toBe(2)
  })
  // F-0761 crit. 2
  it('switches between diagram and code, and copies the text without the fence', async () => {
    const writeText = vi.fn(async (_: string) => {})
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const { container } = render(<Markdown>{fence('graph TD\n  A-->B')}</Markdown>)
    await settle()

    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Copiar bloco de código' })))
    expect(writeText).toHaveBeenLastCalledWith('graph TD\n  A-->B\n')

    // Native buttons, so both work from the keyboard.
    const toggle = screen.getByRole('button', { name: 'Ver código' })
    expect(toggle.tagName).toBe('BUTTON')
    fireEvent.click(toggle)
    expect(svgs()).toHaveLength(0)
    expect(container.querySelector('pre code')).toHaveTextContent('A-->B')
    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Copiar bloco de código' })))
    expect(writeText).toHaveBeenCalledTimes(2)
    expect(writeText).toHaveBeenLastCalledWith('graph TD\n  A-->B\n')

    fireEvent.click(screen.getByRole('button', { name: 'Ver diagrama' }))
    expect(svgs()).toHaveLength(1)
  })
  // F-0761 crit. 3
  it('shows the code and the reason on a syntax error, and the rest of the document as usual', async () => {
    const { container } = render(
      <Markdown>{['Before.', fence('graph TD\n  oops'), fence('graph TD\n  fine'), 'After.'].join('\n\n')}</Markdown>,
    )
    await settle()
    expect(screen.getByText(/Não foi possível renderizar o Mermaid: Parse error on line 2/)).toBeInTheDocument()
    expect(container.querySelector('pre code')).toHaveTextContent('oops')
    expect(screen.getByText('Before.')).toBeInTheDocument()
    expect(screen.getByText('After.')).toBeInTheDocument()
    expect(svgs().map((s) => s.textContent)).toEqual(['fine'])
  })

  // F-0761 crit. 3
  // F-0761 crit. 3
  it('says the line and the excerpt of a parse error, without the parser token names', async () => {
    state.render.mockRejectedValue(new Error("Parse error on line 4:\n...B -->|x --> D\n---------^\nExpecting 'SQE', 'PE', got 'SQS'"))
    const { container } = render(<Markdown>{fence('graph TD\n  B -->|x --> D')}</Markdown>)
    await settle()
    expect(container.querySelector('.form-error')).toHaveTextContent('Parse error on line 4:')
    expect(container.querySelector('.mermaid-where')!.textContent).toBe('...B -->|x --> D\n---------^')
    expect(container).not.toHaveTextContent('Expecting')
  })

  it('shows the block error when the library fails to draw it at all', async () => {
    state.initialize.mockImplementation(() => {
      throw new Error('Failed to fetch dynamically imported module')
    })
    const { container } = render(<Markdown>{fence('graph TD\n  A-->B')}</Markdown>)
    await settle()
    expect(screen.getByText(/Failed to fetch/)).toBeInTheDocument()
    expect(container.querySelector('pre code')).toHaveTextContent('A-->B')
  })

  // F-0761 crit. 8
  it('keeps the last diagram while the text is incomplete, and only then shows the error', async () => {
    const { rerender } = render(<Markdown>{fence('graph TD\n  one')}</Markdown>)
    await settle()
    for (const body of ['graph TD\n  oops', 'graph TD\n  oops -', 'graph TD\n  oops --']) {
      rerender(<Markdown>{fence(body)}</Markdown>)
      await settle(100)
      expect(svgs().map((s) => s.textContent)).toEqual(['one'])
      expect(screen.queryByText(/Parse error/)).not.toBeInTheDocument()
    }
    expect(state.render).toHaveBeenCalledTimes(1)
    await settle()
    expect(screen.getByText(/Parse error/)).toBeInTheDocument()
    rerender(<Markdown>{fence('graph TD\n  two')}</Markdown>)
    expect(screen.queryByText(/Parse error/)).not.toBeInTheDocument()
    await settle()
    expect(svgs().map((s) => s.textContent)).toEqual(['two'])
  })

  // F-0761 crit. 8
  it('shows the code, not an error, while the first text is incomplete', async () => {
    const { container } = render(<Markdown>{fence('graph TD\n  oops')}</Markdown>)
    await settle(100)
    expect(screen.queryByText(/Parse error/)).not.toBeInTheDocument()
    expect(container.querySelector('pre code')).toHaveTextContent('oops')
  })

  // F-0761 crit. 8
  it('never lets a late render replace a newer one', async () => {
    let release = () => {}
    state.render.mockImplementationOnce(
      (id: string, source: string) => new Promise((resolve) => (release = () => resolve(draw(id, source)))),
    )
    const { rerender } = render(<Markdown>{fence('graph TD\n  old')}</Markdown>)
    await settle()
    rerender(<Markdown>{fence('graph TD\n  new')}</Markdown>)
    await settle()
    await act(async () => release())
    expect(svgs().map((s) => s.textContent)).toEqual(['new'])
  })

  // F-0761 crit. 4
  it('redraws when the theme changes', async () => {
    render(<Markdown>{fence('graph TD\n  A-->B')}</Markdown>)
    await settle()
    expect(state.initialize.mock.lastCall![0].theme).toBe('default')
    await act(async () => {
      document.documentElement.dataset.theme = 'dark'
    })
    expect(svgs()).toHaveLength(1) // the old drawing stays until the new one
    await settle()
    expect(state.render).toHaveBeenCalledTimes(2)
    expect(state.initialize.mock.lastCall![0].theme).toBe('dark')
  })
  // F-0761 crit. 5
  it('opens the diagram in a layer over the page, without repeating it, and gives the focus back', async () => {
    const { container } = render(<Markdown>{fence('graph TD\n  wide')}</Markdown>)
    await settle()
    const button = screen.getByRole('button', { name: 'Ampliar' })
    fireEvent.click(button)
    const dialog = container.querySelector('dialog')!
    expect(dialog.open).toBe(true)
    // One drawing in the page: its ids cannot repeat.
    expect(svgs()).toHaveLength(1)
    expect(dialog).toContainElement(svgs()[0])
    expect(svgs()[0].style.width).toBe('900px') // natural size, so it scrolls
    expect(svgs()[0].style.maxWidth).toBe('none')
    // Esc is the dialog's own: it closes and fires `close`.
    await act(async () => dialog.close())
    expect(container.querySelector('dialog')).toBeNull()
    expect(svgs()).toHaveLength(1)
    expect(svgs()[0].style.width).toBe('')
    expect(button).toHaveFocus()
  })

  // F-0761 crit. 5
  it('closes the layer by its button too', async () => {
    const { container } = render(<Markdown>{fence('graph TD\n  wide')}</Markdown>)
    await settle()
    fireEvent.click(screen.getByRole('button', { name: 'Ampliar' }))
    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Fechar' })))
    expect(container.querySelector('dialog')).toBeNull()
    expect(screen.getByRole('button', { name: 'Ampliar' })).toHaveFocus()
  })

  // F-0761 crit. 10
  it('names the diagram by its accTitle, or by a default text', async () => {
    render(
      <Markdown>{[fence('graph TD\n  accTitle: Login flow\n  A-->B'), fence('graph TD\n  C-->D')].join('\n\n')}</Markdown>,
    )
    await settle()
    expect(screen.getByRole('figure', { name: 'Login flow' })).toBeInTheDocument()
    expect(screen.getByRole('figure', { name: 'Diagrama' })).toBeInTheDocument()
    fireEvent.click(screen.getAllByRole('button', { name: 'Ampliar' })[0])
    expect(screen.getByRole('dialog', { name: 'Login flow' })).toBeInTheDocument()
  })
  // F-0761 crit. 8: a chunk of a chat answer rerenders the whole message.
  it('leaves the drawing alone on a rerender with the same source', async () => {
    const doc = fence('graph TD\n  A-->B')
    const { rerender } = render(<Markdown>{doc}</Markdown>)
    await settle()
    const before = svgs()[0]
    rerender(<Markdown>{doc + '\n\nmore text'}</Markdown>)
    expect(svgs()[0]).toBe(before)
  })

  // F-0761 crit. 5
  it('keeps Esc inside the layer', async () => {
    const onKey = vi.fn()
    window.addEventListener('keydown', onKey)
    const { container } = render(<Markdown>{fence('graph TD\n  wide')}</Markdown>)
    await settle()
    fireEvent.click(screen.getByRole('button', { name: 'Ampliar' }))
    fireEvent.keyDown(container.querySelector('dialog')!, { key: 'Escape' })
    expect(onKey).not.toHaveBeenCalled()
    fireEvent.keyDown(container.querySelector('dialog')!, { key: 'a' })
    expect(onKey).toHaveBeenCalledTimes(1)
    window.removeEventListener('keydown', onKey)
  })
})
