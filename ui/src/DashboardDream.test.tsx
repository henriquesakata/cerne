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

  // F-0732 crit. 7
  it('conta as notas que mudaram de lugar, com o que os cards disseram antes e depois', () => {
    const moved = { ...result, moved: 3, moved_before_helped: 4, moved_before_noise: 9, moved_after_helped: 0, moved_after_noise: 0, moved_answered: false }
    const { rerender } = render(<DashboardDream dream={moved} />)
    expect(lines()).toContain('Notas que mudaram de lugar3')
    expect(screen.getByText('Das que mudaram de lugar, antes: ajudaram em 4 cards, foram ruído em 9. Nenhum card respondeu depois do aceite.')).toBeInTheDocument()
    rerender(<DashboardDream dream={{ ...moved, moved_answered: true, moved_after_helped: 5, moved_after_noise: 1 }} />)
    expect(screen.getByText('Das que mudaram de lugar, antes: ajudaram em 4 cards, foram ruído em 9. Depois: ajudaram em 5 cards, foram ruído em 1.')).toBeInTheDocument()
    rerender(<DashboardDream dream={result} />)
    expect(screen.queryByText(/mudaram de lugar, antes/)).not.toBeInTheDocument()
  })

  // F-0734 crit. 8
  it('conta os runbooks criados e as execuções deles', () => {
    const { rerender } = render(<DashboardDream dream={{ ...result, runbooks: 2, runs: 4, runs_ok: 2, runs_failed: 1 }} />)
    expect(lines()).toContain('Runbooks criados2')
    expect(screen.getByText('Execuções desses runbooks: 4, com sucesso 2, com falha 1.')).toBeInTheDocument()
    rerender(<DashboardDream dream={result} />)
    expect(screen.queryByText(/Execuções desses runbooks/)).not.toBeInTheDocument()
  })

  // F-0731 crit. 12
  it('sem aceite no período, não há cartão', () => {
    const { container } = render(<DashboardDream dream={null} />)
    expect(container).toBeEmptyDOMElement()
  })
})

// F-0735 crit. 8
it('counts the contradictions found, resolved and rejected', () => {
  render(<DashboardDream dream={{ ...result, conflicts: 3, conflicts_resolved: 2, conflicts_rejected: 1 }} />)
  expect(screen.getByText('Contradições: 3 achadas, 2 resolvidas, 1 rejeitadas.')).toBeInTheDocument()
})

// F-0736 crit. 7
it('counts the cards of checks, the delivered ones and the notes retired as in-code after that', () => {
  const { rerender } = render(<DashboardDream dream={{ ...result, checks: 3, checks_done: 2, retired_after_check: 1 }} />)
  expect(lines()).toContain('Cards de verificação abertos3')
  expect(screen.getByText('Verificações entregues: 2. Notas com a verificação entregue que depois foram aposentadas por já estarem no código: 1.')).toBeInTheDocument()
  rerender(<DashboardDream dream={result} />)
  expect(screen.queryByText(/Verificações entregues/)).not.toBeInTheDocument()
})
