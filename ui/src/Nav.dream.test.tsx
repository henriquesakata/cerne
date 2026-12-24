import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Nav, { pageName } from './Nav'
import { DreamQueueProvider } from './dreamQueue'
import { I18nProvider, type Messages } from './i18n'
import { fetchDreamProposals, type DreamProposal } from './api'
import { queueOf } from './testDreamQueue'

// The sign on the menu while dream proposals wait for a person (F-0723).
const live = vi.hoisted(() => ({ version: 0, dream: true }))
vi.mock('./live', () => ({
  useProjects: () => ({ projects: [{ pid: 'p1', name: 'P1', dream: live.dream }], activePid: 'p1', setActivePid: () => {}, changed: new Set<string>(), version: live.version, lastChange: { pid: '', seq: 0 } }),
  useLiveVersion: () => live.version,
}))
vi.mock('./NotificationBell', () => ({ default: () => null }))
vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchVersion: vi.fn(async () => ''),
  fetchDreamProposals: vi.fn(),
}))

const queue = (n: number) => Array.from({ length: n }, (_, i) => ({ n: i + 1 }) as DreamProposal)
const ui = (hash = '#/kanban') => <I18nProvider><DreamQueueProvider><Nav hash={hash} /></DreamQueueProvider></I18nProvider>
const signs = (c: HTMLElement) => c.querySelectorAll('.pending-sign').length

beforeEach(() => {
  cleanup()
  localStorage.setItem('cerne-lang', 'pt-BR')
  vi.mocked(fetchDreamProposals).mockReset()
  Object.assign(live, { version: 0, dream: true })
})

describe('Nav with dream proposals waiting', () => {
  // F-0723 crit. 1, F-0723 crit. 2, F-0723 crit. 9
  it.each([
    ['pt-BR', 'Conhecimento', 'Notas', '12 propostas do dreaming para decidir'],
    ['en', 'Knowledge', 'Notes', '12 dreaming proposals to decide'],
  ])('%s: the sign is on the group, and on Notes with the count', async (lang, group, notes, says) => {
    localStorage.setItem('cerne-lang', lang)
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf(queue(12)))
    const { container } = render(ui())
    const btn = await screen.findByRole('button', { name: new RegExp(`^${group}.*${says}`) })
    expect(signs(btn)).toBe(1)
    expect(btn).not.toHaveTextContent(/12(?! )/) // the number is on the item; the button says it to a screen reader
    expect(signs(container)).toBe(1) // no other group
    fireEvent.click(btn)
    const item = within(screen.getByRole('menu')).getByRole('menuitem', { name: new RegExp(`^${notes}.*${says}`) })
    expect(item).toHaveAttribute('href', '#/notes')
    expect(signs(item)).toBe(1)
    expect(within(item).getByText('12')).toBeInTheDocument()
    expect(signs(screen.getByRole('menu'))).toBe(1)
  })

  // F-0723 crit. 3, F-0723 crit. 4
  it('follows the queue without a reload, and only an empty queue takes it away', async () => {
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce(queueOf(queue(2))).mockResolvedValueOnce(queueOf(queue(1))).mockResolvedValue(queueOf([]))
    const { container, rerender } = render(ui())
    await screen.findByRole('button', { name: /2 propostas/ })
    rerender(ui('#/notes/dreaming')) // seen, not decided
    expect(signs(container)).toBe(1)
    live.version = 1
    rerender(ui('#/notes/dreaming'))
    await screen.findByRole('button', { name: /1 proposta do/ })
    live.version = 2
    rerender(ui('#/notes/dreaming'))
    await waitFor(() => expect(signs(container)).toBe(0))
    expect(screen.getByRole('button', { name: /^Conhecimento/ })).toHaveTextContent(/^Conhecimento ▾$/)
  })

  // F-0723 crit. 8, F-0723 crit. 19
  it('has no sign without the route, nor with the dream off', async () => {
    vi.mocked(fetchDreamProposals).mockRejectedValueOnce(new Error('HTTP 404'))
    const first = render(ui())
    await waitFor(() => expect(fetchDreamProposals).toHaveBeenCalled())
    expect(signs(first.container)).toBe(0)
    cleanup()
    live.dream = false
    vi.mocked(fetchDreamProposals).mockResolvedValue(queueOf(queue(3)))
    expect(signs(render(ui()).container)).toBe(0)
  })

  it('a back link to the screen names it', () => {
    const nav = { notes: 'Notes' } as Messages['nav']
    expect(pageName('#/notes/dreaming/4', nav)).toBe('Dreaming')
    expect(pageName('#/notes', nav)).toBe('Notes')
  })
})
