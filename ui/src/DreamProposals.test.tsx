import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import DreamProposals from './DreamProposals'
import { I18nProvider } from './i18n'
import { decideDream, fetchDreamProposals, type DreamProposal } from './api'

const base: DreamProposal = {
  n: 1, kind: 'supersede', scope: 'project', target: 'N-0007', text: 'Run go test.', reason: 'the sessions use go test',
  count: 3, sessions: ['sess-a', 'sess-b', 'sess-c'], current: 'Run make test.',
  excerpts: [{ session: 'sess-a', text: 'always run go test' }, { session: 'sess-b', text: 'never make test' }],
}
const personal: DreamProposal = { ...base, n: 1, kind: 'new', scope: 'personal', target: undefined, text: 'Answer in Portuguese.', current: '', excerpts: [{ session: 'sess-c', text: 'em português' }] }
const instruction: DreamProposal = { ...base, n: 2, kind: 'instruction', target: 'AGENTS.md', line: 'Run `make test`.', text: 'Run `go test ./...`.', current: 'Run `make test`.' }

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchDreamProposals: vi.fn(),
  decideDream: vi.fn(),
}))

beforeEach(() => {
  cleanup()
  localStorage.clear()
  vi.mocked(fetchDreamProposals).mockReset()
  vi.mocked(decideDream).mockReset()
})

const renderIn = (lang: 'pt-BR' | 'en') => {
  localStorage.setItem('cerne-lang', lang)
  return render(<I18nProvider><DreamProposals /></I18nProvider>)
}

// F-0618 crit. 9
describe('DreamProposals', () => {
  it('shows nothing without an open proposal, or when the route is not there', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce([])
    const { container } = renderIn('pt-BR')
    await waitFor(() => expect(fetchDreamProposals).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
    cleanup()
    vi.mocked(fetchDreamProposals).mockRejectedValueOnce(new Error('HTTP 404'))
    const again = renderIn('pt-BR')
    await waitFor(() => expect(fetchDreamProposals).toHaveBeenCalledTimes(2))
    expect(again.container).toBeEmptyDOMElement()
  })

  it('in pt-BR: kind, scope, count, excerpts with their session, the proposal beside the current text, the buttons', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue([base, personal, instruction])
    renderIn('pt-BR')
    expect(await screen.findByRole('heading', { name: /Propostas da passada pelas sessões \(3\)/ })).toBeInTheDocument()
    const first = screen.getByTestId('dream-1')
    expect(within(first).getByText('Substituição')).toBeInTheDocument()
    expect(within(first).getByText('em 3 sessões')).toBeInTheDocument()
    expect(within(first).getByText('sess-a')).toBeInTheDocument()
    expect(within(first).getByText('always run go test')).toBeInTheDocument()
    expect(within(first).getByText('Run go test.')).toBeInTheDocument() // proposed
    expect(within(first).getByText('Run make test.')).toBeInTheDocument() // current
    expect(within(first).getByRole('button', { name: 'Aceitar' })).toBeInTheDocument()
    expect(within(first).getByRole('button', { name: 'Rejeitar' })).toBeInTheDocument()
    expect(within(screen.getByTestId('dream-p1')).getByText(/só desta máquina/i)).toBeInTheDocument()
    expect(within(screen.getByTestId('dream-2')).getByText('Linha atual do arquivo')).toBeInTheDocument()
    expect(within(screen.getByTestId('dream-2')).getByText('AGENTS.md')).toBeInTheDocument()
  })

  it('in English', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue([personal])
    renderIn('en')
    expect(await screen.findByRole('heading', { name: /Proposals from the session pass \(1\)/ })).toBeInTheDocument()
    const card = screen.getByTestId('dream-p1')
    expect(within(card).getByText('in 3 sessions')).toBeInTheDocument()
    expect(within(card).getByText(/this machine only/i)).toBeInTheDocument()
    expect(within(card).getByRole('button', { name: 'Accept' })).toBeInTheDocument()
    expect(within(card).getByRole('button', { name: 'Reject' })).toBeInTheDocument()
  })

  it('accept sends the reference (p1 for the personal queue), shows what it did and reloads; reject too', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce([instruction, personal]).mockResolvedValueOnce([personal]).mockResolvedValue([])
    vi.mocked(decideDream)
      .mockResolvedValueOnce({ ok: true, id: '', diff: '-Run `make test`.\n+Run `go test ./...`.', memory_dir: '' })
      .mockResolvedValueOnce({ ok: true, id: '', diff: '', memory_dir: '' })
    renderIn('pt-BR')
    fireEvent.click(await within(await screen.findByTestId('dream-2')).findByRole('button', { name: 'Aceitar' }))
    await waitFor(() => expect(decideDream).toHaveBeenCalledWith('2', 'accept'))
    expect(await screen.findByText(/nada foi commitado/i)).toBeInTheDocument()
    expect(screen.getByText(/\+Run `go test \.\/\.\.\.`\./)).toBeInTheDocument()
    fireEvent.click(within(screen.getByTestId('dream-p1')).getByRole('button', { name: 'Rejeitar' }))
    await waitFor(() => expect(decideDream).toHaveBeenCalledWith('p1', 'reject'))
  })

  it('a refusal shows as an alert and keeps the proposal', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue([instruction])
    vi.mocked(decideDream).mockResolvedValue({ ok: false, error: 'the quoted line is no longer in the instruction file' })
    renderIn('en')
    fireEvent.click(await screen.findByRole('button', { name: 'Accept' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('the quoted line is no longer')
    expect(screen.getByTestId('dream-2')).toBeInTheDocument()
  })

  // F-0632 crit. 5
  it('shows a PR excerpt with the link of its comment, and a session excerpt without one', async () => {
    const withPR: DreamProposal = {
      ...base,
      excerpts: [
        { session: 'sess-a', text: 'always run go test' },
        { session: 'pr:12', text: 'wrap the error with %w', url: 'https://github.com/o/r/pull/12#discussion_r1' },
      ],
    }
    vi.mocked(fetchDreamProposals).mockResolvedValue([withPR])
    renderIn('en')
    const card = await screen.findByTestId('dream-1')
    const link = within(card).getByRole('link', { name: 'pr:12' })
    expect(link).toHaveAttribute('href', 'https://github.com/o/r/pull/12#discussion_r1')
    expect(link).toHaveAttribute('rel', expect.stringContaining('noreferrer'))
    expect(within(card).getByText('wrap the error with %w')).toBeInTheDocument()
    expect(within(card).queryByRole('link', { name: 'sess-a' })).not.toBeInTheDocument()
  })

  // F-0633 crit. 3
  it('shows the anonymous id of the machine on an excerpt from another machine, and none on a local one', async () => {
    const remote: DreamProposal = {
      ...base,
      excerpts: [
        { session: 'sess-a', text: 'always run go test' },
        { session: 'sess-far', text: 'never make test', machine: 'm-1a2b3c4d' },
      ],
    }
    vi.mocked(fetchDreamProposals).mockResolvedValue([remote])
    renderIn('en')
    const card = await screen.findByTestId('dream-1')
    expect(within(card).getByText('m-1a2b3c4d')).toBeInTheDocument()
    expect(within(card).getAllByText(/^m-/)).toHaveLength(1)
    expect(within(card).getByText('m-1a2b3c4d').closest('li')).toHaveTextContent('Session sess-far · machine m-1a2b3c4d')
  })

  // F-0632 crit. 5
  it('renders a link only for an http or https URL', async () => {
    const bad: DreamProposal = { ...base, excerpts: [{ session: 'pr:12', text: 'wrap it', url: 'javascript:alert(1)' }] }
    vi.mocked(fetchDreamProposals).mockResolvedValue([bad])
    renderIn('en')
    const card = await screen.findByTestId('dream-1')
    expect(within(card).queryByRole('link')).not.toBeInTheDocument()
    expect(within(card).getByText('pr:12')).toBeInTheDocument()
  })

  // F-0632 crit. 5
  it('splits the count by kind when PRs are among the sources', async () => {
    const mixed: DreamProposal = { ...base, count: 3, sessions: ['pr:1', 'pr:2', 'sess-a'] }
    vi.mocked(fetchDreamProposals).mockResolvedValue([mixed])
    renderIn('en')
    expect(await screen.findByText('in 3 sources (1 session, 2 PRs)')).toBeInTheDocument()
    cleanup()
    renderIn('pt-BR')
    expect(await screen.findByText('em 3 fontes (1 sessão, 2 PRs)')).toBeInTheDocument()
  })

  // F-0698 crit. 8
  it('counts the sources by kind with cards among them, in both languages', async () => {
    const mixed: DreamProposal = { ...base, count: 4, sessions: ['pr:1', 'card:F-0001', 'card:F-0002', 'sess-a'] }
    vi.mocked(fetchDreamProposals).mockResolvedValue([mixed])
    renderIn('en')
    expect(await screen.findByText('in 4 sources (1 session, 1 PR, 2 cards)')).toBeInTheDocument()
    cleanup()
    renderIn('pt-BR')
    expect(await screen.findByText('em 4 fontes (1 sessão, 1 PR, 2 cards)')).toBeInTheDocument()
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue([{ ...base, count: 3, sessions: ['card:F-0001', 'card:F-0002', 'sess-a'] }])
    renderIn('en')
    expect(await screen.findByText('in 3 sources (1 session, 2 cards)')).toBeInTheDocument()
    cleanup()
    // a source kind with no source is left out, and one card is singular
    vi.mocked(fetchDreamProposals).mockResolvedValue([{ ...base, count: 3, sessions: ['card:F-0001', 'card:F-0002', 'pr:7'] }])
    renderIn('pt-BR')
    expect(await screen.findByText('em 3 fontes (1 PR, 2 cards)')).toBeInTheDocument()
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue([{ ...base, count: 2, sessions: ['card:F-0001', 'sess-a'] }])
    renderIn('pt-BR')
    expect(await screen.findByText('em 2 fontes (1 sessão, 1 card)')).toBeInTheDocument()
  })

  // F-0698 crit. 8
  it('labels a card excerpt as a card, with its id linked to the card page', async () => {
    const withCard: DreamProposal = {
      ...base,
      excerpts: [{ session: 'sess-a', text: 'always run go test' }, { session: 'card:F-0012', text: 'wrap the error with %w' }],
    }
    vi.mocked(fetchDreamProposals).mockResolvedValue([withCard])
    renderIn('en')
    const card = await screen.findByTestId('dream-1')
    const link = within(card).getByRole('link', { name: 'F-0012' })
    expect(link).toHaveAttribute('href', '#/f/F-0012')
    expect(link.closest('li')).toHaveTextContent('Card F-0012: wrap the error with %w')
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue([withCard])
    renderIn('pt-BR')
    expect((await screen.findByRole('link', { name: 'F-0012' })).closest('li')).toHaveTextContent('Card F-0012: wrap the error with %w')
  })
})
