import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Notes from './Notes'
import type { Note, PromoteRow, StateResponse } from './api'
import { fetchState, promoteNotes, promoteTable } from './api'

const note = (id: string, title: string): Note => ({
  id,
  title,
  state: 'active',
  created_at: '2026-07-25T00:00:00Z',
  updated_at: '2026-07-25T00:00:00Z',
})

const state: StateResponse = {
  project: { name: 'Projeto Demo', modules: [] },
  features: [],
  decisions: [],
  references: [],
  runbooks: [],
  notes: [note('N-0001', 'serves all'), note('N-0002', 'only here')],
  note_candidates: { 'N-0001': 'plat' },
  linked_bases: ['plat'],
}

const row: PromoteRow = {
  id: 'N-0001',
  title: 'serves all',
  action: 'create',
  similar: [{ id: 'plat:N-0009', title: 'almost the same' }],
  keeps: ['triggers'],
  not_sent: ['trigger bash:git push'],
  only_here: ['scripts/run.sh'],
  refusals: [{ text: 'similar to plat:N-0009', force: true }],
}

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchState: vi.fn(async () => state),
  fetchDreamProposals: vi.fn(async () => ({ proposals: [], accepted: 0, rejected: 0 })),
  promoteTable: vi.fn(),
  promoteNotes: vi.fn(async () => ({ ok: true, results: [{ id: 'N-0001', line: 'N-0001 → plat:N-0009: points at the note of plat; kept here as one line pointing there' }] })),
}))
vi.mock('./live', () => ({ useLiveVersion: () => 0, useProjects: () => ({ activePid: 'a', projects: [{ pid: 'a', dream: false }] }) }))

beforeEach(() => {
  cleanup()
  vi.mocked(fetchState).mockResolvedValue(state)
  vi.mocked(promoteTable).mockReset()
  vi.mocked(promoteNotes).mockClear()
})

// F-0767 crit. 14: the Notes screen filters the candidates and promotes them
// with the table the person saw.
describe('Notes: promote to a linked base', () => {
  it('filters the candidates and marks them', async () => {
    render(<Notes />)
    await screen.findByText('only here')
    expect(screen.getByText('candidata a plat')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Só as candidatas' }))
    expect(screen.queryByText('only here')).not.toBeInTheDocument()
  })

  it('shows the table, lets the person point at a base note and sends back what was seen', async () => {
    const pointed: PromoteRow = { ...row, as: 'plat:N-0009', action: 'point', target: { id: 'plat:N-0009', title: 'almost the same' }, similar: [], refusals: [] }
    vi.mocked(promoteTable)
      .mockResolvedValueOnce({ ok: true, table: { base: 'plat', rows: [row] } })
      .mockResolvedValueOnce({ ok: true, table: { base: 'plat', rows: [pointed] } })
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Levar a uma base ligada' }))
    fireEvent.click(screen.getByRole('button', { name: 'Ver a tabela' }))
    await screen.findByText(/similar to plat:N-0009/)
    expect(promoteTable).toHaveBeenLastCalledWith('plat', [{ id: 'N-0001' }])
    expect(screen.getByText(/trigger|gatilho/i, { selector: '.promote-not-sent' })).toHaveTextContent('bash:git push')
    expect(screen.getByText(/scripts\/run\.sh/)).toBeInTheDocument()
    // refused: nothing to confirm until forced or pointed
    expect(screen.getByRole('button', { name: /^Levar 0/ })).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /Criar mesmo assim/ }))
    expect(screen.getByRole('button', { name: /^Levar 1/ })).toBeEnabled()
    fireEvent.click(screen.getByRole('button', { name: 'Apontar para plat:N-0009' }))
    await waitFor(() => expect(promoteTable).toHaveBeenLastCalledWith('plat', [{ id: 'N-0001', as: 'plat:N-0009' }]))
    await screen.findByText(/aponta para plat:N-0009/)
    fireEvent.click(screen.getByRole('button', { name: /^Levar 1/ }))
    await screen.findByText(/kept here as one line pointing there/)
    expect(promoteNotes).toHaveBeenCalledWith({ base: 'plat', rows: [pointed] }, true)
  })

  it('offers nothing without a linked base', async () => {
    vi.mocked(fetchState).mockResolvedValue({ ...state, linked_bases: undefined, note_candidates: undefined })
    render(<Notes />)
    await screen.findByText('only here')
    expect(screen.queryByRole('button', { name: 'Levar a uma base ligada' })).not.toBeInTheDocument()
    expect(screen.queryByRole('checkbox', { name: 'Só as candidatas' })).not.toBeInTheDocument()
  })
})
