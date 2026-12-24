import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import type { DreamResult } from './api'
import DashboardDream from './DashboardDream'

afterEach(cleanup)

const result: DreamResult = {
  retired: 4,
  merged: 7,
  merged_into: 3,
  shortened: 2,
  errata: 5,
  new: 6,
  instructions: 1,
  chars_before: 9000,
  chars_after: 4000,
  unsized: 0,
  answered: true,
  helped: 8,
  noise: 2,
}

const lines = () => screen.getAllByRole('listitem').map((li) => li.textContent)

describe('Dashboard — cartão do dreaming', () => {
  // F-0731 crit. 10
  it('mostra o que os aceites do período fizeram no acervo', () => {
    render(<DashboardDream dream={result} />)
    expect(screen.getByRole('link', { name: 'O que o dreaming mudou' })).toHaveAttribute('href', '#/notes/dreaming')
    expect(lines()).toEqual(expect.arrayContaining(['Notas aposentadas4', 'Notas juntadas7 → 3', 'Notas encurtadas2', 'Notas corrigidas por errata5', 'Notas novas6', 'Instruções mudadas1']))
    expect(lines()).toContain(`Texto ativo−${(5000).toLocaleString('pt-BR')} caracteres`)
  })

  // F-0731 crit. 11
  it('mostra se o que saiu do dreaming serve', () => {
    render(<DashboardDream dream={result} />)
    expect(screen.getByText('Das notas novas ou reescritas: ajudaram em 8 cards, foram ruído em 2.')).toBeInTheDocument()
  })

  // F-0731 crit. 11, 13
  it('sem nenhuma resposta, diz isso em vez de zero; aceite antigo fica sem tamanho', () => {
    render(<DashboardDream dream={{ ...result, answered: false, helped: 0, noise: 0, chars_before: 0, chars_after: 0, unsized: 24 }} />)
    expect(screen.getByText('Nenhum card respondeu ainda sobre as notas novas ou reescritas.')).toBeInTheDocument()
    expect(lines()).toContain('Texto ativonão medido')
  })

  // F-0731 crit. 12
  it('sem aceite no período, não há cartão', () => {
    const { container } = render(<DashboardDream dream={null} />)
    expect(container).toBeEmptyDOMElement()
  })
})
