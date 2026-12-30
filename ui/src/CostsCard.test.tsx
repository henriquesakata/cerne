import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { CostDetailPage } from './CostDetail'
import { I18nProvider } from './i18n'
import type { CostDetail, CostsReport } from './api'
import { yieldingClock } from './yieldingClock'

yieldingClock()

// F-0704: the cost page of one card, with charts first and the tables folded.

const api = vi.hoisted(() => ({
  fetchCosts: vi.fn<(q: string) => Promise<CostsReport>>(),
  fetchCostDetail: vi.fn<(id: string) => Promise<CostDetail>>(),
}))
vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchCosts: api.fetchCosts,
  fetchCostDetail: api.fetchCostDetail,
}))
const live = vi.hoisted(() => ({ version: 0 }))
vi.mock('./live', () => ({ useLiveVersion: () => live.version }))

const zero = { input: 0, cache_creation: 0, cache_read: 0, output: 0 }
const tokens = { input: 100, cache_creation: 0, cache_read: 8000, output: 20 }

const detail = (extra: Partial<CostDetail> = {}) =>
  ({
    id: 'F-0001',
    title: 'Primeira',
    level: 'padrão',
    state: 'implemented',
    completed_at: '2026-10-01T12:00:00Z',
    weighted: 1000,
    tokens,
    by_role: { builder: tokens },
    by_model: { 'claude-opus-5-5': tokens },
    by_effort: {},
    weighted_by_role: { judge: 1000 },
    weighted_by_model: { 'claude-opus-5-5': 1000 },
    weighted_by_type: { input: 100, cache_creation: 0, cache_read: 800, output: 100 },
    weighted_by_effort: { unknown: 1000 },
    gauntlet_share: 0.09,
    has_gauntlet: true,
    rounds: 1,
    defeats: 0,
    efforts: [],
    model_efforts: null,
    effort_source: 'unknown',
    vendors: ['anthropic'],
    cache_rate: 0.98,
    time: {
      active_seconds: 3300,
      wall_seconds: 3300,
      human_wait_seconds: 0,
      by_phase: {},
      by_activity: { código: 3300 },
      sidechain_time: { active_seconds: 600, by_activity: { pesquisa: 600 } },
    },
    report: {
      counters: tokens,
      sidechain: zero,
      messages: 1,
      sessions: 1,
      unattributed: zero,
      tools: {
        by_role: {
          main: { Bash: { calls: 10, failed: 2 }, Read: { calls: 9 } },
          builder: { Bash: { calls: 5 }, Edit: { calls: 4 }, Write: { calls: 3 }, Grep: { calls: 2 }, Glob: { calls: 1 } },
        },
      },
      friction: { prompts: 1, interrupts: 0, compactions: 3, reads: 1, distinct_files: 1, rereads: 0 },
    },
    round_list: [{ n: 1, outcome: 'win' }],
    critic_passes: [{ n: 1, majors: 2, fixed: ['a', 'b'], refuted: [], limits: [] }],
    rework: { amendments: {}, reverts: 0, renewed: 0, total: 0 },
    write_providers: [],
    ...extra,
  }) as unknown as CostDetail

const list = (extra: object = {}) =>
  ({
    since: '2026-09-28',
    until: '2026-10-18',
    min_sample: 3,
    features: ['F-0001', 'F-0002', 'F-0003', 'F-0004'].map((id, i) => ({ id, level: 'padrão', weighted: [1000, 100, 200, 300][i] })),
    ...extra,
  }) as unknown as CostsReport

const open = async (d: CostDetail = detail()) => {
  api.fetchCostDetail.mockResolvedValue(d)
  render(<CostDetailPage id="F-0001" />)
  await screen.findByRole('heading', { level: 1 })
}
const text = (el: Element) => el.textContent!.replace(/\s/g, ' ')
const indicator = (label: string) =>
  Array.from(within(screen.getByRole('group', { name: 'Resumo' })).getByText(label).parentElement!.querySelectorAll('dd'), text)
const bars = (name: string) => within(screen.getByRole('list', { name })).getAllByRole('listitem').map(text)
const block = (title: string) => screen.getByRole('heading', { level: 2, name: title }).closest('section')!

beforeEach(() => {
  cleanup()
  api.fetchCosts.mockReset().mockResolvedValue(list())
  api.fetchCostDetail.mockReset()
  window.location.hash = ''
  localStorage.setItem('cerne-lang', 'pt-BR')
})
afterEach(() => localStorage.clear())

describe('Custos — a página de um card (F-0704)', () => {
  // F-0704 crit. 1, 2
  it('cabeçalho, indicadores, posição no nível, as barras de hoje, os gráficos novos e os detalhes, nesta ordem', async () => {
    await open()
    await screen.findByRole('img', { name: /Custo de 4 cards/ })
    expect(screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)).toEqual([
      'Entre os cards de nível padrão',
      'Por papel',
      'Por modelo',
      'Por esforço',
      'Em que tipo de token',
      'Tempo de agente por atividade',
      'Ferramentas mais chamadas',
      'Revisão',
      'Detalhes',
      'Tokens por papel, modelo e esforço',
      'Tempo ativo',
      'Ferramentas',
      'Atrito da sessão',
      'Atrito do cerne',
      'Passadas do crítico',
      'Retrabalho do ciclo',
      'Subagentes, não atribuído e provedores',
    ])
    const summary = screen.getByRole('group', { name: 'Resumo' })
    const level = screen.getByRole('img', { name: /Custo de 4 cards/ })
    expect(summary.compareDocumentPosition(level) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  // F-0704 crit. 2
  it('a barra por papel usa a cor do papel da lista, não a da posição', async () => {
    await open()
    const legend = screen.getByRole('list', { name: 'Por papel' })
    expect(legend.querySelector('.costs-swatch')).toHaveClass('costs-seg-3')
  })

  // F-0704 crit. 3, 4
  it('os quatro indicadores, com a razão à mediana, os subagentes, as compactações e o resultado do Gauntlet', async () => {
    await open()
    await screen.findByRole('img', { name: /Custo de 4 cards/ })
    expect(indicator('Custo ponderado')).toEqual(['1 mil', '4× a mediana do nível'])
    expect(indicator('Tempo de agente')).toEqual(['1h 5min', 'subagentes 10min'])
    expect(indicator('Lido do cache')).toEqual(['98%', '3 compactações'])
    expect(indicator('Fração do Gauntlet')).toEqual(['9%', '1 rodada · última: vitória'])
    expect(api.fetchCosts).toHaveBeenCalledWith('level=padr%C3%A3o')
  })

  // F-0704 crit. 5
  it('a comparação pendente não segura a página', async () => {
    api.fetchCosts.mockReturnValue(new Promise(() => {}))
    await open()
    expect(screen.getByText('Carregando a comparação com o nível…')).toBeInTheDocument()
    expect(bars('Tempo de agente por atividade')).toHaveLength(2)
    expect(indicator('Custo ponderado')).toEqual(['1 mil'])
    expect(bars('Em que tipo de token')).toHaveLength(4) // F-0776: the card brings its own cost by type
  })

  // F-0704 crit. 5
  it('a falha da comparação mostra uma frase no lugar', async () => {
    api.fetchCosts.mockRejectedValue(new Error('boom'))
    await open()
    expect(await screen.findByText(/A comparação com o nível não carregou: boom/)).toBeInTheDocument()
    expect(bars('Em que tipo de token')).toHaveLength(4)
    expect(indicator('Custo ponderado')).toEqual(['1 mil'])
  })

  // F-0704 crit. 5
  it('uma recarga da comparação que falha não apaga a que já está na tela', async () => {
    live.version = 0
    api.fetchCostDetail.mockResolvedValue(detail())
    const { rerender } = render(<CostDetailPage id="F-0001" />)
    await screen.findByRole('img', { name: /Custo de/ })
    api.fetchCosts.mockRejectedValue(new Error('boom'))
    live.version = 1
    rerender(<CostDetailPage id="F-0001" />)
    await waitFor(() => expect(api.fetchCosts).toHaveBeenCalledTimes(2))
    await act(async () => {})
    expect(screen.getByRole('img', { name: /Custo de/ })).toBeInTheDocument()
    live.version = 0
  })

  // F-0704 crit. 10, 11
  it('sem passada do crítico, o detalhe fechado não conta zero', async () => {
    await open(detail({ critic_passes: [] }))
    const summary = screen.getByRole('heading', { name: 'Passadas do crítico' }).closest('summary')!
    expect(summary).toHaveTextContent(/^Passadas do crítico$/)
  })

  // F-0704 crit. 5, 6
  it('uma resposta sem os campos não derruba a página', async () => {
    api.fetchCosts.mockResolvedValue({} as CostsReport)
    await open()
    expect(await screen.findByText(/A comparação com o nível não carregou/)).toBeInTheDocument()
    expect(bars('Em que tipo de token')).toHaveLength(4)
  })

  // F-0776 crit. 7
  it('um servidor mais antigo, sem o custo por tipo nem os pesos, não derruba a página', async () => {
    await open(detail({ weighted_by_type: undefined }))
    expect(within(block('Em que tipo de token')).getByText(/não mandou o custo por tipo/)).toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'Pesos por modelo', hidden: true })).toBeNull()
  })

  // F-0776 crit. 6, 7
  it('os pesos por modelo do card, e a parte em conta antiga dividida pelo próprio total', async () => {
    await open(
      detail({
        old_sum: ['roles', 'unattributed'],
        weighted_by_role: { judge: 2000, builder: 2000 },
        by_role: { judge: tokens, builder: tokens },
        model_weights: [{ model: 'claude-opus-5-5', input: 1, cache_creation: 1.25, cache_creation_1h: 2, cache_read: 0.05, output: 5 }],
      }),
    )
    const weights = within(screen.getByRole('table', { name: 'Pesos por modelo', hidden: true })).getAllByRole('row', { hidden: true })
    expect(Array.from(weights[1].children, (c) => c.textContent)).toEqual(['claude-opus-5-5', '1', '1,25', '2', '0,05', '5'])
    expect(within(block('Por papel')).getByText(/Conta antiga/)).toBeInTheDocument()
    const rows = within(screen.getByRole('table', { name: 'Por papel', hidden: true })).getAllByRole('row', { hidden: true })
    expect(text(rows[1])).toContain('50%')
    expect(text(rows.at(-1)!)).toContain('4.000')
  })

  // F-0704 crit. 5
  it('card sem nível diz o motivo, ainda com os pesos; nível pequeno também', async () => {
    await open(detail({ level: '' }))
    expect(await screen.findByText('Este card não tem nível: não há com quem comparar.')).toBeInTheDocument()
    expect(await screen.findByRole('list', { name: 'Em que tipo de token' })).toBeInTheDocument()
    await waitFor(() => expect(api.fetchCosts).toHaveBeenCalledWith('level=unknown'))
    cleanup()
    api.fetchCosts.mockResolvedValue(list({ min_sample: 8 }))
    await open()
    expect(await screen.findByText('Só 4 cards de nível padrão no período; a comparação pede pelo menos 8.')).toBeInTheDocument()
    expect(screen.queryByRole('img', { name: /Custo de/ })).toBeNull()
    expect(indicator('Custo ponderado')).toEqual(['1 mil'])
  })

  // F-0704 crit. 6, 7, 8, 13
  it('as barras de tipo de token, tempo e ferramentas fecham os totais, com rótulo e valor', async () => {
    await open()
    await screen.findByRole('list', { name: 'Em que tipo de token' })
    expect(bars('Em que tipo de token')).toEqual(['leitura de cache80% · 800', 'entrada10% · 100', 'saída10% · 100', 'escrita de cache0% · 0'])
    expect(bars('Tempo de agente por atividade')).toEqual(['código85% · 55min', 'pesquisa15% · 10min'])
    expect(bars('Ferramentas mais chamadas')).toEqual([
      'Bash15 chamadas · 2 falhas',
      'Read9 chamadas · 0 falhas',
      'Edit4 chamadas · 0 falhas',
      'Write3 chamadas · 0 falhas',
      'Grep2 chamadas · 0 falhas',
      'outras 1 ferramenta1 chamada · 0 falhas',
    ])
  })

  // F-0704 crit. 10
  it('um card sem tempo, ferramentas, atrito nem papel diz sem medida, nunca zero', async () => {
    const d = detail({ time: null, by_role: null, cache_rate: null, gauntlet_share: null, rounds: 0, round_list: [], critic_passes: [] })
    delete d.report.tools
    delete d.report.friction
    await open(d)
    expect(indicator('Tempo de agente')).toEqual(['sem medida'])
    expect(indicator('Lido do cache')).toEqual(['—', 'compactações: sem medida'])
    expect(indicator('Fração do Gauntlet')).toEqual(['sem medida', 'sem rodada'])
    for (const title of ['Por papel', 'Tempo de agente por atividade', 'Ferramentas mais chamadas']) {
      expect(within(block(title)).getByText('sem medida')).toBeInTheDocument()
      expect(within(block(title)).queryByRole('list')).toBeNull()
    }
  })

  // F-0704 crit. 11
  it('os detalhes começam fechados, com a contagem no rótulo', async () => {
    await open()
    const closed = (title: string) => {
      const d = block(title).querySelector('details')!
      expect(d.open).toBe(false)
      return d.querySelector('summary .column-count')?.textContent
    }
    expect(closed('Tokens por papel, modelo e esforço')).toBeUndefined()
    expect(closed('Tempo ativo')).toBeUndefined()
    expect(closed('Ferramentas')).toBe('6')
    expect(closed('Atrito da sessão')).toBeUndefined()
    expect(closed('Atrito do cerne')).toBeUndefined()
    expect(closed('Passadas do crítico')).toBe('1')
    expect(closed('Retrabalho do ciclo')).toBe('0')
    expect(closed('Subagentes, não atribuído e provedores')).toBeUndefined()
    const tables = block('Tokens por papel, modelo e esforço')
    expect(within(tables).getByRole('table', { name: 'Por papel' })).toBeInTheDocument()
    expect(within(tables).getByRole('table', { name: 'Por modelo' })).toBeInTheDocument()
    expect(within(tables).getByRole('table', { name: 'Por esforço' })).toBeInTheDocument()
  })
})

describe('Custos — o que ficou fora do custo do card (F-0705)', () => {
  const loose = { input: 500, cache_creation: 0, cache_read: 12000, output: 40 }
  const withLoose = (extra: Partial<CostDetail> = {}) =>
    detail({ weighted_unattributed: 60_200_000, report: { ...detail().report, unattributed: loose }, ...extra })
  const outside = () => document.querySelector('.costs-outside')

  // F-0705 crit. 1, 2
  it('a linha vem logo abaixo dos indicadores, neutra, e não muda o custo do card', async () => {
    await open(withLoose())
    const line = outside()!
    expect(text(line)).toBe(
      'Fora deste custo: 60,2 mi das mesmas sessões, sem ligação com nenhum card ou trabalho. Podem ser de outro trabalho ou deste card: a medida não diz. Ver detalhe',
    )
    expect(screen.getByRole('group', { name: 'Resumo' }).nextElementSibling).toBe(line)
    expect(line.closest('details')).toBeNull()
    expect(line).toHaveClass('muted')
    expect(line.getAttribute('role')).toBeNull()
    await waitFor(() => expect(indicator('Custo ponderado')).toEqual(['1 mil', '4× a mediana do nível']))
  })

  // F-0705 crit. 1, 2
  it('em inglês', async () => {
    localStorage.setItem('cerne-lang', 'en')
    api.fetchCostDetail.mockResolvedValue(withLoose())
    render(
      <I18nProvider>
        <CostDetailPage id="F-0001" />
      </I18nProvider>,
    )
    await screen.findByRole('heading', { level: 1 })
    expect(text(outside()!)).toBe(
      'Outside this cost: 60.2M from the same sessions, bound to no card or work item. It may belong to other work or to this card: the measure does not say. See the detail',
    )
  })

  // F-0705 crit. 6
  it('a linha não espera a comparação com o nível', async () => {
    api.fetchCosts.mockReturnValue(new Promise(() => {}))
    await open(withLoose())
    expect(text(outside()!)).toContain('60,2 mi')
  })

  // F-0705 crit. 5
  it('com zero, ou sem o campo de um servidor antigo, não há linha', async () => {
    for (const weighted_unattributed of [0, undefined]) {
      cleanup()
      await open(detail({ weighted_unattributed }))
      expect(outside()).toBeNull()
    }
  })

  // F-0705 crit. 7
  it('o controle da linha abre o detalhe, mesmo de novo depois de fechado, e leva o foco a ele', async () => {
    await open(withLoose())
    const section = block('Subagentes, não atribuído e provedores')
    const details = section.querySelector('details')!
    const button = within(outside() as HTMLElement).getByRole('button', { name: 'Ver detalhe' })
    for (let i = 0; i < 2; i++) {
      expect(details.open).toBe(false)
      act(() => button.click())
      expect(details.open).toBe(true)
      expect(document.activeElement).toBe(details.querySelector('summary'))
      details.open = false
      ;(document.activeElement as HTMLElement).blur()
    }
  })

  const noMain = 'Nenhum gasto do TL (main), a thread principal, foi ligado a este card.'

  // F-0705 crit. 3
  it('com divisão por papel e sem a thread principal, diz isso junto das barras', async () => {
    const cases: Record<string, number>[] = [{ builder: 1000 }, { builder: 1000, main: 0 }]
    for (const weighted_by_role of cases) {
      cleanup()
      await open(detail({ weighted_by_role }))
      expect(within(block('Por papel')).getByText(noMain)).toBeInTheDocument()
    }
  })

  // F-0705 crit. 4
  it('com parte do custo sem papel medido, não diz: o TL pode estar nela', async () => {
    await open(detail({ by_role: { critic: tokens, unknown: tokens }, weighted_by_role: { critic: 100, unknown: 900 } }))
    expect(screen.queryByText(noMain)).toBeNull()
  })

  // F-0705 crit. 3
  it('com a thread principal, não diz', async () => {
    await open(detail({ weighted_by_role: { builder: 600, main: 400 } }))
    expect(screen.queryByText(noMain)).toBeNull()
  })

  // F-0705 crit. 4
  it('sem divisão por papel, só diz sem medida', async () => {
    for (const by_role of [null, {}]) {
      cleanup()
      await open(detail({ by_role, weighted_by_role: { unknown: 1000 } }))
      expect(within(block('Por papel')).getByText('sem medida')).toBeInTheDocument()
      expect(screen.queryByText(noMain)).toBeNull()
    }
  })

  // F-0705 crit. 7
  it('o detalhe mantém as contagens por tipo e ganha o valor ponderado', async () => {
    await open(withLoose())
    const row = within(block('Subagentes, não atribuído e provedores')).getByText(/^Não atribuído/).parentElement!
    expect(text(row.querySelector('dd')!)).toContain('Ponderado 60,2 mi · entrada 500 · escrita de cache 0 · leitura de cache 12.000 · saída 40')
  })
})

describe('the card against a level in the old sum (F-0776)', () => {
  const ids = ['F-0001', 'F-0002', 'F-0003', 'F-0004']
  const level = (weighted: number[], extra: object = {}, flat?: number[]) =>
    list({ features: ids.map((id, i) => ({ id, level: 'padrão', weighted: weighted[i], weighted_flat: flat?.[i] })), ...extra })

  // F-0776 crit. 6: a card outside the list's period is compared by its flat total
  it('a list in the old sum compares the card by its flat total, and says so', async () => {
    api.fetchCosts.mockResolvedValue(level([1000, 1000, 1000, 1000], { old_sum: true }, [1000, 1000, 1000, 1000]))
    await open(detail({ id: 'F-0009', weighted_flat: 4000 }))
    await screen.findByRole('img', { name: /Custo de 4 cards/ })
    expect(indicator('Custo ponderado')).toEqual(['1 mil', '4× a mediana do nível · conta antiga'])
    expect(screen.getByText(/Comparação na conta antiga/)).toBeInTheDocument()
  })

  // F-0776 crit. 6
  it('a flat card puts a priced level in the flat sum too, and says its own total is old', async () => {
    api.fetchCosts.mockResolvedValue(level([100, 100, 100, 100], {}, [500, 500, 500, 500]))
    await open(detail({ old_total: true, weighted_flat: 1000 }))
    await screen.findByRole('img', { name: /Custo de 4 cards/ })
    expect(indicator('Custo ponderado')).toEqual(['1 mil', '2× a mediana do nível'])
    expect(screen.getByText(/Comparação na conta antiga/)).toBeInTheDocument()
    expect(screen.getAllByText(/Nem todo token deste card está dividido por modelo/)).toHaveLength(1)
  })

  // F-0776 crit. 6
  it('marks the left-out figure and the Gauntlet share when they are flat beside a priced total', async () => {
    await open(detail({ old_sum: ['roles', 'unattributed'], weighted_unattributed: 500 }))
    // a short mark: the whole sentence made the row of indicators wrap
    expect(indicator('Fração do Gauntlet').join(' ')).toMatch(/ · conta antiga$/)
    expect(document.querySelector('.costs-outside')!.textContent).toContain('500 (conta antiga)')
  })
})
