import { afterEach, describe, it, expect, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Dashboard, { gateCounts, LightModeNotice, LocalBackendNotice, FirstStepsBlock } from './Dashboard'
import type { Feature } from './api'
import { I18nProvider } from './i18n'

// F-0589: the Dashboard reads features.enabled through useProjects.
let mockFeatures: boolean | undefined = undefined
vi.mock('./live', () => ({
  useProjects: () => ({ projects: [{ pid: 'p1', name: 'P1', features: mockFeatures }], activePid: 'p1' }),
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

// F-0589 crit. 4, 9: with the feature flow off the gates strip, the light-mode
// notice and the Features, Epics, Flow and Process cards go; the other cards
// stay, and turning the flow on brings them back.
describe('Dashboard with features.enabled (F-0589)', () => {
  const stubState = () =>
    vi.stubGlobal('fetch', (url: string) =>
      String(url).endsWith('/state')
        ? Promise.resolve({ ok: true, json: () => Promise.resolve({ features: [], gauntlet: 'off', first_steps: [] }) })
        : new Promise(() => {}),
    )
  const flowTitles = ['Aguardando você', 'Features por estado', 'Épicos', 'Métricas de fluxo', 'Desempenho do processo']

  it('F-0589 crit. 4: off hides the flow cards and keeps the others', async () => {
    mockFeatures = false
    stubState()
    render(<Dashboard />)
    expect(await screen.findByText('Ritmo do projeto')).toBeInTheDocument()
    expect(screen.getByText('Débitos de lint')).toBeInTheDocument()
    for (const title of flowTitles) expect(screen.queryByText(title)).toBeNull()
    expect(document.querySelector('.dash-light-mode')).toBeNull()
  })

  it.each([true, undefined])('F-0589 crit. 9: features=%s shows the flow cards', async (value) => {
    mockFeatures = value
    stubState()
    render(<Dashboard />)
    expect(await screen.findByText('Features por estado')).toBeInTheDocument()
    for (const title of flowTitles.slice(1)) expect(screen.getByText(title)).toBeInTheDocument()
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


// F-0590 crit. 10, 11 (E-0010 risk): the usage card shows the last 7 days and
// leads to #/usage in any project, with the feature flow on or off.
describe('Dashboard usage card (F-0590)', () => {
  const usage = {
    days: 7,
    since: '2026-12-05T00:00:00Z',
    knowledge: {
      created: {
        note: { agent: 3, human: 1 },
        reference: { agent: 0, human: 2 },
        runbook: { agent: 0, human: 0 },
        decision: { agent: 0, human: 0 },
        research: { agent: 1, human: 0 },
      },
      superseded: 0,
      kept: 0,
      total: 20,
    },
    queries: { total: 12, no_result: 4, by_command: {}, by_channel: {}, by_actor: {}, top: [], top_no_result: [], log_since: null, agent_last: null },
    notes: { top_delivered: [], undelivered: 0 },
    calls: {
      total: 9,
      by_command: {},
      by_actor: { agent: 8, human: 1 },
      agent_errors: 2,
      agent_error_rate: 0.25,
      agent_findings: 3,
      top_agent_errors: [],
      human_gate_hits: 0,
      human_gate: [],
      log_since: null as string | null,
    },
  }
  const stub = () =>
    vi.stubGlobal('fetch', (url: string) => {
      const u = String(url)
      if (u.endsWith('/state')) return Promise.resolve({ ok: true, json: () => Promise.resolve({ features: [], first_steps: [] }) })
      if (u.endsWith('/usage?days=7')) return Promise.resolve({ ok: true, json: () => Promise.resolve(usage) })
      return new Promise(() => {})
    })

  it.each([false, true, undefined])('F-0590 crit. 10: features=%s shows the card', async (value) => {
    mockFeatures = value
    stub()
    render(<Dashboard />)
    const link = await screen.findByRole('link', { name: 'Uso dos agentes' })
    expect(link).toHaveAttribute('href', '#/usage')
    const card = link.closest('section')!
    const row = (label: string) => within(card).getByText(label).closest('li')!
    expect(await within(card).findByText('7')).toBeInTheDocument()
    expect(row('Conhecimento novo')).toHaveTextContent('7')
    expect(row('Consultas')).toHaveTextContent('12')
    expect(row('Consultas sem resultado')).toHaveTextContent('4')
    expect(within(card).getByText('Últimos 7 dias')).toBeInTheDocument()
  })

  // F-0591 crit. 10
  it('F-0591 crit. 10: the card shows the agent calls error rate of the last 7 days', async () => {
    mockFeatures = true
    stub()
    render(<Dashboard />)
    const card = (await screen.findByRole('link', { name: 'Uso dos agentes' })).closest('section')!
    expect((await within(card).findByText('Erros dos agentes')).closest('li')).toHaveTextContent('25%')
  })

  // F-0591 crit. 10
  it('F-0591 crit. 10: no agent call shows no rate', async () => {
    mockFeatures = true
    const saved = usage.calls
    usage.calls = { ...saved, by_actor: { agent: 0, human: 1 }, agent_errors: 0, agent_error_rate: 0, agent_findings: 0 }
    stub()
    render(<Dashboard />)
    const card = (await screen.findByRole('link', { name: 'Uso dos agentes' })).closest('section')!
    expect((await within(card).findByText('Erros dos agentes')).closest('li')).toHaveTextContent('—')
    usage.calls = saved
  })

  it('F-0665 crit. 1: the card shows the calls that found problems apart from the error rate', async () => {
    mockFeatures = true
    stub()
    render(<Dashboard />)
    const card = (await screen.findByRole('link', { name: 'Uso dos agentes' })).closest('section')!
    expect((await within(card).findByText('Pendências encontradas')).closest('li')).toHaveTextContent('3')
    expect(within(card).getByText('Erros dos agentes').closest('li')).toHaveTextContent('25%')
    cleanup()
    const saved = usage.calls
    usage.calls = { ...saved, by_actor: { agent: 0, human: 1 }, agent_errors: 0, agent_error_rate: 0, agent_findings: 0 }
    stub()
    render(<Dashboard />)
    const empty = (await screen.findByRole('link', { name: 'Uso dos agentes' })).closest('section')!
    expect((await within(empty).findByText('Pendências encontradas')).closest('li')).toHaveTextContent('—')
    expect(within(empty).getByText('Erros dos agentes').closest('li')).toHaveTextContent('—')
    usage.calls = saved
    cleanup()
    localStorage.setItem('cerne-lang', 'en')
    stub()
    render(
      <I18nProvider>
        <Dashboard />
      </I18nProvider>,
    )
    const en = (await screen.findByRole('link', { name: 'Agents usage' })).closest('section')!
    expect((await within(en).findByText('Findings reported')).closest('li')).toHaveTextContent('3')
  })

  it('F-0590 crit. 11: the card speaks English too', async () => {
    mockFeatures = false
    localStorage.setItem('cerne-lang', 'en')
    stub()
    render(
      <I18nProvider>
        <Dashboard />
      </I18nProvider>,
    )
    const card = (await screen.findByRole('link', { name: 'Agents usage' })).closest('section')!
    expect(await within(card).findByText('New knowledge')).toBeInTheDocument()
    expect(within(card).getByText('Queries with no result')).toBeInTheDocument()
    expect(within(card).getByText('Last 7 days')).toBeInTheDocument()
    expect(within(card).getByText('Agent errors').closest('li')).toHaveTextContent('25%') // F-0591 crit. 11
    localStorage.removeItem('cerne-lang')
  })
})
