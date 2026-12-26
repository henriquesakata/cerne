import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Dreaming from './Dreaming'
import { DreamQueueProvider } from './dreamQueue'
import Experiences from './Experiences'
import { I18nProvider } from './i18n'
import { entityHref } from './entityRoute'
import { decideDream, fetchDreamProposals, fetchExperiences, type DreamProposal, type ExperienceItem, type LessonsPage } from './api'

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchDreamProposals: vi.fn(),
  fetchDreamDecided: vi.fn(async () => []),
  decideDream: vi.fn(),
  fetchExperiences: vi.fn(),
}))
vi.mock('./live', () => ({ useProjects: () => ({ activePid: 'a', projects: [{ pid: 'a', dream: true }] }), useLiveVersion: () => 0 }))

const text = '# Lições de hooks\n\n## O que costuma dar errado\n\n1. **O hook repete.** Marque uma vez. (F-0001, B-0002)\n\n## O que funcionou\n\nNada registrado.\n'
const page: LessonsPage = { component: 'hooks', text, written_at: '2026-12-26T12:00:00Z', cards: 111 }
const card: ExperienceItem = { id: 'F-0001', title: 'Um card', state: 'done', components: ['hooks'], completed_at: '2026-12-01T00:00:00Z', rework: 0, critic_majors: 0, rounds_lost: 0 }
const proposal: DreamProposal = {
  n: 7, kind: 'lessons', scope: 'project', target: 'hooks', title: 'Lições de hooks', text, reason: '', count: 2, sessions: ['card:F-0001', 'card:B-0002'], excerpts: [],
  current: '', lessons: { cards: ['F-0001', 'B-0002', 'F-0003'], until: '2026-12-26T12:00:00Z' },
}

beforeEach(() => {
  cleanup()
  localStorage.setItem('cerne-lang', 'pt-BR')
  vi.mocked(decideDream).mockReset()
})

const experiences = async (lessons: LessonsPage | undefined) => {
  vi.mocked(fetchExperiences).mockImplementation(async (_, component) => ({ items: [card], total: 1, ...(component && lessons ? { lessons } : {}) }))
  render(<I18nProvider><Experiences /></I18nProvider>)
  fireEvent.click(await screen.findByRole('button', { name: /hooks/ }))
}
const dreaming = (proposals: DreamProposal[], hash: string, due?: { component: string; cards: number }[]) => {
  vi.mocked(fetchDreamProposals).mockResolvedValue({ proposals, accepted: 0, rejected: 0, lessons_due: due })
  render(<I18nProvider><DreamQueueProvider><Dreaming hash={hash} /></DreamQueueProvider></I18nProvider>)
}

describe('the lessons page of a component', () => {
  // F-0752 crit. 9
  it('is above the experiences of its component, with its date, its cards and a link on each citation', async () => {
    await experiences(page)
    const region = await screen.findByRole('region', { name: 'Lições de hooks' })
    expect(region).toHaveTextContent('de 111 cards')
    expect(region).toHaveTextContent(/26/)
    expect(within(region).getByRole('link', { name: 'F-0001' })).toHaveAttribute('href', '#/f/F-0001')
    expect(within(region).getByRole('link', { name: 'B-0002' })).toHaveAttribute('href', '#/f/B-0002')
    expect(region.compareDocumentPosition(screen.getByText('Um card')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  // F-0752 crit. 9
  it('gives the command when the component has no page, and nothing without the filter', async () => {
    await experiences(undefined)
    expect(await screen.findByText('cerne dream --lessons hooks')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Limpar' }))
    await screen.findByText('Um card')
    expect(screen.queryByText('cerne dream --lessons hooks')).toBeNull()
  })

  // F-0752 crit. 5, 6, 8
  it('is read whole before it is accepted, and a new version says what it changes', async () => {
    dreaming([{ ...proposal, current: 'x', lessons_diff: { added: ['**Nova.** a (F-0003)'], removed: ['**Velha.** b (F-0001)'], changed: [{ before: 'c (F-0001)', after: 'd (F-0001)' }] } }], '#/notes/dreaming/7')
    const panel = await screen.findByRole('region', { name: 'Proposta escolhida' })
    expect(panel).toHaveTextContent('Página de lições')
    expect(panel).toHaveTextContent('de 3 cards')
    expect(within(panel).getAllByRole('link', { name: 'B-0002' })[0]).toHaveAttribute('href', '#/f/B-0002')
    expect(within(panel).getByText('Entram (1)')).toBeInTheDocument()
    expect(within(panel).getByText('Saem (1)')).toBeInTheDocument()
    expect(within(panel).getByText('Mudam (1)')).toBeInTheDocument()
    expect(within(panel).queryByText(/Trechos/)).toBeNull()
    vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'wiki:lessons/hooks', diff: '', memory_dir: '' })
    fireEvent.click(within(panel).getByRole('button', { name: 'Aceitar' }))
    expect(await screen.findByRole('link', { name: 'wiki:lessons/hooks' })).toHaveAttribute('href', '#/wiki/lessons/hooks')
  })

  // F-0755 crit. 5
  it('can be accepted with others, unless it is stale', async () => {
    dreaming([proposal, { ...proposal, n: 8, target: 'ui', title: 'Lições de ui' }, { ...proposal, n: 9, target: 'cost', title: 'Lições de cost', stale_note: 'wiki:lessons/cost', stale_why: 'changed' }], '#/notes/dreaming')
    vi.mocked(decideDream).mockResolvedValue({ ok: true, id: 'wiki:lessons/hooks', diff: '', memory_dir: '' })
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Marcar: Lições de hooks' }))
    expect(screen.queryByRole('checkbox', { name: 'Marcar: Lições de cost' })).toBeNull()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Marcar: Lições de ui' }))
    fireEvent.click(screen.getByRole('button', { name: 'Aceitar 2' }))
    await waitFor(() => expect(vi.mocked(decideDream).mock.calls).toEqual([['7', 'accept'], ['8', 'accept']]))
  })

  // F-0752 crit. 7
  it('is said to be worth redoing, with the command, also with nothing to decide', async () => {
    dreaming([], '#/notes/dreaming', [{ component: 'hooks', cards: 12 }])
    expect(await screen.findByText(/lições de hooks pode ser refeita: 12 cards/)).toBeInTheDocument()
    expect(screen.getByText('cerne dream --lessons hooks')).toBeInTheDocument()
  })

  it('has its route', () => {
    expect(entityHref('wiki:lessons/hooks')).toBe('#/wiki/lessons/hooks')
  })
})
