import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Notes, { NoteDetail } from './Notes'
import type { Note, PromoteRow, StateResponse } from './api'
import { fetchNote, fetchState, promoteNotes, promoteTable } from './api'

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
  refusals: [{ code: 'similar', values: { target: 'plat:N-0009', title: 'almost the same' }, text: 'similar to plat:N-0009: point at it with --as plat:N-0009', force: true }],
}

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchState: vi.fn(async () => state),
  fetchDreamProposals: vi.fn(async () => ({ proposals: [], accepted: 0, rejected: 0 })),
  promoteTable: vi.fn(),
  fetchNote: vi.fn(),
  fetchGraph: vi.fn(async () => ({ nodes: [], edges: [] })),
  promoteNotes: vi.fn(async () => ({ ok: true, results: [{ id: 'N-0001', action: 'point', target: 'plat:N-0009', kept: true }] })),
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
    // the sentence is the screen's, in its language and with its controls
    await screen.findByText(/há uma nota parecida na base, plat:N-0009 \(almost the same\)/)
    expect(document.body.textContent).not.toMatch(/--as|--force|similar to/)
    expect(promoteTable).toHaveBeenLastCalledWith('plat', [{ id: 'N-0001' }])
    // a refused row says why and nothing of what would happen to it
    expect(screen.queryByText(/criar uma nota nova/)).not.toBeInTheDocument()
    expect(screen.queryByText(/bash:git push/)).not.toBeInTheDocument()
    expect(screen.getByText(/scripts\/run\.sh/)).toBeInTheDocument()
    // refused: nothing to confirm until forced or pointed
    expect(screen.getByRole('button', { name: /^Levar 0/ })).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /Criar esta mesmo assim/ }))
    expect(screen.getByRole('button', { name: /^Levar 1/ })).toBeEnabled()
    expect(screen.getByText(/gatilho bash:git push/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Apontar para plat:N-0009' }))
    await waitFor(() => expect(promoteTable).toHaveBeenLastCalledWith('plat', [{ id: 'N-0001', as: 'plat:N-0009' }]))
    await screen.findByText(/aponta para plat:N-0009/)
    fireEvent.click(screen.getByRole('button', { name: /^Levar 1/ }))
    await screen.findByText(/N-0001 → plat:N-0009: aponta para a nota de plat; fica aqui como uma linha/)
    expect(promoteNotes).toHaveBeenCalledWith({ base: 'plat', rows: [pointed] })
  })

  // F-0767 crit. 4: forcing is a choice of each note, sent on its row.
  it('forces only the row the person ticked', async () => {
    const other: PromoteRow = { ...row, id: 'N-0002', title: 'only here' }
    vi.mocked(promoteTable).mockResolvedValue({ ok: true, table: { base: 'plat', rows: [row, other] } })
    vi.mocked(fetchState).mockResolvedValue({ ...state, note_candidates: { 'N-0001': 'plat', 'N-0002': 'plat' } })
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Levar a uma base ligada' }))
    fireEvent.click(screen.getByRole('button', { name: 'Ver a tabela' }))
    const boxes = await screen.findAllByRole('checkbox', { name: /Criar esta mesmo assim/ })
    fireEvent.click(boxes[0])
    fireEvent.click(screen.getByRole('button', { name: /^Levar 1/ }))
    await waitFor(() => expect(promoteNotes).toHaveBeenCalledWith({ base: 'plat', rows: [{ ...row, force: true }, other] }))
  })

  // F-0767 crit. 4, 5: pointing one note makes the table again and keeps what
  // the person chose on the others; a pointed note can stop pointing.
  it('keeps a forced row when another one is pointed, and lets it stop pointing', async () => {
    const other: PromoteRow = { ...row, id: 'N-0002', title: 'only here' }
    const pointed: PromoteRow = { ...row, as: 'plat:N-0009', action: 'point', target: { id: 'plat:N-0009', title: 'almost the same' }, similar: [], refusals: [] }
    vi.mocked(promoteTable)
      .mockResolvedValueOnce({ ok: true, table: { base: 'plat', rows: [row, other] } })
      .mockResolvedValue({ ok: true, table: { base: 'plat', rows: [pointed, { ...other, force: true }] } })
    vi.mocked(fetchState).mockResolvedValue({ ...state, note_candidates: { 'N-0001': 'plat', 'N-0002': 'plat' } })
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Levar a uma base ligada' }))
    fireEvent.click(screen.getByRole('button', { name: 'Ver a tabela' }))
    fireEvent.click((await screen.findAllByRole('checkbox', { name: /Criar esta mesmo assim/ }))[1])
    fireEvent.click(screen.getAllByRole('button', { name: 'Apontar para plat:N-0009' })[0])
    await waitFor(() => expect(promoteTable).toHaveBeenLastCalledWith('plat', [{ id: 'N-0001', as: 'plat:N-0009' }, { id: 'N-0002', force: true }]))
    fireEvent.click(await screen.findByRole('button', { name: 'Deixar de apontar' }))
    await waitFor(() => expect(promoteTable).toHaveBeenLastCalledWith('plat', [{ id: 'N-0001' }, { id: 'N-0002', force: true }]))
  })

  // F-0767 crit. 5: every refusal that says "point at" has its button.
  it.each([
    ['differs', { target: 'plat:N-0010', fields: 'text' }, 'plat:N-0010'],
    ['glossary', { target: 'plat:N-0011', term: 'Tenant' }, 'plat:N-0011'],
    ['gone_superseded', { old: 'plat:N-0010', new: 'plat:N-0012' }, 'plat:N-0012'],
  ])('offers the note a %s refusal names', async (code, values, id) => {
    vi.mocked(promoteTable).mockResolvedValue({ ok: true, table: { base: 'plat', rows: [{ ...row, refusals: [{ code, values, text: 'x', force: false }] }] } })
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Levar a uma base ligada' }))
    fireEvent.click(screen.getByRole('button', { name: 'Ver a tabela' }))
    await screen.findByText(new RegExp(`"Apontar para ${id}"`))
    expect(screen.getByRole('button', { name: `Apontar para ${id}` })).toBeEnabled()
  })

  // F-0767 crit. 14: a failure is said in the viewer's language too.
  it('says a failure and an unread table in the viewer language', async () => {
    vi.mocked(promoteTable)
      .mockResolvedValueOnce({ ok: false, error: 'the base was not consulted: x', code: 'base_unread', values: { base: 'plat' } })
      .mockResolvedValue({ ok: true, table: { base: 'plat', rows: [{ ...row, refusals: [] }] } })
    vi.mocked(promoteNotes).mockResolvedValueOnce({ ok: true, results: [{ id: 'N-0001', action: 'create', kept: false, failure: { code: 'end_warns', values: { copy: 'plat:N-0010', keeps: 'triggers' }, text: 'the rule is in the base' } }] })
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Levar a uma base ligada' }))
    fireEvent.click(screen.getByRole('button', { name: 'Ver a tabela' }))
    await screen.findByText(/A base plat não foi consultada/)
    fireEvent.click(screen.getByRole('button', { name: 'Ver a tabela' }))
    fireEvent.click(await screen.findByRole('button', { name: /^Levar 1/ }))
    await screen.findByText(/plat:N-0010.*agora tem gatilhos/)
    expect(document.body.textContent).not.toMatch(/the rule is in the base|not consulted/)
  })

  it('offers nothing without a linked base', async () => {
    vi.mocked(fetchState).mockResolvedValue({ ...state, linked_bases: undefined, note_candidates: undefined })
    render(<Notes />)
    await screen.findByText('only here')
    expect(screen.queryByRole('button', { name: 'Levar a uma base ligada' })).not.toBeInTheDocument()
    expect(screen.queryByRole('checkbox', { name: 'Só as candidatas' })).not.toBeInTheDocument()
  })
})

// F-0791 crit. 6, 12: the ids that go marked and the files nobody can open are
// two lines, and a line the mark takes past the cap is said in the screen's words.
describe('Notes: whose ids a promoted note cites', () => {
  const open = async (r: PromoteRow) => {
    vi.mocked(promoteTable).mockResolvedValue({ ok: true, table: { base: 'plat', rows: [r] } })
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Levar a uma base ligada' }))
    fireEvent.click(screen.getByRole('button', { name: 'Ver a tabela' }))
  }

  it('separates the ids from the files', async () => {
    await open({ ...row, refusals: [], similar: [], origin_ids: ['N-0006', 'outra:N-0001'] })
    await screen.findByText("ids que não são da base, gravados como: origin:N-0006 · origin:outra:N-0001")
    expect(screen.getByText('arquivos e imagens que ninguém da base abre: scripts/run.sh')).toBeInTheDocument()
  })

  it.each([
    ['gist_too_long', /com origin: na frente dos ids, o resumo passa a ter 167 caracteres/],
    ['question_too_long', /com origin: na frente dos ids, uma pergunta passa a ter 167 caracteres/],
  ])('says why %s is refused', async (code, why) => {
    await open({ ...row, refusals: [{ code, values: { id: 'N-0001', runes: '167' }, text: 'x', force: false }] })
    await screen.findByText(why)
  })
})

// F-0767 crit. 10, 14: the note's page says where the rule went, under today's
// name, and on a base's note where it came from.
describe('NoteDetail: linked bases', () => {
  const ref = { backend: 'git@host:team/plat.git', branch: 'main', id: 'N-0005' }
  const detail = (extra: Partial<Note>, promoted_base?: string) => ({
    note: { ...note('N-0001', 'serves all'), ...extra },
    doc: 'body',
    errata: '',
    promoted_base,
  })

  it('shows where it was promoted in place of the bare reason', async () => {
    vi.mocked(fetchNote).mockResolvedValue(detail({ state: 'superseded', reason: 'promoted to a linked base', promoted_to: ref }, 'plat'))
    render(<NoteDetail id="N-0001" />)
    await screen.findByText('Levada para plat:N-0005')
    expect(document.body.textContent).not.toContain('promoted to a linked base')
  })

  it('shows where a base note came from', async () => {
    vi.mocked(fetchNote).mockResolvedValue(detail({ origin: { backend: 'git@host:team/app.git', branch: 'main', id: 'N-0002' } }))
    render(<NoteDetail id="N-0001" />)
    await screen.findByText('Veio de N-0002 de git@host:team/app.git, branch main')
  })
})
