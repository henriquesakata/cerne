import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { DecisionDetail } from './Decisions'
import { RunbookDetail } from './Runbooks'
import { NoteDetail } from './Notes'
import type { DocWrite } from './api'
import { fetchDecision, fetchNote, fetchRunbook } from './api'

const at = '2026-12-15T10:00:00Z'
const base = { state: 'active', created_at: at, updated_at: at }
const writes: DocWrite[] = [
  { provider: 'anthropic', model: 'claude-opus-5-5', source: 'transcript', session: 's-1', at: '2026-11-02T12:00:00Z' },
  { provider: 'openai', model: 'gpt-x', source: 'declared', session: 's-2', at: '2026-11-04T12:00:00Z' },
]
let current: DocWrite[] | undefined

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchDecision: vi.fn(async () => ({ decision: { id: 'D-0001', title: 'Decisão', ...base }, doc: 'Corpo.', informed_by: [], errata: '', writes: current })),
  fetchRunbook: vi.fn(async () => ({ runbook: { id: 'RB-0001', title: 'Runbook', ...base }, doc: 'Corpo.', errata: '', writes: current })),
  fetchNote: vi.fn(async () => ({ note: { id: 'N-0001', title: 'Nota', ...base }, doc: 'Corpo.', errata: '', writes: current })),
  fetchGraph: vi.fn(async () => ({ nodes: [], edges: [] })),
  fetchState: vi.fn(async () => ({ project: { name: 'P', modules: [] }, features: [], decisions: [], references: [], runbooks: [], notes: [] })),
}))
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

beforeEach(() => {
  cleanup()
  current = undefined
  vi.mocked(fetchDecision).mockClear()
  vi.mocked(fetchRunbook).mockClear()
  vi.mocked(fetchNote).mockClear()
})

const screens = [
  ['decisão', <DecisionDetail key="d" id="D-0001" />],
  ['runbook', <RunbookDetail key="r" id="RB-0001" />],
  ['nota', <NoteDetail key="n" id="N-0001" />],
] as const

// F-0621 crit. 5: the writer line shows on the three screens, and is absent
// when the entity has no recorded write.
describe.each(screens)('autoria — %s', (_name, node) => {
  it('mostra quem escreveu e a última alteração', async () => {
    current = writes
    render(node)
    expect(await screen.findByText(/Escrito por anthropic\/claude-opus-5-5 em .* · última alteração: openai\/gpt-x em /)).toBeInTheDocument()
  })

  it('não mostra linha sem escrita gravada', async () => {
    current = []
    render(node)
    expect(await screen.findByText('Corpo.')).toBeInTheDocument()
    expect(screen.queryByText(/Escrito por/)).not.toBeInTheDocument()
  })
})
