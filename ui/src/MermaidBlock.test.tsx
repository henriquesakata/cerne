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
})
