import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { I18nProvider } from './i18n'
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
      answers: { cards: 3, helped: 2, noise: 1, helped_notes: 6, noise_notes: 3 },
    }),
    week('2026-05-04', { active: 52, in: 1, out: 9, chars: 41000 }),
  ],
  top_helped: [],
  top_noise: [],
}

// the viewer's date preference writes the day, not the language
const d = (day: string) => new Date(`${day}T00:00:00Z`).toLocaleDateString(undefined, { day: '2-digit', month: '2-digit', timeZone: 'UTC' })
const show = (h: NotesHistory | null = history) => render(<DashboardNotes history={h} until="2026-05-06" />)
const chart = (name: string) => screen.getByRole('list', { name })
const lines = (name: string) => within(chart(name)).getAllByRole('listitem').map((li) => li.textContent ?? '')
const ACTIVE = 'Valores: Notas ativas ao fim da semana'
const SIZE = 'Valores: Texto das notas ativas, em caracteres'
const USE = 'Valores: Notas que ajudaram e que foram ruído, por card que respondeu'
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

  // F-0737 crit. 4, 5, F-0817 crit. 1, 3
  it('mostra por semana as notas que ajudaram e foram ruído por card, e sem resposta nunca é zero', () => {
    const { container } = show()
    // each bar of the utility chart says its number, with one decimal
    expect([...container.querySelectorAll('.costs-beside-total')].map((e) => e.textContent)).toEqual(['2,0', '1,0'])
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
    show({ ...history, answers_since: '2026-01-05', weeks: history.weeks.map((w) => ({ ...w, answers: null })) })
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

describe('Dashboard — ajuda e ruído por card (F-0817)', () => {
  const answers = (cards: number, helped: number, noise: number) => ({ cards, helped: Math.min(cards, helped), noise: Math.min(cards, noise), helped_notes: helped, noise_notes: noise })
  const h: NotesHistory = {
    answers_since: '2026-04-13',
    weeks: [
      week('2026-04-13', { active: 40, chars: 1000, answers: answers(10, 26, 25) }),
      week('2026-04-20', { active: 50, chars: null, answers: answers(3, 1, 1) }),
      week('2026-04-27', { active: 44, chars: 1500, answers: answers(20, 54, 32) }),
    ],
    top_helped: [{ id: 'N-0001', title: 'Retry rule', helped: 4, noise: 1 }],
    top_noise: [{ id: 'N-0002', title: 'Old trap', helped: 0, noise: 5 }],
  }
  const draw = (history: NotesHistory = h, until = '2026-05-01') => render(<DashboardNotes history={history} since="2026-04-04" until={until} minSample={8} />)
  const sentences = () => [...document.querySelectorAll('.dash-said')].map((p) => p.textContent)

  // F-0817 crit. 7, 9, 10, 11, 16
  it('diz o que mudou em cada gráfico, pelas datas que o gráfico usa', () => {
    draw()
    expect(sentences()).toEqual([
      `Semana de ${d('2026-04-27')}, até hoje: 44 notas ativas, 12% a menos que na de ${d('2026-04-20')} (50).`,
      // the week with no measure does not count
      `Semana de ${d('2026-04-27')}, até hoje: ${n(1500)} caracteres, 50% a mais que na de ${d('2026-04-13')} (${n(1000)}).`,
      // nor the one with three cards
      `Semana de ${d('2026-04-27')}, até hoje: 1,6 nota de ruído por card, 36% a menos que na de ${d('2026-04-13')} (2,5): melhor. Ajudaram 2,7 por card, 4% a mais (2,6).`,
    ])
  })

  // F-0817 crit. 12
  it('avisa uma vez só quando não dá para comparar, e diz por quê', () => {
    draw({ ...h, weeks: [week('2026-04-20', { chars: 1000 }), week('2026-04-27', { chars: null, answers: answers(20, 1, 1) })] })
    expect(sentences().slice(1)).toEqual(['Ainda não dá para comparar: tamanho não medido.', 'Ainda não dá para comparar: só uma semana.'])
  })

  // F-0817 crit. 2
  it('traz no detalhe e para o leitor de tela os números da conta', () => {
    draw()
    const detail = screen.getByTestId('notes-week').textContent
    for (const part of ['20 cards responderam: alguma nota ajudou em 20, foi ruído em 20', 'por card: 2,7 ajudaram, 1,6 de ruído', '54 notas ajudaram, 32 de ruído', '37% de ruído entre as notas citadas'])
      expect(detail).toContain(part)
    expect(lines(USE)[0]).toContain('por card: 2,6 ajudaram, 2,5 de ruído')
  })

  // F-0817 crit. 3
  it('escreve zero ruído de quem respondeu, sem barra, e não dá parte de nota nenhuma', () => {
    draw({ ...h, weeks: [h.weeks[0], week('2026-04-27', { answers: answers(9, 0, 0) })] })
    expect(lines(USE)[1]).toContain('por card: 0,0 ajudaram, 0,0 de ruído')
    expect(screen.getByTestId('notes-week').textContent).not.toContain('%')
  })

  // F-0817 crit. 11, 12
  it('escreve a ajuda que ficou igual e a que vinha de zero', () => {
    const pair = (before: number, now: number) => ({
      ...h,
      weeks: [week('2026-04-20', { answers: answers(10, before, 20) }), week('2026-04-27', { answers: answers(10, now, 10) })],
    })
    draw(pair(20, 20))
    expect(sentences()[2]).toMatch(/: melhor\. Ajudaram 2,0 por card, igual \(2,0\)\.$/)
    cleanup()
    draw(pair(0, 20))
    expect(sentences()[2]).toMatch(/Ajudaram 2,0 por card, antes 0,0\.$/)
  })

  // F-0817 crit. 2, 4, 6, 16
  it('fala inglês nas frases, no detalhe e nas listas', () => {
    localStorage.setItem('cerne-lang', 'en')
    render(
      <I18nProvider>
        <DashboardNotes history={h} since="2026-04-04" until="2026-05-01" minSample={8} />
      </I18nProvider>,
    )
    expect(sentences()).toEqual([
      `Week of ${d('2026-04-27')}, so far: 44 active notes, 12% less than the week of ${d('2026-04-20')} (50).`,
      `Week of ${d('2026-04-27')}, so far: 1,500 characters, 50% more than the week of ${d('2026-04-13')} (1,000).`,
      `Week of ${d('2026-04-27')}, so far: 1.6 noise notes per card, 36% less than the week of ${d('2026-04-13')} (2.5): better. 2.7 helped per card, 4% more (2.6).`,
    ])
    const detail = screen.getByTestId('notes-week').textContent
    for (const part of ['per card: 2.7 helped, 1.6 noise', '54 notes helped, 32 noise', '37% noise among the notes cited']) expect(detail).toContain(part)
    expect(within(chart(`Notes that helped most, ${d('2026-04-04')} to ${d('2026-05-01')}`)).getByText('helped on 4, noise on 1')).toBeInTheDocument()
    expect(within(chart(`Notes that were noise most, ${d('2026-04-04')} to ${d('2026-05-01')}`)).getByText('helped on 0, noise on 5')).toBeInTheDocument()
    expect(screen.getByText('Noise is a note shown where it did not serve, not a wrong note.')).toBeInTheDocument()
    localStorage.removeItem('cerne-lang')
  })

  // F-0817 crit. 4: each list wears the colour of its bars in the chart above
  it('pinta as barras das listas com as cores de ajuda e ruído', () => {
    draw()
    expect(chart(`Notas que mais ajudaram, de ${d('2026-04-04')} a ${d('2026-05-01')}`).querySelector('.usage-bar-fill')).toHaveClass('costs-seg-helped')
    expect(chart(`Notas que mais foram ruído, de ${d('2026-04-04')} a ${d('2026-05-01')}`).querySelector('.usage-bar-fill')).toHaveClass('costs-seg-noise')
  })

  // F-0824 crit. 10: how many of the helps had a star, in the list's words; a
  // note with none keeps today's text
  it('diz quantas ajudas tiveram estrela', () => {
    const starred = { ...h, top_helped: [{ id: 'N-0001', title: 'Retry rule', helped: 12, starred: 4, noise: 1 }] }
    draw(starred)
    expect(screen.getByText('ajudou em 12, 4 com estrela, ruído em 1')).toBeInTheDocument()
    expect(screen.getByText('ajudou em 0, ruído em 5')).toBeInTheDocument()
    cleanup()
    localStorage.setItem('cerne-lang', 'en')
    render(
      <I18nProvider>
        <DashboardNotes history={starred} since="2026-04-04" until="2026-05-01" minSample={8} />
      </I18nProvider>,
    )
    expect(screen.getByText('helped on 12, 4 with a star, noise on 1')).toBeInTheDocument()
    localStorage.removeItem('cerne-lang')
  })

  // F-0817 crit. 4, 6, 16
  it('lista as notas para olhar, com o período, e diz o que é ruído', () => {
    draw()
    const helped = chart(`Notas que mais ajudaram, de ${d('2026-04-04')} a ${d('2026-05-01')}`)
    expect(within(helped).getByRole('link', { name: 'N-0001 Retry rule' })).toHaveAttribute('href', '#/n/N-0001')
    expect(within(helped).getByText('ajudou em 4, ruído em 1')).toBeInTheDocument()
    const noise = chart(`Notas que mais foram ruído, de ${d('2026-04-04')} a ${d('2026-05-01')}`)
    expect(within(noise).getByText('ajudou em 0, ruído em 5')).toBeInTheDocument()
    expect(screen.getByText('Ruído é nota mostrada onde não serviu, e não nota errada.')).toBeInTheDocument()
  })

  // F-0817 crit. 6
  it('não mostra a lista sem nota que cumpra a regra', () => {
    draw({ ...h, top_noise: [] })
    expect(screen.queryByRole('list', { name: /mais foram ruído/ })).toBeNull()
    expect(screen.queryByText(/Ruído é nota mostrada/)).toBeNull()
    expect(screen.getByRole('list', { name: /mais ajudaram/ })).toBeInTheDocument()
  })

  // F-0817 crit. 17
  it('com um servidor antigo abre, sem o gráfico por card, as listas e as linhas novas', () => {
    const weeks = h.weeks.map((w) => ({ ...w, answers: w.answers && { cards: w.answers.cards, helped: w.answers.helped, noise: w.answers.noise } }))
    draw({ answers_since: h.answers_since, weeks })
    expect(chart(ACTIVE)).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: USE })).toBeNull()
    expect(screen.queryByRole('list', { name: /Notas que mais/ })).toBeNull()
    const detail = screen.getByTestId('notes-week').textContent
    expect(detail).toContain('20 cards responderam')
    expect(detail).not.toMatch(/por card|entre as notas citadas|NaN/)
  })
})
