import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { DASH_ROLES, DASH_SEG } from './DashboardCharts'

// F-0496: secondary text (--faint, the colour of .muted) passes WCAG AA 1.4.3
// on every surface it sits on, in both theme blocks.
const css = readFileSync('src/app.css', 'utf8')

function block(selector: string): string {
  // The theme blocks open at the start of a line; a later rule that starts
  // with the same selector (`[data-theme='dark'] .x {`) never matches.
  const start = css.indexOf(`\n${selector} {`)
  if (start < 0) throw new Error(`theme block ${selector} not found`)
  return css.slice(start, css.indexOf('\n}', start))
}

function token(src: string, name: string): string {
  const m = new RegExp(`--${name}:\\s*(#[0-9a-fA-F]{3,6})\\s*;`).exec(src)
  if (!m) throw new Error(`--${name} not found`)
  return m[1].length === 4 ? `#${[...m[1].slice(1)].map((c) => c + c).join('')}` : m[1]
}

function luminance(hex: string): number {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
  const lin = (c: number) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b)
}

function ratio(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05)
}

describe('secondary text contrast (F-0496)', () => {
  // F-0496 crit. 1
  it.each([
    ['light', ':root'],
    ['dark', "[data-theme='dark']"],
  ])('%s: --faint reaches 4.5:1 on bg, surface and surface-2, and stays lighter than --muted', (_, selector) => {
    const b = block(selector)
    const faint = token(b, 'faint')
    for (const bg of ['bg', 'surface', 'surface-2']) {
      expect(ratio(faint, token(b, bg)), `--faint on --${bg}`).toBeGreaterThanOrEqual(4.5)
    }
    expect(ratio(token(b, 'muted'), token(b, 'bg'))).toBeGreaterThan(ratio(faint, token(b, 'bg')))
  })
})

describe('faded bar of a small group (F-0829)', () => {
  // F-0829 crit. 7
  it.each([
    ['light', ':root'],
    ['dark', "[data-theme='dark']"],
  ])('%s: reaches 3:1 on the page and stays lighter than a full bar', (_, selector) => {
    const b = block(selector)
    const fill = /\.usage-bar-dim \.usage-bar-fill \{ background: var\(--([\w-]+)\)/.exec(css)![1]
    const dim = ratio(token(b, fill), token(b, 'bg'))
    expect(dim).toBeGreaterThanOrEqual(3)
    expect(ratio(token(b, 'muted'), token(b, 'bg')) / dim).toBeGreaterThan(1.5)
  })
})

// F-0708: the cost colours are stacked in the order of their number, so each
// one must read apart from its neighbour: in OKLab (x100), for normal vision
// and simulated red-green blindness (Machado 2009, severity 1).
const CVD: Record<string, number[][]> = {
  normal: [[1, 0, 0], [0, 1, 0], [0, 0, 1]],
  protan: [[0.152286, 1.052583, -0.204868], [0.114503, 0.786281, 0.099216], [-0.003882, -0.048116, 1.051998]],
  deutan: [[0.367322, 0.860646, -0.227968], [0.280085, 0.672501, 0.047413], [-0.01182, 0.04294, 0.968881]],
}

function oklab(hex: string, vision: string): number[] {
  const lin = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
  const [r, g, b] = CVD[vision].map((row) => Math.min(1, Math.max(0, row[0] * lin[0] + row[1] * lin[1] + row[2] * lin[2])))
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
  return [
    0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
    0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
  ]
}

const deltaE = (a: string, b: string, vision: string) => {
  const [x, y] = [oklab(a, vision), oklab(b, vision)]
  return 100 * Math.hypot(x[0] - y[0], x[1] - y[1], x[2] - y[2])
}

describe('stacked cost colours (F-0708)', () => {
  // F-0708 crit. 21
  it.each([
    ['light', ':root'],
    ['dark', "[data-theme='dark']"],
  ])('%s: each --cost-seg colour reads apart from the next one', (_, selector) => {
    const b = block(selector)
    const seg = [1, 2, 3, 4, 5, 6, 7].map((n) => token(b, `cost-seg-${n}`))
    const close: string[] = []
    for (let i = 0; i < seg.length - 1; i++) {
      for (const [vision, min] of [['normal', 15], ['protan', 8], ['deutan', 8]] as const) {
        const d = deltaE(seg[i], seg[i + 1], vision)
        if (d < min) close.push(`${i + 1}-${i + 2} ${vision} ${d.toFixed(1)} < ${min}`)
      }
    }
    expect(close).toEqual([])
  })
})

// F-0708 crit. 7, 21: the dashboard groups critic and judge into one "review"
// part, so its columns put other colours side by side.
describe("the dashboard's spend columns (F-0708)", () => {
  // F-0708 crit. 21
  it.each([
    ['light', ':root'],
    ['dark', "[data-theme='dark']"],
  ])('%s: builder, review, main and other read apart where they touch', (_, selector) => {
    const b = block(selector)
    const stack = DASH_ROLES.map((r) => token(b, `cost-seg-${DASH_SEG[r].replace('costs-seg-', '')}`))
    for (let i = 0; i < stack.length - 1; i++) {
      expect(deltaE(stack[i], stack[i + 1], 'normal')).toBeGreaterThanOrEqual(15)
      expect(deltaE(stack[i], stack[i + 1], 'protan')).toBeGreaterThanOrEqual(8)
      expect(deltaE(stack[i], stack[i + 1], 'deutan')).toBeGreaterThanOrEqual(8)
    }
  })
})

// F-0723 crit. 9: the sign that something waits stands out on every ground it
// sits on, the active menu item (--fg) included: its ink or its fill reaches
// 3:1 against the ground, and the mark reaches 3:1 on the fill.
describe('the pending sign (F-0723)', () => {
  it.each([
    ['light', ':root'],
    ['dark', "[data-theme='dark']"],
  ])('%s: 3:1 on the menu, the item, the active item and the button', (_, selector) => {
    const b = block(selector)
    const [ink, fill] = [token(b, 'gold-fg'), token(b, 'gold-bg')]
    // the sign is drawn with the two tokens measured here
    expect(css).toMatch(/\.pending-sign-shape \{ fill: var\(--gold-bg\); stroke: var\(--gold-fg\)/)
    expect(css).toMatch(/\.pending-sign-mark \{ fill: none; stroke: var\(--gold-fg\)/)
    expect(ratio(ink, fill)).toBeGreaterThanOrEqual(3)
    for (const ground of ['surface-2', 'surface-3', 'surface', 'fg']) {
      const g = token(b, ground)
      expect(Math.max(ratio(ink, g), ratio(fill, g)), `on --${ground}`).toBeGreaterThanOrEqual(3)
    }
  })
})

// F-0739 crit. 4, F-0739 crit. 8: the mark of what a proposal takes away.
describe('removal mark of the Dreaming panel (F-0739)', () => {
  it.each([
    ['light', ':root'],
    ['dark', "[data-theme='dark']"],
  ])('%s: --danger reaches 4.5:1 on the panel', (_, selector) => {
    const b = block(selector)
    expect(ratio(token(b, 'danger'), token(b, 'surface'))).toBeGreaterThanOrEqual(4.5)
    expect(css).toMatch(/\.dream-lost li::before \{[^}]*color: var\(--danger\)/)
  })
})
