import { readFileSync } from 'node:fs'
import { useEffect, useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Dreaming from './Dreaming'
import { DreamQueueProvider } from './dreamQueue'
import { I18nProvider } from './i18n'
import { decideDream, fetchDreamDecided, fetchDreamDue, fetchDreamProposals, type DreamProposal, type DreamQueue } from './api'
import { queueOf } from './testDreamQueue'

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
  fetchDreamDecided: vi.fn(),
  fetchDreamDue: vi.fn(),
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
  vi.mocked(fetchDreamDecided).mockReset().mockResolvedValue([])
  vi.mocked(fetchDreamDue).mockReset().mockResolvedValue(0)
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
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([
      { ...base, title: 'Rodar os testes' },
      errata,
      { ...base, n: 4, kind: 'merge', target: 'N-0001,N-0002', target_title: 'Primeira' },
      { ...base, n: 5, kind: 'retire', target: 'N-0099' },
      instruction,
      { ...personal, text: '# Responder em português\n\nSempre.' },
    ]))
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
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([base, instruction, personal]))
    open('pt-BR')
    await screen.findByText('N-0007')
    fireEvent.click(rows()[0])
    await waitFor(() => expect(window.location.hash).toBe('#/notes/dreaming/1'))
    const p = await panel()
    for (const text of ['Run go test.', 'the sessions use go test', 'always run go test', 'sess-a']) {
      expect(within(p).getByText(text)).toBeInTheDocument()
    }
    expect(rows().map((r) => r.getAttribute('aria-current'))).toEqual(['true', null, null])
    // the buttons live in the header that stays in sight
    expect(within(p).getByRole('button', { name: 'Aceitar' }).closest('.dreaming-panel-head')).not.toBeNull()
    expect(within(p).getByRole('button', { name: 'Rejeitar' })).toBeInTheDocument()
    // F-0723 crit. 17: the keyboard follows what was opened
    await waitFor(() => expect(within(p).getByRole('heading', { level: 2 })).toHaveFocus())
    fireEvent.click(rows()[1])
    await within(p).findByRole('heading', { level: 2, name: 'AGENTS.md' })
    fireEvent.click(within(p).getByRole('button', { name: 'Lado a lado' })) // F-0739 crit. 5
    expect(within(p).getByText('Linha atual do arquivo')).toBeInTheDocument()
    fireEvent.click(rows()[2])
    expect(await within(p).findByText(/não vai para o backend/)).toBeInTheDocument()
  })

  // F-0723 crit. 14, F-0723 crit. 17
  it('opens a proposal by its address, and going back returns the focus to its line', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([base, personal]))
    open('en', 'p1')
    const p = await panel()
    expect(within(p).getByText('em português')).toBeInTheDocument()
    fireEvent.click(within(p).getByRole('link', { name: /All proposals/ }))
    expect(await screen.findByText(/Choose a proposal/)).toBeInTheDocument()
    expect(rows()[1]).toHaveFocus()
  })

  // F-0723 crit. 3, F-0723 crit. 15
  it('accepting drops the line, says what changed and offers the next one in order', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce(queueOf([base, instruction, errata])).mockResolvedValue(queueOf([base, errata]))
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
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce(queueOf([errata, personal])).mockResolvedValueOnce(queueOf([errata])).mockResolvedValue(queueOf([]))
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
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce(queueOf([personal])).mockResolvedValue(queueOf([]))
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
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([instruction, errata]))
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
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce(queueOf([base, errata])).mockResolvedValueOnce(queueOf([errata])).mockResolvedValue(queueOf([base, errata]))
    let answer: (r: { ok: false; error: string }) => void = () => {}
    vi.mocked(decideDream).mockReturnValue(new Promise((r) => { answer = r }))
    const view = open('en', '1')
    const accept = await screen.findByRole('button', { name: 'Accept' })
    accept.focus()
    fireEvent.click(accept)
    live.version = 1
    view.rerender(ui())
    await waitFor(() => expect(rows()).toHaveLength(1))
    expect(screen.queryByText(/was not found/)).not.toBeInTheDocument()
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
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([base, errata]))
    open('en', '1')
    const p = await panel()
    p.scrollTop = 300
    fireEvent.click(rows()[1])
    await within(p).findByRole('heading', { level: 2, name: /N-0014/ })
    expect(p.scrollTop).toBe(0)
  })

  // F-0723 crit. 16
  it('an empty queue says how to run the pass and where its key is', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([]))
    open('pt-BR')
    expect(await screen.findByText('Nada para decidir.')).toBeInTheDocument()
    expect(screen.getByText('cerne dream')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Configurações › IA' })).toHaveAttribute('href', '#/settings/ai')
  })

  // F-0723 crit. 18
  it.each(['99', 'x', 'p1', '%E0%A4%A'])('an address of no open proposal (%s) says so and leads to the list', async (ref) => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([base]))
    open('en', ref)
    const p = await panel()
    expect(await within(p).findByRole('heading', { level: 2 })).toHaveTextContent(`Proposal ${ref} was not found`)
    expect(within(p).getByRole('link', { name: 'See the open proposals' })).toHaveAttribute('href', '#/notes/dreaming')
  })

  // F-0723 crit. 18
  it('waits for the list before saying a proposal is gone, and follows a decision made elsewhere', async () => {
    let land = (_: DreamQueue) => {}
    vi.mocked(fetchDreamProposals).mockReturnValueOnce(new Promise((r) => { land = r })).mockResolvedValue(queueOf([errata]))
    const { rerender } = open('en', '1')
    expect(screen.queryByText(/was not found/)).not.toBeInTheDocument()
    await act(async () => land(queueOf([base, errata])))
    expect(screen.getByRole('button', { name: 'Accept' })).toBeInTheDocument()
    vi.mocked(fetchDreamDecided).mockResolvedValue([{ ...base, current: '', status: 'accepted', decided_at: '2026-12-24T12:00:00Z', decided_by: 'local', result: 'N-0050' }])
    live.version = 1 // accepted in the terminal
    rerender(ui())
    expect(await screen.findByRole('link', { name: 'N-0050' })).toBeInTheDocument() // F-0738 crit. 9
    expect(screen.queryByRole('button', { name: 'Accept' })).not.toBeInTheDocument()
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
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([withPR]))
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
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([remote]))
    open('en', '1')
    const card = await panel()
    expect(within(card).getByText('m-1a2b3c4d')).toBeInTheDocument()
    expect(within(card).getAllByText(/^m-/)).toHaveLength(1)
    expect(within(card).getByText('m-1a2b3c4d').closest('li')).toHaveTextContent('Session sess-far · machine m-1a2b3c4d')
  })

  // F-0632 crit. 5
  it('renders a link only for an http or https URL', async () => {
    const bad: DreamProposal = { ...base, excerpts: [{ session: 'pr:12', text: 'wrap it', url: 'javascript:alert(1)' }] }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([bad]))
    open('en', '1')
    const card = await panel()
    expect(within(card).getAllByRole('link').map((a) => a.getAttribute('href'))).toEqual(['#/notes/dreaming', '#/n/N-0007']) // the note it changes, F-0739 crit. 2
    expect(within(card).getByText('pr:12')).toBeInTheDocument()
  })

  // F-0632 crit. 5
  it('splits the count by kind when PRs are among the sources', async () => {
    const mixed: DreamProposal = { ...base, count: 3, sessions: ['pr:1', 'pr:2', 'sess-a'] }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([mixed]))
    open('en', '1')
    expect(await panel()).toHaveTextContent('in 3 sources (1 session, 2 PRs)')
    cleanup()
    open('pt-BR', '1')
    expect(await panel()).toHaveTextContent('em 3 fontes (1 sessão, 2 PRs)')
  })

  // F-0698 crit. 8
  it('counts the sources by kind with cards among them, in both languages', async () => {
    const mixed: DreamProposal = { ...base, count: 4, sessions: ['pr:1', 'card:F-0001', 'card:F-0002', 'sess-a'] }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([mixed]))
    open('en', '1')
    expect(await panel()).toHaveTextContent('in 4 sources (1 session, 1 PR, 2 cards)')
    cleanup()
    open('pt-BR', '1')
    expect(await panel()).toHaveTextContent('em 4 fontes (1 sessão, 1 PR, 2 cards)')
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...base, count: 3, sessions: ['card:F-0001', 'card:F-0002', 'sess-a'] }]))
    open('en', '1')
    expect(await panel()).toHaveTextContent('in 3 sources (1 session, 2 cards)')
    cleanup()
    // a source kind with no source is left out, and one card is singular
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...base, count: 3, sessions: ['card:F-0001', 'card:F-0002', 'pr:7'] }]))
    open('pt-BR', '1')
    expect(await panel()).toHaveTextContent('em 3 fontes (1 PR, 2 cards)')
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...base, count: 2, sessions: ['card:F-0001', 'sess-a'] }]))
    open('pt-BR', '1')
    expect(await panel()).toHaveTextContent('em 2 fontes (1 sessão, 1 card)')
  })

  // F-0698 crit. 8
  it('labels a card excerpt as a card, with its id linked to the card page', async () => {
    const withCard: DreamProposal = {
      ...base,
      excerpts: [{ session: 'sess-a', text: 'always run go test' }, { session: 'card:F-0012', text: 'wrap the error with %w' }],
    }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([withCard]))
    open('en', '1')
    const card = await panel()
    const link = within(card).getByRole('link', { name: 'F-0012' })
    expect(link).toHaveAttribute('href', '#/f/F-0012')
    expect(link.closest('li')).toHaveTextContent('Card F-0012: wrap the error with %w')
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([withCard]))
    open('pt-BR', '1')
    expect((await screen.findByRole('link', { name: 'F-0012' })).closest('li')).toHaveTextContent('Card F-0012: wrap the error with %w')
  })

  const review: DreamProposal = {
    ...base, n: 6, kind: 'merge', target: 'N-0001,N-0002', target_title: 'Primeira', text: 'Um texto só.', reason: 'usadas no mesmo momento', current: 'O texto velho.',
    count: 0, sessions: [], excerpts: [], from: 'notes', gist: 'Faça os dois.', removed: ['a história da nota'],
    proof: [{ note: 'N-0001', text: 'o trecho da primeira' }, { note: 'N-0002', text: 'o trecho da segunda' }],
    notes: [{ id: 'N-0001', chars: 900, deliveries: 10, uses: 1, helped: 0, noise: 0 }, { id: 'N-0002', chars: 100, deliveries: 2, uses: 2, helped: 0, noise: 0 }],
    cited_files: ['internal/app/dream.go'], cited_docs: ['D-0010'],
  }
  const retire: DreamProposal = {
    ...review, n: 7, kind: 'retire', target: 'N-0003', target_title: 'Terceira', text: '', gist: undefined, removed: undefined, why: 'in-code',
    proof: [{ file: 'a.go', text: 'func Retry()' }], notes: [{ id: 'N-0003', chars: 50, deliveries: 1, uses: 0, helped: 0, noise: 0 }], cited_files: undefined, cited_docs: undefined,
  }
  const stale: DreamProposal = { ...retire, n: 8, target: 'N-0004', target_title: 'Quarta', stale_note: 'N-0004', stale_why: 'changed', notes: undefined }

  // F-0724 crit. 8
  it('shows a proposal of the notes with its proof, what left, its use and who still cites it', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([review, { ...retire, unmeasured: true }, base]))
    open('pt-BR', '6')
    const p = await panel()
    expect(rows().map((r) => r.textContent)).toEqual([
      'Fusão · 12 entregas, 3 usosN-0001, N-0002 Primeira',
      'Aposentadoria · uso não medido nesta máquinaN-0003 Terceira',
      'Substituição · em 3 sessõesN-0007 ',
    ])
    for (const text of ['Um texto só.', 'usadas no mesmo momento', 'o trecho da primeira', 'o trecho da segunda', 'a história da nota', 'Faça os dois.', 'internal/app/dream.go']) {
      expect(within(p).getByText(text)).toBeInTheDocument()
    }
    expect(within(p).getByRole('link', { name: 'D-0010' })).toHaveAttribute('href', '#/d/D-0010')
    expect(within(p).queryByRole('heading', { name: /^Trechos/ })).not.toBeInTheDocument()
    fireEvent.click(rows()[1])
    expect(await within(p).findByText(/Ela continua na busca/)).toBeInTheDocument()
    expect(within(p).getByText('O texto velho.')).toBeInTheDocument()
    expect(within(p).getByText(/O código já mostra/)).toBeInTheDocument()
    expect(within(p).getByText('func Retry()').closest('li')).toHaveTextContent('a.go')
    expect(within(p).getByText('Nenhum arquivo do projeto nem documento vivo.')).toBeInTheDocument()
    expect(within(p).queryByRole('heading', { name: /^O que se perde/ })).not.toBeInTheDocument()
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...review, removed: undefined, cites_unread: true }, { ...retire, why: 'duplicate', proof: [{ note: 'N-0009' }] }]))
    open('en', '6')
    const en = await panel()
    expect(within(en).getByText('Nothing is lost.')).toBeInTheDocument()
    expect(within(en).getByText(/could not be read/)).toBeInTheDocument()
    fireEvent.click(rows()[1])
    expect((await within(en).findAllByRole('link', { name: 'N-0009' })).at(-1)!.closest('li')).toHaveTextContent('N-0009 says the same and stays')
  })

  // F-0724 crit. 10
  it('marks a stale proposal, says why, and only lets it be rejected', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([retire, stale]))
    open('pt-BR', '8')
    const p = await panel()
    expect(rows()[1]).toHaveTextContent('vencida')
    expect(rows()[0]).not.toHaveTextContent('vencida')
    expect(within(p).getByText(/O texto de N-0004 mudou depois da passada/)).toBeInTheDocument()
    expect(within(p).queryByRole('button', { name: 'Aceitar' })).not.toBeInTheDocument()
    expect(within(p).queryByRole('heading', { name: /^Quem ainda cita/ })).not.toBeInTheDocument()
    vi.mocked(decideDream).mockResolvedValue({ ok: true, id: '', diff: '', memory_dir: '' })
    fireEvent.click(within(p).getByRole('button', { name: 'Rejeitar' }))
    await waitFor(() => expect(decideDream).toHaveBeenCalledWith('8', 'reject'))
  })

  // F-0724 crit. 8, 9: several notes proposals in one act; the personal, the
  // instruction and the stale ones are never in it.
  it('accepts the marked ones one at a time and says what passed and what failed', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([base, instruction, review, retire, personal, stale]))
    open('pt-BR')
    await screen.findByText('Terceira')
    const boxes = screen.getAllByRole('checkbox', { name: /^Marcar: / })
    expect(boxes.map((b) => b.getAttribute('aria-label'))).toEqual(['Marcar: N-0007', 'Marcar: N-0001, N-0002 Primeira', 'Marcar: N-0003 Terceira'])
    const button = screen.getByRole('button', { name: 'Aceitar as marcadas' })
    fireEvent.click(button)
    expect(decideDream).not.toHaveBeenCalled()
    boxes.forEach((b) => fireEvent.click(b))
    expect(button).toHaveTextContent('Aceitar 3')
    fireEvent.click(boxes[0])
    fireEvent.click(boxes[0])
    let answer = (_: Awaited<ReturnType<typeof decideDream>>) => {}
    vi.mocked(decideDream).mockImplementation(() => new Promise((r) => { answer = r }))
    fireEvent.click(button)
    fireEvent.click(button)
    await waitFor(() => expect(decideDream).toHaveBeenCalledTimes(1))
    expect(button).toHaveTextContent('Aceitando 1 de 3…')
    await act(async () => answer({ ok: true, id: 'N-0050', diff: '', memory_dir: '' }))
    expect(decideDream).toHaveBeenCalledTimes(2)
    await act(async () => answer({ ok: false, error: 'stale dream proposal' }))
    expect(decideDream).toHaveBeenCalledTimes(3)
    await act(async () => answer({ ok: true, id: 'N-0051', diff: '', memory_dir: '' }))
    expect(vi.mocked(decideDream).mock.calls).toEqual([['1', 'accept'], ['6', 'accept'], ['7', 'accept']])
    const said = screen.getByRole('status')
    expect(said).toHaveTextContent('2 propostas aceitas.')
    expect(said).toHaveTextContent('1 não foi aceita:')
    expect(said).toHaveTextContent('N-0001, N-0002 Primeira: stale dream proposal')
    await waitFor(() => expect(said).toHaveFocus())
    expect(rows().map((r) => r.getAttribute('href'))).toEqual(['#/notes/dreaming/2', '#/notes/dreaming/6', '#/notes/dreaming/p1', '#/notes/dreaming/8'])
  })

  // F-0724 crit. 8
  it('names in the list the notes a titled proposal joins', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...review, title: 'Uma nota só' }, { ...base, title: 'Das sessões' }]))
    vi.mocked(decideDream).mockResolvedValue({ ok: false, error: 'stale' })
    open('pt-BR', '6')
    const p = await panel()
    expect(rows().map((r) => r.textContent)).toEqual(['Fusão · 12 entregas, 3 usosN-0001, N-0002 Uma nota só', 'Substituição · em 3 sessõesDas sessões'])
    expect(within(p).getByRole('heading', { level: 2 })).toHaveTextContent(/^Uma nota só$/)
    fireEvent.click(screen.getByRole('checkbox', { name: 'Marcar: N-0001, N-0002 Uma nota só' }))
    fireEvent.click(screen.getByRole('button', { name: 'Aceitar 1' }))
    expect(await screen.findByText('N-0001, N-0002 Uma nota só: stale')).toBeInTheDocument()
  })

  // F-0724 crit. 8
  it('shows the documents and five files, and keeps the other files behind a count', async () => {
    const files = Array.from({ length: 212 }, (_, i) => `f${i + 1}.go`)
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...review, cited_files: files }, { ...retire, cited_files: files.slice(0, 5) }, { ...retire, n: 9, cited_files: files.slice(0, 6) }]))
    open('pt-BR', '6')
    const p = await panel()
    const more = within(p).getByText('Mais 207 arquivos')
    const details = more.closest('details')!
    expect(more.tagName).toBe('SUMMARY')
    expect(details.open).toBe(false)
    expect(within(details).getAllByRole('listitem', { hidden: true })).toHaveLength(207)
    expect(details).not.toContainElement(within(p).getByText('f5.go'))
    expect(details).toContainElement(within(p).getByText('f6.go'))
    expect(details).not.toContainElement(within(p).getByText('D-0010'))
    fireEvent.click(rows()[1])
    await waitFor(() => expect(p.querySelector('.dream-more')).toBeNull())
    expect(within(p).getByText('f5.go')).toBeInTheDocument()
    cleanup()
    open('en', '9')
    expect(within(await panel()).getByText('1 more file')).toBeInTheDocument()
  })

  // F-0724 crit. 8
  it('says what only the repeated note had', async () => {
    const dup = { ...retire, why: 'duplicate' as const, proof: [{ note: 'N-0001' }] }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...dup, lost: { when: ['edit:a/**', 'bash:make'], links: ['F-0001'] } }, { ...dup, n: 9 }]))
    open('pt-BR', '7')
    const p = await panel()
    const lost = within(p).getByRole('heading', { name: 'O que se perde (3)' })
    expect(lost.nextElementSibling).toHaveTextContent('N-0001 fica como está, sem estes:')
    expect(lost.nextElementSibling!.nextElementSibling).toHaveTextContent('Gatilho: edit:a/**Gatilho: bash:makeLigação: F-0001')
    fireEvent.click(rows()[1])
    await waitFor(() => expect(within(p).queryByRole('heading', { name: /^O que se perde/ })).not.toBeInTheDocument())
    cleanup()
    open('en', '7')
    expect(within(await panel()).getByRole('heading', { name: 'What is lost (3)' })).toBeInTheDocument()
  })

  // F-0730 crit. 4, 5, 6
  it('says what the cards answered about each note of a proposal of the notes, or that it was not read', async () => {
    const note = { chars: 50, deliveries: 0, uses: 0 }
    const answered: DreamProposal = {
      ...retire, n: 9, target: 'N-0001,N-0002,N-0003', unmeasured: true, notes: [
        { ...note, id: 'N-0001', helped: 3, helped_cards: ['B-0002', 'F-0004', 'F-0005'], noise: 1, noise_cards: ['F-0006'], feedback: [{ context: 'component:ui', helped: 1, noise: 1 }, { context: 'path:a.go', helped: 0, noise: 1 }, { context: 'link', helped: 1, noise: 0 }, { context: 'prompt', helped: 2, noise: 0 }] },
        { ...note, id: 'N-0002', helped: 0, noise: 2, noise_cards: ['F-0004', 'F-0006'] },
        { ...note, id: 'N-0003', helped: 0, noise: 0 },
      ],
    }
    const silent: DreamProposal = { ...retire, n: 10, notes: [{ ...note, id: 'N-0003', helped: 0, noise: 0 }] }
    const unread: DreamProposal = { ...silent, n: 11, feedback_unread: true }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([answered, silent, unread]))
    open('pt-BR', '9')
    const p = await panel()
    const h = within(p).getByRole('heading', { name: 'O que os cards responderam (4)' }).closest('summary')!
    expect(h.compareDocumentPosition(within(p).getByRole('heading', { name: /^Quem ainda cita/ })) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy() // F-0739 crit. 1
    const contexts = within(h.nextElementSibling as HTMLElement).getByRole('list')
    expect(Array.from(contexts.children, (li) => li.textContent)).toEqual([
      'component:ui: ajudou 1, ruído 1',
      'a.go: ajudou 0, ruído 1',
      'ligação com o card: ajudou 1, ruído 0',
      'lembrete no prompt: ajudou 2, ruído 0',
    ])
    contexts.remove()
    expect(Array.from(h.nextElementSibling!.children, (li) => li.textContent)).toEqual([
      'N-0001: ajudou em 3 cards (B-0002, F-0004, F-0005), foi ruído em 1 card (F-0006)',
      'N-0002: ajudou em 0 cards, foi ruído em 2 cards (F-0004, F-0006)',
    ])
    expect(within(h.nextElementSibling as HTMLElement).getByRole('link', { name: 'N-0001' })).toHaveAttribute('href', '#/n/N-0001')
    expect(within(h.nextElementSibling as HTMLElement).getByRole('link', { name: 'B-0002' })).toHaveAttribute('href', '#/f/B-0002')
    fireEvent.click(rows()[1])
    await waitFor(() => expect(within(p).queryByRole('heading', { name: /^O que os cards responderam/ })).not.toBeInTheDocument())
    fireEvent.click(rows()[2])
    expect(await within(p).findByText(/As respostas dos cards não foram lidas/)).toBeInTheDocument()
    cleanup()
    open('en', '9')
    const en = await panel()
    const eh = within(en).getByRole('heading', { name: 'What the cards answered (4)' }).closest('summary')!
    expect(eh.nextElementSibling).toHaveTextContent('N-0001: helped on 3 cards (B-0002, F-0004, F-0005), noise on 1 card (F-0006)')
    expect(eh.nextElementSibling).toHaveTextContent('link to the card: helped 1, noise 0')
    expect(eh.nextElementSibling).toHaveTextContent('prompt reminder: helped 2, noise 0')
    fireEvent.click(rows()[2])
    expect(await within(en).findByText(/The cards’ answers were not read/)).toBeInTheDocument()
  })

  // F-0824 crit. 10: the stars beside the helps of a note, and the context of
  // one the card found on its own
  it('says how many helps had a star, and a note read on its own', async () => {
    const note = { id: 'N-0001', chars: 50, deliveries: 0, uses: 0, noise: 1, noise_cards: ['F-0003'] }
    const proposal: DreamProposal = {
      ...retire, n: 9, target: 'N-0001', unmeasured: true,
      notes: [{ ...note, helped: 2, helped_cards: ['F-0001', 'F-0002'], starred: 1, feedback: [{ context: 'search', helped: 2, starred: 1, noise: 0 }, { context: 'link', helped: 1, noise: 0 }] }],
    }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([proposal]))
    open('pt-BR', '9')
    const h = within(await panel()).getByRole('heading', { name: /^O que os cards responderam/ }).closest('summary')!
    for (const part of ['ajudou em 2 cards (F-0001, F-0002), 1 com estrela, foi ruído em 1 card', 'lida por conta própria: ajudou 2, 1 com estrela, ruído 0', 'ligação com o card: ajudou 1, ruído 0'])
      expect(h.nextElementSibling).toHaveTextContent(part)
    cleanup()
    open('en', '9')
    const en = within(await panel()).getByRole('heading', { name: /^What the cards answered/ }).closest('summary')!
    for (const part of ['helped on 2 cards (F-0001, F-0002), 1 with a star, noise on 1 card', 'found by the agent: helped 2, 1 with a star, noise 0'])
      expect(en.nextElementSibling).toHaveTextContent(part)
  })

  // F-0732 crit. 6
  it('a move whose note has since helped can only be rejected, and is left out of accepting several', async () => {
    const move: DreamProposal = { ...base, n: 12, kind: 'trigger', from: 'notes', target: 'N-0162', text: '', current: '', excerpts: [], sessions: [], components_before: ['cli'], new_components: [], stale_why: 'helped', stale_note: 'N-0162' }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([move]))
    open('pt-BR', '12')
    const p = await panel()
    expect(within(p).getByText(/N-0162 ajudou depois num contexto que a troca tira/)).toBeInTheDocument()
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
    expect(within(p).queryByRole('button', { name: 'Aceitar' })).not.toBeInTheDocument()
    cleanup()
    open('en', '12')
    expect(within(await panel()).getByText(/N-0162 has since helped in a context the move drops/)).toBeInTheDocument()
  })

  // F-0732 crit. 4
  it('shows a move as triggers and components before and after, with the answers per context and no text', async () => {
    const move: DreamProposal = {
      ...base, n: 12, kind: 'trigger', from: 'notes', target: 'N-0162', target_title: 'Testes do cli', text: '', current: '', excerpts: [], sessions: [],
      when_before: ['edit:internal/cli/**'], components_before: ['cli', 'testing'], new_components: ['app'],
      notes: [{ id: 'N-0162', chars: 50, deliveries: 1, uses: 0, helped: 2, helped_cards: ['F-0001', 'F-0002'], noise: 1, noise_cards: ['F-0003'], feedback: [{ context: 'component:cli', helped: 0, noise: 1 }] }],
    }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([move, { ...move, n: 13, new_when: [], new_components: undefined, stale_why: 'changed', stale_note: 'N-0162' }]))
    open('pt-BR', '12')
    const p = await panel()
    const column = (name: string) => within(p).getByRole('heading', { name }).parentElement!
    expect(column('Antes')).toHaveTextContent(/^AntesComponentescli \(sai\)testing \(sai\)$/)
    expect(column('Depois')).toHaveTextContent(/^DepoisComponentesapp \(entra\)$/)
    expect(within(p).getByText(/^Gatilhos, sem mudança:/)).toHaveTextContent('Gatilhos, sem mudança: edit:internal/cli/**')
    expect(within(p).getByRole('heading', { name: /^O que os cards responderam/ }).closest('details')).toHaveTextContent('component:cli: ajudou 0, ruído 1')
    for (const name of [/^Quem ainda cita/, /^Nota atual/, /^Proposta/, /^Texto/]) expect(within(p).queryByRole('heading', { name })).not.toBeInTheDocument()
    expect(rows()[0]).toHaveTextContent('Lugar da nota · sai: cli, testing · entra: appN-0162 Testes do cli')
    expect(screen.getAllByRole('checkbox', { name: /^(Marcar|Select): / })).toHaveLength(1) // accepting several takes a move
    fireEvent.click(rows()[1])
    expect(await within(p).findByText(/O texto, os gatilhos ou os componentes de N-0162 mudaram/)).toBeInTheDocument()
    expect(column('Depois')).toHaveTextContent(/^DepoisGatilhosnenhum$/)
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...move, new_when: ['edit:a.go', 'edit:b.go', 'edit:c.go', 'edit:internal/cli/**'], new_components: undefined }]))
    open('en', '12')
    expect((await screen.findAllByText(/added: edit:a.go, edit:b.go \+1/)).length).toBeGreaterThan(0) // the list names two and counts the rest
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([move]))
    open('en', '12')
    const en = await panel()
    expect(within(en).getByRole('heading', { name: 'After' }).parentElement).toHaveTextContent('app (added)')
    expect(within(en).getByRole('heading', { name: 'Before' }).parentElement).toHaveTextContent('cli (removed)')
  })

  // F-0734 crit. 1, 5, 6, 7
  it('shows a runbook beside the note, what stays, who cites it and what stops showing up, and links to the runbook', async () => {
    const book: DreamProposal = {
      ...base, n: 20, kind: 'runbook', from: 'notes', target: 'N-0162', target_title: 'Release à mão', title: 'Cortar um release', text: '## Procedimento\n\nS1. taguear',
      current: 'Taguear e empurrar.', why: 'procedure', excerpts: [], sessions: [], removed: [], note_triggers: ['bash:git tag'], cited_files: ['internal/a.go'], unmeasured: true,
    }
    const split: DreamProposal = { ...book, n: 21, why: 'mixed', keeps: 'Só o dono tagueia.', note_triggers: undefined, gist: 'Peça ao dono.' }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([book, split]))
    vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'RB-0007', diff: '', memory_dir: '' })
    open('pt-BR', '20')
    const p = await panel()
    expect(rows()[0]).toHaveTextContent('Runbook · a nota sai')
    expect(rows()[1]).toHaveTextContent('Runbook · a nota fica, mais curta')
    expect(rows()[0]).not.toHaveTextContent('uso não medido')
    expect(within(p).getByRole('heading', { name: 'Runbook proposto' }).parentElement).toHaveTextContent('S1. taguear')
    fireEvent.click(within(p).getByRole('button', { name: 'Atual' })) // F-0739 crit. 5
    expect(within(p).getByRole('heading', { name: 'Nota atual' }).parentElement).toHaveTextContent('Taguear e empurrar.')
    expect(p).toHaveTextContent('deixa de aparecer em bash:git tag')
    expect(within(p).getByText(/sai e aponta para um runbook novo/)).toBeInTheDocument()
    expect(within(p).getByRole('heading', { name: /^Quem ainda cita/ }).closest('details')).toHaveTextContent('internal/a.go')
    fireEvent.click(rows()[1])
    expect((await within(p).findByRole('heading', { name: 'O que fica como nota' })).parentElement).toHaveTextContent('Só o dono tagueia.')
    expect(within(p).queryByText(/deixa de aparecer/)).not.toBeInTheDocument()
    fireEvent.click(rows()[0])
    await within(p).findByText(/deixa de aparecer/)
    fireEvent.click(within(p).getByRole('button', { name: 'Aceitar' }))
    expect(await within(p).findByRole('link', { name: 'RB-0007' })).toHaveAttribute('href', '#/rb/RB-0007')
    cleanup()
    open('en', '21')
    expect(within(await panel()).getByRole('heading', { name: 'What stays as a note' })).toBeInTheDocument()
    expect(rows()[1]).toHaveTextContent('Runbook · the note stays, shorter')
  })

  // F-0734 crit. 3
  it('shows the erratum of a runbook as such, with no note sections', async () => {
    const add: DreamProposal = { ...base, n: 22, kind: 'errata', from: 'notes', target: 'RB-0001', target_title: 'Deploy', text: 'S2 leva uma flag.', current: 'S1. deploy', source_note: 'N-0007', excerpts: [], sessions: [], unmeasured: true }
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([add]))
    vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'RB-0001', diff: '', memory_dir: '' })
    open('pt-BR', '22')
    const p = await panel()
    expect(rows()[0]).toHaveTextContent('Errata · soma ao runbook RB-0001')
    fireEvent.click(within(p).getByRole('button', { name: 'Lado a lado' })) // F-0739 crit. 5
    expect(within(p).getByRole('heading', { name: 'Runbook atual' })).toBeInTheDocument()
    expect(within(p).getByRole('link', { name: 'N-0007' })).toHaveAttribute('href', '#/n/N-0007')
    for (const name of [/^O que se perde/, /^Quem ainda cita/]) expect(within(p).queryByRole('heading', { name })).not.toBeInTheDocument()
    fireEvent.click(within(p).getByRole('button', { name: 'Aceitar' }))
    expect(await within(p).findByRole('link', { name: 'RB-0001' })).toHaveAttribute('href', '#/rb/RB-0001')
  })

  // F-0734 crit. 2: a runbook of the sessions says how many sources it came from
  it('says in the list how many sources a runbook of the sessions has', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...base, n: 23, kind: 'runbook', target: '', title: 'Cortar um release', count: 4, sessions: ['s1', 's2', 'pr:1', 'card:F-0001'] }]))
    open('pt-BR')
    await screen.findByText('Cortar um release', { selector: '.dreaming-row-title, .dreaming-row-title *' })
    expect(rows()[0]).toHaveTextContent('Runbook · em 4 fontes (2 sessões, 1 PR, 1 card)')
  })
})

const conflict: DreamProposal = {
  ...base, n: 7, kind: 'conflict', from: 'notes', target: 'N-0001', target_title: 'Deploy day', text: '', current: '', count: 0, sessions: [], excerpts: [],
  question: 'Is Tuesday the only deploy day?', reason: 'They give different days.', settle: 'Read the deploy job.',
  sides: [
    { id: 'N-0001', quote: 'Deploy only on Tuesdays.', other: 'Deploy when the pipeline is green, on Tuesdays.', stake: 'The Tuesday job stays.' },
    { id: 'CLAUDE.md', quote: 'Deploy when green.', other: 'Any day is fine.', stake: 'The Tuesday job is turned off.', gist: 'Any day.', removed: ['Tuesdays only'] },
  ],
  sides_seen: [{ title: 'Deploy day', current: 'Deploy only on Tuesdays.' }, { line: 12 }],
}

// F-0735 crit. 5
it('shows a contradiction with the question, both quotes side by side and three answers, none preselected', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([conflict]))
  open('en', '7')
  const p = await panel()
  expect(rows().map((r) => r.textContent)).toEqual(['Contradiction · N-0001 × CLAUDE.mdIs Tuesday the only deploy day?'])
  expect(within(p).getByRole('heading', { level: 2 })).toHaveTextContent('Is Tuesday the only deploy day?')
  expect(within(p).getByText('Deploy only on Tuesdays.', { selector: 'q' })).toBeInTheDocument()
  expect(within(p).getByText('Deploy when green.', { selector: 'q' })).toBeInTheDocument()
  expect(p).toHaveTextContent('CLAUDE.md does not change: edit it yourself. From line 12 on, put this in the place of the words quoted above:')
  expect(p).toHaveTextContent('N-0001 would then say')
  expect(p).toHaveTextContent('Tuesdays only')
  const answers = within(p).getAllByRole('button')
  expect(answers.map((b) => b.getAttribute('aria-label') ?? b.textContent)).toEqual(['N-0001 holds', 'CLAUDE.md holds', 'Both hold'])
  expect(answers.map((b) => b.className)).toEqual(['queue-btn', 'queue-btn', 'queue-btn'])
  expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
  // both quotes come before any of the long texts, so they are read together
  const order = p.textContent ?? ''
  const texts = order.indexOf('Deploy when the pipeline is green') // F-0739: each effect is also said above, in a line
  expect(order.indexOf('Deploy when green.')).toBeLessThan(texts)
  expect(order.indexOf('Both hold')).toBeLessThan(texts)
  expect(within(p).getByRole('heading', { name: 'If CLAUDE.md holds' })).toBeInTheDocument()
})

// F-0735 crit. 5
it('puts the reason first, each stake above its answer, then how to find out', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([conflict]))
  open('en', '7')
  const p = await panel()
  const columns = p.querySelectorAll('.dream-sides > div')
  expect(columns[0]).toHaveTextContent(/Deploy only on Tuesdays\..*If it holds: The Tuesday job stays\..*N-0001 holds/)
  expect(columns[1]).toHaveTextContent(/Deploy when green\..*If it holds: The Tuesday job is turned off\..*CLAUDE\.md holds/)
  expect(p).toHaveTextContent('There is no contradiction: the proposal leaves the queue and both texts stay as they are.')
  const order = p.textContent ?? ''
  const at = ['They give different days.', 'The Tuesday job is turned off.', 'Both hold', 'How to find out', 'Read the deploy job.', 'If N-0001 holdsCLAUDE.md does not change'].map((s) => order.indexOf(s)) // F-0739 crit. 1, 3
  expect(at).toEqual([...at].sort((a, b) => a - b))
  expect(at).not.toContain(-1)
})

// F-0735 crit. 5: queued before stakes existed, it is still shown and answered
it('shows a contradiction without stakes and settle with its three answers', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...conflict, settle: undefined, sides: conflict.sides!.map(({ stake: _, ...s }) => s) }]))
  open('en', '7')
  const p = await panel()
  expect(p).not.toHaveTextContent('If it holds:')
  expect(p).not.toHaveTextContent('How to find out')
  expect(within(p).getAllByRole('button')).toHaveLength(3)
})

// F-0735 crit. 5, 6
it('sends the side that holds, and says what the person still edits', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([conflict]))
  vi.mocked(decideDream).mockResolvedValue({ ok: true, id: '', diff: '', memory_dir: '' })
  open('pt-BR', '7')
  fireEvent.click(await screen.findByRole('button', { name: 'Vale N-0001' }))
  await screen.findByText('Aceita: vale N-0001.')
  expect(screen.getByText('A edição é sua: o cerne não a faz, e esta proposta não vai lembrar de novo.')).toBeInTheDocument()
  expect(decideDream).toHaveBeenCalledWith('7', 'accept', '', 'N-0001')
  expect(screen.getByText(/CLAUDE\.md não muda: edite você mesmo\. A partir da linha 12, ponha isto no lugar do trecho citado acima:/)).toBeInTheDocument()
  expect(screen.getByText('Deploy when the pipeline is green, on Tuesdays.')).toBeInTheDocument()
})

// F-0735 crit. 5
it('rejects with a ready reason when both hold, and offers no side of a stale one', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([conflict]))
  vi.mocked(decideDream).mockResolvedValue({ ok: true, id: '', diff: '', memory_dir: '' })
  open('en', '7')
  fireEvent.click(await screen.findByRole('button', { name: 'Both hold' }))
  await screen.findByText('Rejected.')
  expect(decideDream).toHaveBeenCalledWith('7', 'reject', 'both hold')
  cleanup()
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...conflict, stale_why: 'changed', stale_note: 'CLAUDE.md' }]))
  open('en', '7')
  const p = await panel()
  expect(p).toHaveTextContent('CLAUDE.md changed or left after the pass.')
  expect(within(p).getAllByRole('button').map((b) => b.textContent)).toEqual(['Reject'])
  // nobody said both hold: a stale one, or one with no sides, is rejected bare
  for (const broken of [{ ...conflict, stale_why: 'changed' as const, stale_note: 'CLAUDE.md' }, { ...conflict, sides: undefined, sides_seen: undefined }]) {
    cleanup()
    vi.mocked(decideDream).mockClear()
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([broken]))
    open('en', '7')
    fireEvent.click(within(await panel()).getByRole('button', { name: 'Reject' }))
    await screen.findByText('Rejected.')
    expect(vi.mocked(decideDream).mock.calls).toEqual([['7', 'reject']])
  }
})

const eachCase: DreamProposal = {
  ...conflict, when: 'Releases or hotfixes, as N-0001 says.', target: 'N-0001,N-0002',
  sides: [
    { ...conflict.sides![0], own: { text: 'Releases go out on Tuesdays.', gist: 'Releases: Tuesdays.', removed: ['hotfixes wait'] } },
    { id: 'N-0002', quote: 'Deploy when green.', other: 'Any day is fine.', own: { text: 'Hotfixes go out any day.', gist: 'Hotfixes: any day.' } },
  ],
  sides_seen: [{ title: 'Deploy day', current: 'Deploy only on Tuesdays.' }, { title: 'Hotfix', current: 'Deploy when green.' }],
}

// F-0740 crit. 5, 9
it('offers each in its case only with the field, with the condition and the two texts, none marked', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([eachCase]))
  open('en', '7')
  const p = await panel()
  const answers = within(p).getAllByRole('button')
  expect(answers.map((b) => b.textContent)).toEqual(['N-0001 holds', 'N-0002 holds', 'Each in its case', 'Both hold'])
  expect(answers.map((b) => b.className)).toEqual(['queue-btn', 'queue-btn', 'queue-btn', 'queue-btn'])
  expect(p).toHaveTextContent('Releases or hotfixes, as N-0001 says.')
  const block = within(p).getByRole('heading', { name: 'With each in its case' }).closest('section')!
  expect(block).toHaveTextContent('Releases go out on Tuesdays.')
  expect(block).toHaveTextContent('Hotfixes go out any day.')
  expect(p).toHaveTextContent('Each in its case, N-0001: hotfixes wait')
  expect(p).toHaveTextContent('Each in its case, N-0001 leaves and a new note takes its place. N-0002 leaves and a new note takes its place.')
  cleanup()
  // one side without its text: the field is not there
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...eachCase, sides: [eachCase.sides![0], { ...eachCase.sides![1], own: undefined }] }]))
  open('en', '7')
  expect(within(await panel()).queryByRole('button', { name: 'Each in its case' })).not.toBeInTheDocument()
  cleanup()
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...eachCase, sides: [eachCase.sides![0], { ...eachCase.sides![1], own: { text: '' } }] }]))
  open('en', '7')
  expect(within(await panel()).queryByRole('button', { name: 'Each in its case' })).not.toBeInTheDocument()
  cleanup()
  open('pt-BR', '7')
  const q = await panel()
  expect(within(q).getAllByRole('button').map((b) => b.textContent)).toEqual(['Vale N-0001', 'Vale N-0002', 'Os dois valem'])
  expect(q).not.toHaveTextContent('Cada um no seu caso')
})

// F-0740 crit. 7: only "each in its case" says what the other side will say;
// the other answers keep their words
it('says who writes the side cerne does not, and that it contradicts until then', async () => {
  const withBoth = {
    ...eachCase,
    sides: [eachCase.sides![0], { ...conflict.sides![1], own: { text: 'Any day, for hotfixes.' } }],
    sides_seen: conflict.sides_seen,
  }
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([withBoth]))
  open('pt-BR', '7')
  const block = within(await panel()).getByRole('heading', { name: 'Com cada um no seu caso' }).closest('section')!
  expect(block).toHaveTextContent('CLAUDE.md passa a dizer isto com a sua edição: a partir da linha 12, no lugar do trecho citado acima:')
  expect(block).toHaveTextContent('Até lá, o texto antigo ainda contradiz a nota nova.')
  expect(block).not.toHaveTextContent('não muda')
  expect(screen.getByRole('heading', { name: 'Se N-0001 valer' }).closest('section')).toHaveTextContent('CLAUDE.md não muda')
  cleanup()
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...withBoth, sides: [withBoth.sides[0], { ...withBoth.sides[1], id: 'D-0001' }] }]))
  open('en', '7')
  expect(within(await panel()).getByRole('heading', { name: 'With each in its case' }).closest('section')).toHaveTextContent('D-0001 gives way to a new decision, which you record:')
})

// F-0740 crit. 5, 7: the commands come with the accept, never before it
const withDecision = {
  ...eachCase,
  sides: [eachCase.sides![0], { id: 'D-0001', quote: 'Freeze on Mondays.', other: 'No freeze.', own: { text: '# Freeze for N-0001\n\n## Decision\n\nTrains only.' } }],
  sides_seen: [eachCase.sides_seen![0], { title: 'Freeze' }],
}
const supersede = 'cerne decision supersede D-0001 --by D-NNNN --reason "each in its case"'

it('says before the accept that the commands come after it, and brings them then', async () => {
  const record = ['cerne decision new "Freeze for N-0003" --file <file> --facet infra', supersede]
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([withDecision]))
  vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'N-0003', diff: '', memory_dir: '', record })
  open('en', '7')
  const block = within(await panel()).getByRole('heading', { name: 'With each in its case' }).closest('section')!
  expect(block).toHaveTextContent('The commands come after you accept: first cerne decision new, then the supersede.')
  expect(block).not.toHaveTextContent('--by D-NNNN')
  fireEvent.click(screen.getByRole('button', { name: 'Each in its case' }))
  await screen.findByText('Accepted: each in its case.')
  const status = screen.getByRole('status')
  for (const c of record) expect(within(status).getByText(c, { selector: 'code' })).toBeInTheDocument()
  expect(status).toHaveTextContent('Save the text to a file and run these, with the id the first one prints in place of D-NNNN:')
  expect(status).toHaveTextContent('Compare with cerne show D-0001 before recording.')
  // what is copied is the Markdown source, headings included
  const source = status.querySelector('.dream-source pre')!
  expect(source.textContent).toBe('# Freeze for N-0003\n\n## Decision\n\nTrains only.\n')
  expect(within(status).getByRole('button', { name: 'Copy code block' })).toBeInTheDocument()
})

it('tells the person to record a decision first when its own text is only a part', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...withDecision, sides: [withDecision.sides[0], { ...withDecision.sides[1], own: { text: 'Trains only.' } }] }]))
  vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'N-0003', diff: '', memory_dir: '', record: [supersede] })
  open('pt-BR', '7')
  fireEvent.click(await screen.findByRole('button', { name: 'Cada um no seu caso' }))
  await screen.findByText('Aceita: cada um no seu caso.')
  const status = screen.getByRole('status')
  expect(status).toHaveTextContent('O texto é só uma parte: registre antes a decisão nova com cerne decision new e depois rode:')
  expect(within(status).getByText(supersede, { selector: 'code' })).toBeInTheDocument()
  expect(status).toHaveTextContent('Compare com cerne show D-0001 antes de registrar.')
})

// F-0740 crit. 5, 9: what is read to choose is a full paragraph above its button
it('puts the case and the no-contradiction sentence in their own paragraphs above the buttons', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([eachCase]))
  open('pt-BR', '7')
  const p = await panel()
  for (const [button, sentence] of [
    ['Cada um no seu caso', 'Se depender do caso: Releases or hotfixes, as N-0001 says.'],
    ['Os dois valem', 'Não há contradição: a proposta sai da fila e os dois textos ficam como estão.'],
  ]) {
    const row = within(p).getByRole('button', { name: button }).parentElement!
    expect(row.textContent).toBe(button)
    const said = row.previousElementSibling as HTMLElement
    expect(said.textContent).toBe(sentence)
    expect(said.tagName).toBe('P')
    expect(said.querySelector('.muted')).toBeNull()
  }
  expect(within(p).getByText('Se depender do caso:').tagName).toBe('STRONG')
})

// F-0740 crit. 5, 6
it('sends both and links the two new notes', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([eachCase]))
  vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'N-0003', also: 'N-0004', diff: '', memory_dir: '' })
  open('pt-BR', '7')
  fireEvent.click(await screen.findByRole('button', { name: 'Cada um no seu caso' }))
  await screen.findByText('Aceita: cada um no seu caso.')
  expect(decideDream).toHaveBeenCalledWith('7', 'accept', '', 'both')
  expect(screen.getByRole('link', { name: 'N-0003' })).toHaveAttribute('href', '#/n/N-0003')
  expect(screen.getByRole('link', { name: 'N-0004' })).toHaveAttribute('href', '#/n/N-0004')
  expect(screen.queryByText(/A edição é sua/)).not.toBeInTheDocument()
})

// F-0740 crit. 7
it('says what the person still writes in a file that holds in its case', async () => {
  const withFile = { ...eachCase, sides: [eachCase.sides![0], { ...conflict.sides![1], own: { text: 'Any day, for hotfixes, unlike N-0001.' } }], sides_seen: conflict.sides_seen }
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([withFile]))
  vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'N-0003', diff: '', memory_dir: '' })
  open('en', '7')
  fireEvent.click(await screen.findByRole('button', { name: 'Each in its case' }))
  await screen.findByText('Accepted: each in its case.')
  expect(screen.getByRole('link', { name: 'N-0003' })).toBeInTheDocument()
  expect(screen.getByRole('status')).toHaveTextContent('CLAUDE.md will say this once you edit it: from line 12 on, in the place of the words quoted above:')
  expect(screen.getByRole('status')).toHaveTextContent('Until you do, the old text still contradicts the new note.')
  // it cites the note that took the replaced one's place
  expect(screen.getByRole('status')).toHaveTextContent('Any day, for hotfixes, unlike N-0003.')
})

const check: DreamProposal = {
  ...base, n: 8, kind: 'check', from: 'notes', target: 'N-0001', target_title: 'Commands', title: 'Check the package line', text: '', current: '', count: 0, sessions: [], excerpts: [],
  reason: 'A test can read the files.',
  proof: [{ note: 'N-0001', text: 'Every command file starts with a package line.' }],
  check: { rule: 'Every file under cmd/ opens with a package line.', how: 'test', where: 'cmd', message: 'Add the package line.', passes: 'package cmd', fails: 'func main() {}' },
}

// F-0736 crit. 4
it('shows a check with its two examples together, and says the note does not change', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([check]))
  open('en', '8')
  const p = await panel()
  expect(rows()[0].textContent).toBe('Check · test in cmdN-0001 Check the package line')
  expect(p).toHaveTextContent('Accepting opens a card for the check. N-0001 does not change.')
  const text = p.textContent ?? ''
  const order = ['A test can read the files.', 'Every file under cmd/ opens with a package line.', 'Passes', 'package cmd', 'Fails', 'func main() {}', 'Add the package line.'] // F-0739 crit. 1
   .map((s) => text.indexOf(s))
  expect(order).toEqual([...order].sort((a, b) => a - b))
  expect(order[0]).toBeGreaterThan(-1)
  expect(within(p).getByText('Every command file starts with a package line.')).toBeInTheDocument()
  expect(text).not.toMatch(/What is lost|Who still cites/)
  expect(screen.getByRole('checkbox', { name: /^(Marcar|Select): / })).toBeInTheDocument() // accepts in a batch like the others of the notes
})

// F-0736 crit. 4, 5
it('links the card the accept opened', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([check]))
  vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'F-0042', diff: '', memory_dir: '' })
  open('pt-BR', '8')
  fireEvent.click(within(await panel()).getByRole('button', { name: 'Aceitar' }))
  expect(await screen.findByRole('link', { name: 'F-0042' })).toHaveAttribute('href', '#/f/F-0042')
  expect(screen.getByRole('status').textContent).toContain('Aceita. Card da verificação:')
})

// B-0169
it('asks which module the card is of when nothing says it, and accepts with the answer', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...check, modules: ['one', 'commons'] }]))
  vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'F-0042', diff: '', memory_dir: '' })
  open('en', '8')
  const p = await panel()
  const accept = within(p).getByRole('button', { name: 'Accept' })
  expect(accept).toHaveAttribute('aria-disabled', 'true')
  fireEvent.click(accept)
  expect(decideDream).not.toHaveBeenCalled()
  expect(within(p).getByRole('button', { name: 'Reject' })).not.toHaveAttribute('aria-disabled')
  expect(screen.queryByRole('checkbox', { name: /^Select: / })).not.toBeInTheDocument() // a batch has no answer to give
  fireEvent.change(within(p).getByRole('combobox', { name: 'Module of the card' }), { target: { value: 'commons' } })
  fireEvent.click(accept)
  expect(await screen.findByRole('link', { name: 'F-0042' })).toBeInTheDocument()
  expect(decideDream).toHaveBeenCalledExactlyOnceWith('8', 'accept', '', undefined, { module: 'commons' })
})

// B-0170
it('asks which capability the card is of, beside the module, and accepts with both answers', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...check, modules: ['one', 'commons'], capabilities: [{ id: 'C-0002', path: 'Alpha' }, { id: 'C-0003', path: 'Studio › Issues' }] }]))
  vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'F-0042', diff: '', memory_dir: '' })
  open('en', '8')
  const p = await panel()
  const accept = within(p).getByRole('button', { name: 'Accept' })
  fireEvent.change(within(p).getByRole('combobox', { name: 'Module of the card' }), { target: { value: 'commons' } })
  expect(accept).toHaveAttribute('aria-disabled', 'true')
  fireEvent.click(accept)
  expect(decideDream).not.toHaveBeenCalled()
  expect(screen.queryByRole('checkbox', { name: /^Select: / })).not.toBeInTheDocument()
  fireEvent.change(within(p).getByRole('combobox', { name: 'Capability of the card' }), { target: { value: 'C-0003' } })
  fireEvent.click(accept)
  expect(await screen.findByRole('link', { name: 'F-0042' })).toBeInTheDocument()
  expect(decideDream).toHaveBeenCalledExactlyOnceWith('8', 'accept', '', undefined, { module: 'commons', capability: 'C-0003' })
})

// F-0736 crit. 6
it('says a proposal waits for the card of the check, with its link, and never that it is stale', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...check, stale_why: 'check-open', stale_note: 'F-0042' }]))
  open('en', '8')
  const p = await panel()
  expect(rows()[0].textContent).toContain('Check · waits for F-0042')
  expect(within(p).getByRole('link', { name: 'F-0042' })).toHaveAttribute('href', '#/f/F-0042')
  expect(p.textContent).toContain('Waits for the card of the check, F-0042: until it is done the note protects the rule.')
  expect(document.body.textContent).not.toMatch(/stale|Reject it to clear/)
  expect(within(p).queryByRole('button', { name: 'Accept' })).not.toBeInTheDocument()
})

// F-0736 crit. 4
it('says a check warns and shows each case apart', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...check, check: { ...check.check!, warns: true, passes: 'keep one\n\nkeep two', fails: 'bad one' } }]))
  open('en', '8')
  const p = await panel()
  expect(p.textContent).toContain('Warns and lets the work go on; it does not refuse.')
  expect([...p.querySelectorAll('pre')].map((x) => x.textContent)).toEqual(['keep one', 'keep two', 'bad one'])
})

// F-0736
it('shows a comment line as the heading of the cases below it, not as a case', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...check, check: { ...check.check!, passes: '// internal/x/a.go\nvar ask = canAsk\n  --flag value\n#include <x.h>', fails: '# only\n// a.go\nask := 1' } }]))
  open('en', '8')
  const p = await panel()
  expect([...p.querySelectorAll('pre')].map((x) => x.textContent)).toEqual(['var ask = canAsk', '  --flag value', '#include <x.h>', 'ask := 1'])
  expect([...p.querySelectorAll('.dream-compare h5')].map((x) => x.textContent)).toEqual(['// internal/x/a.go', '# only\n// a.go'])
})

// F-0736 crit. 5
it('says a check waits for the feature flow, and never that it is stale', async () => {
  vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([{ ...check, stale_why: 'flow-off', stale_note: 'N-0001' }]))
  open('en', '8')
  const p = await panel()
  expect(rows()[0].textContent).toContain('Check · waits for the feature flow')
  expect(p.textContent).toContain('The feature flow is off: this can be accepted once it is turned on.')
  expect(document.body.textContent).not.toMatch(/stale|Reject it to clear/)
  expect(within(p).queryByRole('button', { name: 'Accept' })).not.toBeInTheDocument()
})

// The panel in blocks (F-0739). One proposal of each kind, with every piece the
// panel showed before the blocks, so nothing leaves it unnoticed.
describe('the panel in blocks (F-0739)', () => {
  const none = { excerpts: [], sessions: [], count: 0 }
  const seen = { deliveries: 0, uses: 0, helped: 0, noise: 0 }
  const swap: DreamProposal = {
    ...base, ...none, n: 41, from: 'notes', title: 'Texto curto', target_title: 'Título de hoje', text: '## Regra\n\nUse o curto.', current: 'O texto longo de hoje.', chars_before: 3200, reason: 'a história já está no card', why: 'outdated',
    gist: 'Use o curto.', removed: ['a história da mudança', 'o exemplo repetido'], proof: [{ file: 'a.go', text: 'func Curto()' }], cited_files: ['b.go'], cited_docs: ['D-0010'],
    notes: [{ ...seen, id: 'N-0007', chars: 3200, deliveries: 12, uses: 3, helped: 1, helped_cards: ['F-0001'], noise: 2, noise_cards: ['F-0001', 'F-0002'] }],
  }
  const merge: DreamProposal = { ...swap, n: 42, kind: 'merge', target: 'N-0001,N-0002', removed: [], cited_files: undefined, cited_docs: undefined, unmeasured: true, chars_before: 60, notes: [{ ...seen, id: 'N-0001', chars: 40 }, { ...seen, id: 'N-0002', chars: 20 }] }
  const repeated: DreamProposal = { ...swap, n: 43, kind: 'retire', title: undefined, text: '', gist: undefined, removed: undefined, why: 'duplicate', proof: [{ note: 'N-0009' }], lost: { when: ['edit:a/**', 'bash:make'], links: ['F-0001'] }, cites_unread: true, feedback_unread: true }
  const fresh: DreamProposal = { ...base, n: 44, kind: 'new', target: undefined, title: 'Rodar os testes', current: '' }
  const erratum: DreamProposal = { ...errata, n: 45, current: '---\ncerne_id: N-0014\n---\nDoze letras.', chars_before: 12, text: 'Mais seis' }
  const gone: DreamProposal = { ...base, n: 46, kind: 'retire', text: 'O comando saiu do Makefile.\n\n- e do CI' }
  const move: DreamProposal = { ...swap, n: 47, kind: 'trigger', title: undefined, text: '', current: '', gist: undefined, removed: undefined, when_before: ['edit:a.go'], new_when: ['edit:b.go'], components_before: ['cli'] }
  const book: DreamProposal = { ...swap, n: 48, kind: 'runbook', title: 'Cortar um release', removed: ['um aviso'], note_triggers: ['bash:git tag'], why: 'procedure', gist: undefined }
  const split: DreamProposal = { ...book, n: 49, keeps: 'Só o dono tagueia.', note_triggers: undefined, why: 'mixed' }
  const addition: DreamProposal = { ...swap, n: 50, kind: 'errata', target: 'RB-0001', title: undefined, source_note: 'N-0007', removed: undefined, gist: undefined, notes: undefined, proof: undefined, cited_docs: undefined, cited_files: undefined }

  const bare: DreamProposal = { ...conflict, sides: undefined, sides_seen: undefined }

  const at = async (p: DreamProposal, lang: 'pt-BR' | 'en' = 'pt-BR') => {
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([p]))
    open(lang, p.scope === 'personal' ? `p${p.n}` : String(p.n))
    const el = await panel()
    await within(el).findByRole('heading', { level: 2 })
    return el
  }
  const titles = (p: HTMLElement) => within(p).queryAllByRole('heading', { level: 3 }).map((h) => h.textContent)
  const block = (p: HTMLElement, name: RegExp) => within(p).getByRole('heading', { level: 3, name }).closest<HTMLElement>('.dream-block')!

  // F-0739 crit. 1, F-0739 crit. 3, F-0739 crit. 9, F-0739 crit. 12
  it.each<[string, DreamProposal, string[], string[], string[]]>([
    ['swap', swap, ['Motivo', 'O que muda', 'O que se perde (2)', 'Texto', 'Prova (1)', 'Quem ainda cita (2)', 'O que os cards responderam (2)'], ['Reason', 'What changes', 'What is lost (2)', 'Text', 'Proof (1)', 'Who still cites it (2)', 'What the cards answered (2)'],
      ['Desatualizada: a história já está no card', 'N-0007 sai e uma nota nova entra no lugar.', 'Título de hoje', '12 entregas, 3 usos', 'Use o curto.', 'Resumo da nota nova', 'func Curto()', 'b.go', 'D-0010', 'ajudou em 1 card (F-0001), foi ruído em 2 cards (F-0001, F-0002)']],
    ['merge', merge, ['Motivo', 'O que muda', 'O que se perde', 'Texto', 'Prova (1)', 'Quem ainda cita (0)'], ['Reason', 'What changes', 'What is lost', 'Text', 'Proof (1)', 'Who still cites it (0)'],
      ['N-0001, N-0002 saem e uma nota nova entra no lugar.', 'Nada se perde.', 'Usonão medido nesta máquina', 'N-0001 Título de hoje', 'Nenhum arquivo do projeto nem documento vivo.']],
    ['repeated', repeated, ['Motivo', 'O que muda', 'O que se perde (3)', 'Texto', 'Prova (1)', 'Quem ainda cita', 'O que os cards responderam'], ['Reason', 'What changes', 'What is lost (3)', 'Text', 'Proof (1)', 'Who still cites it', 'What the cards answered'],
      ['Repetida: ', 'N-0007 sai e N-0009 fica. A que sai continua na busca, como histórico.', 'N-0009 fica como está, sem estes:', 'O texto longo de hoje.', 'diz o mesmo e fica', 'Não foi possível ler quem cita', 'As respostas dos cards não foram lidas']],
    ['new', fresh, ['Motivo', 'O que muda', 'Texto', 'Trechos (2)'], ['Reason', 'What changes', 'Text', 'Excerpts (2)'], ['Entra uma nota nova.', 'Run go test.', 'always run go test']],
    ['personal', personal, ['Motivo', 'O que muda', 'Texto', 'Trechos (1)'], ['Reason', 'What changes', 'Text', 'Excerpts (1)'], ['Só desta máquina: não vai para o backend.', 'Answer in Portuguese.', 'em português']],
    ['errata', erratum, ['Motivo', 'O que muda', 'Texto', 'Trechos (2)'], ['Reason', 'What changes', 'Text', 'Excerpts (2)'], ['N-0014 fica e ganha uma errata com o texto abaixo.', 'Mais seis']],
    ['retire of the sessions', gone, ['Motivo', 'O que muda', 'Texto', 'Trechos (2)'], ['Reason', 'What changes', 'Text', 'Excerpts (2)'], ['O comando saiu do Makefile.', 'N-0007 sai. Ela continua na busca, como histórico.', 'Run make test.']],
    ['instruction', instruction, ['Motivo', 'O que muda', 'Texto', 'Trechos (2)'], ['Reason', 'What changes', 'Text', 'Excerpts (2)'], ['Uma linha de AGENTS.md é trocada no arquivo, sem commit.']],
    ['move', move, ['Motivo', 'O que muda', 'O que se perde (1)', 'Lugar da nota', 'Prova (1)', 'O que os cards responderam (2)'], ['Reason', 'What changes', 'What is lost (1)', 'Where the note shows up', 'Proof (1)', 'What the cards answered (2)'],
      ['N-0007 fica com o mesmo texto e muda onde aparece.', 'edit:a.go (sai)', 'edit:b.go (entra)', 'Componentes, sem mudança: cli']],
    ['runbook', book, ['Motivo', 'O que muda', 'O que se perde (2)', 'Texto', 'Prova (1)', 'Quem ainda cita (2)', 'O que os cards responderam (2)'], ['Reason', 'What changes', 'What is lost (2)', 'Text', 'Proof (1)', 'Who still cites it (2)', 'What the cards answered (2)'],
      ['N-0007 sai e aponta para um runbook novo.', 'um aviso', 'A nota deixa de aparecer em bash:git tag: um runbook não tem gatilho.', 'Runbook proposto']],
    ['split', split, ['Motivo', 'O que muda', 'O que se perde (1)', 'Texto', 'Prova (1)', 'Quem ainda cita (2)', 'O que os cards responderam (2)'], ['Reason', 'What changes', 'What is lost (1)', 'Text', 'Proof (1)', 'Who still cites it (2)', 'What the cards answered (2)'],
      ['O passo a passo de N-0007 vira um runbook novo, e uma nota mais curta entra no lugar dela.', 'O que fica como nota', 'Só o dono tagueia.']],
    ['errata of a runbook', addition, ['Motivo', 'O que muda', 'Texto'], ['Reason', 'What changes', 'Text'], ['RB-0001 fica e ganha uma errata com o texto abaixo.', 'Vem da nota', 'N-0007']],
    ['check', check, ['Motivo', 'O que muda', 'Verificação', 'Prova (1)'], ['Reason', 'What changes', 'Check', 'Proof (1)'], ['Aceitar abre um card para a verificação. N-0001 não muda.', 'Commands', 'Every file under cmd/', 'package cmd', 'func main() {}', 'Add the package line.', 'teste: cmd']],
    ['contradiction', conflict, ['Motivo', 'O que muda', 'O que se perde (1)', 'As respostas', 'Se N-0001 valer', 'Se CLAUDE.md valer'], ['Reason', 'What changes', 'What is lost (1)', 'The answers', 'If N-0001 holds', 'If CLAUDE.md holds'],
      ['Se N-0001 valer, CLAUDE.md não muda no aceite: a edição é sua.', 'Se CLAUDE.md valer, N-0001 sai e uma nota nova entra no lugar', 'Tuesdays only', 'Read the deploy job.', 'Any day is fine.']],
  ])('%s: the blocks come in one order, with everything the panel says', async (_, p, pt, en, says) => {
    const el = await at(p)
    expect(titles(el)).toEqual(pt)
    expect(el.querySelector('.dreaming-panel-head')!.nextElementSibling!.firstElementChild).toBe(block(el, /^Motivo$/))
    expect(el).toHaveTextContent(p.reason)
    for (const s of says) expect(el).toHaveTextContent(s)
    expect(titles(await at(p, 'en'))).toEqual(en)
  })

  // F-0739 crit. 2
  it('says the effect with links, the size with its change, and the use', async () => {
    let el = await at(swap)
    let what = block(el, /^O que muda$/)
    expect(within(what).getAllByRole('link', { name: 'N-0007' })[0]).toHaveAttribute('href', '#/n/N-0007')
    expect(what).toHaveTextContent('3.200 → 22 caracteres (−99%)')
    el = await at(merge, 'en')
    what = block(el, /^What changes$/)
    expect(within(what).getAllByRole('link').map((a) => a.textContent)).toEqual(expect.arrayContaining(['N-0001', 'N-0002']))
    expect(what).toHaveTextContent('60 → 22 characters (−63%)')
    expect(block(await at(erratum), /^O que muda$/)).toHaveTextContent('12 → 21 caracteres (+75%)')
    expect(block(await at(fresh), /^O que muda$/)).toHaveTextContent('Tamanho12 caracteres')
    expect(block(await at(repeated), /^O que muda$/)).toHaveTextContent('3.200 → 0 caracteres (−100%)')
    expect(block(await at(split), /^O que muda$/)).toHaveTextContent('3.200 → 18 caracteres') // the runbook is no note
    expect(block(await at(conflict), /^O que muda$/)).toHaveTextContent('24 → 16 caracteres (−33%)')
    // the server could not read the note: no number, never one counted from the raw file
    expect(block(await at({ ...erratum, chars_before: undefined }), /^O que muda$/)).not.toHaveTextContent('caracteres')
    // no note's text changes, or nothing was measured: no number
    for (const p of [move, addition, check, instruction, personal]) expect(block(await at(p), /^O que muda$/)).not.toHaveTextContent('caracteres')
    expect(block(await at(fresh), /^O que muda$/)).not.toHaveTextContent(/uso/i)
  })

  // F-0739 crit. 3
  it('reads the ids and the `names` of the reason as links and code', async () => {
    const why = block(await at({ ...swap, reason: 'o `gh pr merge` da N-0014 já barra' }), /^Motivo$/)
    expect(within(why).getByText('gh pr merge').tagName).toBe('CODE')
    expect(within(why).getByRole('link', { name: 'N-0014' })).toHaveAttribute('href', '#/n/N-0014')
  })

  // F-0739 crit. 4
  it('lists one loss a line, and says when nothing is lost', async () => {
    const lines = async (p: DreamProposal) => within(block(await at(p), /^O que se perde/)).queryAllByRole('listitem').map((li) => li.textContent)
    expect(await lines(swap)).toEqual(['a história da mudança', 'o exemplo repetido'])
    expect(await lines(repeated)).toEqual(['Gatilho: edit:a/**', 'Gatilho: bash:make', 'Ligação: F-0001'])
    expect(await lines(move)).toEqual(['Gatilho: edit:a.go'])
    expect(await lines(conflict)).toEqual(['Se CLAUDE.md valer: Tuesdays only'])
    expect(await lines(merge)).toEqual([])
    // the mark is a sign of its own, not a colour
    expect(readFileSync('src/app.css', 'utf8')).toMatch(/\.dream-lost li::before \{ content: '−'/)
  })

  // F-0739 crit. 5, F-0739 crit. 11
  it('shows one text at a time, the proposed one first, and both on request', async () => {
    const el = await at(swap)
    const text = block(el, /^Texto$/)
    const pick = (name: string) => within(text).getByRole('button', { name })
    expect(within(text).getAllByRole('button').map((b) => [b.textContent, b.getAttribute('aria-pressed')])).toEqual([['Proposto', 'true'], ['Atual', 'false'], ['Lado a lado', 'false']])
    expect(within(text).getByRole('heading', { level: 4, name: 'Regra' })).toBeInTheDocument() // the text's own heading goes under the block's
    expect(text).not.toHaveTextContent('O texto longo de hoje.')
    fireEvent.click(pick('Atual'))
    expect(text).toHaveTextContent('O texto longo de hoje.')
    expect(within(text).queryByRole('heading', { name: 'Regra' })).not.toBeInTheDocument()
    fireEvent.click(pick('Lado a lado'))
    expect(within(text).getAllByRole('heading', { level: 4 }).map((h) => h.textContent)).toEqual(expect.arrayContaining(['Proposta', 'Nota atual']))
    expect(text).toHaveTextContent(/Use o curto.*O texto longo de hoje/)
    const en = block(await at(swap, 'en'), /^Text$/)
    expect(within(en).getAllByRole('button').map((b) => b.textContent)).toEqual(['Proposed', 'Current', 'Side by side'])
  })

  // F-0739 crit. 5
  it.each([['a new note', fresh, 'Run go test.'], ['a retired one', repeated, 'O texto longo de hoje.']] as const)('%s has one text and no choice', async (_, p, says) => {
    const text = block(await at(p), /^Texto$/)
    expect(within(text).queryByRole('button')).not.toBeInTheDocument()
    expect(text).toHaveTextContent(says)
  })

  // F-0739 crit. 6, F-0739 crit. 10: jsdom lays nothing out, so this reads the
  // rules; the browser measured 75 characters at most at 52ch.
  it('keeps a line of text short, and stacks the two texts on a phone', () => {
    const css = readFileSync('src/app.css', 'utf8')
    expect(css).toMatch(/\.dream-block \.doc :is\(p, blockquote, li:not\(:has\(pre, table\)\)\) \{ max-width: 52ch; \}/)
    expect(css).toMatch(/^\.dream-compare \{ display: grid; grid-template-columns: repeat\(auto-fit, minmax\(18rem, 1fr\)\)/m)
  })

  // F-0739 crit. 9
  it('keeps the shape of a retirement\'s reason, how to find out, and the name of a runbook', async () => {
    expect(within(block(await at(gone), /^Motivo$/)).getByRole('listitem')).toHaveTextContent('e do CI')
    expect(await at(bare)).toHaveTextContent('Como descobrirRead the deploy job.')
    expect(block(await at({ ...addition, title: 'Um passo a mais' }), /^O que muda$/)).toHaveTextContent('Runbook atualTítulo de hoje')
  })

  // F-0739 crit. 7
  it('folds what the proposal stands on, except what justifies it', async () => {
    const folds = (el: HTMLElement) => Object.fromEntries([...el.querySelectorAll<HTMLDetailsElement>('details.dream-block')].map((d) => [d.querySelector('h3')!.textContent, d.open]))
    expect(folds(await at(swap))).toEqual({ 'Prova (1)': false, 'Quem ainda cita (2)': false, 'O que os cards responderam (2)': false })
    // a retirement stands on its proof; what could not be read says so unopened
    const el = await at(repeated)
    expect(folds(el)).toEqual({ 'Prova (1)': true })
    expect(within(el).getByText(/Não foi possível ler quem cita/)).toBeVisible()
    expect(within(el).getByText(/As respostas dos cards não foram lidas/)).toBeVisible()
    expect(folds(await at(fresh))).toEqual({ 'Trechos (2)': true })
  })

  // F-0739 crit. 11
  it('another proposal opens at the top with the proposed text', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([swap, { ...swap, n: 60, target: 'N-0060', title: 'Outra' }]))
    open('pt-BR', '41')
    const el = await panel()
    fireEvent.click(within(el).getByRole('button', { name: 'Lado a lado' }))
    el.scrollTop = 300
    fireEvent.click(rows()[1])
    await within(el).findByRole('heading', { level: 2, name: 'Outra' })
    expect(within(el).getByRole('button', { name: 'Proposto' })).toHaveAttribute('aria-pressed', 'true')
    expect(el.scrollTop).toBe(0)
  })

  // F-0739 crit. 3, F-0739 crit. 10: why it cannot be accepted sits with the
  // buttons, so the reason is still the first block.
  it('keeps why it cannot be accepted beside the buttons', async () => {
    const el = await at({ ...swap, stale_why: 'changed', stale_note: 'N-0007', notes: undefined })
    const head = el.querySelector<HTMLElement>('.dreaming-panel-head')!
    expect(head).toHaveTextContent(/O texto de N-0007 mudou depois da passada/)
    expect(within(head).getByRole('button', { name: 'Rejeitar' })).toBeInTheDocument()
    expect(titles(el)[0]).toBe('Motivo')
    expect(readFileSync('src/app.css', 'utf8')).toMatch(/\.dreaming-panel-head \{\n  position: sticky;\n  top: 0;/)
  })
})

describe('Dreaming, notes by condition', () => {
  const move = (n: number, id: string, cond: string, more: Partial<DreamProposal> = {}): DreamProposal => ({
    ...base, n, kind: 'trigger', from: 'notes', target: id, target_title: `Note ${id}`, new_when: [cond], text: '', current: '', excerpts: [], sessions: [], ...more,
  })
  const queue = [
    base,
    move(2, 'N-0001', 'bash:make', { missed: ['F-0001'], gist: 'run make first', fired: { cards: 3, matched: 2, no_record: 1 } }),
    move(3, 'N-0002', 'bash:make', { relearned: ['F-0002'], fired: { cards: 0, matched: 0, no_record: 4 } }),
    move(4, 'N-0003', 'always'),
  ]

  // F-0748 crit. 3, 4: one heading per condition, a line per note with the
  // evidence and the past cards, and one mark that takes the group, less the
  // ones taken out.
  it('groups the proposals by the condition and accepts a group at once', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf(queue))
    vi.mocked(decideDream).mockResolvedValue({ ok: true, id: '', diff: '', memory_dir: '' })
    open('en')
    const group = await screen.findByRole('checkbox', { name: 'Select every note of the condition bash:make' })
    expect(screen.getByRole('checkbox', { name: 'Select every note of the condition always' })).toBeInTheDocument()
    expect(screen.getByText('2 notes')).toBeInTheDocument()
    expect(screen.getByText('Other proposals')).toBeInTheDocument()
    expect(rows().map((r) => r.textContent)).toEqual([
      'fired in 2 of 3 past cards, 1 with no record · missed on F-0001 · new summary: run make firstN-0001 Note N-0001',
      'past cards: no record · learned again by F-0002N-0002 Note N-0002',
      'every cardN-0003 Note N-0003',
      'Replacement · in 3 sessionsN-0007 ',
    ])
    fireEvent.click(group)
    expect(screen.getByRole('button', { name: 'Accept 2' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select: N-0002 Note N-0002' }))
    expect((group as HTMLInputElement).indeterminate).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Accept 1' }))
    await waitFor(() => expect(vi.mocked(decideDream).mock.calls).toEqual([['2', 'accept']]))
  })

  // F-0755 crit. 1, 2, 3, 4, 7, 8: the personal, the instruction, the
  // contradiction and the stale one are never in it.
  it('selects every proposal that can go together, the groups included', async () => {
    const alone = [personal, { ...instruction, n: 20 }, { ...conflict, n: 21 }, { ...base, n: 22, target: 'N-0022', stale_note: 'N-0022', stale_why: 'changed' as const }]
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([...queue, ...alone]))
    open('en')
    const all = await screen.findByRole<HTMLInputElement>('checkbox', { name: 'Select all' })
    const each = screen.getAllByRole<HTMLInputElement>('checkbox', { name: /^Select: / })
    expect(each).toHaveLength(4)
    fireEvent.click(all)
    expect(screen.getByRole('button', { name: 'Accept 4' })).toBeInTheDocument()
    for (const box of screen.getAllByRole('checkbox')) expect(box).toBeChecked()
    fireEvent.click(each[0])
    expect(all.indeterminate).toBe(true)
    expect(all).not.toBeChecked()
    fireEvent.click(each[0])
    expect(all.indeterminate).toBe(false)
    expect(all).toBeChecked()
    fireEvent.click(all)
    for (const box of screen.getAllByRole('checkbox')) expect(box).not.toBeChecked()
    expect(screen.getByRole('button', { name: 'Accept the selected' })).toBeInTheDocument()
    expect(decideDream).not.toHaveBeenCalled()
    cleanup()
    open('pt-BR')
    expect(await screen.findByRole('checkbox', { name: 'Selecionar tudo' })).toBeInTheDocument()
  })

  // F-0755 crit. 1, 6
  it('has no select all with nothing to accept together, and holds it while a batch runs', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([personal]))
    open('en')
    await screen.findByText('Answer in Portuguese.')
    expect(screen.queryByRole('checkbox')).toBeNull()
    cleanup()
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf(queue))
    vi.mocked(decideDream).mockImplementation(() => new Promise(() => {}))
    open('en')
    const all = await screen.findByRole('checkbox', { name: 'Select all' })
    fireEvent.click(all)
    fireEvent.click(screen.getByRole('button', { name: 'Accept 4' }))
    await waitFor(() => expect(all).toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: 'Accepted 0' }))
    expect(await screen.findByText('No proposal was accepted yet.')).toBeInTheDocument()
    expect(screen.queryByRole('checkbox')).toBeNull()
  })

  // F-0748 crit. 3: the panel keeps the detail, with the line accepted together.
  it('shows the evidence and the new line in the panel', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf(queue))
    open('pt-BR', '2')
    const p = await panel()
    expect(p).toHaveTextContent('Resumo novo, aceito junto: run make first')
    expect(p).toHaveTextContent('faltou em F-0001')
    expect(p).toHaveTextContent('dispararia em 2 de 3 cards passados, 1 sem registro')
  })
})

// F-0801 crit. 15
describe('the notes that wait for the short pass', () => {
  it.each([
    ['pt-BR', 1, 'Os cards mostraram 1 nota no lugar errado desde a última revisão. Peça ao seu agente para rodar cerne dream --notes --due.'],
    ['pt-BR', 7, 'Os cards mostraram 7 notas no lugar errado desde a última revisão. Peça ao seu agente para rodar cerne dream --notes --due.'],
    ['en', 7, 'The cards showed 7 notes in the wrong place since the last review. Ask your agent to run cerne dream --notes --due.'],
  ] as const)('are counted with the command, in %s, %d of them', async (lang, n, text) => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([]))
    vi.mocked(fetchDreamDue).mockResolvedValue(n)
    open(lang)
    expect((await screen.findByText('cerne dream --notes --due')).closest('p')).toHaveTextContent(text)
  })

  it.each([['none waits', async () => 0], ['the count was not read', async () => { throw new Error('HTTP 500') }]])('say nothing when %s', async (_, answer) => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([]))
    vi.mocked(fetchDreamDue).mockImplementation(answer)
    open('pt-BR')
    await screen.findByText(/Nada para decidir/)
    await waitFor(() => expect(fetchDreamDue).toHaveBeenCalled())
    await act(async () => {})
    expect(screen.queryByText('cerne dream --notes --due')).toBeNull()
    expect(screen.queryByText(/HTTP 500/)).toBeNull()
  })
})
