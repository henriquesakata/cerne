import { useEffect, useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Dreaming from './Dreaming'
import { DreamQueueProvider } from './dreamQueue'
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

// The live version, moved by hand: a decision made in the terminal advances it.
const live = vi.hoisted(() => ({ activePid: 'a', version: 0, projects: [{ pid: 'a', dream: true }] }))
vi.mock('./live', () => ({ useProjects: () => live, useLiveVersion: () => live.version }))

beforeEach(() => {
  cleanup()
  live.version = 0
  history.replaceState(null, '', '#/notes/dreaming')
  localStorage.clear()
  vi.mocked(fetchDreamProposals).mockReset()
  vi.mocked(decideDream).mockReset()
})

// Screen follows the address the way App does.
function Screen() {
  const [hash, setHash] = useState(window.location.hash)
  useEffect(() => {
    const on = () => setHash(window.location.hash)
    window.addEventListener('hashchange', on)
    return () => window.removeEventListener('hashchange', on)
  }, [])
  return <Dreaming hash={hash} />
}
const ui = () => <I18nProvider><DreamQueueProvider><Screen /></DreamQueueProvider></I18nProvider>
const open = (lang: 'pt-BR' | 'en', ref = '') => {
  localStorage.setItem('cerne-lang', lang)
  history.replaceState(null, '', ref ? `#/notes/dreaming/${ref}` : '#/notes/dreaming')
  return render(ui())
}
const panel = () => screen.findByRole('region', { name: /Proposta escolhida|Chosen proposal/ })
const rows = () => within(screen.getByRole('region', { name: /para decidir|to decide/ })).queryAllByRole('link').filter((a) => a.classList.contains('dreaming-row'))
const errata: DreamProposal = { ...base, n: 3, kind: 'errata', target: 'N-0014', target_title: 'Gates humanos', text: 'O merge também é humano.' }

describe('Dreaming', () => {
  // F-0723 crit. 12, F-0723 crit. 13
  it('says what dreaming is and lists one summary line per open proposal', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue([
      { ...base, title: 'Rodar os testes' },
      errata,
      { ...base, n: 4, kind: 'merge', target: 'N-0001,N-0002', target_title: 'Primeira' },
      { ...base, n: 5, kind: 'retire', target: 'N-0099' },
      instruction,
      { ...personal, text: '# Responder em português\n\nSempre.' },
    ])
    open('pt-BR')
    await screen.findByText('Rodar os testes')
    expect(screen.getByRole('heading', { level: 1, name: 'Dreaming' })).toBeInTheDocument()
    expect(screen.getByText(/passada do cerne pelas sessões recentes.*Nada muda até você aceitar/)).toBeInTheDocument()
    expect(rows().map((r) => r.textContent)).toEqual([
      'Substituição · em 3 sessõesRodar os testes',
      'Errata · em 3 sessõesN-0014 Gates humanos',
      'Fusão · em 3 sessõesN-0001, N-0002 Primeira',
      'Aposentadoria · em 3 sessõesN-0099 ',
      'Instrução desatualizada · em 3 sessõesAGENTS.md ',
      'Nota nova · em 3 sessões · só desta máquinaResponder em português',
    ])
    expect(screen.queryByText('always run go test')).not.toBeInTheDocument() // the body waits for the choice
    expect(screen.queryByRole('button', { name: 'Aceitar' })).not.toBeInTheDocument()
  })

  // F-0723 crit. 14
  it('opens the chosen line in the panel, marks it and puts it in the address', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue([base, instruction, personal])
    open('pt-BR')
    await screen.findByText('N-0007')
    fireEvent.click(rows()[0])
    await waitFor(() => expect(window.location.hash).toBe('#/notes/dreaming/1'))
    const p = await panel()
    for (const text of ['Run go test.', 'Run make test.', 'the sessions use go test', 'always run go test', 'sess-a']) {
      expect(within(p).getByText(text)).toBeInTheDocument()
    }
    expect(rows().map((r) => r.getAttribute('aria-current'))).toEqual(['true', null, null])
    // the buttons live in the header that stays in sight
    expect(within(p).getByRole('button', { name: 'Aceitar' }).closest('.dreaming-panel-head')).not.toBeNull()
    expect(within(p).getByRole('button', { name: 'Rejeitar' })).toBeInTheDocument()
    // F-0723 crit. 17: the keyboard follows what was opened
    await waitFor(() => expect(within(p).getByRole('heading', { level: 2 })).toHaveFocus())
    fireEvent.click(rows()[1])
    expect(await within(p).findByText('Linha atual do arquivo')).toBeInTheDocument()
    fireEvent.click(rows()[2])
    expect(await within(p).findByText(/não vai para o backend/)).toBeInTheDocument()
  })

  // F-0723 crit. 14, F-0723 crit. 17
  it('opens a proposal by its address, and going back returns the focus to its line', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue([base, personal])
    open('en', 'p1')
    const p = await panel()
    expect(within(p).getByText('em português')).toBeInTheDocument()
    fireEvent.click(within(p).getByRole('link', { name: /All proposals/ }))
    expect(await screen.findByText(/Choose a proposal/)).toBeInTheDocument()
    expect(rows()[1]).toHaveFocus()
  })

  // F-0723 crit. 3, F-0723 crit. 15
  it('accepting drops the line, says what changed and offers the next one in order', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce([base, instruction, errata]).mockResolvedValue([base, errata])
    vi.mocked(decideDream).mockResolvedValue({ ok: true, id: '', diff: '-Run `make test`.\n+Run `go test ./...`.', memory_dir: '' })
    open('pt-BR', '2')
    fireEvent.click(await screen.findByRole('button', { name: 'Aceitar' }))
    await waitFor(() => expect(decideDream).toHaveBeenCalledWith('2', 'accept'))
    const p = await panel()
    expect(await within(p).findByText(/nada foi commitado/i)).toBeInTheDocument()
    expect(within(p).getByText(/\+Run `go test \.\/\.\.\.`\./)).toBeInTheDocument()
    expect(rows()).toHaveLength(2)
    await waitFor(() => expect(fetchDreamProposals).toHaveBeenCalledTimes(2)) // every count follows
    expect(within(p).getByRole('heading', { level: 2 })).toHaveFocus()
    fireEvent.click(within(p).getByRole('link', { name: /N-0014 Gates humanos/ }))
    expect(await within(p).findByRole('button', { name: 'Aceitar' })).toBeEnabled()
    expect(window.location.hash).toBe('#/notes/dreaming/3')
  })

  // F-0723 crit. 15
  it('a personal proposal keeps its text after the decision, and a note links to what it became', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce([errata, personal]).mockResolvedValueOnce([errata]).mockResolvedValue([])
    vi.mocked(decideDream)
      .mockResolvedValueOnce({ ok: true, id: '', diff: '', memory_dir: '/mem' })
      .mockResolvedValueOnce({ ok: true, id: 'N-0014', diff: '', memory_dir: '' })
    open('en', 'p1')
    fireEvent.click(await screen.findByRole('button', { name: 'Accept' }))
    const p = await panel()
    expect(await within(p).findByText(/No note was created/)).toBeInTheDocument()
    expect(within(p).getByRole('status')).toHaveTextContent('Answer in Portuguese.')
    expect(within(p).getByText('Memory folder: /mem')).toBeInTheDocument()
    // the last of the list: the next one is the first still open
    fireEvent.click(within(p).getByRole('link', { name: /N-0014/ }))
    fireEvent.click(await within(p).findByRole('button', { name: 'Accept' }))
    expect(await within(p).findByRole('link', { name: 'N-0014' })).toHaveAttribute('href', '#/n/N-0014')
  })

  // F-0723 crit. 15, F-0723 crit. 16
  it('the last decision keeps its result beside the empty list', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce([personal]).mockResolvedValue([])
    vi.mocked(decideDream).mockResolvedValue({ ok: true, id: '', diff: '', memory_dir: '' })
    open('en', 'p1')
    fireEvent.click(await screen.findByRole('button', { name: 'Reject' }))
    await waitFor(() => expect(decideDream).toHaveBeenCalledWith('p1', 'reject'))
    expect(await screen.findByText('Rejected.')).toBeInTheDocument()
    expect(screen.getByText('Nothing to decide.')).toBeInTheDocument()
    expect(screen.queryByText('Next:')).not.toBeInTheDocument()
  })

  // F-0723 crit. 15
  it('a refusal shows as an alert and keeps the proposal, and does not follow to the next one', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue([instruction, errata])
    vi.mocked(decideDream).mockResolvedValue({ ok: false, error: 'the quoted line is no longer in the instruction file' })
    open('en', '2')
    fireEvent.click(await screen.findByRole('button', { name: 'Accept' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('the quoted line is no longer')
    expect(rows()).toHaveLength(2)
    fireEvent.click(rows()[1])
    expect(await screen.findByRole('heading', { level: 2, name: /N-0014/ })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  // F-0723 crit. 15, F-0723 crit. 18: the server commits before it answers, so
  // the queue may drop the proposal while the decision is still on its way.
  it('a decision on its way keeps the proposal, its focus and its lock, whatever the queue says', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce([base, errata]).mockResolvedValueOnce([errata]).mockResolvedValue([base, errata])
    let answer: (r: { ok: false; error: string }) => void = () => {}
    vi.mocked(decideDream).mockReturnValue(new Promise((r) => { answer = r }))
    const view = open('en', '1')
    const accept = await screen.findByRole('button', { name: 'Accept' })
    accept.focus()
    fireEvent.click(accept)
    live.version = 1
    view.rerender(ui())
    await waitFor(() => expect(rows()).toHaveLength(1))
    expect(screen.queryByText(/no longer open/)).not.toBeInTheDocument()
    expect(accept).toHaveFocus()
    // another line and back: still locked, one request only
    fireEvent.click(rows()[0])
    await screen.findByRole('heading', { level: 2, name: /N-0014/ })
    act(() => { window.location.hash = '#/notes/dreaming/1'; window.dispatchEvent(new HashChangeEvent('hashchange')) })
    const again = await screen.findByRole('button', { name: 'Accept' })
    expect(again).toHaveAttribute('aria-disabled', 'true')
    fireEvent.click(again)
    fireEvent.click(screen.getByRole('button', { name: 'Reject' }))
    expect(decideDream).toHaveBeenCalledTimes(1)
    await act(async () => answer({ ok: false, error: 'the push was refused' }))
    expect(screen.getByRole('alert')).toHaveTextContent('the push was refused')
    await waitFor(() => expect(rows()).toHaveLength(2)) // what the server kept
    expect(screen.getByRole('button', { name: 'Accept' })).not.toHaveAttribute('aria-disabled')
  })

  // F-0723 crit. 14
  it('opens each proposal at its top', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue([base, errata])
    open('en', '1')
    const p = await panel()
    p.scrollTop = 300
    fireEvent.click(rows()[1])
    await within(p).findByRole('heading', { level: 2, name: /N-0014/ })
    expect(p.scrollTop).toBe(0)
  })

  // F-0723 crit. 16
  it('an empty queue says how to run the pass and where its key is', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue([])
    open('pt-BR')
    expect(await screen.findByText('Nada para decidir.')).toBeInTheDocument()
    expect(screen.getByText('cerne dream')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Configurações › IA' })).toHaveAttribute('href', '#/settings/ai')
  })

  // F-0723 crit. 18
  it.each(['99', 'x', 'p1', '%E0%A4%A'])('an address of no open proposal (%s) says so and leads to the list', async (ref) => {
    vi.mocked(fetchDreamProposals).mockResolvedValue([base])
    open('en', ref)
    const p = await panel()
    expect(within(p).getByRole('heading', { level: 2 })).toHaveTextContent(`Proposal ${ref} is no longer open`)
    expect(within(p).getByRole('link', { name: 'See the open proposals' })).toHaveAttribute('href', '#/notes/dreaming')
  })

  // F-0723 crit. 18
  it('waits for the list before saying a proposal is gone, and follows a decision made elsewhere', async () => {
    let land = (_: DreamProposal[]) => {}
    vi.mocked(fetchDreamProposals).mockReturnValueOnce(new Promise((r) => { land = r })).mockResolvedValue([errata])
    const { rerender } = open('en', '1')
    expect(screen.queryByText(/no longer open/)).not.toBeInTheDocument()
    await act(async () => land([base, errata]))
    expect(screen.getByRole('button', { name: 'Accept' })).toBeInTheDocument()
    live.version = 1 // accepted in the terminal
    rerender(ui())
    expect(await screen.findByText('Proposal 1 is no longer open')).toBeInTheDocument()
    expect(rows()).toHaveLength(1)
  })

  it('a list that cannot be read says so, with a retry, instead of an empty queue', async () => {
    vi.mocked(fetchDreamProposals).mockRejectedValue(new Error('HTTP 500'))
    open('en')
    expect(await screen.findByText('Could not read the proposals: HTTP 500')).toBeInTheDocument()
    expect(screen.queryByText('Nothing to decide.')).not.toBeInTheDocument()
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
    open('en', '1')
    const card = await panel()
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
    open('en', '1')
    const card = await panel()
    expect(within(card).getByText('m-1a2b3c4d')).toBeInTheDocument()
    expect(within(card).getAllByText(/^m-/)).toHaveLength(1)
    expect(within(card).getByText('m-1a2b3c4d').closest('li')).toHaveTextContent('Session sess-far · machine m-1a2b3c4d')
  })

  // F-0632 crit. 5
  it('renders a link only for an http or https URL', async () => {
    const bad: DreamProposal = { ...base, excerpts: [{ session: 'pr:12', text: 'wrap it', url: 'javascript:alert(1)' }] }
    vi.mocked(fetchDreamProposals).mockResolvedValue([bad])
    open('en', '1')
    const card = await panel()
    expect(within(card).getAllByRole('link').map((a) => a.getAttribute('href'))).toEqual(['#/notes/dreaming'])
    expect(within(card).getByText('pr:12')).toBeInTheDocument()
  })

  // F-0632 crit. 5
  it('splits the count by kind when PRs are among the sources', async () => {
    const mixed: DreamProposal = { ...base, count: 3, sessions: ['pr:1', 'pr:2', 'sess-a'] }
    vi.mocked(fetchDreamProposals).mockResolvedValue([mixed])
    open('en', '1')
    expect(await panel()).toHaveTextContent('in 3 sources (1 session, 2 PRs)')
    cleanup()
    open('pt-BR', '1')
    expect(await panel()).toHaveTextContent('em 3 fontes (1 sessão, 2 PRs)')
  })

  // F-0698 crit. 8
  it('counts the sources by kind with cards among them, in both languages', async () => {
    const mixed: DreamProposal = { ...base, count: 4, sessions: ['pr:1', 'card:F-0001', 'card:F-0002', 'sess-a'] }
    vi.mocked(fetchDreamProposals).mockResolvedValue([mixed])
    open('en', '1')
    expect(await panel()).toHaveTextContent('in 4 sources (1 session, 1 PR, 2 cards)')
    cleanup()
    open('pt-BR', '1')
    expect(await panel()).toHaveTextContent('em 4 fontes (1 sessão, 1 PR, 2 cards)')
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue([{ ...base, count: 3, sessions: ['card:F-0001', 'card:F-0002', 'sess-a'] }])
    open('en', '1')
    expect(await panel()).toHaveTextContent('in 3 sources (1 session, 2 cards)')
    cleanup()
    // a source kind with no source is left out, and one card is singular
    vi.mocked(fetchDreamProposals).mockResolvedValue([{ ...base, count: 3, sessions: ['card:F-0001', 'card:F-0002', 'pr:7'] }])
    open('pt-BR', '1')
    expect(await panel()).toHaveTextContent('em 3 fontes (1 PR, 2 cards)')
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue([{ ...base, count: 2, sessions: ['card:F-0001', 'sess-a'] }])
    open('pt-BR', '1')
    expect(await panel()).toHaveTextContent('em 2 fontes (1 sessão, 1 card)')
  })

  // F-0698 crit. 8
  it('labels a card excerpt as a card, with its id linked to the card page', async () => {
    const withCard: DreamProposal = {
      ...base,
      excerpts: [{ session: 'sess-a', text: 'always run go test' }, { session: 'card:F-0012', text: 'wrap the error with %w' }],
    }
    vi.mocked(fetchDreamProposals).mockResolvedValue([withCard])
    open('en', '1')
    const card = await panel()
    const link = within(card).getByRole('link', { name: 'F-0012' })
    expect(link).toHaveAttribute('href', '#/f/F-0012')
    expect(link.closest('li')).toHaveTextContent('Card F-0012: wrap the error with %w')
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue([withCard])
    open('pt-BR', '1')
    expect((await screen.findByRole('link', { name: 'F-0012' })).closest('li')).toHaveTextContent('Card F-0012: wrap the error with %w')
  })
})
