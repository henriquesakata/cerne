import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { instantMs, pageRows, Pager, sortRows, useSortPage } from './sortPage'

afterEach(cleanup)

type R = { id: string; v: number | string | null }
const rows: R[] = [
  { id: 'C', v: 2 },
  { id: 'A', v: 2 },
  { id: 'N2', v: null },
  { id: 'B', v: 1 },
  { id: 'N1', v: null },
]
const ids = (rs: R[]) => rs.map((r) => r.id)

describe('sortRows', () => {
  // F-0616 crit. 4
  it('desempata pelo id e deixa o ausente no fim nas duas direções', () => {
    const get = (r: R) => r.v
    expect(ids(sortRows(rows, get, 'asc', (r) => r.id))).toEqual(['B', 'A', 'C', 'N1', 'N2'])
    expect(ids(sortRows(rows, get, 'desc', (r) => r.id))).toEqual(['A', 'C', 'B', 'N1', 'N2'])
  })
  // F-0616 crit. 4
  it('undefined e texto vazio também são ausentes', () => {
    const rs = [
      { id: 'U', v: undefined },
      { id: 'E', v: '' },
      { id: 'X', v: 'b' },
      { id: 'Y', v: 'a' },
    ] as unknown as R[]
    const get = (r: R) => r.v
    expect(ids(sortRows(rs, get, 'asc', (r) => r.id))).toEqual(['Y', 'X', 'E', 'U'])
    expect(ids(sortRows(rs, get, 'desc', (r) => r.id))).toEqual(['X', 'Y', 'E', 'U'])
  })
  // F-0616 crit. 3, 4
  it('instantMs compara instantes com fuso e fração, e trata o inválido como ausente', () => {
    expect(instantMs('2026-10-05T09:00:00-03:00')!).toBeGreaterThan(instantMs('2026-10-05T10:00:00Z')!)
    expect(instantMs('2026-10-05T10:00:00.5Z')!).toBeGreaterThan(instantMs('2026-10-05T10:00:00Z')!)
    expect([instantMs(''), instantMs(undefined), instantMs('nope')]).toEqual([null, null, null])
  })
  it('não altera a lista de entrada', () => {
    const copy = [...rows]
    sortRows(rows, (r) => r.v, 'asc', (r) => r.id)
    expect(rows).toEqual(copy)
  })
})

describe('pageRows', () => {
  const many = Array.from({ length: 250 }, (_, i) => i + 1)
  // F-0616 crit. 5
  it('corta 100 por página e leva a página fora do intervalo à última', () => {
    expect(pageRows(many, 1).rows).toHaveLength(100)
    const p2 = pageRows(many, 2)
    expect([p2.rows[0], p2.rows[99], p2.pages]).toEqual([101, 200, 3])
    expect(pageRows(many, 99)).toMatchObject({ page: 3, rows: many.slice(200) })
  })
})

describe('Pager', () => {
  // F-0616 crit. 5
  it('não aparece com 100 linhas ou menos', () => {
    render(<Pager page={1} pages={1} total={100} onPage={() => {}} />)
    expect(screen.queryByRole('navigation')).toBeNull()
  })
  // F-0616 crit. 8
  it('nav rotulado, linhas X–Y de Z, página atual e extremos desabilitados', () => {
    const onPage = vi.fn()
    const { rerender } = render(<Pager page={1} pages={3} total={250} onPage={onPage} />)
    const nav = screen.getByRole('navigation', { name: 'Páginas da tabela' })
    expect(nav).toHaveTextContent('linhas 1–100 de 250')
    expect(within(nav).getByRole('button', { name: 'Página 1' })).toHaveAttribute('aria-current', 'page')
    expect(within(nav).getByRole('button', { name: 'Anterior' })).toBeDisabled()
    fireEvent.click(within(nav).getByRole('button', { name: 'Próxima' }))
    expect(onPage).toHaveBeenCalledWith(2)
    rerender(<Pager page={3} pages={3} total={250} onPage={onPage} />)
    expect(screen.getByRole('navigation')).toHaveTextContent('linhas 201–250 de 250')
    expect(screen.getByRole('button', { name: 'Próxima' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Anterior' })).toBeEnabled()
  })
})

function Host() {
  const [p, setP] = useState(1)
  const { onPage, topRef } = useSortPage<'a'>(new URLSearchParams(), (patch) => setP(Number(patch.page) || 1), { key: 'a', dir: 'asc' }, ['a'])
  return (
    <>
      <div ref={topRef} data-testid="top" tabIndex={-1} />
      <Pager page={p} pages={2} total={150} onPage={onPage} />
    </>
  )
}

describe('foco do pager', () => {
  // F-0616 crit. 8
  it('depois de Próxima o foco vai para o topo da tabela, não se perde no botão desabilitado', () => {
    render(<Host />)
    const next = screen.getByRole('button', { name: 'Próxima' })
    next.focus()
    fireEvent.click(next)
    expect(screen.getByRole('button', { name: 'Próxima' })).toBeDisabled()
    expect(document.activeElement).toBe(screen.getByTestId('top'))
  })
})
