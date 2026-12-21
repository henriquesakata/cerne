import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Experiences from './Experiences'
import Search from './Search'
import { I18nProvider } from './i18n'
import type { ExperienceItem } from './api'

const api = vi.hoisted(() => ({
  fetchExperiences: vi.fn(),
  fetchExperience: vi.fn(),
  search: vi.fn(),
}))
vi.mock('./api', () => ({
  fetchExperiences: api.fetchExperiences,
  fetchExperience: api.fetchExperience,
  search: api.search,
}))
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

const item = (id: string, over: Partial<ExperienceItem> = {}): ExperienceItem => ({
  id,
  title: `Título ${id}`,
  level: 'padrão',
  state: 'done',
  components: ['cli'],
  completed_at: '2026-12-01T00:00:00Z',
  rework: 2,
  critic_majors: 3,
  rounds_lost: 1,
  last_loss: 'o juiz preferiu o outro lado',
  ...over,
})

beforeEach(() => {
  cleanup()
  Object.values(api).forEach((f) => f.mockReset())
  api.fetchExperiences.mockImplementation(async (q: string, component: string) => {
    const all = [item('F-0002', { components: ['app'], rework: null }), item('F-0001')]
    const items = all.filter((i) => (!component || i.components.includes(component)) && (!q || i.id === 'F-0001'))
    return { items, total: items.length }
  })
})

// F-0697 crit. 4
// F-0697 crit. 4
describe('Experiences', () => {
  it('lista as experiências na ordem recebida, com os números e a frase do juiz', async () => {
    render(<Experiences />)
    const first = (await screen.findByText('F-0002')).closest('li')!
    expect(within(first).getByText('Título F-0002')).toBeInTheDocument()
    expect(within(first).getByText('não medido', { exact: false })).toBeInTheDocument() // rework nil, never 0
    const second = screen.getByText('F-0001').closest('li')!
    expect(within(second).getByText('padrão')).toBeInTheDocument()
    expect(within(second).getByText('o juiz preferiu o outro lado', { exact: false })).toBeInTheDocument()
    expect(second.textContent).toContain('3')
    const order = screen.getAllByRole('listitem').map((li) => li.textContent?.slice(0, 6))
    expect(order[0]).toBe('F-0002')
  })

  it('filtra por texto (só nas experiências) e por componente', async () => {
    render(<Experiences />)
    await screen.findByText('F-0002')
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'regra' } })
    fireEvent.click(screen.getByRole('button', { name: 'Buscar' }))
    await waitFor(() => expect(api.fetchExperiences).toHaveBeenLastCalledWith('regra', ''))
    await waitFor(() => expect(screen.queryByText('F-0002')).not.toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'Limpar' }))
    await screen.findByText('F-0002')
    fireEvent.click(screen.getByRole('button', { name: /^app/ }))
    await waitFor(() => expect(api.fetchExperiences).toHaveBeenLastCalledWith('', 'app'))
    await waitFor(() => expect(screen.queryByText('F-0001')).not.toBeInTheDocument())
  })

  it('abre a experiência inteira e leva ao custo do card', async () => {
    api.fetchExperience.mockResolvedValue({ ...item('F-0001'), text: 'F-0001  [done]  Título F-0001\n  texto inteiro da experiência' })
    render(<Experiences />)
    const li = (await screen.findByText('F-0001')).closest('li')!
    const toggle = within(li).getByRole('button', { name: /F-0001/ })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    const whole = await within(li).findByText('texto inteiro da experiência', { exact: false })
    // the heading line repeats the row: the open text starts after it
    expect(whole.textContent).not.toContain('[done]')
    expect(api.fetchExperience).toHaveBeenCalledWith('F-0001')
    expect(within(li).getByRole('link', { name: 'Ver o custo do card' })).toHaveAttribute('href', '#/costs/F-0001')
  })
})

// F-0697 crit. 5
describe('Search — rótulo da experiência', () => {
  const hit = { entity_id: 'F-0001', kind: 'feature', state: 'done', doc: 'experience', title: 'Um card', snippet: '' }
  it('rotula o documento como experiência, em pt-BR e em en', async () => {
    api.search.mockResolvedValue({ results: [hit] })
    render(<Search initialQuery="x" />)
    const badge = (await screen.findByText('F-0001')).parentElement!
    expect(within(badge).getByText('experiência')).toBeInTheDocument()
    expect(badge.textContent).not.toContain('feature/experience')
    cleanup()
    localStorage.setItem('cerne-lang', 'en')
    render(
      <I18nProvider>
        <Search initialQuery="x" />
      </I18nProvider>,
    )
    expect(await screen.findByText('experience')).toBeInTheDocument()
  })
})
