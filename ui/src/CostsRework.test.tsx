import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Costs from './Costs'
import { CostDetailPage } from './CostDetail'
import type { CostDetail, CostsReport } from './api'
import { I18nProvider } from './i18n'
import { yieldingClock } from './yieldingClock'

yieldingClock()

// F-0691: the card's rework beside the critic's passes, and two lines that say
// what the failure counts and the unattributed tokens cover.

const api = vi.hoisted(() => ({
  fetchCosts: vi.fn<(q: string) => Promise<CostsReport>>(),
  fetchCostDetail: vi.fn<(id: string) => Promise<CostDetail>>(),
}))
vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchCosts: api.fetchCosts,
  fetchCostDetail: api.fetchCostDetail,
}))
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

const zero = { input: 0, cache_creation: 0, cache_read: 0, output: 0 }

const feat = (id: string, extra: Record<string, unknown> = {}) => ({
  id,
  title: `Feature ${id}`,
  level: 'leve',
  state: 'implemented',
  completed_at: '2026-09-29T12:00:00Z',
  weighted: 100,
  tokens: { ...zero, input: 50 },
  by_role: { builder: { ...zero, input: 50 } },
  by_model: { 'claude-opus-5-5': { ...zero, input: 50 } },
  by_effort: {},
  weighted_by_role: { builder: 100 },
  weighted_by_model: { 'claude-opus-5-5': 100 },
  weighted_by_effort: { unknown: 100 },
  gauntlet_share: 0,
  has_gauntlet: false,
  rounds: 0,
  defeats: 0,
  efforts: [],
  model_efforts: null,
  effort_source: 'unknown',
  vendors: ['anthropic'],
  time: null,
  ...extra,
})

beforeEach(() => {
  cleanup()
  api.fetchCostDetail.mockReset()
  window.location.hash = ''
  localStorage.setItem('cerne-lang', 'pt-BR')
})
afterEach(() => localStorage.clear())

const detail = (extra: Record<string, unknown>) =>
  ({
    ...feat('F-0001'),
    report: { counters: { ...zero, input: 50 }, sidechain: zero, messages: 1, sessions: 1, unattributed: zero },
    round_list: [],
    write_providers: [],
    ...extra,
  }) as unknown as CostDetail

const rework = (r: object | null) => detail({ rework: r })

describe('Custos — retrabalho do ciclo e leituras (F-0691)', () => {
  // F-0691 crit. 1
  it('mostra o total e as partes no formato da tela Processo, depois das passadas do crítico', async () => {
    api.fetchCostDetail.mockResolvedValue(rework({ amendments: { spec: 1 }, reverts: 0, renewed: 1, total: 2 }))
    render(<CostDetailPage id="F-0001" />)
    const h = await screen.findByRole('heading', { name: 'Retrabalho do ciclo' })
    expect(h.closest('section')).toHaveTextContent('2 no total — emendas na spec 1 · aprovações renovadas 1')
    const critic = screen.getByRole('heading', { name: 'Passadas do crítico' })
    expect(critic.compareDocumentPosition(h) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  // F-0691 crit. 2
  it('zero medido diz "sem retrabalho" e card sem criação diz "sem medida"', async () => {
    api.fetchCostDetail.mockResolvedValue(rework({ amendments: {}, reverts: 0, renewed: 0, total: 0 }))
    const { unmount } = render(<CostDetailPage id="F-0001" />)
    let h = await screen.findByRole('heading', { name: 'Retrabalho do ciclo' })
    expect(h.closest('section')).toHaveTextContent('sem retrabalho')
    unmount()
    api.fetchCostDetail.mockResolvedValue(rework(null))
    render(<CostDetailPage id="F-0001" />)
    h = await screen.findByRole('heading', { name: 'Retrabalho do ciclo' })
    expect(h.closest('section')).toHaveTextContent('sem medida')
    expect(h.closest('section')).not.toHaveTextContent('sem retrabalho')
  })

  // F-0691 crit. 4
  it('o bloco Atrito do cerne diz o que cada contagem de falha cobre', async () => {
    api.fetchCostDetail.mockResolvedValue(
      detail({
        report: {
          counters: { ...zero, input: 50 }, sidechain: zero, messages: 1, sessions: 1, unattributed: zero,
          cerne: { calls: 3, failed: 1, failed_by_class: {}, failed_by_command: {}, hook_bytes: {}, sessions_without_log: 0 },
        },
      }),
    )
    render(<CostDetailPage id="F-0001" />)
    const h = await screen.findByRole('heading', { name: 'Atrito do cerne' })
    expect(h.closest('section')).toHaveTextContent(/Ferramentas, o Bash conta como falha todo comando que saiu com erro, incluídos achados e comandos de fora do cerne/)
    expect(h.closest('section')).toHaveTextContent(/só comandos do cerne, e achado não é falha/)
  })

  // F-0691 crit. 5
  it('a linha "Não atribuído" diz que não entra no custo do card', async () => {
    api.fetchCostDetail.mockResolvedValue(detail({}))
    render(<CostDetailPage id="F-0001" />)
    const dt = await screen.findByText('Não atribuído (fora de qualquer ligação)')
    expect(dt.parentElement).toHaveTextContent(/sessões deste card, fora de qualquer ligação.*não entram no custo do card/)
  })
})
