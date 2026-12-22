import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { Bars, DayColumns, scaleTop, type DayPoint } from './UsageCharts'

const browserSpeaks = (locale: string) => vi.spyOn(navigator, 'languages', 'get').mockReturnValue([locale])
beforeEach(() => void browserSpeaks('pt-BR'))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const point = (d: number, value: number | null, measured = true): DayPoint => ({
  day: `2026-12-${String(d).padStart(2, '0')}`,
  measured,
  value,
  text: value === null ? (measured ? 'sem chamadas' : 'não medido') : String(value),
})
const format = (v: number) => String(Math.round(v))
const week = [point(15, null, false), point(16, 10), point(17, 40), point(18, 0), point(19, null), point(20, 5), point(21, 20)]
const svgText = (svg: Element, cls: string) => Array.from(svg.querySelectorAll(`text.${cls}`), (e) => e.textContent)

describe('Usage charts (F-0702)', () => {
  // F-0702 crit. 8, 13
  it('F-0702 crit. 8, 13: each bar has its label and value written, under an accessible name; the drawing is hidden', () => {
    render(
      <Bars
        name="Commands that fail"
        bars={[
          { key: 'a', label: 'lint', value: 40, text: '40 errors', tone: 'danger' },
          { key: 'b', label: 'others', value: 10, part: 5, text: '10 errors', tone: 'faint' },
        ]}
      />,
    )
    const items = within(screen.getByRole('list', { name: 'Commands that fail' })).getAllByRole('listitem')
    expect(items.map((i) => i.textContent)).toEqual(['lint40 errors', 'others10 errors'])
    const track = items[1].querySelector('.usage-bar-track')!
    expect(track).toHaveAttribute('aria-hidden', 'true')
    expect(track.querySelector('.usage-bar-fill')).toHaveStyle({ width: '25%' })
    expect(track.querySelector('.usage-bar-fill')).toHaveClass('faint')
    expect(track.querySelector('.usage-bar-part')).toHaveStyle({ width: '12.5%' })
    expect(items[0].querySelector('.usage-bar-fill')).toHaveClass('danger')
  })

  // F-0702 crit. 4
  it('F-0702 crit. 4: the scale ends at the first round number that holds the peak', () => {
    expect([1, 10, 10.4, 40, 423, 2540, 9999].map((v) => Math.round(scaleTop(v) * 10) / 10)).toEqual([1, 10, 12, 40, 500, 3000, 10000])
  })

  // F-0702 crit. 4
  it('F-0702 crit. 4: a day follows the date format of the viewer, not of the interface language', () => {
    browserSpeaks('en-US')
    const { container } = render(<DayColumns name="Calls" points={week} format={format} />)
    expect(svgText(container.querySelector('svg')!, 'usage-col-day')[0]).toBe('12/15')
  })

  // F-0702 crit. 4
  it('F-0702 crit. 4: the middle grid line is left out when half the scale is not a whole number', () => {
    const ticks = (peak: number) => {
      const { container } = render(<DayColumns name="Calls" points={[point(20, peak), point(21, 1)]} format={format} />)
      return svgText(container.querySelector('svg')!, 'usage-col-tick')
    }
    expect(ticks(1)).toEqual(['0', '1'])
    expect(ticks(3)).toEqual(['0', '3'])
    expect(ticks(40)).toEqual(['0', '20', '40'])
  })

  // F-0702 crit. 4
  it('F-0702 crit. 4: in 30 days the last value gives way when it would print over the peak', () => {
    const values = (yesterday: number, today: number) => {
      const points = Array.from({ length: 30 }, (_, i) => point(i + 1, i === 28 ? yesterday : i === 29 ? today : 1))
      const { container } = render(<DayColumns name="Calls" points={points} format={format} />)
      return svgText(container.querySelector('svg')!, 'usage-col-value')
    }
    expect(values(100, 98)).toEqual(['100'])
    expect(values(100, 40)).toEqual(['100', '40'])
  })

  // F-0702 crit. 8
  it('F-0702 crit. 8: the bars of a chart share one scale, and zero draws none', () => {
    render(<Bars name="Kinds" bars={[{ key: 'a', label: 'Notes', value: 0, text: '0' }]} />)
    expect(screen.getByRole('list').querySelector('.usage-bar-fill')).toBeNull()
    // Every row takes the list's columns, so a long value does not shorten its own track.
    const css = readFileSync(resolve(__dirname, 'app.css'), 'utf8')
    expect(css).toMatch(/\.usage-bars li \{[^}]*grid-template-columns: subgrid/)
  })

  // F-0702 crit. 4, 13
  it('F-0702 crit. 4, 13: the columns are an image named by their start, end and peak, with every value readable', () => {
    render(<DayColumns name="Calls per day" points={week} format={format} />)
    const svg = screen.getByRole('img', { name: 'Calls per day: de 16/12 (10) a 21/12 (20); pico de 40 em 17/12.' })
    expect(svgText(svg, 'usage-col-value')).toEqual(['10', '40', '0', '5', '20'])
    expect(svgText(svg, 'usage-col-day')).toEqual(['15/12', '16/12', '17/12', '18/12', '19/12', '20/12', '21/12'])
    const list = svg.parentElement!.querySelector('ul.sr-only')!
    expect(list.textContent).toContain('17/12: 40')
    expect(list.textContent).toContain('19/12: sem chamadas')
  })

  // F-0702 crit. 5
  it('F-0702 crit. 5: a day before the log is marked not measured, never zero', () => {
    render(<DayColumns name="Calls per day" points={week} format={format} />)
    const svg = screen.getByRole('img')
    expect(svgText(svg, 'usage-col-none')).toEqual(['não medido'])
    expect(svg.querySelectorAll('line.usage-col-unmeasured')).toHaveLength(1)
    expect(svg.parentElement!.querySelector('ul.sr-only')!.textContent).toContain('15/12: não medido')
  })

  // F-0702 crit. 4, 13
  it('F-0702 crit. 4, 13: in 30 days only the peak and the last day are labelled, and the dates are spaced', () => {
    const month = Array.from({ length: 30 }, (_, i) => point(i + 1, i === 9 ? 99 : i))
    render(<DayColumns name="Calls per day" points={month} format={format} />)
    const svg = screen.getByRole('img')
    expect(svgText(svg, 'usage-col-value')).toEqual(['99', '29'])
    expect(svgText(svg, 'usage-col-day')).toEqual(['05/12', '10/12', '15/12', '20/12', '25/12', '30/12'])
    expect(svg.querySelectorAll('rect')).toHaveLength(30)
    // The last column's words, centred on it, stay inside the drawing (about 34 units wide).
    for (const text of svg.querySelectorAll('text.usage-col-value, text.usage-col-day'))
      expect(Number(text.getAttribute('x')) + 17).toBeLessThanOrEqual(520)
  })
})
