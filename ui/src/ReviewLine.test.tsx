import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { I18nProvider } from './i18n'
import ReviewLine from './ReviewLine'
import { keepEntity } from './api'

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  keepEntity: vi.fn(async () => ({ ok: true })),
}))

beforeEach(() => {
  cleanup()
  localStorage.clear()
  vi.mocked(keepEntity).mockClear()
})

function show(lang: 'en' | 'pt-BR', props: Partial<React.ComponentProps<typeof ReviewLine>> = {}) {
  localStorage.setItem('cerne-lang', lang)
  const onKept = vi.fn()
  render(
    <I18nProvider>
      <ReviewLine kind="notes" id="N-0001" active review={undefined} onKept={onKept} {...props} />
    </I18nProvider>,
  )
  return onKept
}

// F-0578 crit. 3: the review line and the review action, in both languages.
describe('ReviewLine (F-0578)', () => {
  it('says never reviewed, in English and pt-BR', () => {
    show('en')
    expect(screen.getByText('Never reviewed')).toBeInTheDocument()
    cleanup()
    show('pt-BR')
    expect(screen.getByText('Nunca conferida')).toBeInTheDocument()
  })

  it('says when and by whom, person or agent', () => {
    show('en', { review: { at: '2026-12-05T10:00:00Z', by: 'human', content_hash: 'x' } })
    expect(screen.getByText('Reviewed on 2026-12-05 by a person (human)')).toBeInTheDocument()
    cleanup()
    show('pt-BR', { review: { at: '2026-12-05T10:00:00Z', by: 'agent:m-1', agent: true, content_hash: 'x' } })
    expect(screen.getByText('Conferida em 2026-12-05 por agente (agent:m-1)')).toBeInTheDocument()
  })

  it('the button keeps the entity and reloads', async () => {
    const onKept = show('en')
    fireEvent.click(screen.getByRole('button', { name: 'Mark as reviewed' }))
    await waitFor(() => expect(onKept).toHaveBeenCalled())
    expect(keepEntity).toHaveBeenCalledWith('notes', 'N-0001')
  })

  it('shows the refusal and offers no button on a retired entity', async () => {
    vi.mocked(keepEntity).mockResolvedValueOnce({ ok: false, error: 'note N-0001 is not active' })
    show('pt-BR')
    fireEvent.click(screen.getByRole('button', { name: 'Marcar como conferida' }))
    expect(await screen.findByText('note N-0001 is not active')).toBeInTheDocument()
    cleanup()
    show('en', { active: false })
    expect(screen.queryByRole('button')).toBeNull()
  })
})
