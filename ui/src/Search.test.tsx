import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Search from './Search'
import { search } from './api'
import type { SearchHit } from './api'

const hits: SearchHit[] = [
  {
    entity_id: 'F-0195',
    kind: 'feature',
    state: 'in_development',
    doc: 'spec',
    title: 'Badge de esclarecimento',
    snippet: 'trecho',
  },
]

const routeHits: SearchHit[] = [
  { entity_id: 'N-0001', kind: 'note', state: 'active', doc: '', title: 'Uma nota', snippet: '' },
  { entity_id: 'RB-0001', kind: 'runbook', state: 'current', doc: '', title: 'Um runbook', snippet: '' },
  { entity_id: 'Q-0001', kind: 'research', state: '', doc: '', title: 'Uma pesquisa', snippet: '' },
  { entity_id: 'W-0001', kind: 'work', state: '', doc: '', title: 'Sem rota', snippet: '' },
]

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  search: vi.fn(async (q: string) =>
    q === 'timezone'
      ? { results: routeHits.slice(0, 1), swaps: [{ from: 'timezone', to: 'Fuso horário', note: 'N-0009' }] }
      : { results: q === 'rotas' ? routeHits : hits },
  ),
}))

beforeEach(() => vi.mocked(search).mockClear())
afterEach(cleanup)

describe('Search — termo vindo da rota (F-0196 C9)', () => {
  it('busca na montagem quando recebe initialQuery, sem submit', async () => {
    render(<Search initialQuery="badge" />)

    await waitFor(() => expect(search).toHaveBeenCalledWith('badge'))
    expect(await screen.findByText('F-0195')).toBeInTheDocument()
    expect(screen.getByRole('textbox')).toHaveValue('badge')
  })

  // Regressão: a página continua inerte até o submit quando aberta direto.
  it('não dispara busca alguma na montagem sem a prop', async () => {
    render(<Search />)
    await waitFor(() => expect(screen.getByRole('textbox')).toBeInTheDocument())
    expect(search).not.toHaveBeenCalled()
  })
})

// F-0549 crit. 6
describe('Search — uma tabela de rotas', () => {
  it('leva nota, runbook e pesquisa a página certa; id sem página vira texto', async () => {
    render(<Search initialQuery="rotas" />)
    expect((await screen.findByText('N-0001')).closest('a')).toHaveAttribute('href', '#/n/N-0001')
    expect(screen.getByText('RB-0001').closest('a')).toHaveAttribute('href', '#/rb/RB-0001')
    expect(screen.getByText('Q-0001').closest('a')).toHaveAttribute('href', '#/q/Q-0001')
    expect(screen.getByText('pesquisa')).toBeInTheDocument()
    expect(screen.getByText('W-0001').closest('a')).toBeNull()
  })
})

// F-0603 crit. 2, 7: a tela diz qual troca do glossário a busca fez e por qual
// nota, nos dois dicionários.
describe('Search — troca do glossário', () => {
  it('mostra a troca com a nota como link', async () => {
    render(<Search initialQuery="timezone" />)
    const line = await screen.findByText(/no lugar de "timezone"/)
    expect(line).toHaveTextContent('Buscou também por "Fuso horário" no lugar de "timezone"')
    expect(screen.getByRole('link', { name: 'N-0009' })).toHaveAttribute('href', '#/n/N-0009')
  })

  it('sem troca, nenhuma linha', async () => {
    render(<Search initialQuery="badge" />)
    await screen.findByText('F-0195')
    expect(screen.queryByText(/no lugar de/)).toBeNull()
  })
})
