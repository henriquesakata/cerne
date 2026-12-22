import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import type { CostFeature } from './api'
import { CardDots, CostBars, LevelHistogram, ReviewTrail, WeekSpend } from './CostCharts'
import { levelPosition } from './costStats'

const card = (id: string, weighted: number, extra: Partial<CostFeature> = {}) =>
  ({
    id,
    title: `Feature ${id}`,
    level: 'padrão',
    weighted,
    completed_at: '2026-09-29T12:00:00Z',
    weighted_by_role: { builder: weighted },
    weighted_by_model: { 'claude-opus-5-5': weighted },
    ...extra,
  }) as CostFeature

const period = { since: '2026-09-28', until: '2026-10-14', now: Date.parse('2026-12-01T00:00:00Z') }
const features = [
  card('F-0001', 100),
  card('F-0002', 100_000, { weighted_by_role: { builder: 60_000, judge: 40_000 } }),
  card('F-0003', 1000, { completed_at: '2026-10-13T12:00:00Z' }),
]

// Intl separates a number from its unit with a no-break space.
const text = (el: Element | null) => el!.textContent!.replace(/\s/g, ' ')

afterEach(() => {
  cleanup()
  window.location.hash = ''
})

// F-0703 crit. 7, 9
it('num período longo os rótulos de semana se espaçam e a última continua escrita', () => {
  const start = Date.parse('2026-01-05T12:00:00Z')
  const year = Array.from({ length: 52 }, (_, i) =>
    card(`F-${1000 + i}`, 1000, { completed_at: new Date(start + i * 7 * 86_400_000).toISOString() }),
  )
  const long = { since: '2026-01-01', until: '2026-12-31', now: Date.parse('2027-02-01T00:00:00Z') }
  render(<WeekSpend features={year} {...long} />)
  render(<CardDots features={year} outliers={new Set()} {...long} />)
  for (const svg of screen.getAllByRole('img')) {
    const xs = [...svg.querySelectorAll('text')].filter((e) => /^W\d\d$/.test(e.textContent!)).map((e) => Number(e.getAttribute('x')))
    expect(Math.min(...xs.slice(1).map((x, i) => x - xs[i]))).toBeGreaterThan(50)
    expect(within(svg).getByText('W53')).toBeInTheDocument()
  }
  expect(document.querySelectorAll('.costs-week-total').length).toBeLessThan(20)
  expect(document.querySelectorAll('.costs-columns rect')).toHaveLength(52) // every column stays drawn
})

describe('CardDots', () => {
  const dots = () => screen.getByRole('img', { name: /Cada card/ })

  // F-0703 crit. 6, 15
  it('um ponto por card, em escala logarítmica, com a mediana por semana e o fora da curva maior', () => {
    render(<CardDots features={features} outliers={new Set(['F-0002'])} {...period} />)
    expect(dots()).toHaveAccessibleName(/3 cards.*3 semanas.*1 fora da curva/)
    const circle = (id: string) => dots().querySelector<SVGCircleElement>(`circle[data-id="${id}"]`)!
    expect(dots().querySelectorAll('circle')).toHaveLength(3)
    const y = (id: string) => Number(circle(id).getAttribute('cy'))
    // 100 → 1000 → 100000: one decade and two, never a linear squash at the foot
    expect((y('F-0001') - y('F-0003')) / (y('F-0003') - y('F-0002'))).toBeCloseTo(0.5)
    expect(circle('F-0002')).toHaveClass('out')
    expect(Number(circle('F-0002').getAttribute('r'))).toBeGreaterThan(Number(circle('F-0001').getAttribute('r')))
    expect(text(circle('F-0002').querySelector('title'))).toBe('F-0002 · Feature F-0002 · 100 mil')
    expect(dots().querySelectorAll('.costs-dots-median')).toHaveLength(2) // the empty week has none
    expect(screen.getByText(/escala logarítmica/i)).toBeInTheDocument()
    expect(circle('F-0001').closest('[aria-hidden="true"]')).not.toBeNull()
  })

  // F-0703 crit. 6
  it('o clique num ponto abre o custo do card', () => {
    render(<CardDots features={features} outliers={new Set()} {...period} />)
    fireEvent.click(dots().querySelector('circle[data-id="F-0003"]')!)
    expect(window.location.hash).toBe('#/costs/F-0003')
    expect(screen.queryByText(/mediana do nível/)).toBeNull() // no outlier, no legend for one
  })

  // F-0703 crit. 9
  it('a semana cortada ou em andamento diz parcial por texto', () => {
    render(<CardDots features={features} outliers={new Set()} {...period} />)
    expect(within(dots()).getAllByText('parcial')).toHaveLength(1) // W42 ends after `until`
  })

  // F-0703 crit. 6, 15
  it('um card só desenha sem erro; sem gasto, uma frase no lugar do desenho', () => {
    render(<CardDots features={[features[0]]} outliers={new Set()} {...period} />)
    expect(dots().querySelector('circle')!.getAttribute('cy')).not.toMatch(/NaN|Infinity/)
    expect(dots()).toHaveAccessibleName(/1 card em 1 semana/)
    cleanup()
    render(<CardDots features={[card('F-0001', 0)]} outliers={new Set()} {...period} />)
    expect(screen.queryByRole('img')).toBeNull()
    expect(screen.getByText('Sem gasto para desenhar.')).toBeInTheDocument()
  })
})

describe('WeekSpend', () => {
  const chart = () => screen.getByRole('img', { name: /Gasto por semana/ })

  // F-0703 crit. 7, 15
  it('colunas empilhadas por papel, com o total em cima e a cor do papel', () => {
    render(<WeekSpend features={features} {...period} />)
    expect(Array.from(chart().querySelectorAll('.costs-week-total'), text)).toEqual(['100,1 mil', '0', '1 mil'])
    expect(Array.from(chart().querySelectorAll('rect'), (r) => r.getAttribute('class'))).toEqual([
      'costs-seg-1',
      'costs-seg-3',
      'costs-seg-1',
    ])
    const lines = within(screen.getByRole('list', { name: 'Gasto de cada semana' })).getAllByRole('listitem')
    expect(lines.map(text)).toEqual([
      'W40: 100,1 mil — construtor 60,1 mil, juiz 40 mil',
      'W41: 0',
      'W42 (parcial): 1 mil — construtor 1 mil',
    ])
    expect(within(screen.getByRole('list', { name: 'Papéis no gasto semanal' })).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      'construtor',
      'juiz',
    ])
  })

  // F-0703 crit. 9
  it('a semana parcial diz parcial no desenho', () => {
    render(<WeekSpend features={features} {...period} />)
    expect(within(chart()).getAllByText('parcial')).toHaveLength(1)
  })

  // F-0703 crit. 15
  it('sem gasto, uma frase no lugar do desenho', () => {
    render(<WeekSpend features={[card('F-0001', 0)]} {...period} />)
    expect(screen.queryByRole('img')).toBeNull()
    expect(screen.getByText('Sem gasto para desenhar.')).toBeInTheDocument()
  })
})

describe('CostBars', () => {
  const rows = (name: string) => within(screen.getByRole('list', { name })).getAllByRole('listitem').map(text)

  // F-0703 crit. 8, 15
  it('os 5 mais caros com link, a mediana por nível com o número de cards e o gasto por modelo', () => {
    render(
      <CostBars
        features={[
          ...[1, 2, 3, 4, 5, 6].map((n) => card(`F-000${n}`, n * 100)),
          card('F-0007', 50, { level: '', weighted_by_model: { unknown: 50 } }),
          card('F-0008', 1, { level: 'leve', weighted_by_model: { 'gpt-5': 1 } }),
        ]}
      />,
    )
    expect(rows('Cards mais caros')).toHaveLength(5)
    expect(screen.getByRole('link', { name: 'F-0006 Feature F-0006' })).toHaveAttribute('href', '#/costs/F-0006')
    expect(rows('Mediana por nível')).toEqual(['leve · 1 card1', 'padrão · 6 cards350', 'desconhecido · 1 card50'])
    expect(rows('Gasto por modelo')).toEqual(['claude-opus-5-598% · 2,1 mil', 'desconhecido2% · 50', 'gpt-5<1% · 1'])
  })

  // F-0703 crit. 8
  it('um modelo só é 100%; poucos cards não viram 5; sem gasto, uma frase', () => {
    render(<CostBars features={[card('F-0001', 7)]} />)
    expect(rows('Gasto por modelo')).toEqual(['claude-opus-5-5100% · 7'])
    expect(rows('Cards mais caros')).toHaveLength(1)
    cleanup()
    render(<CostBars features={[card('F-0001', 0)]} />)
    expect(screen.queryByRole('list')).toBeNull()
    expect(screen.getAllByText('Sem gasto para desenhar.')).toHaveLength(3)
  })
})

describe('LevelHistogram', () => {
  const group = [card('F-0001', 100), card('F-0002', 1000), card('F-0003', 1100), card('F-0004', 100_000)]
  const draw = (mine: CostFeature, cards = group) => {
    const position = levelPosition(mine, cards, 2) as Exclude<ReturnType<typeof levelPosition>, { small: number }>
    return render(<LevelHistogram card={mine} group={cards} position={position} level="standard" since="2026-09-28" until="2026-10-18" />)
  }
  const chart = () => screen.getByRole('img', { name: /standard/ })
  const at = (re: RegExp) => {
    const el = [...chart().querySelectorAll('text')].find((t) => re.test(t.textContent!.replace(/\s/g, ' ')))!
    return { x: Number(el.getAttribute('x')), y: Number(el.getAttribute('y')), anchor: el.getAttribute('text-anchor') }
  }

  // F-0704 crit. 4
  it('numa caixa mais estreita que o gráfico, abre com a coluna deste card à vista', () => {
    const width = vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(960)
    const seen = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(680)
    try {
      draw(group[3])
      const box = chart().parentElement!
      const x = (at(/este card/).x / 1100) * 960
      expect(box.scrollLeft).toBeGreaterThan(0)
      expect(x - box.scrollLeft).toBeGreaterThan(0)
    } finally {
      width.mockRestore()
      seen.mockRestore()
    }
  })

  // F-0704 crit. 4, 13
  it('nome acessível, este card e a mediana por texto, a posição e o período escritos', () => {
    draw(group[3])
    expect(chart()).toHaveAccessibleName(/4 cards.*standard.*100\smil.*1º mais caro.*mediana 1,1\smil/)
    expect(at(/este card · 100 mil/)).toBeTruthy()
    expect(at(/mediana · 1,1 mil/)).toBeTruthy()
    expect(text(document.body)).toMatch(/1º mais caro de 4/)
    expect(text(document.body)).toMatch(/95,2× a mediana do nível/)
    expect(text(document.body)).toMatch(/período padrão.*(28\/09.*18\/10|09\/28.*10\/18)/)
    expect(text(document.body)).toMatch(/Escala logarítmica/)
  })

  // F-0704 crit. 13
  it('as colunas dizem quantos cards têm, e as faixas se leem sem mouse', () => {
    draw(group[0])
    const items = within(screen.getByRole('list', { name: 'Cards por faixa de custo' })).getAllByRole('listitem')
    expect(items.map((li) => Number(text(li).match(/: (\d+) card/)![1])).reduce((a, b) => a + b, 0)).toBe(4)
    expect(chart().querySelector('rect.mark')).not.toBeNull()
  })

  // F-0704 crit. 4
  it('card fora do grupo é dito como tal', () => {
    draw(card('F-0099', 5000))
    expect(text(document.body)).toMatch(/Fora do grupo: 1 dos 4 cards dele custou mais/)
    expect(chart()).toHaveAccessibleName(/Fora do grupo: 1 dos 4/)
    cleanup()
    draw(card('F-0099', 50)) // cheaper than all of them: never "number 5 of 4"
    expect(text(document.body)).toMatch(/Fora do grupo: 4 dos 4 cards dele custaram mais/)
  })

  // F-0704 crit. 4
  it('um grupo de custo igual põe o card e a mediana no mesmo lugar, com uma ponta só no eixo', () => {
    const same = [card('F-0001', 500), card('F-0002', 500)]
    draw(same[0], same)
    expect(at(/mediana ·/).x).toBe(at(/este card/).x)
    expect([...chart().querySelectorAll('.tick-label')].map(text)).toEqual(['500'])
  })

  // F-0704 crit. 3, 4
  it('um card bem abaixo da mediana não se lê como custo zero', () => {
    draw(group[0], [...group, ...['5', '6', '7'].map((n) => card(`F-000${n}`, 100_000))])
    expect(text(document.body)).toMatch(/<0,1× a mediana do nível/)
  })

  // F-0704 crit. 4, 13
  it('o card na primeira faixa, na última ou na da mediana: os rótulos ficam em linhas diferentes e dentro do desenho', () => {
    for (const mine of [group[0], group[3], group[1]]) {
      draw(mine)
      const own = at(/este card/)
      const mid = at(/mediana ·/)
      expect(mid.y - own.y).toBeGreaterThan(40)
      for (const l of [own, mid]) {
        if (l.x < 150) expect(l.anchor).toBe('start')
        else if (l.x > 1100 - 150) expect(l.anchor).toBe('end')
      }
      cleanup()
    }
  })
})

describe('ReviewTrail', () => {
  const passes = [
    { n: 1, majors: 2, fixed: ['a'], refuted: ['b'], limits: [] },
    { n: 2, majors: 1, fixed: null, refuted: null, limits: ['c'] },
  ]
  const rounds = [{ n: 1, outcome: 'loss' as const }, { n: 2, outcome: 'win' as const }]
  const items = () => within(screen.getByRole('list', { name: 'Revisão' })).getAllByRole('listitem').map(text)

  // F-0704 crit. 9, 13
  it('as passadas em ordem, com graves e destino, depois as rodadas com o resultado escrito', () => {
    render(<ReviewTrail passes={passes} rounds={rounds} />)
    expect(items()).toEqual([
      'Crítico 1: 2 graves · 1 corrigido, 1 refutado',
      'Crítico 2: 1 grave · 1 aceito como limite',
      'Rodada 1 — derrota',
      'Rodada 2 — vitória',
    ])
  })

  // F-0704 crit. 9, 10
  it('só um dos lados diz a falta do outro; sem nada, uma frase', () => {
    const { unmount } = render(<ReviewTrail passes={[]} rounds={rounds} />)
    expect(items()[0]).toBe('Sem passada do crítico registrada.')
    unmount()
    render(<ReviewTrail passes={passes} rounds={[]} />)
    expect(items().at(-1)).toBe('Sem rodada registrada na seção Gauntlet.')
    cleanup()
    render(<ReviewTrail passes={undefined} rounds={null} />)
    expect(screen.getByText('Sem passada do crítico e sem rodada do Gauntlet registradas.')).toBeInTheDocument()
    expect(screen.queryByRole('list')).toBeNull()
  })
})
