import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Dashboard, { gateCounts, LightModeNotice, LocalBackendNotice, FirstStepsBlock } from './Dashboard'
import type { Feature } from './api'
import { DreamQueueProvider } from './dreamQueue'
import { I18nProvider } from './i18n'

// F-0589: the Dashboard reads features.enabled through useProjects.
let mockFeatures: boolean | undefined = undefined
let mockDream = false // F-0723: dream.enabled, the same way
vi.mock('./live', () => ({
  useProjects: () => ({ projects: [{ pid: 'p1', name: 'P1', features: mockFeatures, dream: mockDream }], activePid: 'p1' }),
  useLiveVersion: () => 0,
}))

// A faixa "Aguardando você" só vale se contar o gate certo: candidate espera
// approve e implemented espera accept (F-0131). done/rejected/superseded já
// passaram por um humano e não podem reaparecer como pendência.
const f = (id: string, state: Feature['state']) => ({ id, title: id, state }) as Feature

describe('gateCounts', () => {
  it('conta apenas os estados que aguardam um gate humano', () => {
    const features = [
      f('F-1', 'candidate'),
      f('F-2', 'candidate'),
      f('F-3', 'approved'),
      f('F-4', 'in_development'),
      f('F-5', 'implemented'),
      f('F-6', 'done'),
      f('F-7', 'rejected'),
      f('F-8', 'superseded'),
    ]
    expect(gateCounts(features, [{ rule: 'stale-note' }])).toEqual({
      approve: 2,
      accept: 1,
      lint: 1,
      total: 4,
    })
  })

  it('achado consultivo não é dívida aberta (F-0316, P-0002)', () => {
    const findings = [{ rule: 'broken-link' }, { rule: 'stale-pending', advisory: true }, { rule: 'wiki-source-unknown', advisory: true }]
    expect(gateCounts([], findings)).toEqual({ approve: 0, accept: 0, lint: 1, total: 1 })
  })

  // F-0793 crit. 9
  it('keeps the five rules of ProjectLint out of the problem count', () => {
    const findings = ['base-ref-not-in-force', 'base-ref-not-found', 'base-not-checked', 'note-undelivered', 'dead-trigger'].map(
      (rule) => ({ rule, advisory: true }),
    )
    expect(gateCounts([], findings)).toEqual({ approve: 0, accept: 0, lint: 0, total: 0 })
  })

  it('zera quando nada aguarda — o estado vazio da faixa', () => {
    expect(gateCounts([f('F-1', 'done'), f('F-2', 'in_development')], [])).toEqual({
      approve: 0,
      accept: 0,
      lint: 0,
      total: 0,
    })
  })
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals() // also when an assertion failed before the test's own cleanup
})

// Modo leve (F-0364, critério 4): o projeto que roda sem o Gauntlet vê isso no
// dashboard; com o Gauntlet ligado (ou servidor antigo, sem o campo) nada aparece.
describe('LightModeNotice', () => {
  it('avisa quando o projeto roda sem o Gauntlet', () => {
    render(<LightModeNotice gauntlet="off" />)
    expect(screen.getByText(/Modo leve: sem Gauntlet/)).toBeInTheDocument()
  })

  it('aponta para a tela de Configurações, não para o .cernerc (F-0392)', () => {
    render(<LightModeNotice gauntlet="off" />)
    expect(screen.getByRole('link', { name: 'Configurações' })).toHaveAttribute('href', '#/settings')
    expect(screen.queryByText(/\.cernerc/)).toBeNull()
  })

  it('não aparece com o Gauntlet ligado nem sem o campo', () => {
    const { container, rerender } = render(<LightModeNotice gauntlet="on" />)
    expect(container).toBeEmptyDOMElement()
    rerender(<LightModeNotice />)
    expect(container).toBeEmptyDOMElement()
  })
})

// F-0643 crit. 6: a faixa do backend local mostra o caminho e o comando que o
// move, em pt-BR e em inglês, e some sem o campo.
describe('LocalBackendNotice', () => {
  it('mostra o caminho e o comando em pt-BR', () => {
    render(<LocalBackendNotice path="/home/ana/docs.git" />)
    expect(screen.getByText(/\/home\/ana\/docs\.git/)).toBeInTheDocument()
    expect(screen.getByText(/só nesta máquina/)).toBeInTheDocument()
    expect(screen.getByText('cerne backend move <url>')).toBeInTheDocument()
  })

  // F-0643 impeccable: data that lives on one machine is a warning, in the
  // system's warning style (DESIGN.md Warning Amber), not the muted line of a
  // visible choice like light mode.
  it('é um aviso, no estilo de aviso do sistema', () => {
    render(<LocalBackendNotice path="/home/ana/docs.git" />)
    const note = screen.getByRole('status')
    expect(note).toHaveClass('notice', 'notice-warning')
    expect(note).not.toHaveClass('dash-light-mode')
  })

  it('mostra o caminho e o comando em inglês', () => {
    localStorage.setItem('cerne-lang', 'en')
    try {
      render(
        <I18nProvider>
          <LocalBackendNotice path="/home/ana/docs.git" />
        </I18nProvider>,
      )
      expect(screen.getByText(/only on this machine/)).toBeInTheDocument()
      expect(screen.getByText('cerne backend move <url>')).toBeInTheDocument()
    } finally {
      localStorage.removeItem('cerne-lang')
    }
  })

  it('não aparece sem o caminho', () => {
    const { container, rerender } = render(<LocalBackendNotice path="" />)
    expect(container).toBeEmptyDOMElement()
    rerender(<LocalBackendNotice />)
    expect(container).toBeEmptyDOMElement()
  })
})

// First steps (T-0011): the block shows while the server's list is not empty,
// ticks what is done and disappears after the first accept.
describe('FirstStepsBlock', () => {
  const steps = (done: number) =>
    ['ask', 'approve', 'accept'].map((key, i) => ({ key, done: i < done }))

  it.each([
    [0, 0],
    [1, 1],
    [2, 2],
  ])('with %i step(s) done it ticks %i', (done, ticked) => {
    render(<FirstStepsBlock steps={steps(done)} />)
    expect(screen.getAllByRole('listitem')).toHaveLength(3)
    expect(screen.queryAllByText('feito')).toHaveLength(ticked)
    expect(screen.queryAllByText('pendente')).toHaveLength(3 - ticked)
  })

  it('disappears after the first accept (empty list) and without the field', () => {
    const { container, rerender } = render(<FirstStepsBlock steps={[]} />)
    expect(container).toBeEmptyDOMElement()
    rerender(<FirstStepsBlock />)
    expect(container).toBeEmptyDOMElement()
  })
})

// F-0580 crit. 7: the interview opens the list, with its own text in both
// UI languages, ticked by the same rule as cerne next.
// F-0581 crit. 4: the text says the agent shows what it will record and
// waits for the yes.
// B-0196: a critic may have approved the spec already (gates.approve = review)
describe('FirstStepsBlock approve step', () => {
  it('says the person approves only what a critic has not', () => {
    render(<FirstStepsBlock steps={[{ key: 'approve', done: false }]} />)
    expect(screen.getByRole('listitem')).toHaveTextContent('Aprove a spec, se um crítico ainda não a aprovou, no Kanban.')
  })
})

describe('FirstStepsBlock interview step', () => {
  afterEach(() => localStorage.removeItem('cerne-lang'))
  it.each([
    ['en', 'Ask your agent to interview you about the project; it shows what it will record and waits for your yes.', 'to do'],
    ['pt-BR', 'Peça ao seu agente que entreviste você sobre o projeto; ele mostra o que vai gravar e espera o seu sim.', 'pendente'],
  ])('shows the interview first in %s', (lang, text, todo) => {
    localStorage.setItem('cerne-lang', lang)
    render(
      <I18nProvider>
        <FirstStepsBlock
          steps={[
            { key: 'interview', done: false },
            { key: 'ask', done: false },
          ]}
        />
      </I18nProvider>,
    )
    const items = screen.getAllByRole('listitem')
    expect(items[0]).toHaveTextContent(text)
    expect(items[0]).toHaveTextContent(todo)
  })
})

// Knowledge project (F-0529, critério 3): note and reference steps and the fixed
// ask line, in both UI languages, never the feature texts.
// E-0007 crit. 1
// F-0529 crit. 3
describe('FirstStepsBlock in a knowledge project', () => {
  afterEach(() => localStorage.removeItem('cerne-lang'))
  const steps = [
    { key: 'note', done: true },
    { key: 'reference', done: false },
  ]
  it.each([
    ['en', 'Ask your agent to save what it learned as a note.', 'Register an external source with cerne reference new.', 'Query what the project knows: cerne ask.', 'done'],
    ['pt-BR', 'Peça ao seu agente que grave como nota o que ele aprendeu.', 'Registre uma fonte externa com cerne reference new.', 'Consulte o que o projeto sabe: cerne ask.', 'feito'],
  ])('shows the knowledge steps in %s', (lang, note, ref, ask, done) => {
    localStorage.setItem('cerne-lang', lang)
    render(
      <I18nProvider>
        <FirstStepsBlock steps={steps} knowledge />
      </I18nProvider>,
    )
    expect(screen.getAllByRole('listitem')).toHaveLength(2)
    expect(screen.getByText(note)).toBeInTheDocument()
    expect(screen.getByText(ref)).toBeInTheDocument()
    expect(screen.getByText(ask)).toBeInTheDocument()
    expect(screen.getAllByText(done)).toHaveLength(1)
    expect(screen.queryByText(/Kanban/)).toBeNull()
  })

  it('shows no ask line outside a knowledge project', () => {
    render(<FirstStepsBlock steps={[{ key: 'ask', done: false }]} />)
    expect(screen.queryByText(/cerne ask/)).toBeNull()
  })
})

// Wiring (T-0011): the Dashboard mounts the band; removing <FirstStepsBand />
// from the screen fails this test, which the block tests alone do not catch.
describe('Dashboard first steps wiring', () => {
  it('shows the block when /state carries first_steps', async () => {
    const state = { features: [], first_steps: [{ key: 'ask', done: false }] }
    vi.stubGlobal('fetch', (url: string) =>
      String(url).endsWith('/state')
        ? Promise.resolve({ ok: true, json: () => Promise.resolve(state) })
        : new Promise(() => {}),
    )
    render(<Dashboard />)
    expect(await screen.findByText('Primeiros passos')).toBeInTheDocument()
  })
})

// F-0589 crit. 4, 9: with the feature flow off the gates strip and the
// light-mode notice go; turning the flow on brings them back.
describe('Dashboard with features.enabled (F-0589)', () => {
  const stubState = () => {
    const state = { features: [], gauntlet: 'off', first_steps: [] }
    stub({ '/state': state, '/lint': { findings: [] } })
  }

  it('F-0589 crit. 4: off hides the gates strip and keeps the rest', async () => {
    mockFeatures = false
    stubState()
    render(<Dashboard />)
    expect(await screen.findByText('Ritmo do projeto')).toBeInTheDocument()
    expect(screen.queryByText('Aguardando você')).toBeNull()
    expect(document.querySelector('.dash-light-mode')).toBeNull()
  })

  it.each([true, undefined])('F-0589 crit. 9: features=%s shows the gates strip', async (value) => {
    mockFeatures = value
    stubState()
    render(<Dashboard />)
    expect(await screen.findByText('Aguardando você')).toBeInTheDocument()
    expect(await screen.findByText(/Modo leve: sem Gauntlet/)).toBeInTheDocument()
  })
})

// F-0589 crit. 4: with the flow off the first-steps card carries the knowledge
// steps the server sends and no link to the hidden Kanban.
describe('Dashboard first steps with features.enabled off (F-0589)', () => {
  it('F-0589 crit. 4: no Kanban link, knowledge steps', async () => {
    mockFeatures = false
    const state = {
      features: [],
      knowledge: true,
      first_steps: [
        { key: 'interview', done: false },
        { key: 'note', done: false },
        { key: 'reference', done: false },
      ],
    }
    vi.stubGlobal('fetch', (url: string) =>
      String(url).endsWith('/state')
        ? Promise.resolve({ ok: true, json: () => Promise.resolve(state) })
        : new Promise(() => {}),
    )
    render(<Dashboard />)
    expect(await screen.findByText('Primeiros passos')).toBeInTheDocument()
    expect(screen.getByText('Peça ao seu agente que grave como nota o que ele aprendeu.')).toBeInTheDocument()
    expect(screen.queryByText(/Kanban/)).toBeNull()
    expect(screen.queryByText(/primeira funcionalidade/)).toBeNull()
  })
})


// F-0708: the page composes the state, the events, the works and the lint it
// fetches once with the summary, which has its own load.
const urls: string[] = []
const never = new Promise<never>(() => {})
function stub(answers: Record<string, unknown>) {
  urls.length = 0
  vi.stubGlobal('fetch', (url: string) => {
    const u = String(url).replace(/^.*\/projects\/[^/]*/, '')
    urls.push(u)
    const key = Object.keys(answers).find((k) => u === k || u.startsWith(`${k}?`))
    if (!key) return never
    const body = answers[key]
    if (body === 404) return Promise.resolve({ ok: false, status: 404, json: () => Promise.reject(new Error('not json')) })
    return Promise.resolve({ ok: true, json: () => Promise.resolve(body) })
  })
}

const card = (id: string, state: string, parent?: string) => ({ id, title: `T ${id}`, state, parent })
const work = (id: string, state: string) => ({ id, title: `T ${id}`, state })
const usage = {
  knowledge: { created: { note: { agent: 60, human: 3 }, reference: { agent: 0, human: 20 } } },
  queries: { total: 500, by_actor: { agent: 437 } },
  calls: { by_actor: { agent: 100, human: 1 }, agent_error_rate: 0.05 },
}
const ind = (value: number) => ({ value, previous: value, n: 30, previous_n: 30 })
const summary = {
  days: 28,
  since: '2026-11-25',
  until: '2026-12-22',
  min_sample: 8,
  bucket: 'week',
  indicators: { deliveries: ind(291) },
  cards: { delivered: [], spend: [], cost_weeks: [], rework_weeks: [], changes: [], models: [], top_cards: [] },
  base: null,
}
const baseSummary = (attention: Record<string, unknown>) => ({
  ...summary,
  cards: null,
  indicators: {},
  base: {
    live_total: 0, created: [], closed_works: [], themes: [], kinds: [], searches: null, notes: [], use_since: null,
    work_spend: [], top_works: [], changes: [], agents: [], skills: [], runbooks: [], gaps: [],
    attention: { unreviewed_notes: 0, stalled_runs: [], unanswered: 0, rarely_queried: false, ...attention },
  },
})
const full = {
  '/state': {
    features: [
      card('F-1', 'candidate'),
      card('F-2', 'in_development'),
      card('E-1', 'in_development'),
      card('F-3', 'done', 'E-1'),
      card('F-4', 'candidate', 'E-1'),
      card('E-2', 'done'),
      card('F-5', 'done', 'E-2'),
      card('E-3', 'superseded'),
      card('F-6', 'done', 'E-3'),
    ],
    first_steps: [],
  },
  '/events': { events: [] },
  '/work': { works: [work('W-1', 'active'), work('W-2', 'done')] },
  '/lint': { findings: [{ rule: 'x' }, { rule: 'y', advisory: true }] },
  '/savings': { saved_pct: 95.2 },
  '/usage': usage,
  '/dashboard': summary,
}
const headings = () => [...document.querySelectorAll('h1, h2')].map((h) => h.textContent)
const section = (name: string) => screen.getByRole('heading', { name }).closest('section')!

describe('the dashboard page (F-0708)', () => {
  beforeEach(() => {
    mockFeatures = undefined
  })
  afterEach(() => {
    localStorage.removeItem('cerne-lang')
  })

  // F-0708 crit. 1, 11, 29
  // T-0023 crit. 1, 2
  it('puts the period, the gates, the heatmap, the numbers, what is in progress and the footer in order', async () => {
    stub(full)
    render(<Dashboard />)
    await screen.findByText('entregas')
    await screen.findByText('Aguardando você')
    expect(headings()).toEqual(['Dashboard', 'Aguardando você', 'Ritmo do projeto', 'Em andamento'])
    const order = [...document.querySelectorAll('.dash-period, .dash-attention, .dash-kpis, .dash-empty, .heatmap, .dash-progress, .dash-footer')]
    expect(order.map((n) => n.classList[0])).toEqual(['dash-period', 'dash-attention', 'heatmap', 'dash-kpis', 'muted', 'dash-card', 'dash-footer'])
    const gates = section('Aguardando você')
    expect(within(gates).getByRole('link', { name: /2.*aprova/i })).toHaveAttribute('href', '#/backlog')
    expect(within(gates).getByRole('link', { name: /1 em aberto/ })).toHaveAttribute('href', '#/lint')
    expect(screen.queryByText('Pede atenção')).toBeNull()
  })

  // F-0708 crit. 2
  it.each([
    ['#/', 28],
    ['#/?days=7', 7],
    ['#/?days=90', 90],
    ['#/?days=12', 28],
  ])('reads the period from %s', async (hash, days) => {
    stub(full)
    render(<Dashboard hash={hash} />)
    expect(screen.getByRole('link', { name: `${days} dias` })).toHaveAttribute('aria-current', 'true')
    for (const d of [7, 28, 90]) expect(screen.getByRole('link', { name: `${d} dias` })).toHaveAttribute('href', `#/?days=${d}`)
    expect(screen.getByText(`comparado com os ${days} dias anteriores`)).toBeInTheDocument()
    await screen.findByText('entregas')
    expect(urls).toContain(`/dashboard?days=${days}`)
    expect(urls).toContain(`/usage?days=${days}`)
  })

  // F-0708 crit. 2, 25
  it('says once, by the title, that there is no earlier period, instead of on every number', async () => {
    const indicators = { deliveries: { value: 5, previous: null, n: 5, previous_n: null }, spend: { value: 1e6, previous: null, n: 5, previous_n: null } }
    stub({ ...full, '/dashboard': { ...summary, indicators } })
    render(<Dashboard />)
    await screen.findByText('entregas')
    expect(screen.getByText('ainda sem os 28 dias anteriores para comparar')).toBeInTheDocument()
    expect(screen.queryByText('comparado com os 28 dias anteriores')).toBeNull()
    expect(screen.queryByText('sem período anterior para comparar')).toBeNull()
  })

  // F-0708 crit. 19
  it('fetches each address once on one opening', async () => {
    stub(full)
    render(<Dashboard />)
    await screen.findByText('entregas')
    await screen.findByText(/437/)
    expect([...urls].sort()).toEqual(['/dashboard?days=28', '/events', '/lint', '/savings', '/state', '/usage?days=28', '/work'])
  })

  // F-0708 crit. 19
  // T-0023 crit. 3
  it('does not hold the gates, the heatmap or what is in progress for the summary', async () => {
    const { '/dashboard': _, ...rest } = full
    stub(rest)
    render(<Dashboard />)
    expect(await screen.findByText('Aguardando você')).toBeInTheDocument()
    expect(await screen.findByRole('link', { name: 'W-1 T W-1' })).toBeInTheDocument()
    expect(screen.getByText('Ritmo do projeto')).toBeInTheDocument()
    expect(screen.queryByText('entregas')).toBeNull()
  })

  // F-0708 crit. 11, 19
  it('shows the gates it knows while the slow lint is on its way, and does not claim all clear', async () => {
    const { '/lint': _, ...rest } = full
    stub(rest)
    render(<Dashboard />)
    const gates = (await screen.findByText('Aguardando você')).closest('section')!
    expect(await within(gates).findByRole('link', { name: /2.*aprova/i })).toBeInTheDocument()
    expect(within(gates).getByText('Carregando…')).toBeInTheDocument()
    expect(within(gates).queryByRole('link', { name: /em aberto/ })).toBeNull()
  })

  // F-0708 crit. 20
  it('says so in place of the numbers when the server has no summary', async () => {
    stub({ ...full, '/dashboard': 404 })
    render(<Dashboard />)
    expect(await screen.findByText(/Os indicadores e gráficos não carregaram/)).toBeInTheDocument()
    expect(await screen.findByText('Aguardando você')).toBeInTheDocument()
    expect(screen.getByText('Ritmo do projeto')).toBeInTheDocument()
  })

  // F-0708 crit. 12
  it('lists the cards in development, the active works and the open epics with their progress', async () => {
    stub(full)
    render(<Dashboard />)
    const now = section('Em andamento')
    expect(await within(now).findByRole('link', { name: 'F-2 T F-2' })).toHaveAttribute('href', '#/f/F-2')
    expect(await within(now).findByRole('link', { name: 'W-1 T W-1' })).toBeInTheDocument()
    const epic = within(now).getByRole('link', { name: 'E-1 T E-1' }).closest('li')!
    expect(epic).toHaveTextContent('1/2')
    expect(epic.querySelector('progress')).toHaveAttribute('value', '1')
    expect(epic.querySelector('progress')).toHaveAttribute('max', '2')
    for (const gone of ['E-2', 'E-3', 'W-2']) expect(now).not.toHaveTextContent(gone)
  })

  // F-0708 crit. 12
  it('says that nothing is in progress', async () => {
    stub({ ...full, '/state': { features: [], first_steps: [] }, '/work': { works: [] } })
    render(<Dashboard />)
    expect(await screen.findByText('Nada em andamento agora.')).toBeInTheDocument()
  })

  // F-0708 crit. 12
  it.each([undefined, 404])('does not claim nothing is in progress while the cards are unknown (%s)', async (state) => {
    const { '/state': _, ...rest } = full
    stub({ ...rest, '/work': { works: [] }, ...(state ? { '/state': state } : {}) })
    render(<Dashboard />)
    await screen.findByText(/437/)
    expect(screen.queryByText('Nada em andamento agora.')).toBeNull()
    expect(within(section('Em andamento')).getByText(state ? 'Erro ao carregar esta parte.' : 'Carregando…')).toBeInTheDocument()
  })

  // F-0708 crit. 13
  it('counts no event when the events did not load', async () => {
    stub({ ...full, '/events': 404 })
    render(<Dashboard />)
    expect(await within(section('Ritmo do projeto')).findByText('Erro ao carregar esta parte.')).toBeInTheDocument()
    expect(screen.queryByText(/0 evento/)).toBeNull()
  })

  // F-0708 crit. 13
  it('keeps the heatmap, 52 weeks of it', async () => {
    stub({ ...full, '/events': { events: [{ id: '1', at: new Date().toISOString() }] } })
    render(<Dashboard />)
    await screen.findByText(/1 evento/)
    expect(document.querySelectorAll('.heatmap-grid .heat')).toHaveLength(52 * 7)
    expect(document.querySelectorAll('.heatmap-grid .heat-4')).toHaveLength(1)
  })

  // T-0023 crit. 5
  it('opens the heatmap on the latest weeks when it does not fit', () => {
    const wide = vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(725)
    try {
      stub(full)
      render(<Dashboard />)
      expect(document.querySelector('.heatmap')!.scrollLeft).toBe(725)
    } finally {
      wide.mockRestore()
    }
  })

  // F-0708 crit. 14
  it('ends with four numbers, each leading to its screen', async () => {
    stub(full)
    render(<Dashboard />)
    const foot = document.querySelector<HTMLElement>('.dash-footer')!
    const links: [RegExp, string][] = [
      [/acervo reduzido em 95,2%/, '#/stats'],
      [/437 consultas dos agentes ao cerne/, '#/usage'],
      [/5% de erro dos agentes/, '#/usage'],
      [/83 conhecimentos novos/, '#/usage'],
    ]
    for (const [name, href] of links) expect(await within(foot).findByRole('link', { name })).toHaveAttribute('href', href)
  })

  // F-0708 crit. 14
  it('shows no error rate without an agent call, and keeps the footer when one address fails', async () => {
    stub({ ...full, '/savings': 404, '/usage': { ...usage, calls: { by_actor: { agent: 0, human: 1 }, agent_error_rate: 0 } } })
    render(<Dashboard />)
    const foot = document.querySelector<HTMLElement>('.dash-footer')!
    expect(await within(foot).findByRole('link', { name: '— de erro dos agentes' })).toBeInTheDocument()
    expect(within(foot).getByRole('link', { name: 'acervo reduzido em —' })).toBeInTheDocument()
  })

  // F-0708 crit. 16
  it('opens a new project on the first steps and says what will appear', async () => {
    stub({ ...full, '/state': { features: [], first_steps: [{ key: 'ask', done: false }] }, '/work': { works: [] }, '/lint': { findings: [] } })
    render(<Dashboard />)
    expect(await screen.findByText('Primeiros passos')).toBeInTheDocument()
    expect(await screen.findByText(/Os gráficos aparecem aqui/)).toBeInTheDocument()
  })

  // F-0708 crit. 17, 28
  it('with the flow off asks for attention on the knowledge, and never names a card', async () => {
    mockFeatures = false
    stub({ ...full, '/dashboard': baseSummary({ unreviewed_notes: 4, stalled_runs: ['W-9'], unanswered: 2, rarely_queried: true }) })
    render(<Dashboard />)
    await screen.findByText(/4 nota/)
    const gates = section('Pede atenção')
    const links = within(gates).getAllByRole('link').map((a) => a.getAttribute('href'))
    expect(links).toEqual(['#/notes', '#/activity', '#/lint', '#/usage', '#/usage'])
    expect(gates).toHaveTextContent('quase não consultam a base')
    expect(await screen.findByRole('link', { name: 'W-1 T W-1' })).toBeInTheDocument()
    expect(document.body.textContent).not.toMatch(/card|épico|Gauntlet|aprov|F-2/i)
  })

  // F-0708 crit. 28
  it('with the flow off says all is well only once everything answered', async () => {
    mockFeatures = false
    stub({ ...full, '/lint': { findings: [] }, '/dashboard': baseSummary({}) })
    render(<Dashboard />)
    expect(await screen.findByText('Está tudo em dia.')).toBeInTheDocument()
    cleanup()
    const { '/dashboard': _, ...rest } = full
    stub({ ...rest, '/lint': { findings: [] } })
    render(<Dashboard />)
    await screen.findByRole('link', { name: 'W-1 T W-1' })
    expect(screen.queryByText('Está tudo em dia.')).toBeNull()
  })

  // F-0708 crit. 17
  it('with the flow off names no card in a failure either', async () => {
    mockFeatures = false
    stub({ ...full, '/state': 404, '/lint': 404, '/dashboard': baseSummary({}) })
    render(<Dashboard />)
    await screen.findAllByText('Erro ao carregar esta parte.')
    expect(document.body.textContent).not.toMatch(/card/i)
  })

  // F-0708 crit. 1, 14
  it('speaks English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    stub(full)
    render(
      <I18nProvider>
        <Dashboard />
      </I18nProvider>,
    )
    expect(screen.getByText('compared with the 28 days before')).toBeInTheDocument()
    expect(await screen.findByRole('link', { name: '437 agent queries to cerne' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'In progress' })).toBeInTheDocument()
  })
})

describe('the dream proposals in what waits for the person (F-0723)', () => {
  const base = { attention: { unreviewed_notes: 0, stalled_runs: [], unanswered: 0, rarely_queried: false } }
  const quiet = { '/state': { features: [], first_steps: [] }, '/lint': { findings: [] }, '/dashboard': { ...summary, base } }
  const mount = () => render(<DreamQueueProvider><Dashboard /></DreamQueueProvider>)
  beforeEach(() => {
    mockDream = true
  })
  afterEach(() => {
    mockDream = false
    mockFeatures = undefined
  })

  // F-0723 crit. 5
  it.each([
    [undefined, 'Aguardando você'],
    [false, 'Pede atenção'],
  ])('one line leads to the Dreaming screen, with features.enabled=%s', async (features, title) => {
    mockFeatures = features
    stub({ ...quiet, '/dream/proposals': { proposals: [{ n: 1 }, { n: 2 }] } })
    mount()
    const link = await screen.findByRole('link', { name: '2 propostas do dreaming para decidir' })
    expect(link).toHaveAttribute('href', '#/notes/dreaming')
    expect(link.querySelector('.pending-sign')).not.toBeNull()
    expect(link.closest('section')).toBe(section(title))
  })

  // F-0723 crit. 5
  it('does not say nothing waits while the queue is still being read', async () => {
    stub(quiet) // the queue never answers
    mount()
    await screen.findByText('Aguardando você')
    await screen.findByText('entregas')
    expect(within(section('Aguardando você')).getByText('Carregando…')).toBeInTheDocument()
  })

  // F-0723 crit. 8, F-0723 crit. 19
  it.each([
    ['the route is not there', true],
    ['the dream is off', false],
  ])('has no line and no error when %s', async (_, on) => {
    mockDream = on
    stub({ ...quiet, '/dream/proposals': on ? 404 : { proposals: [{ n: 1 }] } })
    mount()
    await screen.findByText('entregas')
    expect(await within(section('Aguardando você')).findByText('Nada aguardando você — nenhum gate aberto, nenhum débito.')).toBeInTheDocument()
    expect(screen.queryByText(/dreaming/)).toBeNull()
  })
})

// F-0737 crit. 1: the block of the notes, with the card flow and without it.
describe('the notes week by week on the page (F-0737)', () => {
  const week = (start: string) => ({ start, active: 2, in: 1, out: 0, chars: 10, marks: [], answers: null })
  const notes_history = { answers_since: '', weeks: [week('2026-12-14'), week('2026-12-21')] }
  afterEach(() => {
    mockFeatures = undefined
  })

  it.each([
    ['on', true, summary],
    ['off', false, baseSummary({})],
  ])('shows it with the flow %s', async (_, flow, report) => {
    mockFeatures = flow
    stub({ ...full, '/dashboard': { ...report, notes_history } })
    render(<Dashboard />)
    expect(await screen.findByRole('heading', { name: 'As notas, semana a semana' })).toBeInTheDocument()
  })

  // F-0817 crit. 4: the lists are of the report's own period
  it('names the period of the lists by the report', async () => {
    const top_noise = [{ id: 'N-0001', title: 'Old trap', helped: 0, noise: 2 }]
    stub({ ...full, '/dashboard': { ...summary, since: '2026-12-01', until: '2026-12-28', notes_history: { ...notes_history, top_helped: [], top_noise } } })
    render(<Dashboard />)
    const list = await screen.findByRole('list', { name: /Notas que mais foram ruído/ })
    const day = (iso: string) => new Date(`${iso}T00:00:00Z`).toLocaleDateString(undefined, { day: '2-digit', month: '2-digit', timeZone: 'UTC' })
    expect(list).toHaveAccessibleName(`Notas que mais foram ruído, de ${day('2026-12-01')} a ${day('2026-12-28')}`)
  })

  // F-0817 crit. 9: the notes' weeks answer to the report's minimum sample
  it('holds the notes sentence to the report\'s minimum sample', async () => {
    const answers = { cards: 5, helped: 5, noise: 5, helped_notes: 5, noise_notes: 5 }
    const weeks = notes_history.weeks.map((w) => ({ ...w, answers }))
    stub({ ...full, '/dashboard': { ...summary, min_sample: 8, notes_history: { answers_since: '2026-12-14', weeks, top_helped: [], top_noise: [] } } })
    render(<Dashboard />)
    await screen.findByRole('heading', { name: 'As notas, semana a semana' })
    const use = screen.getByRole('heading', { name: 'Notas que ajudaram e que foram ruído, por card que respondeu' })
    expect(use.nextElementSibling).toHaveTextContent('Ainda não dá para comparar: poucos cards.')
  })
})
