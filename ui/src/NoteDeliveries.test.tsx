import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { NoteDetail } from './Notes'
import { I18nProvider } from './i18n'
import type { Note, NoteDetail as NoteDetailData } from './api'
import { fetchNote } from './api'

const note: Note = {
  id: 'N-0001',
  title: 'Nota viva',
  state: 'active',
  created_at: '2026-07-25T00:00:00Z',
  updated_at: '2026-07-25T00:00:00Z',
}

const withDeliveries: NoteDetailData = {
  note,
  doc: 'Corpo da nota.',
  errata: '',
  // Keys as Go's JSON sends them (sorted); the page orders them like note show.
  by_channel: { bash: 2, context: 1, edit: 3, prompt: 1 },
  recent_deliveries: [
    { ts: '2026-12-05T13:00:00Z', channel: 'context', target: 'montar o painel' },
    { ts: '2026-12-05T11:00:00Z', channel: 'bash', target: 'go test' },
    { ts: '2026-12-05T10:00:00Z', channel: 'prompt', target: '' },
    { ts: '2026-12-05T09:00:00Z', channel: 'edit', target: 'a.go' },
  ],
}

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchNote: vi.fn(),
  fetchGraph: vi.fn(async () => ({ nodes: [], edges: [] })),
}))
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

beforeEach(() => cleanup())
afterEach(() => localStorage.clear())

// F-0577 crit. 3: the open note shows the count by channel and the recent
// deliveries with date, channel and target, in both languages.
describe('Nota — por onde chegou (F-0577)', () => {
  it('pt-BR: contagem por canal e entregas recentes', async () => {
    localStorage.setItem('cerne-lang', 'pt-BR')
    vi.mocked(fetchNote).mockResolvedValue(withDeliveries)
    render(<I18nProvider><NoteDetail id="N-0001" /></I18nProvider>)
    expect(await screen.findByText('Entregas por canal')).toBeInTheDocument()
    expect(screen.getByText('edição 3')).toBeInTheDocument()
    expect(screen.getByText('comando 2')).toBeInTheDocument()
    expect(screen.getByText('lembrete no prompt 1')).toBeInTheDocument()
    expect(screen.getByText('pacote do cerne context 1')).toBeInTheDocument()
    expect(screen.getByText('go test')).toBeInTheDocument()
    expect(screen.getByText('montar o painel')).toBeInTheDocument()
    expect(screen.getAllByText('2026-12-05')).toHaveLength(4)
  })

  it('en: labels in English', async () => {
    localStorage.setItem('cerne-lang', 'en')
    vi.mocked(fetchNote).mockResolvedValue(withDeliveries)
    render(<I18nProvider><NoteDetail id="N-0001" /></I18nProvider>)
    expect(await screen.findByText('Deliveries by channel')).toBeInTheDocument()
    expect(screen.getByText('edit 3')).toBeInTheDocument()
    expect(screen.getByText('command 2')).toBeInTheDocument()
    expect(screen.getByText('prompt reminder 1')).toBeInTheDocument()
    expect(screen.getByText('context pack 1')).toBeInTheDocument()
    const tags = screen.getAllByText(/^(edit|command|prompt reminder|context pack) \d$/).map((e) => e.textContent)
    expect(tags).toEqual(['edit 3', 'command 2', 'prompt reminder 1', 'context pack 1'])
  })

  it('nota sem entrega mostra uma linha só', async () => {
    localStorage.setItem('cerne-lang', 'en')
    vi.mocked(fetchNote).mockResolvedValue({ note, doc: 'Corpo da nota.', errata: '' })
    render(<I18nProvider><NoteDetail id="N-0001" /></I18nProvider>)
    expect(await screen.findByText('No delivery recorded.')).toBeInTheDocument()
    expect(screen.queryByRole('list')).toBeNull()
  })
})
