import { readFileSync } from 'node:fs'
import { useEffect, useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Dreaming from './Dreaming'
import { DreamQueueProvider, useDreamCount } from './dreamQueue'
import { I18nProvider } from './i18n'
import { decideDream, fetchDreamDecided, fetchDreamProposals, type DreamProposal } from './api'
import { queueOf } from './testDreamQueue'

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchDreamProposals: vi.fn(),
  fetchDreamDecided: vi.fn(),
  decideDream: vi.fn(),
}))
const live = vi.hoisted(() => ({ activePid: 'a', version: 0, projects: [{ pid: 'a', dream: true }] }))
vi.mock('./live', () => ({ useProjects: () => live, useLiveVersion: () => live.version }))

const base: DreamProposal = {
  n: 1, kind: 'supersede', scope: 'project', target: 'N-0007', target_title: 'Test command', text: 'Run go test.', reason: 'the sessions use go test',
  count: 3, sessions: ['s1', 's2', 's3'], current: 'Run make test.', excerpts: [{ session: 's1', text: 'always run go test' }],
}
const second: DreamProposal = { ...base, n: 2, target: 'N-0008', target_title: 'Lint command' }
const stale: DreamProposal = { ...base, n: 3, target: 'N-0009', stale_why: 'changed', stale_note: 'N-0009' }
const past = (n: number, day: string, more: Partial<DreamProposal> = {}): DreamProposal => ({
  ...base, n, current: '', status: 'accepted', decided_at: `2026-12-${day}T15:00:00Z`, decided_by: 'local', result: 'N-0050', ...more,
})
const swapped = past(11, '23', { title: 'Run the tests with go', current: 'Text of today.' })
const refused = past(12, '22', { status: 'rejected', result: undefined, reject_reason: 'not ours' })
const mine = past(1, '21', { scope: 'personal', kind: 'new', target: undefined, target_title: undefined, text: 'Answer in Portuguese.', result: undefined })

beforeEach(() => {
  cleanup()
  live.version = 0
  localStorage.clear()
  vi.mocked(fetchDreamProposals).mockReset().mockResolvedValue(queueOf([base, second, stale], 2, 1))
  vi.mocked(fetchDreamDecided).mockReset().mockResolvedValue([swapped, refused, mine])
  vi.mocked(decideDream).mockReset()
})

function Screen() {
  const [hash, setHash] = useState(window.location.hash)
  useEffect(() => {
    const on = () => setHash(window.location.hash)
    window.addEventListener('hashchange', on)
    return () => window.removeEventListener('hashchange', on)
  }, [])
  return <><output data-testid="menu">{String(useDreamCount())}</output><Dreaming hash={hash} /></>
}
const ui = () => <I18nProvider><DreamQueueProvider><Screen /></DreamQueueProvider></I18nProvider>
const open = (lang: 'pt-BR' | 'en', at = '') => {
  localStorage.setItem('cerne-lang', lang)
  localStorage.setItem('cerne-date-locale', lang === 'en' ? 'en-US' : lang)
  localStorage.setItem('cerne-time-zone', 'UTC')
  history.replaceState(null, '', at ? `#/notes/dreaming/${at}` : '#/notes/dreaming')
  return render(ui())
}
const filter = () => within(screen.getByRole('group', { name: /Estado|State/ })).getAllByRole('button')
const counts = () => filter().map((b) => b.textContent)
const pressed = () => filter().filter((b) => b.getAttribute('aria-pressed') === 'true').map((b) => b.textContent)
const rows = () => screen.queryAllByRole('link').filter((a) => a.classList.contains('dreaming-row'))
const panel = () => screen.findByRole('region', { name: /Proposta escolhida|Chosen proposal/ })

describe('the counts of the Dreaming screen (F-0738)', () => {
  // F-0738 crit. 1, F-0738 crit. 2, F-0738 crit. 13, F-0738 crit. 14
  it.each([
    ['pt-BR', ['Pendentes 2', 'Aceitas 2', 'Rejeitadas 1'], 'Mais 1 não dá para aceitar agora.'],
    ['en', ['Pending 2', 'Accepted 2', 'Rejected 1'], '1 more cannot be accepted now.'],
  ] as const)('%s: says how many wait and how many were decided, and reads no decided one', async (lang, want, blocked) => {
    open(lang)
    await screen.findAllByText(/Test command/)
    expect(counts()).toEqual(want)
    expect(pressed()).toEqual([want[0]])
    expect(screen.getByText(blocked)).toBeInTheDocument()
    expect(screen.getByTestId('menu')).toHaveTextContent('2') // the menu's number
    expect(fetchDreamDecided).not.toHaveBeenCalled()
  })

  // F-0738 crit. 4: jsdom lays nothing out, so this reads the rule.
  it('the filter is in the block that sticks to the top of the list', async () => {
    open('en')
    await screen.findAllByRole('checkbox')
    const block = screen.getByRole('group', { name: 'State' }).closest('.dreaming-list > .dreaming-tools')
    expect(block).not.toBeNull()
    expect(readFileSync('src/app.css', 'utf8')).toMatch(/^\.dreaming-tools \{ position: sticky; top: 0;/m)
  })

  // F-0738 crit. 3
  it('moves at once with a decision, and not twice when the reread lands', async () => {
    let land = (_: ReturnType<typeof queueOf>) => {}
    vi.mocked(fetchDreamProposals).mockReset().mockResolvedValueOnce(queueOf([base, second], 2, 1)).mockReturnValue(new Promise((r) => { land = r }))
    vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'N-0051', diff: '', memory_dir: '' })
    open('en', '1')
    fireEvent.click(await screen.findByRole('button', { name: 'Accept' }))
    await waitFor(() => expect(counts()).toEqual(['Pending 1', 'Accepted 3', 'Rejected 1']))
    await act(async () => land(queueOf([second], 3, 1)))
    expect(counts()).toEqual(['Pending 1', 'Accepted 3', 'Rejected 1'])
  })

  // F-0738 crit. 3
  it('a batch with a failure counts only what passed', async () => {
    vi.mocked(fetchDreamProposals).mockReset().mockResolvedValueOnce(queueOf([base, second], 2, 1)).mockReturnValue(new Promise(() => {}))
    vi.mocked(decideDream).mockResolvedValueOnce({ ok: true, id: 'N-0051', diff: '', memory_dir: '' }).mockResolvedValueOnce({ ok: false, error: 'no' })
    open('en')
    for (const box of await screen.findAllByRole('checkbox', { name: /^Select: / })) fireEvent.click(box)
    fireEvent.click(screen.getByRole('button', { name: 'Accept 2' }))
    await screen.findByText('1 was not accepted:')
    expect(counts()).toEqual(['Pending 1', 'Accepted 3', 'Rejected 1'])
  })

  // F-0738 crit. 3
  it('follows a decision made elsewhere, also in the history', async () => {
    const view = open('en', 'rejected')
    await waitFor(() => expect(rows()).toHaveLength(1))
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([second], 2, 2))
    vi.mocked(fetchDreamDecided).mockResolvedValue([past(1, '24', { status: 'rejected', result: undefined }), swapped, refused, mine])
    live.version = 1
    view.rerender(ui())
    await waitFor(() => expect(counts()).toEqual(['Pending 1', 'Accepted 2', 'Rejected 2']))
    await waitFor(() => expect(rows()).toHaveLength(2))
  })
})

describe('the decided proposals (F-0738)', () => {
  // F-0738 crit. 5, F-0738 crit. 10, F-0738 crit. 12
  it('lists the accepted ones as the server orders them, by address, with nothing to mark', async () => {
    open('pt-BR')
    await screen.findAllByRole('checkbox')
    fireEvent.click(filter()[1])
    expect(window.location.hash).toBe('#/notes/dreaming/accepted')
    await waitFor(() => expect(rows().map((r) => r.getAttribute('href'))).toEqual(['#/notes/dreaming/11', '#/notes/dreaming/p1']))
    expect(pressed()).toEqual(['Aceitas 2'])
    expect(rows()[0]).toHaveTextContent('Substituição · 23/12/2026')
    expect(rows()[0]).toHaveTextContent('Run the tests with go')
    expect(rows()[1]).toHaveTextContent('Nota nova · 21/12/2026 · só desta máquina')
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Aceitar/ })).not.toBeInTheDocument()
    fireEvent.click(filter()[2])
    await waitFor(() => expect(rows().map((r) => r.getAttribute('href'))).toEqual(['#/notes/dreaming/12']))
    fireEvent.click(filter()[0])
    expect(window.location.hash).toBe('#/notes/dreaming')
    await waitFor(() => expect(rows()).toHaveLength(3))
  })

  // F-0738 crit. 14
  it('the keyboard stays on the filter it just used, also with a proposal open', async () => {
    open('en', '11')
    await waitFor(() => expect(pressed()).toEqual(['Accepted 2']))
    for (const i of [2, 0, 1]) {
      filter()[i].focus()
      fireEvent.click(filter()[i])
      await waitFor(() => expect(filter()[i]).toHaveAttribute('aria-pressed', 'true'))
      expect(filter()[i]).toHaveFocus()
    }
  })

  // F-0738 crit. 6, F-0738 crit. 7, F-0738 crit. 8, F-0738 crit. 9
  it('opens an accepted one by its address: the decision, the links and the proposed text, and no button', async () => {
    open('en', '11')
    const p = await panel()
    expect(await within(p).findByRole('heading', { level: 2, name: 'Run the tests with go' })).toBeInTheDocument()
    expect(pressed()).toEqual(['Accepted 2'])
    expect(p).toHaveTextContent(/Accepted.*12\/23\/26, 3:00.PM, by a person/)
    expect(within(p).getByRole('link', { name: 'N-0050' })).toHaveAttribute('href', '#/n/N-0050')
    expect(within(p).getByRole('link', { name: 'N-0007' })).toHaveAttribute('href', '#/n/N-0007')
    expect(p).toHaveTextContent('Run go test.')
    expect(p).toHaveTextContent('the sessions use go test')
    expect(p).toHaveTextContent('always run go test')
    expect(p).not.toHaveTextContent(/Current note|Text of today/)
    expect(within(p).queryByRole('button')).not.toBeInTheDocument()
    expect(within(p).getByRole('link', { name: /All proposals/ })).toHaveAttribute('href', '#/notes/dreaming/accepted')
  })

  // F-0738 crit. 6, F-0738 crit. 7
  it('a rejected one says why, and one with no event, or personal, has no result', async () => {
    open('pt-BR', '12')
    const p = await panel()
    await waitFor(() => expect(p).toHaveTextContent('Motivo da rejeição: not ours'))
    expect(p).toHaveTextContent(/Rejeitada.*22\/12\/2026, 15:00, por uma pessoa/)
    expect(p).not.toHaveTextContent('Nota criada')
    cleanup()
    open('pt-BR', 'p1')
    const q = await panel()
    await waitFor(() => expect(q).toHaveTextContent('Answer in Portuguese.'))
    expect(q).toHaveTextContent('só desta máquina')
    expect(q).not.toHaveTextContent('Nota criada')
    expect(q).not.toHaveTextContent('Aceitar mostra o texto')
  })

  // F-0738 crit. 6, F-0738 crit. 8: what the panel works out from today's
  // notes, or says of an accept still to come, stays out of a decided one.
  it('keeps the checked quotes and drops who cites it today', async () => {
    vi.mocked(fetchDreamDecided).mockResolvedValue([
      past(20, '20', { from: 'notes', removed: ['the old step'], gist: 'Use go.', sessions: [], excerpts: [] }),
      past(21, '19', { from: 'notes', kind: 'retire', why: 'in-code', text: '', result: 'N-0007', proof: [{ file: 'a.go', text: 'func x' }], sessions: [], excerpts: [] }),
      past(22, '18', { from: 'notes', kind: 'check', result: 'F-0042', check: { rule: 'r', how: 'test', where: 'a_test.go', message: 'm', passes: 'ok', fails: 'no' }, sessions: [], excerpts: [] }),
      past(24, '16', { from: 'notes', kind: 'runbook', title: 'Tag it', result: 'RB-0004', removed: [] }),
      past(23, '17', { kind: 'runbook', title: 'Cut a release', result: 'RB-0003', result_note: 'N-0060', keeps: 'By hand.', source_note: 'N-0070' }),
    ])
    const at = async (ref: string) => {
      cleanup()
      open('en', ref)
      const p = await panel()
      await within(p).findByRole('heading', { level: 2 })
      return p
    }
    let p = await at('20')
    expect(p).toHaveTextContent('the old step')
    expect(p).not.toHaveTextContent('Who still cites')
    p = await at('21')
    expect(p).toHaveTextContent('Note retired: N-0007')
    expect(within(p).getByText('func x')).toBeInTheDocument()
    p = await at('22')
    expect(within(p).getByRole('link', { name: 'F-0042' })).toHaveAttribute('href', '#/f/F-0042')
    expect(p).not.toHaveTextContent(/Accepting opens/)
    p = await at('24')
    expect(p).not.toHaveTextContent('Nothing is lost') // F-0739: the history does not say which triggers went
    p = await at('23')
    expect(within(p).getByRole('link', { name: 'RB-0003' })).toBeInTheDocument()
    expect(within(p).getByRole('link', { name: 'N-0060' })).toBeInTheDocument()
    expect(p).toHaveTextContent('By hand.')
    expect(within(p).getByRole('link', { name: 'N-0070' })).toBeInTheDocument()
  })

  // F-0738 crit. 6, F-0738 crit. 7
  it('a contradiction says which side held, with no answer to give', async () => {
    const conflict: DreamProposal = {
      ...past(30, '20'), kind: 'conflict', from: 'notes', target: 'N-0001', title: undefined, question: 'Which day?', settle: 'Look at the release log.', kept: 'N-0001', result: undefined, text: '',
      sides: [{ id: 'N-0001', quote: 'On Tuesdays.', other: 'Deploy on Tuesdays.', stake: 'Releases wait a week.' }, { id: 'CLAUDE.md', quote: 'When green.', other: 'Deploy when green.' }],
    }
    vi.mocked(fetchDreamDecided).mockResolvedValue([conflict, { ...conflict, n: 31, status: 'rejected', kept: undefined, reject_reason: 'both hold' }])
    open('en', '30')
    let p = await panel()
    await within(p).findByRole('heading', { level: 2, name: 'Which day?' })
    expect(p).toHaveTextContent('N-0001 holds')
    expect(p).toHaveTextContent('Deploy on Tuesdays.')
    expect(p).toHaveTextContent('Releases wait a week.')
    expect(p).toHaveTextContent('Look at the release log.')
    expect(p).not.toHaveTextContent('Deploy when green.')
    expect(p).not.toHaveTextContent('line 0')
    expect(within(p).queryByRole('button')).not.toBeInTheDocument()
    cleanup()
    open('pt-BR', '31')
    p = await panel()
    await waitFor(() => expect(p).toHaveTextContent('Motivo da rejeição: Os dois valem'))
    expect(within(p).queryByRole('button')).not.toBeInTheDocument()
  })

  // F-0740 crit. 6, 10
  it('a contradiction answered with each in its case shows the two new notes', async () => {
    const both: DreamProposal = {
      ...past(32, '20'), kind: 'conflict', from: 'notes', target: 'N-0001,N-0002', title: undefined, question: 'Which day?', when: 'Releases or hotfixes.', kept: 'both', result: 'N-0003', result_also: 'N-0004', text: '',
      sides: [{ id: 'N-0001', quote: 'On Tuesdays.', other: 'Loser two.', own: { text: 'Releases on Tuesdays, unlike N-0002.' } }, { id: 'N-0002', quote: 'When green.', other: 'Loser one.', own: { text: 'Hotfixes any day.' } }],
    }
    vi.mocked(fetchDreamDecided).mockResolvedValue([both])
    open('en', '32')
    const p = await panel()
    await within(p).findByRole('heading', { level: 2, name: 'Which day?' })
    expect(p).toHaveTextContent('Each in its case.')
    expect(p).not.toHaveTextContent('both holds')
    expect(within(p).getByRole('link', { name: 'N-0003' })).toBeInTheDocument()
    expect(within(p).getByRole('link', { name: 'N-0004' })).toBeInTheDocument()
    expect(p).toHaveTextContent('In place of: N-0001, N-0002')
    expect(p).toHaveTextContent('Releases or hotfixes.')
    expect(p).toHaveTextContent('Releases on Tuesdays, unlike N-0004.')
    expect(p).toHaveTextContent('If it depends on the case: Releases or hotfixes.')
    expect(p).toHaveTextContent('Hotfixes any day.')
    expect(p).not.toHaveTextContent('Loser')
    expect(within(p).queryByRole('button')).not.toBeInTheDocument()
  })

  // F-0766 crit. 1: a rule of a linked base is neither renamed nor linked.
  it('leaves a base id as written beside the notes it replaced', async () => {
    const both: DreamProposal = {
      ...past(34, '20'), kind: 'conflict', from: 'notes', target: 'N-0001,N-0002', title: undefined, question: 'Which day?', when: 'As plat:N-0009 and N-0010 say.', kept: 'both', result: 'N-0003', result_also: 'N-0004', text: '',
      sides: [{ id: 'N-0001', quote: 'On Tuesdays.', other: 'Loser two.', own: { text: 'Unlike N-0002, as plat:N-0002 says.' } }, { id: 'N-0002', quote: 'When green.', other: 'Loser one.', own: { text: 'Any day.' } }],
    }
    vi.mocked(fetchDreamDecided).mockResolvedValue([both])
    open('en', '34')
    const p = await panel()
    await within(p).findByRole('heading', { level: 2, name: 'Which day?' })
    expect(p).toHaveTextContent('Unlike N-0004, as plat:N-0002 says.')
    expect(within(p).getByRole('link', { name: 'N-0010' })).toBeInTheDocument()
    expect(within(p).queryByRole('link', { name: 'N-0009' })).not.toBeInTheDocument()
  })

  // F-0740 crit. 6: an older cerne that rewrote the queue dropped the two keys
  it('shows no empty block for an each-in-its-case answer that lost its texts', async () => {
    const lost: DreamProposal = {
      ...past(33, '20'), kind: 'conflict', from: 'notes', target: 'N-0001,N-0002', title: undefined, question: 'Which day?', kept: 'both', result: 'N-0003', result_also: 'N-0004', text: '',
      sides: [{ id: 'N-0001', quote: 'On Tuesdays.', other: 'Loser two.' }, { id: 'N-0002', quote: 'When green.', other: 'Loser one.' }],
    }
    vi.mocked(fetchDreamDecided).mockResolvedValue([lost])
    open('en', '33')
    const p = await panel()
    await within(p).findByRole('heading', { level: 2, name: 'Which day?' })
    expect(p).toHaveTextContent('Each in its case.')
    expect(p).toHaveTextContent('On Tuesdays.')
    expect(within(p).getByRole('link', { name: 'N-0004' })).toBeInTheDocument()
    expect(p).not.toHaveTextContent(/With each in its case|If it depends|Loser/)
  })

  // F-0738 crit. 9
  it('waits for the history before saying a proposal does not exist', async () => {
    let land = (_: DreamProposal[]) => {}
    vi.mocked(fetchDreamDecided).mockReset().mockReturnValue(new Promise((r) => { land = r }))
    open('en', '99')
    const p = await panel()
    expect(p).not.toHaveTextContent('not found')
    await act(async () => land([swapped]))
    expect(within(p).getByRole('heading', { level: 2 })).toHaveTextContent('Proposal 99 was not found')
  })

  // F-0738 crit. 9: the result of a decision made here stays, and coming back
  // to it later, or from the history, opens the decided one.
  it('a decision made here keeps its result, and later opens as history', async () => {
    vi.mocked(fetchDreamProposals).mockReset().mockResolvedValueOnce(queueOf([base, second], 2, 1)).mockResolvedValue(queueOf([second], 3, 1))
    vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'N-0051', diff: '', memory_dir: '' })
    open('en', '1')
    fireEvent.click(await screen.findByRole('button', { name: 'Accept' }))
    const p = await panel()
    expect(await within(p).findByText('Next:')).toBeInTheDocument()
    expect(pressed()).toEqual(['Pending 1'])
    expect(fetchDreamDecided).not.toHaveBeenCalled()
    vi.mocked(fetchDreamDecided).mockResolvedValue([past(1, '24', { result: 'N-0051' }), swapped])
    fireEvent.click(filter()[1])
    await waitFor(() => expect(rows()).toHaveLength(2))
    fireEvent.click(rows()[0])
    const q = await panel()
    await waitFor(() => expect(q).toHaveTextContent(/Accepted.*12\/24\/26/))
    expect(pressed()).toEqual(['Accepted 3'])
    expect(within(q).queryByText('Next:')).not.toBeInTheDocument()
  })

  // F-0738 crit. 11
  it('each state says when it has none, with the filter in sight', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([], 1, 0))
    vi.mocked(fetchDreamDecided).mockResolvedValue([swapped])
    open('pt-BR')
    expect(await screen.findByText('Nada para decidir.')).toBeInTheDocument()
    expect(counts()).toEqual(['Pendentes 0', 'Aceitas 1', 'Rejeitadas 0'])
    fireEvent.click(filter()[2])
    expect(await screen.findByText('Nenhuma proposta rejeitada.')).toBeInTheDocument()
    cleanup()
    vi.mocked(fetchDreamDecided).mockResolvedValue([])
    open('en', 'accepted')
    expect(await screen.findByText('No proposal was accepted yet.')).toBeInTheDocument()
  })

  it('a history that cannot be read says so, with a retry', async () => {
    vi.mocked(fetchDreamDecided).mockRejectedValue(new Error('HTTP 500'))
    open('en', 'accepted')
    expect(await screen.findByText('Could not read the proposals: HTTP 500')).toBeInTheDocument()
    expect(counts()).toEqual(['Pending 2', 'Accepted 2', 'Rejected 1'])
  })
})
