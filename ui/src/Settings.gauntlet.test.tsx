// What the Gauntlet costs, under its description (F-0772): the numbers of
// GET /api/settings, in the viewer's language.
import { cleanup, render, screen, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import Settings from './Settings'
import { I18nProvider } from './i18n'
import type { GauntletCost, SettingsView } from './api'

const fetchSettings = vi.fn()
vi.mock('./api', async (actual) => ({ ...(await actual<typeof import('./api')>()), fetchSettings: () => fetchSettings() }))
vi.mock('./live', () => ({ useLiveVersion: () => 0, useProjects: () => ({ projects: [{ pid: 'p1', name: 'P' }], activePid: 'p1' }) }))

const row = (id: string, title: string) => ({
  id, title, type: 'string', default: 'on', enum: ['on', 'off'], scopes: ['project', 'host'],
  description: `about ${id}`, group: 'process', value: 'on', origin: 'default',
})
const none = { features: 0, needed: 3 }
const full = { features: 4, needed: 3, share: 0.25, tokens: 1250 }
const only = { features: 3, needed: 3, share: 0.1, tokens: 500 }
const view = (cost?: GauntletCost) =>
  ({ files: {}, settings: [row('gates.gauntlet', 'Gauntlet'), row('gates.other', 'Other')], gauntlet_cost: cost }) as unknown as SettingsView

async function line(lang: string, cost?: GauntletCost) {
  localStorage.setItem('cerne-lang', lang)
  fetchSettings.mockResolvedValue(view(cost))
  render(
    <I18nProvider>
      <Settings group="process" />
    </I18nProvider>,
  )
  const gauntlet = await screen.findByRole('listitem', { name: 'Gauntlet' })
  expect(within(screen.getByRole('listitem', { name: 'Other' })).queryByTestId('gauntlet-cost')).toBeNull()
  return within(gauntlet).queryByTestId('gauntlet-cost')?.textContent
}

beforeEach(() => {
  cleanup()
  localStorage.clear()
  fetchSettings.mockReset()
})

// F-0772 crit. 5, 8
describe('the cost of the Gauntlet in Settings', () => {
  it.each([0, 2])('says what to expect with %i measured features', async (n) => {
    expect(await line('en', { features: n, needed: 3, critic_only: none })).toBe(
      `Cost: at least two more agents per delivery (a critic and a blind judge), and it grows with the size of the change. This project's own figure shows here after 3 measured features (${n} of 3 so far).`,
    )
    cleanup()
    expect(await line('pt-BR', { features: n, needed: 3, critic_only: none })).toBe(
      `Custo: pelo menos dois agentes a mais por entrega (um crítico e um juiz cego), e cresce com o tamanho da mudança. O valor deste projeto aparece aqui depois de 3 features medidas (${n} de 3 até agora).`,
    )
  })

  it('counts the critic-only cards on the way to their sample', async () => {
    expect(await line('en', { features: 2, needed: 3, critic_only: { features: 1, needed: 3 } })).toContain('(2 of 3 so far; 1 of 3 with the critic only).')
  })

  it('shows the measured share, and the critic-only one beside it', async () => {
    expect(await line('en', { ...full, critic_only: none })).toBe(
      "Cost measured in this project (critic and judge): 25% of a card's cost, 1.3K weighted tokens (median of 4 features).",
    )
    cleanup()
    expect(await line('pt-BR', { ...full, critic_only: only })).toBe(
      'Custo medido neste projeto (crítico e juiz): 25% do custo de um card, 1,3\u00a0mil tokens ponderados (mediana de 4 features). Só com o crítico: 10%, 500 tokens ponderados (3 features).',
    )
  })

  it('says the judge is not measured when only the critic-only sample is big enough', async () => {
    expect(await line('en', { features: 1, needed: 3, critic_only: only })).toBe(
      "Cost measured in this project, on cards with the critic only: 10% of a card's cost, 500 weighted tokens (median of 3 features). The cost with critic and judge is not measured here yet (1 of 3 features).",
    )
    cleanup()
    expect(await line('pt-BR', { features: 1, needed: 3, critic_only: only })).toContain('O custo com crítico e juiz ainda não foi medido aqui (1 de 3 features).')
  })

  it('reads the cost with the switch', async () => {
    const text = await line('en', { ...full, critic_only: none })
    const box = (name: string, description: string) =>
      within(screen.getByRole('listitem', { name })).queryByRole('checkbox', { description })
    expect(box('Gauntlet', `about gates.gauntlet ${text}`)).not.toBeNull()
    expect(box('Other', 'about gates.other')).not.toBeNull()
  })

  it('leaves the count out when the server could not read the backend', async () => {
    const unread = { needed: 3, critic_only: { needed: 3 } }
    expect(await line('en', unread)).toBe(
      "Cost: at least two more agents per delivery (a critic and a blind judge), and it grows with the size of the change. This project's own figure shows here after 3 measured features.",
    )
    cleanup()
    expect(await line('pt-BR', unread)).toContain('depois de 3 features medidas.')
  })

  it('shows nothing with an older server', async () => {
    expect(await line('en', undefined)).toBeUndefined()
  })
})

describe('the old sum of one Gauntlet sample (F-0776)', () => {
  // F-0776 crit. 6
  it('marks the sample it is of, not both', async () => {
    const got = (await line('en', { ...full, old_sum: true, critic_only: only }))!
    expect(got.indexOf('Old sum')).toBeGreaterThan(-1)
    expect(got.indexOf('Old sum')).toBeLessThan(got.indexOf('With the critic'))
    const other = (await line('en', { ...full, critic_only: { ...only, old_sum: true } }))!
    expect(other.indexOf('Old sum')).toBeGreaterThan(other.indexOf('With the critic'))
  })
})
