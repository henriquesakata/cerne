import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { DreamQueueProvider, useDreamCount } from './dreamQueue'
import { fetchDreamProposals, type DreamProposal, type DreamQueue } from './api'
import { I18nProvider } from './i18n'
import { queueOf } from './testDreamQueue'

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchDreamProposals: vi.fn(),
}))
const live = vi.hoisted(() => ({ activePid: 'a', version: 0, projects: [] as { pid: string; dream?: boolean }[] }))
vi.mock('./live', () => ({ useProjects: () => live, useLiveVersion: () => live.version }))

const queue = (n: number) => Array.from({ length: n }, (_, i) => ({ n: i + 1 }) as DreamProposal)
const Count = () => <output>{String(useDreamCount())}</output>
const ui = () => <I18nProvider><DreamQueueProvider><Count /></DreamQueueProvider></I18nProvider>

beforeEach(() => {
  cleanup()
  vi.mocked(fetchDreamProposals).mockReset()
  Object.assign(live, { activePid: 'a', version: 0, projects: [{ pid: 'a', dream: true }, { pid: 'b', dream: true }] })
})

describe('the dream queue every screen reads', () => {
  // F-0723 crit. 4, F-0723 crit. 8
  it('is unknown until read, follows the backend, and keeps the last value when a reread fails', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce(queueOf(queue(3))).mockResolvedValueOnce(queueOf(queue(2))).mockRejectedValue(new Error('HTTP 500'))
    const { rerender } = render(ui())
    expect(screen.getByRole('status')).toHaveTextContent('null')
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('3'))
    live.version = 1
    rerender(ui())
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('2'))
    live.version = 2
    rerender(ui())
    await waitFor(() => expect(fetchDreamProposals).toHaveBeenCalledTimes(3))
    await act(async () => {})
    expect(screen.getByRole('status')).toHaveTextContent('2')
  })

  // F-0723 crit. 8
  it('counts a first read that fails as none', async () => {
    vi.mocked(fetchDreamProposals).mockRejectedValue(new Error('HTTP 404'))
    render(ui())
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('0'))
  })

  // F-0723 crit. 8
  it('drops the count of the previous project until the new one lands', async () => {
    let land = (_: DreamQueue) => {}
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce(queueOf(queue(3))).mockReturnValueOnce(new Promise((r) => { land = r }))
    const { rerender } = render(ui())
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('3'))
    live.activePid = 'b'
    rerender(ui())
    expect(screen.getByRole('status')).toHaveTextContent('null')
    await act(async () => land(queueOf(queue(1))))
    expect(screen.getByRole('status')).toHaveTextContent('1')
  })

  // F-0723 crit. 19
  it.each([false, undefined])('asks for nothing and counts none with the dream off (%s)', async (dream) => {
    live.projects = [{ pid: 'a', dream }]
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf(queue(3)))
    const { rerender } = render(ui())
    await act(async () => {})
    expect(screen.getByRole('status')).toHaveTextContent('0')
    expect(fetchDreamProposals).not.toHaveBeenCalled()
    live.projects = [{ pid: 'a', dream: true }] // turned on in Settings
    rerender(ui())
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('3'))
  })

  // F-0724 crit. 10: a stale proposal waits for nobody.
  it('does not count the stale ones', async () => {
    const [a, b] = queue(2)
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf([a, { ...b, stale_note: 'N-0001', stale_why: 'changed' }]))
    render(ui())
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('1'))
  })
})
