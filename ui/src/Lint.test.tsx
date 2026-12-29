import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Lint from './Lint'
import { fetchLintStatus } from './api'
import { I18nProvider } from './i18n'

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchLintStatus: vi.fn(async () => ({
    findings: [{ rule: 'broken-link', file: 'spec.md', detail: 'link quebrado para F-9999' }],
    stale: true,
  })),
}))

// Versão ao vivo controlável (F-0300): a tela re-busca quando ela muda.
const live = vi.hoisted(() => ({ version: 0 }))
vi.mock('./live', () => ({ useLiveVersion: () => live.version }))

beforeEach(() => {
  cleanup()
  localStorage.clear()
  live.version = 0
})

// F-0300: uma atualização que falha não apaga os achados — vira aviso com
// "Tentar de novo"; os dois valores da resposta (findings, stale) ficam.
describe('Lint — falha de carga (F-0300)', () => {
  it('mantém os achados e mostra o aviso quando a re-busca ao vivo falha', async () => {
    const { rerender } = render(<Lint />)
    expect(await screen.findByText('link quebrado para F-9999')).toBeInTheDocument()
    expect(screen.getByText('atualizando…')).toBeInTheDocument()

    vi.mocked(fetchLintStatus).mockRejectedValueOnce(new Error('HTTP 502'))
    live.version = 1
    rerender(<Lint />)
    const notice = await screen.findByRole('status')
    expect(notice).toHaveTextContent('Não foi possível atualizar: HTTP 502')
    expect(screen.getByText('link quebrado para F-9999')).toBeInTheDocument()
    expect(screen.getByText('atualizando…')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull())
    expect(screen.getByText('link quebrado para F-9999')).toBeInTheDocument()
  })

  it('oferece "Tentar de novo" na página de erro da primeira carga', async () => {
    vi.mocked(fetchLintStatus).mockRejectedValueOnce(new Error('offline'))
    render(<Lint />)
    expect(await screen.findByText('Erro ao rodar o lint: offline')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    expect(await screen.findByText('link quebrado para F-9999')).toBeInTheDocument()
  })
})

// F-0316 (P-0002): o total conta só o que bloqueia; o achado consultivo
// aparece, marcado como aviso, sem entrar na conta de problemas.
describe('Lint — achados consultivos (F-0316)', () => {
  it('conta só os bloqueantes e marca o consultivo como aviso', async () => {
    vi.mocked(fetchLintStatus).mockResolvedValueOnce({
      findings: [
        { rule: 'broken-link', file: 'spec.md', detail: 'link quebrado para F-9999' },
        { rule: 'wiki-source-unknown', file: 'content/wiki/project.md', detail: 'unknown source: F-0999', advisory: true },
        { rule: 'stale-pending', file: 'entities/pendings/P-0001.json', detail: 'pendência velha', advisory: true },
      ],
      stale: false,
    })
    render(<Lint />)
    expect(await screen.findByText('1 problema(s) · 2 aviso(s)')).toBeInTheDocument()
    expect(screen.getByText('pendência velha')).toBeInTheDocument()
    expect(screen.getByText('unknown source: F-0999').closest('li')).toHaveTextContent('aviso')
    expect(screen.getByText('link quebrado para F-9999').closest('li')).not.toHaveTextContent('aviso')
  })
})

// F-0385: a regra stale-decision tem rótulo próprio no painel de débitos.
describe('Lint — decisão parada (F-0385)', () => {
  it('rotula o achado stale-decision e o mostra como aviso', async () => {
    vi.mocked(fetchLintStatus).mockResolvedValueOnce({
      findings: [
        { rule: 'stale-decision', entity: 'D-0006', detail: 'every component (cli, ui) is also on the newer active D-0007', advisory: true },
      ],
      stale: false,
    })
    render(<Lint />)
    expect(await screen.findByText(/Decisão parada/)).toBeInTheDocument()
    expect(screen.getByText(/every component \(cli, ui\)/)).toBeInTheDocument()
  })
})

// The five rules app.ProjectLint adds to the backend-only pass (F-0793).
const FIVE = {
  'base-ref-not-in-force': ['Menção a regra de outra base que saiu de vigor', "Mention of a linked base's rule no longer in force"],
  'base-ref-not-found': ['Menção a id que a base não tem', 'Mention of an id the base does not have'],
  'base-not-checked': ['Base ligada não conferida', 'Linked base not checked'],
  'note-undelivered': ['Nota que nenhum agente recebeu', 'Note no agent received'],
  'dead-trigger': ['Gatilho morto (nenhum arquivo do projeto)', 'Dead trigger (no project file matches)'],
}

describe('Lint — the rules of ProjectLint (F-0793)', () => {
  // F-0793 crit. 3
  it.each([
    ['pt-BR', 0],
    ['en', 1],
  ])('names the five rules in %s', async (lang, i) => {
    localStorage.setItem('cerne-lang', lang)
    vi.mocked(fetchLintStatus).mockResolvedValueOnce({
      findings: Object.keys(FIVE).map((rule) => ({ rule, detail: rule, advisory: true })),
      stale: false,
    })
    render(
      <I18nProvider>
        <Lint />
      </I18nProvider>,
    )
    await screen.findByText('dead-trigger')
    for (const names of Object.values(FIVE)) {
      expect(screen.getByRole('heading', { level: 2, name: `${names[i]} 1` })).toBeInTheDocument()
    }
  })

  // F-0793 crit. 4: a muted line by the counts, above the list; on an empty page,
  // below the success box. Never a success box itself.
  it.each([
    ['pt-BR', [], 'O comando cerne lint confere também as regras que leem o código do projeto.', 'Nenhum problema encontrado.'],
    ['en', [], "The cerne lint command also checks the rules that read the project's code.", 'No problem found.'],
    ['pt-BR', [{ rule: 'broken-link', detail: 'x' }], 'O comando cerne lint confere também as regras que leem o código do projeto.', '1 problema(s)'],
    ['en', [{ rule: 'broken-link', detail: 'x' }], "The cerne lint command also checks the rules that read the project's code.", '1 problem(s)'],
  ])('says in %s what only cerne lint checks', async (lang, findings, sentence, above) => {
    localStorage.setItem('cerne-lang', lang)
    vi.mocked(fetchLintStatus).mockResolvedValueOnce({ findings, stale: false })
    render(
      <I18nProvider>
        <Lint />
      </I18nProvider>,
    )
    const code = await screen.findByText('cerne lint', { selector: 'code' })
    const line = code.closest('p')!
    expect(line).toHaveTextContent(sentence)
    expect(line).toHaveClass('counts')
    expect(line).not.toHaveClass('notice')
    expect(line.previousElementSibling).toHaveTextContent(above)
    for (const h of screen.queryAllByRole('heading', { level: 2 })) {
      expect(line.compareDocumentPosition(h) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    }
  })
})
