import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import App from './App'
import { setNavGuard } from './navGuard'
import {
  fetchCostDetail,
  fetchCosts,
  fetchHandoff,
  fetchHandoffs,
  fetchIdeas,
  fetchPendings,
  fetchState,
  promoteIdea,
  search,
  unpromoteIdea,
} from './api'
import type { ProjectInfo, StateResponse } from './api'

const state: StateResponse = {
  project: { name: 'Projeto Demo', modules: [] },
  features: [],
  decisions: [],
  references: [],
  runbooks: [],
  notes: [],
}

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchState: vi.fn(async () => state),
  fetchProjects: vi.fn(async () => []),
  search: vi.fn(async () => []),
  fetchSettings: vi.fn(async () => ({ settings: [], files: {} })),
  fetchPendings: vi.fn(async () => []),
  fetchIdeas: vi.fn(async () => []),
  fetchHandoffs: vi.fn(async () => []),
  fetchMirror: vi.fn(async () => ({ enabled: false, trackers: [], cards: [], ideas: [], lastSync: null })),
  fetchHandoff: vi.fn(async () => { throw new Error('handoff not found') }),
  fetchCosts: vi.fn(async () => { throw new Error('costs down') }),
  fetchCostDetail: vi.fn(async () => { throw new Error('feature not found: F-0001') }),
  promoteIdea: vi.fn(),
  unpromoteIdea: vi.fn(),
}))

// Os providers viram passthrough: o alvo aqui é o roteador e a montagem
// global da palette, não o live stream nem as notificações.
vi.mock('./live', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./live')>()),
  LiveProvider: ({ children }: { children: ReactNode }) => <>{children}</>,
  useLiveVersion: () => 0,
  useProjects: () => ({ projects: mockProjects, activePid: mockActivePid }),
}))

let mockProjects: ProjectInfo[] = []
let mockActivePid = 'p1'
let vaultMounts = 0

// O Grafo real puxa React Flow; aqui basta saber se a rota o monta.
vi.mock('./Graph', () => ({ default: () => <p>grafo montado</p> }))
// data-mount numbers each mount, so a test sees a remount (F-0464 A2).
vi.mock('./Vault', async () => {
  const { useState } = await import('react')
  return {
    default: function Vault({ hash }: { hash: string }) {
      const [mount] = useState(() => ++vaultMounts)
      return <p data-mount={mount}>cofre montado em {hash}</p>
    },
  }
})

vi.mock('./notifications', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./notifications')>()),
  NotificationsProvider: ({ children }: { children: ReactNode }) => <>{children}</>,
}))

// O Nav mede a barra com ResizeObserver, que o jsdom não implementa.
class NoopResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= NoopResizeObserver as unknown as typeof ResizeObserver

beforeEach(() => {
  vi.mocked(search).mockClear()
  mockProjects = []
  mockActivePid = 'p1'
})
afterEach(cleanup)

describe('App — palette e rota de busca (F-0196)', () => {
  // C12: a palette é global — vale em qualquer rota, não só no kanban.
  it('abre a palette fora do kanban', async () => {
    window.location.hash = '#/wiki'
    render(<App />)

    fireEvent.keyDown(document, { key: 'k', metaKey: true })
    await waitFor(() => expect(screen.getByRole('combobox')).toBeInTheDocument())
  })

  // C9: #/search/<termo> cai na busca já executada.
  it('roteia #/search/<termo> para a busca com o termo aplicado', async () => {
    window.location.hash = '#/search/badge%20novo'
    render(<App />)

    await waitFor(() => expect(search).toHaveBeenCalledWith('badge novo'))
  })

  // C9 (regressão): a rota sem termo continua inerte até o submit.
  it('mantém #/search sem termo inerte', async () => {
    window.location.hash = '#/search'
    render(<App />)

    await waitFor(() => expect(screen.getByRole('textbox')).toBeInTheDocument())
    expect(search).not.toHaveBeenCalled()
  })
})

describe('App — endereço antigo do canal (F-0769)', () => {
  // F-0769 crit. 1
  it('F-0769 crit. 1: #/rooms/channel vira #/rooms sem deixar entrada no histórico', async () => {
    window.location.hash = '#/rooms/channel'
    const entries = window.history.length
    render(<App />)
    await waitFor(() => expect(window.location.hash).toBe('#/rooms'))
    expect(window.history.length).toBe(entries)
    expect(screen.queryByText(/canal do projeto|project channel/i)).toBeNull()
  })
})

describe('App — rota de Settings (F-0315)', () => {
  it('#/settings monta a tela e a engrenagem da nav fica marcada como página atual', async () => {
    window.location.hash = '#/settings'
    render(<App />)

    expect(await screen.findByRole('heading', { level: 1, name: 'Configurações' })).toBeInTheDocument()
    const link = screen.getByRole('link', { name: 'Configurações' })
    expect(link).toHaveAttribute('href', '#/settings')
    expect(link).toHaveAttribute('aria-current', 'page')
    // Settings não é seção de LINKS: nenhum link de seção fica ativo por fallback.
    expect(screen.getByRole('link', { name: 'Dashboard' })).not.toHaveClass('active')
  })
})

describe('App — rota do Grafo governada por graph.enabled (F-0315)', () => {
  it('com graph desligado, #/graph cai no dashboard e não monta o Grafo', async () => {
    mockProjects = [{ pid: 'p1', name: 'P1', graph: false }]
    window.location.hash = '#/graph'
    render(<App />)
    await waitFor(() => expect(screen.getByRole('main')).toBeInTheDocument())
    expect(screen.queryByText('grafo montado')).toBeNull()
  })

  it('com graph ligado, #/graph monta o Grafo', async () => {
    mockProjects = [{ pid: 'p1', name: 'P1', graph: true }]
    window.location.hash = '#/graph'
    render(<App />)
    expect(await screen.findByText('grafo montado')).toBeInTheDocument()
  })
})

describe('App — rota do Cofre (F-0463)', () => {
  it.each(['#/vault', '#/vault/D-0001/spec'])('%s monta o Cofre, carregado sob demanda', async (hash) => {
    window.location.hash = hash
    render(<App />)
    expect(await screen.findByText(`cofre montado em ${hash}`)).toBeInTheDocument()
  })
})

describe('App — nav guard (F-0464 critério 9)', () => {
  afterEach(() => setNavGuard(null))

  it('nav guard: a refusing guard puts the URL back and keeps the route', async () => {
    window.location.hash = '#/vault/N-0001'
    render(<App />)
    await screen.findByText('cofre montado em #/vault/N-0001')
    const guard = vi.fn(() => false)
    setNavGuard(guard)
    window.location.hash = '#/wiki'
    await waitFor(() => expect(guard).toHaveBeenCalled())
    expect(window.location.hash).toBe('#/vault/N-0001')
    expect(screen.getByText('cofre montado em #/vault/N-0001')).toBeInTheDocument()
  })

  it('nav guard: an accepting guard lets the route change', async () => {
    window.location.hash = '#/vault/N-0001'
    render(<App />)
    await screen.findByText('cofre montado em #/vault/N-0001')
    setNavGuard(() => true)
    window.location.hash = '#/vault/D-0001'
    expect(await screen.findByText('cofre montado em #/vault/D-0001')).toBeInTheDocument()
  })
})

// B-0104: each entry remembers the page it was opened from, for the feature
// page's back link; the entry the app loaded on has none.
describe('App — origin of each history entry (B-0104)', () => {
  it('the loaded entry has no origin; a new one remembers the previous page', async () => {
    window.location.hash = '#/wiki'
    await new Promise((r) => setTimeout(r)) // let the hashchange of the set above pass
    history.replaceState(null, '')
    render(<App />)
    await waitFor(() => expect(history.state).toEqual({ from: null }))

    window.location.hash = '#/search'
    await waitFor(() => expect(history.state).toEqual({ from: '#/wiki' }))
  })

  it('an entry revisited by Back keeps the origin it had', async () => {
    window.location.hash = '#/search'
    render(<App />)
    history.replaceState({ from: '#/kanban' }, '')
    window.dispatchEvent(new HashChangeEvent('hashchange', { oldURL: 'http://localhost/#/f/F-0002' }))
    expect(history.state).toEqual({ from: '#/kanban' })
  })
})

describe('App — the vault per project (F-0464 audit A2)', () => {
  it('project switch: the vault remounts on another project, so no draft crosses over', async () => {
    window.location.hash = '#/vault/N-0001'
    const { rerender } = render(<App />)
    const mount = async () => (await screen.findByText('cofre montado em #/vault/N-0001')).getAttribute('data-mount')
    const first = await mount()
    rerender(<App />)
    expect(await mount()).toBe(first)
    mockActivePid = 'p2'
    rerender(<App />)
    expect(await mount()).not.toBe(first)
  })
})

describe('App — deep link para uma aba desligada vira #/ (F-0315, crítica C15)', () => {
  it.each([
    ['#/graph', { graph: false }],
    ['#/mindmap', { mindmap: false }],
  ])('%s com a chave off troca o hash por #/ e a nav marca o Dashboard', async (hash, gate) => {
    mockProjects = [{ pid: 'p1', name: 'P1', ...gate }]
    window.location.hash = hash
    render(<App />)
    await waitFor(() => expect(window.location.hash).toBe('#/'))
    await waitFor(() => expect(screen.getByRole('link', { name: 'Dashboard' })).toHaveClass('active'))
  })
})

// F-0589 crit. 3, 5, 9: com features.enabled desligada as telas do fluxo caem no
// Dashboard; a página de uma feature existente continua abrindo; ligada, voltam.
describe('App — fluxo de features desligável (F-0589)', () => {
  it.each(['#/kanban', '#/backlog', '#/mirror', '#/manage', '#/new', '#/bug', '#/pendings', '#/ideas', '#/mirror?x=1', '#/pendings?from=F-1'])(
    'F-0589 crit. 3: %s com a chave off troca o hash por #/',
    async (hash) => {
      mockProjects = [{ pid: 'p1', name: 'P1', features: false }]
      window.location.hash = hash
      render(<App />)
      await waitFor(() => expect(window.location.hash).toBe('#/'))
      await waitFor(() => expect(screen.getByRole('link', { name: 'Dashboard' })).toHaveClass('active'))
    },
  )

  it('F-0589 crit. 5: #/f/<id> segue aberta com a chave off', async () => {
    mockProjects = [{ pid: 'p1', name: 'P1', features: false }]
    window.location.hash = '#/f/F-0001'
    render(<App />)
    await new Promise((r) => setTimeout(r, 50))
    expect(window.location.hash).toBe('#/f/F-0001')
  })

  // F-0809 crit. 10: a tela Ideias abre pelo endereço, sem promover.
  it('F-0809 crit. 10: num projeto de conhecimento #/ideas abre sem o botão Promover, e #/kanban não', async () => {
    mockProjects = [{ pid: 'p1', name: 'P1', features: false, knowledge: true }]
    vi.mocked(fetchIdeas).mockImplementation(async () => [{ id: 'I-0001', title: 'Pesquisar outbox pattern', state: 'active', created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z' }])
    window.location.hash = '#/ideas?search=outbox'
    render(<App />)
    expect(await screen.findByRole('button', { name: 'Virar nota I-0001' })).toBeInTheDocument()
    expect(window.location.hash).toBe('#/ideas?search=outbox')
    expect(screen.queryByRole('button', { name: /Promover/ })).toBeNull()
    expect(screen.queryByText(/funil/)).toBeNull()
    expect(screen.queryByText(/^Promovidas/)).toBeNull()
    window.location.hash = '#/kanban'
    await waitFor(() => expect(window.location.hash).toBe('#/'))
    vi.mocked(fetchIdeas).mockImplementation(async () => [])
  })

  it('F-0589 crit. 9: #/kanban com a chave ligada fica onde está', async () => {
    mockProjects = [{ pid: 'p1', name: 'P1', features: true }]
    window.location.hash = '#/kanban'
    render(<App />)
    await new Promise((r) => setTimeout(r, 50))
    expect(window.location.hash).toBe('#/kanban')
  })
})

// F-0334 crit. 1 e 5: #/pendings aceita filtro no endereço (rota por prefixo)
// e #/ideas monta o painel de ideias real da F-0312.
describe('App — pendências e ideias (F-0334)', () => {
  it('#/pendings?from=… monta a tela de pendências já filtrada', async () => {
    window.location.hash = '#/pendings?from=F-0331'
    render(<App />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Pendências' })).toBeInTheDocument()
    await waitFor(() => expect(fetchPendings).toHaveBeenCalledWith({ state: 'all', from: 'F-0331', component: '' }))
  })

  it.each(['#/pendingsfoo', '#/ideasfoo'])('%s não monta pendências nem ideias (a mesma regra da nav)', async (hash) => {
    window.location.hash = hash
    render(<App />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Dashboard' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Pendências' })).toBeNull()
    expect(screen.queryByPlaceholderText('Anote uma ideia e tecle Enter…')).toBeNull()
  })

  it('#/ideas monta o painel de ideias', async () => {
    window.location.hash = '#/ideas'
    render(<App />)
    // Crítica C14: como toda tela, um h1 — visível desde a F-0416 (crit. 2).
    const h1 = await screen.findByRole('heading', { level: 1, name: 'Ideias' })
    expect(h1).not.toHaveClass('sr-only')
    expect(screen.queryByRole('heading', { level: 2, name: 'Ideias' })).toBeNull()
    expect(screen.getByPlaceholderText('Anote uma ideia e tecle Enter…')).toBeInTheDocument()
  })

  it('#/mirror monta a aba Espelho (F-0465)', async () => {
    window.location.hash = '#/mirror'
    render(<App />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Espelho' })).toBeInTheDocument()
  })

  it('#/mirrorfoo não monta o Espelho (F-0465)', async () => {
    window.location.hash = '#/mirrorfoo'
    render(<App />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Dashboard' })).toBeInTheDocument()
  })

  it('#/ideas?state=… também monta o painel, com o filtro (F-0416 crit. 3)', async () => {
    window.location.hash = '#/ideas?state=promoted'
    render(<App />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Ideias' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /^Promovidas/ })).toHaveAttribute('aria-pressed', 'true')
  })
})

// Crítica C16: sem os módulos o Promover sairia sem --module num projeto que o
// exige; a tela de ideias espera por eles e, se a busca falha, mostra o erro.
describe('App — #/ideas espera os módulos (F-0334, crítica C16)', () => {
  afterEach(() => vi.mocked(fetchState).mockImplementation(async () => state))

  it('com a busca do estado falhando, mostra o erro e não monta o painel', async () => {
    vi.mocked(fetchState).mockRejectedValue(new Error('boom'))
    window.location.hash = '#/ideas'
    render(<App />)
    expect(await screen.findByText('Erro ao carregar o estado: boom')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Tentar de novo' })).toBeInTheDocument()
    expect(screen.queryByPlaceholderText('Anote uma ideia e tecle Enter…')).toBeNull()
  })

  it('enquanto os módulos não chegam, o painel não aparece', async () => {
    vi.mocked(fetchState).mockImplementation(() => new Promise(() => {}))
    window.location.hash = '#/ideas'
    render(<App />)
    expect(await screen.findByText('Carregando…')).toBeInTheDocument()
    expect(screen.queryByPlaceholderText('Anote uma ideia e tecle Enter…')).toBeNull()
  })
})

// Crítica C5: no Backlog a candidata nova aparece ao lado do painel; nesta
// porta nada mudava. O wrapper anuncia a promoção e leva ao Backlog.
describe('App — #/ideas anuncia a promoção (F-0334, crítica C5)', () => {
  afterEach(() => vi.mocked(fetchIdeas).mockImplementation(async () => []))

  it('promover mostra o aviso com o link para o Backlog', async () => {
    const idea = { id: 'I-0001', title: 'Uma ideia', state: 'active' as const, created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z' }
    vi.mocked(fetchIdeas).mockImplementation(async () => [idea])
    vi.mocked(promoteIdea).mockResolvedValue({ idea: { ...idea, state: 'promoted', promoted_to: 'F-0009' }, feature: {} as never })
    window.location.hash = '#/ideas'
    render(<App />)
    const status = await screen.findByRole('status')
    expect(status).toBeEmptyDOMElement()
    fireEvent.click(await screen.findByRole('button', { name: 'Promover I-0001' }))
    await waitFor(() => expect(status).toHaveTextContent('Ideia promovida — a candidata está no Brainstorming.'))
    expect(within(status).getByRole('link', { name: 'Abrir o Brainstorming' })).toHaveAttribute('href', '#/backlog')
  })

  // B-0076 crit. 6: o aviso desfaz a promoção que acabou de acontecer.
  it('Desfazer no aviso devolve a ideia e anuncia', async () => {
    const idea = { id: 'I-0001', title: 'Uma ideia', state: 'active' as const, created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z' }
    vi.mocked(fetchIdeas).mockImplementation(async () => [idea])
    vi.mocked(promoteIdea).mockResolvedValue({ idea: { ...idea, state: 'promoted', promoted_to: 'F-0009' }, feature: {} as never })
    vi.mocked(unpromoteIdea).mockResolvedValue({ idea, feature: {} as never })
    window.location.hash = '#/ideas'
    render(<App />)
    const status = await screen.findByRole('status')
    fireEvent.click(await screen.findByRole('button', { name: 'Promover I-0001' }))
    fireEvent.click(await within(status).findByRole('button', { name: 'Desfazer a promoção de I-0001' }))
    await waitFor(() => expect(status).toHaveTextContent('Promoção desfeita — a ideia voltou para Ideias.'))
    expect(unpromoteIdea).toHaveBeenCalledWith('I-0001')
    expect(within(status).queryByRole('button')).toBeNull()
  })

  it('uma recusa do desfazer aparece no aviso', async () => {
    const idea = { id: 'I-0001', title: 'Uma ideia', state: 'active' as const, created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z' }
    vi.mocked(fetchIdeas).mockImplementation(async () => [idea])
    vi.mocked(promoteIdea).mockResolvedValue({ idea: { ...idea, state: 'promoted', promoted_to: 'F-0009' }, feature: {} as never })
    vi.mocked(unpromoteIdea).mockRejectedValue(new Error('the promotion cannot be undone: F-0009 is approved'))
    window.location.hash = '#/ideas'
    render(<App />)
    const status = await screen.findByRole('status')
    fireEvent.click(await screen.findByRole('button', { name: 'Promover I-0001' }))
    fireEvent.click(await within(status).findByRole('button', { name: 'Desfazer a promoção de I-0001' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('the promotion cannot be undone: F-0009 is approved')
  })
})

// F-0386 crit. 2–4: a área de passagens, a lista com o filtro na URL e o
// detalhe por id; o resto do prefixo cai no Dashboard, como na nav.
describe('App — passagens (F-0386)', () => {
  it.each(['#/handoffs', '#/handoffs?f=closed'])('%s monta a área de passagens', async (hash) => {
    window.location.hash = hash
    render(<App />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Passagens' })).toBeInTheDocument()
    await waitFor(() => expect(fetchHandoffs).toHaveBeenCalled())
  })

  it('#/handoffs/HO-0001 monta o detalhe daquela passagem', async () => {
    window.location.hash = '#/handoffs/HO-0001'
    render(<App />)
    expect(await screen.findByText('Erro ao carregar a passagem: handoff not found')).toBeInTheDocument()
    expect(fetchHandoff).toHaveBeenCalledWith('HO-0001')
  })

  // Crítica do F-0386: um %-encoding quebrado não derruba a árvore com
  // URIError — o id vai cru e o servidor responde 404.
  it('#/handoffs/%E0%A4%A passa o id cru e mostra o 404', async () => {
    window.location.hash = '#/handoffs/%E0%A4%A'
    render(<App />)
    expect(await screen.findByText('Erro ao carregar a passagem: handoff not found')).toBeInTheDocument()
    expect(fetchHandoff).toHaveBeenCalledWith('%E0%A4%A')
  })

  it('#/handoffsfoo não monta a área', async () => {
    window.location.hash = '#/handoffsfoo'
    render(<App />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Dashboard' })).toBeInTheDocument()
  })
})

// F-0391 crit. 1: a área Custos, com os filtros na hash, e o detalhe por id;
// o resto do prefixo cai no Dashboard, como na nav.
describe('App — custos (F-0391)', () => {
  // F-0614: Costs waits for the project's flag, so the project has to be listed.
  beforeEach(() => {
    mockProjects = [{ pid: 'p1', name: 'P1' }]
  })

  it.each(['#/costs', '#/costs?vendor=anthropic'])('%s monta a área de custos', async (hash) => {
    window.location.hash = hash
    render(<App />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Custos' })).toBeInTheDocument()
    await waitFor(() => expect(fetchCosts).toHaveBeenCalledWith(hash.split('?')[1] ?? ''))
  })

  it('#/costs/F-0001 monta o detalhe daquela feature', async () => {
    window.location.hash = '#/costs/F-0001'
    render(<App />)
    expect(await screen.findByText('Erro ao carregar o custo: feature not found: F-0001')).toBeInTheDocument()
    expect(fetchCostDetail).toHaveBeenCalledWith('F-0001')
  })

  it('#/costsfoo não monta a área', async () => {
    window.location.hash = '#/costsfoo'
    render(<App />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Dashboard' })).toBeInTheDocument()
  })
})

// F-0723 crit. 11, F-0723 crit. 19
describe('App — the Dreaming screen', () => {
  it.each(['#/notes/dreaming', '#/notes/dreaming/4'])('%s opens it, inside the Notes area, only with dream.enabled on', async (hash) => {
    mockProjects = [{ pid: 'p1', name: 'P', dream: true }]
    window.location.hash = hash
    render(<App />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Dreaming' })).toBeInTheDocument()
    cleanup()
    mockProjects = [{ pid: 'p1', name: 'P', dream: false }]
    render(<App />)
    await waitFor(() => expect(window.location.hash).toBe('#/notes'))
    expect(screen.queryByRole('heading', { level: 1, name: 'Dreaming' })).not.toBeInTheDocument()
  })
})
