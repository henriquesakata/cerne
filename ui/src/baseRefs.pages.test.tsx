import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { DecisionDetail } from './Decisions'
import { NoteDetail } from './Notes'
import { ReferenceDetail } from './References'
import { ResearchDetail } from './Research'
import { RunbookDetail } from './Runbooks'
import { loadVaultDoc } from './vault-doc'
import { I18nProvider } from './i18n'

vi.mock('./api', async (importOriginal) => {
  const base_refs = { 'plat:N-0136': { title: 'Use the mask input', state: 'active', in_force: true } }
  const doc = 'see [[plat:N-0136]]'
  const entity = { title: 'x', state: 'superseded', created_at: '2026-01-01T00:00:00Z' }
  return {
    ...(await importOriginal<typeof import('./api')>()),
    fetchDecision: vi.fn(async () => ({ decision: { ...entity, id: 'D-0001' }, doc, errata: '', informed_by: [], base_refs })),
    fetchNote: vi.fn(async () => ({ note: { ...entity, id: 'N-0001' }, doc, errata: '', base_refs })),
    fetchReference: vi.fn(async () => ({ reference: { ...entity, id: 'R-0001' }, doc, base_refs })),
    fetchRunbook: vi.fn(async () => ({ runbook: { ...entity, id: 'RB-0001' }, doc: 'x', errata: doc, base_refs })),
    fetchResearch: vi.fn(async () => ({ research: { ...entity, id: 'Q-0001' }, doc, sources: [], followed_by: [], base_refs })),
    fetchResearchList: vi.fn(async () => []),
  }
})

afterEach(cleanup)

// F-0766 crit. 2: every page of a document hands its base refs to the text.
describe('document pages show a cited rule of a linked base', () => {
  it.each([
    ['decision', <DecisionDetail id="D-0001" />],
    ['note', <NoteDetail id="N-0001" />],
    ['reference', <ReferenceDetail id="R-0001" />],
    ['runbook errata', <RunbookDetail id="RB-0001" />],
    ['research', <ResearchDetail id="Q-0001" />],
  ])('%s', async (_, page) => {
    const { container } = render(<I18nProvider>{page}</I18nProvider>)
    await waitFor(() => expect(container.querySelector('.wikilink-base')?.textContent).toBe('Use the mask input (plat:N-0136)'))
  })

  it('the vault document carries them', async () => {
    expect((await loadVaultDoc('D-0001')).baseRefs?.['plat:N-0136'].title).toBe('Use the mask input')
  })
})
