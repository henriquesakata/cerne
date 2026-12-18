import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import QuoteComment, { QUOTE_MAX_CHARS, buildQuote, elideSnippet } from './QuoteComment'

beforeEach(() => {
  cleanup()
  window.getSelection()?.removeAllRanges()
})

// selectDom monta uma seleção real no jsdom entre dois nós de texto — é assim
// que o usuário atravessa nós inline (<strong>, <code>, <a>).
function selectDom(start: Node, startOffset: number, end: Node, endOffset: number) {
  const range = document.createRange()
  range.setStart(start, startOffset)
  range.setEnd(end, endOffset)
  const sel = window.getSelection()!
  sel.removeAllRanges()
  sel.addRange(range)
}

function selectInTextarea(el: HTMLTextAreaElement, start: number, end: number) {
  el.focus()
  el.setSelectionRange(start, end)
}

describe('elideSnippet (F-0250 critério 6)', () => {
  it('mantém trecho curto intacto, normalizando espaço', () => {
    expect(elideSnippet('  o critério   5\nmistura duas coisas ')).toBe('o critério 5 mistura duas coisas')
  })

  it('elide o meio preservando as duas pontas', () => {
    const long = 'INICIO' + 'x'.repeat(QUOTE_MAX_CHARS * 2) + 'FIM'
    const out = elideSnippet(long)
    expect(out.length).toBeLessThanOrEqual(QUOTE_MAX_CHARS)
    expect(out.startsWith('INICIO')).toBe(true)
    expect(out.endsWith('FIM')).toBe(true)
    expect(out).toContain('…')
  })
})

describe('buildQuote (F-0250 critério 2)', () => {
  it('cita o trecho como blockquote e emenda o comentário', () => {
    expect(buildQuote('o critério 5', 'mistura duas coisas  ')).toBe(
      '> o critério 5\n\nmistura duas coisas\n\n',
    )
  })
})

describe('QuoteComment (F-0250)', () => {
  it('critério 1/2: seleção no card abre o popover e confirmar injeta citação+comentário', () => {
    const onQuote = vi.fn()
    render(
      <QuoteComment onQuote={onQuote}>
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    const p = screen.getByText(/mistura duas coisas/)
    expect(screen.queryByRole('button', { name: /comentar/i })).not.toBeInTheDocument()

    selectDom(p.firstChild!, 0, p.firstChild!, 12)
    fireEvent.mouseUp(p)

    const input = screen.getByPlaceholderText(/ajustar/i)
    fireEvent.change(input, { target: { value: 'separar em dois critérios' } })
    fireEvent.click(screen.getByRole('button', { name: /^comentar$/i }))

    expect(onQuote.mock.calls[0][0]).toBe('> o critério 5\n\nseparar em dois critérios\n\n')
    expect(screen.queryByPlaceholderText(/ajustar/i)).not.toBeInTheDocument()
  })

  it('critério 5: seleção atravessando nós inline cita o texto visível, sem markup', () => {
    const onQuote = vi.fn()
    const { container } = render(
      <QuoteComment onQuote={onQuote}>
        <p>
          o critério <strong>5</strong> mistura
        </p>
      </QuoteComment>,
    )
    const p = container.querySelector('p')!
    selectDom(p.firstChild!, 0, p.lastChild!, 8)
    fireEvent.mouseUp(p)

    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'ajuste' } })
    fireEvent.click(screen.getByRole('button', { name: /^comentar$/i }))

    expect(onQuote.mock.calls[0][0]).toBe('> o critério 5 mistura\n\najuste\n\n')
  })

  it('critério 1: seleção dentro de textarea do card também abre o popover', () => {
    const onQuote = vi.fn()
    render(
      <QuoteComment onQuote={onQuote}>
        <textarea defaultValue={'## Problema\nFalta exportação.'} />
      </QuoteComment>,
    )
    const ta = screen.getByRole('textbox') as HTMLTextAreaElement
    selectInTextarea(ta, 12, 30)
    fireEvent.mouseUp(ta)

    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'vago' } })
    fireEvent.click(screen.getByRole('button', { name: /^comentar$/i }))

    expect(onQuote.mock.calls[0][0]).toBe('> Falta exportação.\n\nvago\n\n')
  })

  it('critério 9: Esc descarta o popover sem tocar no compositor', () => {
    const onQuote = vi.fn()
    render(
      <QuoteComment onQuote={onQuote}>
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    const p = screen.getByText(/mistura duas coisas/)
    selectDom(p.firstChild!, 0, p.firstChild!, 12)
    fireEvent.mouseUp(p)
    expect(screen.getByPlaceholderText(/ajustar/i)).toBeInTheDocument()

    fireEvent.keyDown(document, { key: 'Escape' })

    expect(screen.queryByPlaceholderText(/ajustar/i)).not.toBeInTheDocument()
    expect(onQuote).not.toHaveBeenCalled()
  })

  it('critério 9: clique fora descarta o popover sem chamar onQuote', () => {
    const onQuote = vi.fn()
    render(
      <QuoteComment onQuote={onQuote}>
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    const p = screen.getByText(/mistura duas coisas/)
    selectDom(p.firstChild!, 0, p.firstChild!, 12)
    fireEvent.mouseUp(p)

    fireEvent.mouseDown(document.body)

    expect(screen.queryByPlaceholderText(/ajustar/i)).not.toBeInTheDocument()
    expect(onQuote).not.toHaveBeenCalled()
  })

  it('seleção vazia (clique simples) não abre popover', () => {
    render(
      <QuoteComment onQuote={vi.fn()}>
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    fireEvent.mouseUp(screen.getByText(/mistura duas coisas/))
    expect(screen.queryByPlaceholderText(/ajustar/i)).not.toBeInTheDocument()
  })

  it('critério 3: dois comentários acumulam no compositor, na ordem em que foram criados', () => {
    const quotes: string[] = []
    render(
      <QuoteComment onQuote={(q) => void quotes.push(q)}>
        <p>primeiro trecho e segundo trecho</p>
      </QuoteComment>,
    )
    const p = screen.getByText(/primeiro trecho/)

    selectDom(p.firstChild!, 0, p.firstChild!, 16)
    fireEvent.mouseUp(p)
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'um' } })
    fireEvent.click(screen.getByRole('button', { name: /^comentar$/i }))

    selectDom(p.firstChild!, 18, p.firstChild!, 32)
    fireEvent.mouseUp(p)
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'dois' } })
    fireEvent.click(screen.getByRole('button', { name: /^comentar$/i }))

    expect(quotes).toEqual(['> primeiro trecho\n\num\n\n', '> segundo trecho\n\ndois\n\n'])
  })

  it('comentário vazio não confirma — o botão fica desabilitado', () => {
    const onQuote = vi.fn()
    render(
      <QuoteComment onQuote={onQuote}>
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    const p = screen.getByText(/mistura duas coisas/)
    selectDom(p.firstChild!, 0, p.firstChild!, 12)
    fireEvent.mouseUp(p)

    const confirm = screen.getByRole('button', { name: /^comentar$/i })
    expect(confirm).toBeDisabled()
    fireEvent.click(confirm)
    expect(onQuote).not.toHaveBeenCalled()
  })
})

// F-0613: the same box sends a change request straight from the card's page.
describe('QuoteComment envio direto (F-0613)', () => {
  const open = (text = 'o critério 5 mistura duas coisas') => {
    const p = screen.getByText(text)
    selectDom(p.firstChild!, 0, p.firstChild!, 12)
    fireEvent.mouseUp(p)
  }

  // F-0613 crit. 1, crit. 3
  it('mostra a linha de destino e o rótulo do botão que a página passa', () => {
    render(
      <QuoteComment onQuote={vi.fn()} note="Vai para: sessão X" confirmLabel="Enviar">
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    open()
    expect(screen.getByRole('dialog')).toHaveTextContent('Vai para: sessão X')
    expect(screen.getByRole('button', { name: 'Enviar' })).toBeInTheDocument()
  })

  // F-0613 crit. 2
  it('fecha só quando o envio volta bem', async () => {
    let done!: () => void
    const onQuote = vi.fn((_q: string) => new Promise<void>((r) => (done = r)))
    render(
      <QuoteComment onQuote={onQuote} confirmLabel="Enviar">
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    open()
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'dividir' } })
    fireEvent.click(screen.getByRole('button', { name: 'Enviar' }))
    expect(onQuote.mock.calls[0][0]).toBe('> o critério 5\n\ndividir\n\n')
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Enviar' })).toBeDisabled()
    done()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  // F-0613 crit. 5
  it('durante o envio, Esc, clique fora e Cancelar não fecham a caixa', async () => {
    let done!: () => void
    render(
      <QuoteComment onQuote={() => new Promise<void>((r) => (done = r))} confirmLabel="Enviar">
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    open()
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'dividir' } })
    fireEvent.click(screen.getByRole('button', { name: 'Enviar' }))
    fireEvent.keyDown(document, { key: 'Escape' })
    fireEvent.mouseDown(document.body)
    expect(screen.getByRole('button', { name: /cancelar/i })).toBeDisabled()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    done()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  // F-0613 crit. 4
  it('um erro antigo não reaparece na próxima seleção', async () => {
    render(
      <QuoteComment onQuote={async () => Promise.reject(new Error('canal fora do ar'))} confirmLabel="Enviar">
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    open()
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'dividir' } })
    fireEvent.click(screen.getByRole('button', { name: 'Enviar' }))
    await screen.findByRole('alert')
    // A new selection starts with a press outside the box, which closes it.
    fireEvent.mouseDown(document.body)
    open()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  // F-0613 crit. 2
  it('um envio que volta com texto mostra esse texto no lugar do formulário', async () => {
    const onQuote = vi.fn(async () => 'Pedido enviado para X.')
    render(
      <QuoteComment onQuote={onQuote} confirmLabel="Enviar">
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    open()
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'dividir' } })
    fireEvent.click(screen.getByRole('button', { name: 'Enviar' }))
    expect(onQuote).toHaveBeenCalledWith('> o critério 5\n\ndividir\n\n', 'o critério 5', 'dividir')
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Pedido enviado para X.'))
    expect(screen.queryByPlaceholderText(/ajustar/i)).not.toBeInTheDocument()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  // B-0130: React commits the outcome, then runs useEffect in a Scheduler task
  // of its own. When the commit outlasts the Scheduler's 5 ms slice (a loaded
  // CI runner), an Esc lands before the effect attaches its listener. A clock
  // that jumps 10 ms per read makes React yield there every time; the Esc is
  // pressed as the outcome reaches the DOM.
  it('Esc pressionado assim que o resultado aparece fecha a caixa', async () => {
    let resolve!: (outcome: string) => void
    render(
      <QuoteComment onQuote={() => new Promise<string>((r) => (resolve = r))} confirmLabel="Enviar">
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    open()
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'dividir' } })
    fireEvent.click(screen.getByRole('button', { name: 'Enviar' }))
    let now = performance.now()
    const clock = vi.spyOn(performance, 'now').mockImplementation(() => (now += 10))
    let pressed = false
    const watch = new MutationObserver(() => {
      if (pressed || !screen.queryByRole('status')) return
      pressed = true
      fireEvent.keyDown(document, { key: 'Escape' })
    })
    watch.observe(document.body, { childList: true, subtree: true, characterData: true })
    try {
      resolve('Pedido enviado para X.')
      await waitFor(() => expect(pressed).toBe(true))
    } finally {
      watch.disconnect()
      clock.mockRestore()
    }
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  // F-0613 crit. 4
  it('falha no envio mantém a caixa com o pedido e mostra o erro', async () => {
    const onQuote = vi.fn(async () => {
      throw new Error('canal fora do ar')
    })
    render(
      <QuoteComment onQuote={onQuote} confirmLabel="Enviar">
        <p>o critério 5 mistura duas coisas</p>
      </QuoteComment>,
    )
    open()
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'dividir' } })
    fireEvent.keyDown(screen.getByPlaceholderText(/ajustar/i), { key: 'Enter' })
    expect(await screen.findByRole('alert')).toHaveTextContent('canal fora do ar')
    expect(screen.getByPlaceholderText(/ajustar/i)).toHaveValue('dividir')
    expect(screen.getByRole('button', { name: 'Enviar' })).toBeEnabled()
  })

  // F-0613 crit. 7
  it('fromFields={false}: seleção dentro de campo não abre a caixa', () => {
    render(
      <QuoteComment onQuote={vi.fn()} fromFields={false}>
        <textarea defaultValue={'## Problema\nFalta exportação.'} />
      </QuoteComment>,
    )
    const ta = screen.getByRole('textbox') as HTMLTextAreaElement
    selectInTextarea(ta, 12, 30)
    fireEvent.mouseUp(ta)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
