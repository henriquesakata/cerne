import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import type { NotesHistory, NotesWeek } from './api'
import DashboardNotes from './DashboardNotes'

afterEach(cleanup)

const week = (start: string, extra: Partial<NotesWeek>): NotesWeek => ({ start, active: 2, in: 0, out: 0, chars: 10, marks: [], answers: null, ...extra })

const history: NotesHistory = {
  answers_since: '2026-04-27',
  weeks: [
    week('2026-04-20', { active: 48, in: 48, chars: 53000, marks: [{ at: '2026-04-21T09:00:00Z', kind: 'sessions', pass: true, accepted: 3 }] }),
    week('2026-04-27', {
      active: 60,
      in: 14,
      out: 2,
      chars: null,
      marks: [{ at: '2026-04-28T09:00:00Z', kind: 'sessions', pass: false, accepted: 2 }],
      answers: { cards: 3, helped: 2, noise: 1 },
    }),
    week('2026-05-04', { active: 52, in: 1, out: 9, chars: 41000 }),
  ],
}

// the viewer's date preference writes the day, not the language
const d = (day: string) => new Date(`${day}T00:00:00Z`).toLocaleDateString(undefined, { day: '2-digit', month: '2-digit', timeZone: 'UTC' })
const show = (h: NotesHistory | null = history) => render(<DashboardNotes history={h} until="2026-05-06" />)
const chart = (name: string) => screen.getByRole('list', { name })
const lines = (name: string) => within(chart(name)).getAllByRole('listitem').map((li) => li.textContent ?? '')
const ACTIVE = 'Valores: Notas ativas ao fim da semana'
const SIZE = 'Valores: Texto das notas ativas, em caracteres'
const USE = 'Valores: Cards que responderam sobre as notas'
const n = (v: number) => new Intl.NumberFormat('pt-BR').format(v)

describe('Dashboard — as notas semana a semana', () => {
  // F-0737 crit. 1
  it('mostra as notas ativas ao fim de cada semana', () => {
    show()
    expect(screen.getByRole('heading', { name: 'As notas, semana a semana' })).toBeInTheDocument()
    expect(lines(ACTIVE).map((l) => /(\d+) notas ativas/.exec(l)?.[1])).toEqual(['48', '60', '52'])
  })

  // F-0737 crit. 2
  it('mostra o tamanho do texto num gráfico próprio, e não como zero quando não medido', () => {
    show()
    const size = lines(SIZE)
    expect(size).toHaveLength(3)
    expect(size[0]).toContain(`${n(53000)} caracteres`)
    expect(size[1]).toContain('tamanho não medido')
  })

  // F-0737 crit. 3
  it('marca a semana da rodada e a do aceite, com data, tipo e aceitas', () => {
    const { container } = show()
    const marks = within(screen.getByRole('list', { name: 'Rodadas do dreaming e aceites no período' }))
      .getAllByRole('listitem')
      .map((li) => li.textContent)
    expect(marks).toEqual([`${d('2026-04-28')}: 2 aceitas de uma rodada das sessões`, `${d('2026-04-21')}: rodada das sessões do dreaming, 3 propostas aceitas`])
    expect([...container.querySelectorAll('.costs-mark text')].map((e) => e.textContent)).toContain(d('2026-04-21'))
  })

  // F-0737 crit. 4, 5
  it('mostra por semana os cards que responderam, e sem resposta nunca é zero', () => {
    const { container } = show()
    // each bar of the utility chart says its number
    expect([...container.querySelectorAll('.costs-beside-total')].map((e) => e.textContent)).toEqual(['3', '2', '1'])
    const use = lines(USE)
    // the week before the first answer is not in the chart
    expect(use).toHaveLength(2)
    expect(use[0]).toContain('3 cards responderam: alguma nota ajudou em 2, foi ruído em 1')
    expect(use[1]).toContain('sem resposta')
    expect(use[1]).not.toMatch(/\b0\b/)
  })

  // F-0737 crit. 6
  it('marca a semana em curso como parcial', () => {
    show()
    const active = lines(ACTIVE)
    expect(active[2]).toContain('parcial')
    expect(active[1]).not.toContain('parcial')
  })

  // F-0737 crit. 7
  it('dá os valores exatos da semana ao focar, passar o mouse ou tocar', () => {
    show()
    const detail = () => screen.getByTestId('notes-week').textContent ?? ''
    const columns = screen.getAllByRole('button', { name: /^Semana de/ })
    expect(columns).toHaveLength(3)
    expect(detail()).toContain('52 notas ativas') // the running week to start with
    fireEvent.focus(columns[0])
    for (const part of ['48 notas ativas', 'entraram 48', 'saíram 0', `${n(53000)} caracteres`, `${d('2026-04-21')}: rodada das sessões do dreaming, 3`])
      expect(detail()).toContain(part)
    fireEvent.mouseEnter(columns[1])
    expect(detail()).toContain('60 notas ativas')
    fireEvent.click(columns[2])
    expect(detail()).toContain('saíram 9')
  })

  // F-0737 crit. 8
  it('escreve os mesmos valores para o leitor de tela', () => {
    show()
    for (const part of ['48 notas ativas', 'entraram 48', 'saíram 0', `${n(53000)} caracteres`, `${d('2026-04-21')}: rodada`]) expect(lines(ACTIVE)[0]).toContain(part)
  })

  // F-0737 crit. 9
  it('sem resposta no período, diz que menos notas não é acervo melhor', () => {
    const sentence = /menos notas, sozinho, não quer dizer acervo melhor/
    show()
    expect(screen.queryByText(sentence)).toBeNull()
    cleanup()
    show({ answers_since: '', weeks: history.weeks.map((w) => ({ ...w, answers: null })) })
    expect(screen.getByText(sentence)).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: USE })).toBeNull()
  })

  // F-0737 crit. 7
  it('duas rodadas iguais no dia não deixam linhas da semana anterior', () => {
    const pass = { at: '2026-04-21T09:00:00Z', kind: 'sessions', pass: true, accepted: 3 } as const
    show({ answers_since: '', weeks: [week('2026-04-20', { marks: [pass, pass] }), week('2026-04-27', { active: 7 })] })
    const rows = () => within(screen.getByTestId('notes-week')).getAllByRole('listitem')
    const [first, second] = screen.getAllByRole('button', { name: /^Semana de/ })
    for (const [column, want] of [[first, 6], [second, 4], [first, 6], [second, 4]] as const) {
      fireEvent.focus(column)
      expect(rows()).toHaveLength(want)
    }
  })

  // F-0737 crit. 3, 7, 8
  it('com todo o total em zero ou sem medida, as semanas, as marcas e a lista ficam', () => {
    const marks = history.weeks[0].marks
    show({ answers_since: '', weeks: [week('2026-04-20', { active: 0, chars: null, marks }), week('2026-04-27', { active: 0, chars: null })] })
    expect(screen.queryByText('Sem gasto para desenhar.')).toBeNull()
    expect(lines(ACTIVE)).toHaveLength(2)
    expect(lines(SIZE)[0]).toContain('tamanho não medido')
    expect(screen.getAllByRole('button', { name: /^Semana de/ })).toHaveLength(2)
    expect(document.querySelectorAll('.costs-mark').length).toBeGreaterThan(0)
  })

  // F-0737 crit. 5, 9
  it('com respostas só antes do período, o gráfico fica, com as semanas sem resposta', () => {
    show({ answers_since: '2026-01-05', weeks: history.weeks.map((w) => ({ ...w, answers: null })) })
    expect(lines(USE)).toHaveLength(3)
    for (const l of lines(USE)) expect(l).toContain('sem resposta')
    expect(screen.getByText(/menos notas, sozinho/)).toBeInTheDocument()
  })

  // F-0737 crit. 7
  it('a semana escolhida segue a mesma quando o período muda, e some para a última', () => {
    const view = show()
    const detail = () => screen.getByTestId('notes-week').textContent ?? ''
    fireEvent.click(screen.getAllByRole('button', { name: /^Semana de/ })[1])
    const older = week('2026-04-13', { active: 11 })
    view.rerender(<DashboardNotes history={{ ...history, weeks: [older, ...history.weeks] }} until="2026-05-06" />)
    expect(detail()).toContain('60 notas ativas')
    view.rerender(<DashboardNotes history={{ ...history, weeks: [older, history.weeks[2]] }} until="2026-05-06" />)
    expect(detail()).toContain('52 notas ativas')
  })

  // F-0737 crit. 4
  it('ajudou leva a cor de bom e ruído a de alerta, na barra e na legenda', () => {
    const { container } = show()
    for (const cls of ['.costs-seg-helped', '.costs-seg-noise']) {
      expect(container.querySelector(`rect${cls}`)).not.toBeNull()
      expect(container.querySelector(`.costs-swatch${cls}`)).not.toBeNull()
    }
  })

  // F-0737 crit. 3
  it('escreve um rótulo por semana, atrás das barras, numa linha só e sem encostar', () => {
    const pass = (at: string) => ({ at, kind: 'sessions', pass: true, accepted: 1 }) as const
    const many = Array.from({ length: 26 }, (_, i) => {
      const start = new Date(Date.UTC(2025, 10, 10 + 7 * i)).toISOString().slice(0, 10)
      return week(start, { marks: [0, 1, 2].map((n) => pass(new Date(Date.parse(start) + n * 86400000).toISOString())) })
    })
    const two = week('2026-05-04', { marks: [pass('2026-05-04T09:00:00Z'), pass('2026-05-05T09:00:00Z')] })
    const view = show({ answers_since: '', weeks: [history.weeks[1], two] })
    const chartOf = (c: HTMLElement) => c.querySelector('svg')!
    const texts = (c: HTMLElement) => [...chartOf(c).querySelectorAll('.costs-mark text')]
    expect(texts(view.container).map((e) => e.textContent)).toContain(`${d('2026-05-04')}, ${d('2026-05-05')}`)
    view.rerender(<DashboardNotes history={{ answers_since: '', weeks: many }} until="2026-05-06" />)
    const labels = texts(view.container)
    expect(new Set(labels.map((e) => e.getAttribute('y'))).size).toBe(1)
    expect(labels.at(-1)!.textContent).toBe('3 rodadas')
    expect(labels.length).toBeLessThan(26) // the ones that would touch are not written
    expect(chartOf(view.container).querySelectorAll('.costs-mark line')).toHaveLength(26)
    // behind the bars: the drawing comes first
    const mark = chartOf(view.container).querySelector('.costs-mark')!
    expect(mark.compareDocumentPosition(chartOf(view.container).querySelector('rect.costs-seg-1')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  // F-0737 crit. 7
  it('a semana escolhida aparece nos três gráficos, contornada', () => {
    const { container } = show()
    fireEvent.click(screen.getAllByRole('button', { name: /^Semana de/ })[0])
    const picked = [...container.querySelectorAll('svg')].map((s) => [...s.querySelectorAll('.costs-pick')].findIndex((g) => g.hasAttribute('data-on')))
    expect(picked).toEqual([0, 0, 0])
    const css = readFileSync(resolve(__dirname, 'app.css'), 'utf8')
    expect(css).toMatch(/\.costs-pick\[data-on\] \.costs-pick-area \{[^}]*fill: color-mix/)
    expect(css).toMatch(/\.costs-pick\[data-on\] text \{[^}]*font-weight: 700/) // not by colour alone
  })

  // F-0737 crit. 3
  it('a lista de baixo não repete a semana que o detalhe já mostra', () => {
    show()
    const name = { name: 'Rodadas do dreaming e aceites no período' }
    const [first] = screen.getAllByRole('button', { name: /^Semana de/ })
    fireEvent.click(first)
    const rows = within(screen.getByRole('list', name)).getAllByRole('listitem')
    expect(rows.map((li) => li.textContent)).toEqual([`${d('2026-04-28')}: 2 aceitas de uma rodada das sessões`])
    cleanup()
    show({ answers_since: '', weeks: [week('2026-04-27', {}), history.weeks[0]] })
    expect(screen.queryByRole('list', name)).toBeNull()
  })

  // F-0737 crit. 3
  it('com muitas rodadas, a lista fica recolhida', () => {
    const marks = Array.from({ length: 7 }, (_, i) => ({ at: `2026-04-2${i}T09:00:00Z`, kind: 'sessions' as const, pass: true, accepted: 1 }))
    show({ answers_since: '', weeks: [week('2026-04-20', { marks }), week('2026-04-27', {})] })
    const list = screen.getByRole('list', { name: 'Rodadas do dreaming e aceites no período', hidden: true })
    expect(list.closest('details')).not.toBeNull()
    expect(list.closest('details')!.open).toBe(false)
    expect(screen.getByText('Rodadas do dreaming e aceites no período (7)').tagName).toBe('SUMMARY')
    cleanup()
    show()
    expect(screen.getByRole('list', { name: 'Rodadas do dreaming e aceites no período' }).closest('details')).toBeNull()
  })

  it('sem histórico, não há bloco', () => {
    const { container } = show(null)
    expect(container).toBeEmptyDOMElement()
  })
})
