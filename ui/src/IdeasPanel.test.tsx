import { readFileSync } from 'node:fs'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import IdeasPanel from './IdeasPanel'
import { I18nProvider, useT } from './i18n'
import { HTTPError, SimilarExists, StaleIdea, setApiProject, type Feature, type Idea, type MirrorOverview, type MirrorSyncOutcome, type Note } from './api'
import { yieldingClock } from './yieldingClock'

// B-0134: every test here runs on a clock that makes React's Scheduler yield.
yieldingClock()

const idea = (id: string, title: string, body?: string): Idea => ({
  id,
  title,
  body,
  state: 'active',
  created_at: '2026-11-06T10:00:00Z',
  updated_at: '2026-11-06T10:00:00Z',
})

let ideas: Idea[] = []
const fetchIdeas = vi.fn(async (_state?: 'all', _search?: string) => ideas)
const editIdea = vi.fn<(id: string, edit: { title: string; body: string }, updatedAt: string) => Promise<Idea>>()
const restoreIdea = vi.fn<(id: string) => Promise<Idea>>()
const createIdea = vi.fn<(title: string, body: string, facets: string[], components: string[], token: string) => Promise<Idea>>()
const dropIdea = vi.fn<(id: string, reason: string) => Promise<Idea>>()
const ideaToNote = vi.fn<(id: string) => Promise<{ idea: Idea; note: Note }>>()
const promoteIdea = vi.fn<(id: string, module: string, force?: boolean) => Promise<{ idea: Idea; feature: Feature }>>()
const mirrorOff: MirrorOverview = { enabled: false, trackers: [], cards: [], ideas: [], lastSync: null }
let mirror: MirrorOverview = mirrorOff
const postMirrorSync = vi.fn<() => Promise<MirrorSyncOutcome>>()

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchIdeas: (state?: 'all', search?: string) => (search ? fetchIdeas(state, search) : fetchIdeas(state)),
  editIdea: (id: string, edit: { title: string; body: string }, updatedAt: string) => editIdea(id, edit, updatedAt),
  restoreIdea: (id: string) => restoreIdea(id),
  createIdea: (title: string, body: string, facets: string[], components: string[], token: string) =>
    createIdea(title, body, facets, components, token),
  dropIdea: (id: string, reason: string) => dropIdea(id, reason),
  promoteIdea: (...a: [string, string, boolean?]) => promoteIdea(...a),
  ideaToNote: (id: string) => ideaToNote(id),
  fetchMirror: async () => mirror,
  postMirrorSync: () => postMirrorSync(),
}))

beforeEach(() => {
  cleanup()
  ideas = []
  fetchIdeas.mockClear()
  createIdea.mockReset()
  dropIdea.mockReset()
  editIdea.mockReset()
  restoreIdea.mockReset()
  promoteIdea.mockReset()
  ideaToNote.mockReset()
  mirror = mirrorOff
  postMirrorSync.mockReset()
  localStorage.clear()
})

const input = () => screen.getByRole('textbox', { name: 'Nova ideia' }) as HTMLInputElement
const capture = (text: string) => {
  fireEvent.change(input(), { target: { value: text } })
  fireEvent.submit(input().closest('form')!)
}
// An expanded row repeats its text in the detail (F-0416): the first match is the summary.
const row = (text: string) => within(screen.getAllByText(text)[0].closest('li')!)
// The row's disclosure (F-0416): its name starts with the idea id.
const toggle = (id: string) => screen.getByRole('button', { name: new RegExp(`^${id}`) })

describe('IdeasPanel (F-0312)', () => {
  it('captura só com o texto', async () => {
    createIdea.mockResolvedValue(idea('I-0001', 'talvez um dia X'))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('Nenhuma ideia ativa.')
    const details = input().closest('form')!.querySelector('details')!
    expect(details.open).toBe(false)
    capture('  talvez um dia X ')
    await waitFor(() => expect(createIdea).toHaveBeenCalledWith('talvez um dia X', '', [], [], expect.any(String)))
  })

  it('a ideia nova aparece sem recarregar', async () => {
    createIdea.mockImplementation(async (text) => {
      ideas = [idea('I-0001', text)]
      return ideas[0]
    })
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('Nenhuma ideia ativa.')
    capture('exportar o kanban')
    expect(await screen.findByText('exportar o kanban')).toBeInTheDocument()
    expect(input().value).toBe('')
  })

  it('falha mantém o texto e oferece tentar de novo', async () => {
    createIdea.mockRejectedValueOnce(new Error('backend fora'))
    createIdea.mockResolvedValueOnce(idea('I-0001', 'não perder isto'))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('Nenhuma ideia ativa.')
    capture('não perder isto')
    expect(await screen.findByText(/backend fora/)).toBeInTheDocument()
    expect(input().value).toBe('não perder isto')
    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(createIdea).toHaveBeenCalledTimes(2))
    // C2: the retry re-sends the SAME submission token, so a capture whose
    // push landed before the failure is returned, never duplicated.
    const [first, second] = createIdea.mock.calls
    expect(second).toEqual(first)
    expect(first[4]).toMatch(/.+/)
    await waitFor(() => expect(input().value).toBe(''))
    expect(screen.queryByText(/backend fora/)).toBeNull()
  })

  it('cada envio novo leva um token novo (C2)', async () => {
    createIdea.mockImplementation(async (text) => idea('I-0001', text))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('Nenhuma ideia ativa.')
    capture('uma')
    await waitFor(() => expect(createIdea).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(input().value).toBe(''))
    capture('outra')
    await waitFor(() => expect(createIdea).toHaveBeenCalledTimes(2))
    expect(createIdea.mock.calls[1][4]).not.toBe(createIdea.mock.calls[0][4])
  })

  it('texto digitado durante o envio é mantido (C4)', async () => {
    let land: (i: Idea) => void = () => {}
    createIdea.mockImplementation(() => new Promise<Idea>((resolve) => (land = resolve)))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('Nenhuma ideia ativa.')
    capture('primeira ideia')
    expect(await screen.findByRole('button', { name: 'Salvando…' })).toBeInTheDocument()
    fireEvent.change(input(), { target: { value: 'primeira ideia e a segunda' } })
    land(idea('I-0001', 'primeira ideia'))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Anotar' })).toBeInTheDocument())
    expect(input().value).toBe('primeira ideia e a segunda')
  })

  it('lista ativas com texto, data, promover e descartar', async () => {
    ideas = [idea('I-0002', 'segunda ideia'), idea('I-0001', 'primeira ideia')]
    promoteIdea.mockResolvedValue({ idea: { ...ideas[1], state: 'promoted' }, feature: {} as Feature })
    dropIdea.mockResolvedValue({ ...ideas[0], state: 'dropped' })
    const onPromoted = vi.fn()
    render(<IdeasPanel modules={['core']} onPromoted={onPromoted} />)
    expect(await screen.findByText('primeira ideia')).toBeInTheDocument()
    // C18: the local date, not the UTC slice of created_at.
    expect(row('primeira ideia').getByText(new Date('2026-11-06T10:00:00Z').toLocaleDateString('pt-BR'))).toBeInTheDocument()
    const loads = fetchIdeas.mock.calls.length
    fireEvent.click(row('primeira ideia').getByRole('button', { name: 'Promover I-0001' }))
    await waitFor(() => expect(promoteIdea).toHaveBeenCalledWith('I-0001', '', false))
    await waitFor(() => expect(onPromoted).toHaveBeenCalled())
    await waitFor(() => expect(fetchIdeas.mock.calls.length).toBeGreaterThan(loads))
    // B-0134: the actions stay locked until the reload after the promote settles.
    await waitFor(() => expect(row('segunda ideia').getByRole('button', { name: 'Descartar I-0002' })).toBeEnabled())
    fireEvent.click(row('segunda ideia').getByRole('button', { name: 'Descartar I-0002' }))
    // C11: one click only asks; the drop goes on confirm, with the reason.
    expect(dropIdea).not.toHaveBeenCalled()
    fireEvent.change(row('segunda ideia').getByRole('textbox', { name: 'Motivo do descarte de I-0002 (opcional)' }), { target: { value: 'duplicada' } })
    fireEvent.click(row('segunda ideia').getByRole('button', { name: 'Confirmar descarte de I-0002' }))
    await waitFor(() => expect(dropIdea).toHaveBeenCalledWith('I-0002', 'duplicada'))
    await waitFor(() => expect(fetchIdeas.mock.calls.length).toBeGreaterThan(loads + 1))
  })

  it('promover barrado pela guarda mostra as parecidas e oferece forçar (C9)', async () => {
    ideas = [idea('I-0001', 'Cache the lint result per backend HEAD commit')]
    promoteIdea.mockRejectedValueOnce(
      new SimilarExists('a similar registration already exists: F-0004 [candidate] Cache the lint results', [
        { id: 'F-0004', state: 'candidate', title: 'Cache the lint results per backend HEAD' },
      ]),
    )
    promoteIdea.mockResolvedValueOnce({ idea: { ...ideas[0], state: 'promoted' }, feature: {} as Feature })
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText(ideas[0].title)
    fireEvent.click(row(ideas[0].title).getByRole('button', { name: 'Promover I-0001' }))
    const similar = await screen.findByRole('link', { name: /F-0004/ })
    expect(similar).toHaveAttribute('href', '#/f/F-0004')
    expect(screen.getByText(/Cache the lint results per backend HEAD/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Promover I-0001 mesmo assim' }))
    await waitFor(() => expect(promoteIdea).toHaveBeenLastCalledWith('I-0001', '', true))
  })

  it('o corpo só entra no DOM com a linha aberta (C10, F-0416 crit. 4 e 5, F-0419 crit. 6)', async () => {
    ideas = [idea('I-0001', 'Primeira linha da ideia longa', 'detalhe '.repeat(200))]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    const shown = await screen.findByText('Primeira linha da ideia longa')
    expect(shown).toHaveClass('queue-title')
    expect(document.body.textContent).not.toContain('detalhe')
    const t = toggle('I-0001')
    expect(t).toHaveAttribute('aria-expanded', 'false')
    expect(t.querySelector('svg.queue-chevron')).not.toBeNull()
    fireEvent.click(t)
    expect(t).toHaveAttribute('aria-expanded', 'true')
    expect(document.getElementById(t.getAttribute('aria-controls')!)).toHaveTextContent(/detalhe detalhe/)
    fireEvent.click(t)
    expect(screen.queryByText(/detalhe detalhe/)).toBeNull()
  })

  it('descartar sem motivo e cancelar não descartam por engano (C11)', async () => {
    ideas = [idea('I-0001', 'uma ideia')]
    dropIdea.mockResolvedValue({ ...ideas[0], state: 'dropped' })
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('uma ideia')
    fireEvent.click(row('uma ideia').getByRole('button', { name: 'Descartar I-0001' }))
    fireEvent.click(row('uma ideia').getByRole('button', { name: 'Cancelar' }))
    expect(row('uma ideia').queryByRole('button', { name: 'Confirmar descarte de I-0001' })).toBeNull()
    fireEvent.click(row('uma ideia').getByRole('button', { name: 'Descartar I-0001' }))
    fireEvent.click(row('uma ideia').getByRole('button', { name: 'Confirmar descarte de I-0001' }))
    await waitFor(() => expect(dropIdea).toHaveBeenCalledWith('I-0001', ''))
  })

  it('erros são anunciados (C12)', async () => {
    ideas = [idea('I-0001', 'uma ideia')]
    createIdea.mockRejectedValueOnce(new Error('backend fora'))
    promoteIdea.mockRejectedValueOnce(new Error('push recusado'))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('uma ideia')
    capture('outra')
    expect(await screen.findByRole('alert')).toHaveTextContent('backend fora')
    expect(screen.getByRole('alert')).toHaveClass('form-error') // F-0416 crit. 8, the capture too
    fireEvent.click(row('uma ideia').getByRole('button', { name: 'Promover I-0001' }))
    await waitFor(() => expect(screen.getAllByRole('alert').map((a) => a.textContent).join(' ')).toContain('push recusado'))
  })

  it('recusas conhecidas em pt-BR, e o erro some no sucesso seguinte (C18)', async () => {
    ideas = [idea('I-0001', 'uma ideia')]
    // B-0081: the server's English refusal still maps to the UI's own text.
    createIdea.mockRejectedValueOnce(new HTTPError('unknown facet: nope (one of infra, code, data, process, auth)', 422))
    createIdea.mockResolvedValue(idea('I-0002', 'outra'))
    promoteIdea.mockRejectedValueOnce(new HTTPError('the idea is not active: I-0001 is dropped (reason: x)', 422))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('uma ideia')
    expect(screen.getByRole('textbox', { name: 'Facetas (separadas por vírgula)' })).toBeInTheDocument()
    capture('outra')
    expect(await screen.findByRole('alert')).toHaveTextContent('Faceta desconhecida')
    expect(screen.getByRole('alert')).not.toHaveTextContent('unknown facet')
    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
    fireEvent.click(row('uma ideia').getByRole('button', { name: 'Promover I-0001' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('não está mais ativa')
    capture('mais uma')
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
  })

  it('com 2+ módulos, promover pede o módulo', async () => {
    ideas = [idea('I-0001', 'atalho de teclado')]
    promoteIdea.mockResolvedValue({ idea: { ...ideas[0], state: 'promoted' }, feature: {} as Feature })
    render(<IdeasPanel modules={['core', 'web']} onPromoted={() => {}} />)
    await screen.findByText('atalho de teclado')
    fireEvent.click(row('atalho de teclado').getByRole('button', { name: 'Promover I-0001' }))
    expect(promoteIdea).not.toHaveBeenCalled()
    fireEvent.change(row('atalho de teclado').getByRole('combobox', { name: 'Módulo de I-0001' }), { target: { value: 'web' } })
    fireEvent.click(row('atalho de teclado').getByRole('button', { name: 'Confirmar promoção de I-0001' }))
    await waitFor(() => expect(promoteIdea).toHaveBeenCalledWith('I-0001', 'web', false))
  })

  it('lista as fontes que informam a ideia (F-0389)', async () => {
    ideas = [
      { ...idea('I-0001', 'com fonte'), informed_by: [{ id: 'R-0001', title: 'Artigo SDD', url: 'https://example.com/sdd' }] },
      idea('I-0002', 'sem fonte'),
    ]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('com fonte')
    fireEvent.click(screen.getByRole('button', { name: 'Expandir tudo' }))
    const link = row('com fonte').getByRole('link', { name: 'Artigo SDD' })
    expect(link).toHaveAttribute('href', 'https://example.com/sdd')
    expect(row('com fonte').getByText('Fontes:')).toBeInTheDocument()
    expect(row('sem fonte').queryByText('Fontes:')).toBeNull()
  })

  it('lista as pesquisas que informam a ideia aberta, com link, data e pergunta (F-0718 crit. 4)', async () => {
    ideas = [
      {
        ...idea('I-0001', 'testada'),
        state: 'active',
        research: [
          { id: 'Q-0002', title: 'A segunda pergunta', created_at: '2026-12-09T12:00:00Z' },
          { id: 'Q-0001', title: 'A primeira pergunta', created_at: '2026-12-02T12:00:00Z' },
        ],
      },
      { ...idea('I-0002', 'sem pesquisa'), research: [] },
    ]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('testada')
    fireEvent.click(screen.getByRole('button', { name: 'Expandir tudo' }))
    const r = row('testada')
    expect(r.getByText('Pesquisas:')).toBeInTheDocument()
    expect(r.getAllByRole('link', { name: /^Q-/ }).map((a) => a.getAttribute('href'))).toEqual(['#/q/Q-0002', '#/q/Q-0001'])
    const first = r.getByRole('link', { name: 'Q-0002 A segunda pergunta' }).closest('li')!
    expect(first).toHaveTextContent('A segunda pergunta')
    expect(first).toHaveTextContent(/2026/)
    expect(row('sem pesquisa').queryByText('Pesquisas:')).toBeNull()
  })

  it('marca a fonte aposentada e aceita fonte sem URL (F-0389)', async () => {
    ideas = [
      {
        ...idea('I-0001', 'com fontes'),
        informed_by: [
          { id: 'R-0001', title: 'Velha', url: 'https://example.com/v', state: 'obsolete' },
          { id: 'R-0002', title: 'Sem URL', state: 'current' },
        ],
      },
    ]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('com fontes')
    fireEvent.click(toggle('I-0001'))
    const r = row('com fontes')
    expect(r.getByRole('link', { name: 'Velha' })).toBeInTheDocument()
    expect(r.getByText('(aposentada)')).toBeInTheDocument()
    expect(r.getByText(/Sem URL/)).toBeInTheDocument()
    expect(r.queryByRole('link', { name: 'Sem URL' })).toBeNull()
    expect(r.getAllByText(/aposentada/)).toHaveLength(1)
  })
})

// F-0416: a tela #/ideas (modo página, com o hash) e a linha de fila.
const closed: Idea[] = [
  idea('I-0003', 'ainda ativa'),
  { ...idea('I-0002', 'virou feature'), state: 'promoted', promoted_to: 'F-0340', closed_at: '2026-11-08T10:00:00Z', facets: ['code'], components: ['kanban'] },
  { ...idea('I-0001', 'não vale a pena'), state: 'dropped', reason: 'fora do produto', closed_at: '2026-11-07T10:00:00Z' },
  { ...idea('I-0004', 'já atendida', 'veio junto da **F-0350**'), state: 'resolved', reason: 'coberta pela F-0350', closed_at: '2026-11-09T10:00:00Z' },
]
const pill = (label: string) =>
  within(screen.getByRole('group', { name: 'Estado' })).getByRole('button', { name: new RegExp(`^${label}`) })

describe('IdeasPanel — tela #/ideas (F-0416 crit. 2 e 3)', () => {
  beforeEach(() => {
    window.location.hash = ''
  })

  it('h1, pílulas com contagem e uma busca só com state=all; abre nas ativas', async () => {
    ideas = closed
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas" />)
    expect(await screen.findByText('ainda ativa')).toBeInTheDocument()
    expect(fetchIdeas).toHaveBeenCalledWith('all')
    expect(screen.getByRole('heading', { level: 1, name: 'Ideias' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { level: 2 })).toBeNull()
    expect(within(screen.getByRole('group', { name: 'Estado' })).getAllByRole('button').map((b) => b.textContent)).toEqual([
      'Ativas 1',
      'Resolvidas 1',
      'Descartadas 1',
      'Promovidas 1',
      'Todas 4',
    ])
    expect(pill('Ativas')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByText('1 ideia')).toBeInTheDocument()
    expect(screen.queryByText('virou feature')).toBeNull()
  })

  it('a pílula leva o estado ao hash', async () => {
    ideas = closed
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas" />)
    await screen.findByText('ainda ativa')
    fireEvent.click(pill('Descartadas'))
    expect(window.location.hash).toBe('#/ideas?state=dropped')
  })

  it('o estado vem do hash; um estado desconhecido é reescrito para ativas', async () => {
    ideas = closed
    const { unmount } = render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas?state=all" />)
    await screen.findByText('virou feature')
    expect(screen.getByText('4 ideias')).toBeInTheDocument()
    unmount()
    window.location.hash = '#/ideas?state=xyz'
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas?state=xyz" />)
    await screen.findByText('ainda ativa')
    expect(window.location.hash).toBe('#/ideas?state=active')
  })

  it('o filtro vazio diz qual estado está ativo', async () => {
    ideas = [closed[0]]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas?state=dropped" />)
    expect(await screen.findByText('Nenhuma ideia no filtro Descartadas.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Expandir tudo' })).toBeNull()
  })

  it('sem o hash, o modo Backlog: h2, só as ativas da API, sem pílulas', async () => {
    ideas = [closed[0]]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('ainda ativa')
    expect(fetchIdeas).toHaveBeenCalledWith(undefined)
    expect(screen.getByRole('heading', { level: 2, name: 'Ideias' })).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'Estado' })).toBeNull()
  })
})

describe('IdeasPanel — ideia fechada (F-0416 crit. 4 e 5)', () => {
  it('a promovida tem chip, nenhuma ação e, no detalhe, o link da feature criada', async () => {
    ideas = closed
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas?state=promoted" />)
    await screen.findByText('virou feature')
    const r = row('virou feature')
    expect(r.getByText('Promovida')).toHaveClass('chip')
    expect(r.queryByRole('button', { name: /Promover|Descartar/ })).toBeNull()
    fireEvent.click(toggle('I-0002'))
    expect(r.getByRole('link', { name: 'F-0340' })).toHaveAttribute('href', '#/f/F-0340')
    // crit. 5: the detail carries the facets and the components (critic #2).
    const detail = within(document.getElementById(toggle('I-0002').getAttribute('aria-controls')!)!)
    expect(detail.getByText('code')).toHaveClass('tag-facet')
    expect(detail.getByText('kanban')).toHaveClass('tag-component')
    expect(r.getByText(`Fechada em ${new Date('2026-11-08T10:00:00Z').toLocaleDateString('pt-BR')}`)).toBeInTheDocument()
  })

  it('a descartada sai riscada, sem ação, e o detalhe mostra o motivo', async () => {
    ideas = closed
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas?state=dropped" />)
    await screen.findByText('não vale a pena')
    const r = row('não vale a pena')
    expect(r.getByText('Descartada')).toHaveClass('chip-obsolete')
    expect(r.queryByRole('button', { name: /Promover|Descartar/ })).toBeNull()
    fireEvent.click(toggle('I-0001'))
    expect(r.getByText(/fora do produto/)).toBeInTheDocument()
  })
})

describe('IdeasPanel — expandir e recolher tudo (F-0416 crit. 6)', () => {
  it('abre e fecha todas as linhas mostradas', async () => {
    ideas = [idea('I-0002', 'duas'), idea('I-0001', 'uma')]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('duas')
    fireEvent.click(screen.getByRole('button', { name: 'Expandir tudo' }))
    expect([toggle('I-0002'), toggle('I-0001')].map((b) => b.getAttribute('aria-expanded'))).toEqual(['true', 'true'])
    expect(screen.getByRole('button', { name: 'Expandir tudo' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Recolher tudo' }))
    expect([toggle('I-0002'), toggle('I-0001')].map((b) => b.getAttribute('aria-expanded'))).toEqual(['false', 'false'])
  })

  it('o erro de ação usa o estilo de erro de formulário (crit. 8)', async () => {
    ideas = [idea('I-0001', 'uma ideia')]
    promoteIdea.mockRejectedValueOnce(new Error('push recusado'))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('uma ideia')
    fireEvent.click(row('uma ideia').getByRole('button', { name: 'Promover I-0001' }))
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveClass('form-error')
    expect(alert).not.toHaveClass('status')
  })
})

// F-0416 crit. 1: the 40vh ceiling is the Backlog's, not the panel's — on
// #/ideas the list takes the page. Layout is CSS: pin the rules.
describe('IdeasPanel — teto de altura só no Backlog (F-0416 crit. 1)', () => {
  const css = readFileSync('src/app.css', 'utf8')
  const rule = (sel: string) =>
    new RegExp(`(^|\\n)${sel.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} \\{([^}]*)\\}`).exec(css)?.[2] ?? null

  it('a lista não tem teto no painel; o Backlog põe o seu', () => {
    expect(css).not.toMatch(/(^|\n)\.ideas-list \{[^}]*max-height/)
    expect(rule('.backlog-list-col .ideas-list')).toMatch(/max-height: 40vh/)
  })

  it('nenhum literal de cor e nenhuma transição nas regras da fila e das ideias (DESIGN.md)', () => {
    // Every rule whose selector names a .queue-/.ideas- class, compound ones included (critic #8).
    const own = css.match(/\n[^\n{}]*\.(queue|ideas)-[^{]*\{[^}]*\}/g)!.join('\n')
    expect(own).toContain('.backlog-list-col .ideas-list')
    expect(own).toContain(".queue-toggle[aria-expanded='true'] .queue-title")
    expect(own).not.toMatch(/#[0-9a-f]{3,8}\b|rgb\(|transition|animation/i)
  })
})

// F-0419: a ideia no padrão das pendências — título, corpo e o estado resolvida.
describe('IdeasPanel — título, corpo e resolvida (F-0419 crit. 6)', () => {
  beforeEach(() => {
    window.location.hash = ''
  })

  it('a resolvida tem pílula e chip de concluída, sem ação; o corpo sai em markdown no detalhe', async () => {
    ideas = closed
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas?state=resolved" />)
    await screen.findByText('já atendida')
    expect(pill('Resolvidas')).toHaveAttribute('aria-pressed', 'true')
    const r = row('já atendida')
    expect(r.getByText('Resolvida')).toHaveClass('chip-done')
    expect(r.queryByRole('button', { name: /Promover|Descartar/ })).toBeNull()
    fireEvent.click(toggle('I-0004'))
    expect(r.getByText('F-0350', { selector: 'strong' })).toBeInTheDocument()
    expect(r.getByText(/coberta pela F-0350/)).toBeInTheDocument()
  })

  it('a captura manda título e, aberto o "mais", o corpo', async () => {
    createIdea.mockResolvedValue(idea('I-0001', 'exportar CSV'))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('Nenhuma ideia ativa.')
    fireEvent.change(screen.getByRole('textbox', { name: 'Corpo (opcional, markdown)' }), { target: { value: 'com **cabeçalho**' } })
    capture('exportar CSV')
    await waitFor(() => expect(createIdea).toHaveBeenCalledWith('exportar CSV', 'com **cabeçalho**', [], [], expect.any(String)))
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Corpo (opcional, markdown)' })).toHaveValue(''))
  })

  it('o título com quebra de linha recusado pelo servidor sai em pt-BR (crítica F-0419 #5)', async () => {
    createIdea.mockRejectedValueOnce(new HTTPError('the idea title must be a single line', 422))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('Nenhuma ideia ativa.')
    capture('x')
    expect(await screen.findByRole('alert')).toHaveTextContent('O título da ideia é uma linha só')
  })

  it('o título vazio recusado pelo servidor sai em pt-BR', async () => {
    createIdea.mockRejectedValueOnce(new HTTPError('the idea title cannot be empty', 422))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('Nenhuma ideia ativa.')
    capture('x')
    expect(await screen.findByRole('alert')).toHaveTextContent('O título da ideia não pode ficar vazio.')
  })
})

describe('IdeasPanel — título longo (F-0419 crit. 6)', () => {
  it('recolhida, o título corta em 280; aberta, mostra o título inteiro', async () => {
    const long = 'palavra '.repeat(50) + 'FIM'
    ideas = [idea('I-0001', long)]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    const t = await screen.findByRole('button', { name: /^I-0001/ })
    expect(t.textContent).not.toContain('FIM')
    fireEvent.click(t)
    expect(t.textContent).toContain('FIM')
  })
})

describe('IdeasPanel — ideia importada de um tracker (B-0063)', () => {
  const mirrored = (id: string, title: string, kind: string, issue: string): Idea => ({
    ...idea(id, title),
    mirror: { tracker: kind, kind, id: issue, url: `https://example.test/${kind}/${issue}` },
  })

  // B-0063
  it('a ideia com mirror leva a etiqueta da issue com link, e a linha se destaca das comuns', async () => {
    ideas = [mirrored('I-0053', 'Linux packaging', 'github', '4'), idea('I-0001', 'ideia comum')]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas" />)
    const link = await screen.findByRole('link', { name: 'issue do GitHub #4' })
    expect(link).toHaveAttribute('href', 'https://example.test/github/4')
    expect(link).toHaveAttribute('target', '_blank')
    expect(link.closest('li')).toHaveClass('ideas-item-mirror')
    expect(screen.getByText('ideia comum').closest('li')).not.toHaveClass('ideas-item-mirror')
    expect(row('ideia comum').queryByRole('link')).toBeNull()
  })

  // B-0063
  it('outros kinds levam o nome do kind; id que não é número vai sem #', async () => {
    ideas = [
      mirrored('I-0002', 'a', 'gitlab', '3'),
      mirrored('I-0003', 'b', 'jira', 'PROJ-12'),
      mirrored('I-0004', 'c', 'forgejo', '9'),
    ]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas" />)
    expect(await screen.findByRole('link', { name: 'issue do GitLab #3' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'issue do Jira PROJ-12' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'issue do forgejo #9' })).toBeInTheDocument()
  })
})

describe('IdeasPanel — Virar nota (F-0571)', () => {
  // F-0571 crit. 8: Virar nota asks first, with the title and tags the note carries.
  it('Virar nota confirma com título e tags, cria a nota e mostra o id com link', async () => {
    ideas = [{ ...idea('I-0001', 'pegadinha do cache'), facets: ['infra'], components: ['gitea'] }]
    ideaToNote.mockResolvedValue({ idea: { ...ideas[0], state: 'resolved' }, note: { id: 'N-0007' } as Note })
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('pegadinha do cache')
    fireEvent.click(row('pegadinha do cache').getByRole('button', { name: 'Virar nota I-0001' }))
    expect(ideaToNote).not.toHaveBeenCalled()
    const ask = await screen.findByTestId('idea-note-confirm')
    expect(ask).toHaveTextContent('pegadinha do cache')
    expect(ask).toHaveTextContent('infra')
    expect(ask).toHaveTextContent('gitea')
    const loads = fetchIdeas.mock.calls.length
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar nota de I-0001' }))
    await waitFor(() => expect(ideaToNote).toHaveBeenCalledWith('I-0001'))
    const link = await screen.findByRole('link', { name: 'N-0007' })
    expect(link).toHaveAttribute('href', '#/notes')
    await waitFor(() => expect(fetchIdeas.mock.calls.length).toBeGreaterThan(loads))
  })

  it('Virar nota recusada aparece no painel', async () => {
    ideas = [idea('I-0001', 'uma ideia')]
    ideaToNote.mockRejectedValueOnce(new HTTPError('the idea is not active: I-0001 is resolved', 422))
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    await screen.findByText('uma ideia')
    fireEvent.click(row('uma ideia').getByRole('button', { name: 'Virar nota I-0001' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Confirmar nota de I-0001' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('não está mais ativa')
    expect(screen.queryByRole('link', { name: /^N-/ })).toBeNull()
  })
})

// F-0620: edit in place, restore a dropped idea, search by text.
describe('IdeasPanel — editar, restaurar e buscar (F-0620)', () => {
  beforeEach(() => {
    window.location.hash = ''
  })
  const startEdit = async (id: string, title: string) => {
    await screen.findByText(title)
    fireEvent.click(row(title).getByRole('button', { name: `Editar ${id}` }))
    return {
      title: screen.getByRole('textbox', { name: `Título de ${id}` }) as HTMLInputElement,
      body: screen.getByRole('textbox', { name: `Corpo de ${id}` }) as HTMLTextAreaElement,
    }
  }

  // F-0620 crit. 6
  it('edita título e corpo no lugar e salva com a versão lida', async () => {
    ideas = [idea('I-0001', 'velha', 'corpo velho')]
    editIdea.mockResolvedValue({ ...ideas[0], title: 'nova', body: 'corpo novo' })
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    const f = await startEdit('I-0001', 'velha')
    expect(f.title.value).toBe('velha')
    expect(f.body.value).toBe('corpo velho')
    fireEvent.change(f.title, { target: { value: 'nova' } })
    fireEvent.change(f.body, { target: { value: 'corpo novo' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar I-0001' }))
    await waitFor(() => expect(editIdea).toHaveBeenCalledWith('I-0001', { title: 'nova', body: 'corpo novo' }, '2026-11-06T10:00:00Z'))
    await waitFor(() => expect(screen.queryByRole('textbox', { name: 'Título de I-0001' })).toBeNull())
  })

  // F-0620 crit. 7
  it('versão mais nova: mantém o texto da pessoa, avisa e deixa carregar a nova', async () => {
    ideas = [idea('I-0001', 'velha', 'corpo velho')]
    const newer = { ...ideas[0], title: 'de outro lado', body: 'outro corpo', updated_at: '2026-11-07T10:00:00Z' }
    editIdea.mockRejectedValueOnce(new StaleIdea('the idea changed since you read it: I-0001', newer))
    editIdea.mockResolvedValueOnce(newer)
    render(<IdeasPanel modules={[]} onPromoted={() => {}} />)
    const f = await startEdit('I-0001', 'velha')
    fireEvent.change(f.title, { target: { value: 'meu texto' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar I-0001' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('mudou depois')
    expect((screen.getByRole('textbox', { name: 'Título de I-0001' }) as HTMLInputElement).value).toBe('meu texto')
    fireEvent.click(screen.getByRole('button', { name: 'Carregar a versão nova' }))
    expect((screen.getByRole('textbox', { name: 'Título de I-0001' }) as HTMLInputElement).value).toBe('de outro lado')
    fireEvent.click(screen.getByRole('button', { name: 'Salvar I-0001' }))
    await waitFor(() => expect(editIdea).toHaveBeenLastCalledWith('I-0001', { title: 'de outro lado', body: 'outro corpo' }, '2026-11-07T10:00:00Z'))
  })

  // F-0620 crit. 8
  it('a descartada tem Restaurar, a ativa não', async () => {
    ideas = closed
    restoreIdea.mockResolvedValue({ ...closed[2], state: 'active' })
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas?state=all" />)
    await screen.findByText('não vale a pena')
    expect(row('ainda ativa').queryByRole('button', { name: 'Restaurar I-0003' })).toBeNull()
    expect(row('não vale a pena').queryByRole('button', { name: 'Editar I-0001' })).toBeNull()
    fireEvent.click(row('não vale a pena').getByRole('button', { name: 'Restaurar I-0001' }))
    await waitFor(() => expect(restoreIdea).toHaveBeenCalledWith('I-0001'))
  })

  // F-0620 crit. 9
  it('a busca vai ao servidor, combina com o estado e fica no hash', async () => {
    ideas = closed
    const view = render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas?state=dropped" />)
    await screen.findByText('não vale a pena')
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar nas ideias' }), { target: { value: 'vale pena' } })
    await waitFor(() => expect(window.location.hash).toBe('#/ideas?state=dropped&search=vale%20pena'))
    // the app shell hands the new address back as the prop
    view.rerender(<IdeasPanel modules={[]} onPromoted={() => {}} hash={window.location.hash} />)
    await waitFor(() => expect(fetchIdeas).toHaveBeenCalledWith('all', 'vale pena'))
    fireEvent.click(pill('Todas'))
    expect(window.location.hash).toBe('#/ideas?state=all&search=vale%20pena')
  })

  it('a busca vem do hash', async () => {
    ideas = closed
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas?state=all&search=cache" />)
    await screen.findByText('não vale a pena')
    expect(fetchIdeas).toHaveBeenCalledWith('all', 'cache')
    expect((screen.getByRole('searchbox', { name: 'Buscar nas ideias' }) as HTMLInputElement).value).toBe('cache')
  })

  // F-0620 crit. 10
  it('os textos novos existem em inglês e em pt-BR', () => {
    const keys = ['edit', 'editOf', 'editTitleOf', 'editBodyOf', 'saveOf', 'newerVersion', 'loadNewer', 'restore', 'restoreOf', 'searchLabel', 'searchPlaceholder'] as const
    const seen: Record<string, Record<string, string>> = {}
    const Probe = () => {
      const { t } = useT()
      seen[localStorage.getItem('cerne-lang')!] = Object.fromEntries(
        keys.map((k) => [k, typeof t.ideas[k] === 'function' ? (t.ideas[k] as (id: string) => string)('I-1') : (t.ideas[k] as string)]),
      )
      return null
    }
    for (const lang of ['en', 'pt-BR']) {
      localStorage.setItem('cerne-lang', lang)
      render(
        <I18nProvider>
          <Probe />
        </I18nProvider>,
      )
    }
    localStorage.removeItem('cerne-lang')
    for (const lang of ['en', 'pt-BR']) for (const k of keys) expect(seen[lang][k], `${lang}.${k}`).toBeTruthy()
    for (const k of keys) expect(seen.en[k], k).not.toBe(seen['pt-BR'][k])
  })
})

describe('IdeasPanel — sync e ideias não lidas (F-0487)', () => {
  const imported = (id: string, title: string, issue: string): Idea => ({
    ...idea(id, title),
    mirror: { tracker: 'gh', kind: 'github', id: issue, url: `https://example.test/issues/${issue}` },
  })
  const on = (lastSync: MirrorOverview['lastSync'] = null): MirrorOverview => ({
    enabled: true,
    trackers: [{ name: 'gh', kind: 'github', url: 'https://example.test' }],
    cards: [],
    ideas: [],
    lastSync,
  })
  const KEY = 'cerne.ideas.seen.p1'
  beforeEach(() => setApiProject('p1'))
  const page = () => render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas" />)

  // F-0487 crit. 4
  it('com o espelho ligado, Sincronizar roda o sync, trava enquanto roda e recarrega a lista', async () => {
    mirror = on({ at: '2026-11-21T10:00:00Z', trackers: [{ name: 'gh', synced: 0, imported: 2, errors: [] }] })
    let finish: (o: MirrorSyncOutcome) => void = () => {}
    postMirrorSync.mockImplementation(() => new Promise((r) => (finish = r)))
    page()
    expect(await screen.findByText(/2 ideias importadas/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Sincronizar' }))
    const running = await screen.findByRole('button', { name: 'Sincronizando…' })
    expect(running).toBeDisabled()
    const before = fetchIdeas.mock.calls.length
    ideas = [imported('I-0009', 'issue nova', '12')]
    finish({ kind: 'ok', ideas: ['I-0009'] })
    expect(await screen.findByText('issue nova')).toBeInTheDocument()
    expect(fetchIdeas.mock.calls.length).toBeGreaterThan(before)
    expect(await screen.findByRole('button', { name: 'Sincronizar' })).toBeEnabled()
  })

  // F-0487 crit. 4
  it('com o espelho desligado, nem botão nem linha do sync', async () => {
    ideas = [idea('I-0001', 'comum')]
    page()
    await screen.findByText('comum')
    expect(screen.queryByRole('button', { name: 'Sincronizar' })).toBeNull()
    expect(screen.queryByText(/Último sync|O sync ainda não rodou/)).toBeNull()
  })

  // F-0487 crit. 4
  it('um sync já em andamento vira aviso, não erro', async () => {
    mirror = on()
    postMirrorSync.mockResolvedValue({ kind: 'busy' })
    page()
    fireEvent.click(await screen.findByRole('button', { name: 'Sincronizar' }))
    expect(await screen.findByRole('status')).toHaveTextContent(/já há um sync rodando/i)
  })

  // F-0487 crit. 5
  it('o tracker que falhou aparece num alerta com o nome e o erro, e a lista continua', async () => {
    mirror = on({ at: '2026-11-21T10:00:00Z', trackers: [{ name: 'gh', synced: 0, imported: 0, errors: ['gh: not logged in'] }] })
    ideas = [imported('I-0053', 'Linux packaging', '4')]
    page()
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('gh')
    expect(alert).toHaveTextContent('not logged in')
    expect(screen.getByText('Linux packaging')).toBeInTheDocument()
  })

  // F-0487 crit. 7
  it('abrir a tela marca como vistas as importadas e põe "nova" nas que não tinham sido vistas', async () => {
    localStorage.setItem(KEY, JSON.stringify(['I-0053']))
    ideas = [imported('I-0053', 'vista antes', '4'), imported('I-0054', 'chegou agora', '3'), idea('I-0001', 'comum')]
    page()
    await screen.findByText('chegou agora')
    await waitFor(() => expect(row('chegou agora').getByText('nova')).toBeInTheDocument())
    expect(row('vista antes').queryByText('nova')).toBeNull()
    expect(row('comum').queryByText('nova')).toBeNull()
    expect(JSON.parse(localStorage.getItem(KEY)!).sort()).toEqual(['I-0053', 'I-0054'])
    // Back on the screen later, nothing is new any more.
    cleanup()
    page()
    await screen.findByText('chegou agora')
    expect(screen.queryByText('nova')).toBeNull()
  })

  // B-0157: a search (F-0620) lists only the matches; the others stay seen.
  it('buscar não devolve à contagem as importadas que ficaram fora do resultado', async () => {
    localStorage.setItem(KEY, JSON.stringify(['I-0053']))
    ideas = [imported('I-0054', 'chegou agora', '3')]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas?state=active&search=agora" />)
    expect(await screen.findByText('nova')).toBeInTheDocument() // the effect that marks them ran
    expect(JSON.parse(localStorage.getItem(KEY)!).sort()).toEqual(['I-0053', 'I-0054'])
  })

  // F-0487 crit. 9
  it('em inglês: o botão, o aviso do tracker e a etiqueta nova', async () => {
    localStorage.setItem('cerne-lang', 'en')
    mirror = on({ at: '2026-11-21T10:00:00Z', trackers: [{ name: 'gh', synced: 0, imported: 1, errors: ['boom'] }] })
    ideas = [imported('I-0054', 'arrived', '3')]
    render(<IdeasPanel modules={[]} onPromoted={() => {}} hash="#/ideas" />, { wrapper: I18nProvider })
    expect(await screen.findByRole('button', { name: 'Sync' })).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('Tracker gh failed in the last sync: boom')
    await waitFor(() => expect(row('arrived').getByText('new')).toBeInTheDocument())
  })

  // F-0487 crit. 8
  it('storage cheio na escrita: a tela segue e a etiqueta nova aparece', async () => {
    const set = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('quota')
    })
    try {
      ideas = [imported('I-0054', 'chegou agora', '3')]
      page()
      await waitFor(() => expect(row('chegou agora').getByText('nova')).toBeInTheDocument())
    } finally {
      set.mockRestore()
    }
  })

  // F-0487 crit. 8
  it('storage inacessível: sem "nova" e a tela não quebra', async () => {
    const get = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied')
    })
    try {
      ideas = [imported('I-0054', 'chegou agora', '3')]
      page()
      expect(await screen.findByText('chegou agora')).toBeInTheDocument()
      expect(screen.queryByText('nova')).toBeNull()
    } finally {
      get.mockRestore()
    }
  })
})
