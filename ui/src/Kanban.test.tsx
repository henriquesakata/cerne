import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Kanban from './Kanban'
import { I18nProvider } from './i18n'
import type { ActiveWorkItem, Feature, StateResponse } from './api'
import { fetchState } from './api'

const feature = (id: string, extra: Partial<Feature> = {}): Feature => ({
  id,
  title: `Feature ${id}`,
  module: '',
  state: 'in_development',
  created_at: '2026-07-25T00:00:00Z',
  updated_at: '2026-07-25T00:00:00Z',
  ...extra,
})

const state = (
  open?: Record<string, number>,
  activeWork?: Record<string, ActiveWorkItem[]>,
): StateResponse => ({
  project: { name: 'Projeto Demo', modules: [] },
  features: [
    feature('F-0001'),
    feature('F-0002'),
    feature('F-0003', { parent: 'F-0001' }),
  ],
  decisions: [],
  references: [],
  runbooks: [],
  notes: [],
  ...(open ? { open_clarifications: open } : {}),
  ...(activeWork ? { active_work: activeWork } : {}),
})

let payload: StateResponse = state()

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchState: vi.fn(async () => payload),
  fetchLint: vi.fn(async () => []),
}))

// Versão ao vivo controlável (F-0300): a tela re-busca quando ela muda.
const live = vi.hoisted(() => ({ version: 0 }))
vi.mock('./live', () => ({ useLiveVersion: () => live.version }))

// cardOf localiza o card da feature pelo id exibido no topo dele.
const cardOf = (id: string) => screen.getAllByText(id)[0].closest('a')

beforeEach(() => {
  cleanup()
  payload = state()
  live.version = 0
  localStorage.clear()
})

describe('Kanban — badge de esclarecimento pendente (F-0195)', () => {
  // C4: contagem >= 1 vira badge com o número e title explicando a espera.
  it('mostra o badge com a contagem no card com pendência', async () => {
    payload = state({ 'F-0001': 3 })
    render(<Kanban />)

    const badge = await waitFor(() => {
      const el = cardOf('F-0001')?.querySelector('.badge-clarify')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    expect(badge).toHaveTextContent('3')
    expect(badge).toHaveAttribute('title', expect.stringContaining('3'))
  })

  // C5: feature fora do mapa não ganha badge algum.
  it('não desenha badge na feature sem pendência', async () => {
    payload = state({ 'F-0001': 3 })
    render(<Kanban />)

    await waitFor(() => expect(cardOf('F-0002')).toBeInTheDocument())
    expect(cardOf('F-0002')?.querySelector('.badge-clarify')).toBeNull()
  })

  // C6: servidor antigo não manda o campo — o board renderiza mesmo assim.
  it('renderiza o board sem o campo open_clarifications', async () => {
    render(<Kanban />)

    await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
    expect(document.querySelectorAll('.badge-clarify')).toHaveLength(0)
  })

  // C7: o mesmo Card serve as duas visões — o badge acompanha o agrupamento.
  it('mostra o badge também na faixa do épico', async () => {
    payload = state({ 'F-0003': 1 })
    render(<Kanban />)

    const toggle = await screen.findByLabelText(/agrupar por épico/i)
    toggle.click()

    await waitFor(() => {
      const lane = document.querySelector('.epic-lane-cards')
      expect(lane?.querySelector('.badge-clarify')).toBeInTheDocument()
    })
  })
})

describe('Kanban — sem coluna candidate (F-0202)', () => {
  it('não renderiza a coluna de candidatas', async () => {
    render(<Kanban />)
    await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
    expect(screen.queryByText('Candidatas')).not.toBeInTheDocument()
  })
})

describe('Kanban — badge de W-itens ativos (F-0202)', () => {
  it('mostra o badge com a contagem e os atores no title', async () => {
    payload = state(undefined, {
      'F-0001': [
        { id: 'W-0001', actor: 'alice@host' },
        { id: 'W-0002', actor: 'bob@host' },
      ],
    })
    render(<Kanban />)

    const badge = await waitFor(() => {
      const el = cardOf('F-0001')?.querySelector('.badge-work')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    expect(badge).toHaveTextContent('2')
    expect(badge).toHaveAttribute('title', expect.stringContaining('alice@host'))
    expect(badge).toHaveAttribute('title', expect.stringContaining('bob@host'))
  })

  it('não desenha badge na feature sem W-item ativo', async () => {
    payload = state(undefined, { 'F-0001': [{ id: 'W-0001', actor: 'alice@host' }] })
    render(<Kanban />)

    await waitFor(() => expect(cardOf('F-0002')).toBeInTheDocument())
    expect(cardOf('F-0002')?.querySelector('.badge-work')).toBeNull()
  })

  it('renderiza o board sem o campo active_work', async () => {
    render(<Kanban />)
    await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
    expect(document.querySelectorAll('.badge-work')).toHaveLength(0)
  })
})

describe('Kanban — chips de papel épico/task (F-0203)', () => {
  // Critério 8: papel épico = filhos OU prefixo E-; task = prefixo T-.
  it('marca E- como épico mesmo sem filhos e T- como task', async () => {
    payload = {
      ...state(),
      features: [
        feature('E-0001'),
        feature('T-0001', { parent: 'E-0001' }),
        feature('F-0009'),
      ],
    }
    render(<Kanban />)

    await waitFor(() => expect(cardOf('E-0001')).toBeInTheDocument())
    expect(cardOf('E-0001')?.querySelector('.badge-epic')).toHaveTextContent('épico')
    expect(cardOf('T-0001')?.querySelector('.badge-task')).toHaveTextContent('task')
    expect(cardOf('T-0001')?.querySelector('.badge-epic')).toBeNull()
    expect(cardOf('F-0009')?.querySelector('.badge-epic')).toBeNull()
    expect(cardOf('F-0009')?.querySelector('.badge-task')).toBeNull()
  })

  // Invariante (critério 6): F- com filhos segue épico — papel estrutural.
  it('mantém o chip de épico em F- com filhos', async () => {
    render(<Kanban />)
    await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
    expect(cardOf('F-0001')?.querySelector('.badge-epic')).toBeInTheDocument()
  })
})

describe('Kanban — chip de prioridade, handle do owner e ordenação (F-0204)', () => {
  // Critério 4: chip de prioridade e handle do owner aparecem no card.
  it('renderiza o chip de prioridade e o handle do owner', async () => {
    payload = {
      ...state(),
      features: [feature('F-0001', { priority: 'p0', owner: 'ana' })],
    }
    render(<Kanban />)

    const card = await waitFor(() => {
      const el = cardOf('F-0001')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    expect(card.querySelector('.badge-priority')).toHaveTextContent('p0')
    expect(card).toHaveTextContent('@ana')
  })

  // T-0006 critério 5: o card mostra a origem da demanda.
  it('mostra o chip de origem quando o card a tem', async () => {
    payload = { ...state(), features: [feature('F-0001', { origin: 'human' })] }
    render(<Kanban />)
    await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
    expect(cardOf('F-0001')?.querySelector('.badge-origin')).toHaveAttribute('data-origin', 'human')
  })

  // Critério 4 (sem os campos): nenhum chip/handle desenhado.
  it('não desenha chip nem handle quando owner/priority ausentes', async () => {
    render(<Kanban />)
    await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
    expect(cardOf('F-0001')?.querySelector('.badge-priority')).toBeNull()
    expect(cardOf('F-0001')?.querySelector('.card-owner')).toBeNull()
  })

  // Critério 4: a coluna ordena por prioridade — p0 primeiro, sem prioridade
  // por último — independentemente da ordem de chegada.
  it('ordena os cards da coluna por prioridade (p0 primeiro, sem prioridade por último)', async () => {
    payload = {
      ...state(),
      features: [
        feature('F-0001', { state: 'approved', priority: 'p2' }),
        feature('F-0002', { state: 'approved', priority: 'p0' }),
        feature('F-0003', { state: 'approved' }),
      ],
    }
    render(<Kanban />)

    await waitFor(() => expect(cardOf('F-0002')).toBeInTheDocument())
    const column = cardOf('F-0002')?.closest('.column')
    const ids = Array.from(column?.querySelectorAll('.card-id') ?? []).map((el) => el.textContent)
    expect(ids).toEqual(['F-0002', 'F-0001', 'F-0003'])
  })
})

// F-0300: uma atualização que falha não apaga o quadro — vira aviso com
// "Tentar de novo"; sem quadro ainda, a página de erro oferece o mesmo botão.
describe('Kanban — falha de carga (F-0300)', () => {
  it('mantém o quadro e mostra o aviso quando a re-busca ao vivo falha', async () => {
    const { rerender } = render(<Kanban />)
    await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())

    vi.mocked(fetchState).mockRejectedValueOnce(new Error('HTTP 502'))
    live.version = 1
    rerender(<Kanban />)
    const notice = await screen.findByRole('status')
    expect(notice).toHaveTextContent('Não foi possível atualizar: HTTP 502')
    expect(cardOf('F-0001')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull())
    expect(cardOf('F-0001')).toBeInTheDocument()
  })

  it('oferece "Tentar de novo" na página de erro da primeira carga', async () => {
    vi.mocked(fetchState).mockRejectedValueOnce(new Error('offline'))
    render(<Kanban />)
    expect(await screen.findByText('Erro ao carregar o estado: offline')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
  })
})

// F-0318 critério 8: aprovação vencida ganha badge próprio no card, distinto
// do card aprovado limpo; a lista vem do servidor (stale_approvals).
describe('Kanban — badge de aprovação vencida (F-0318)', () => {
  it('só a feature vencida ganha o badge', async () => {
    payload = {
      ...state(),
      features: [feature('F-0001', { state: 'approved' }), feature('F-0002', { state: 'approved' })],
      stale_approvals: ['F-0001'],
    }
    render(<Kanban />)

    const badge = await waitFor(() => {
      const el = cardOf('F-0001')?.querySelector('.badge-stale')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    expect(badge).toHaveAttribute('title', expect.stringMatching(/reaprov/i))
    expect(cardOf('F-0002')?.querySelector('.badge-stale')).toBeNull()
  })

  it('servidor antigo sem o campo: nenhum badge', async () => {
    payload = { ...state(), features: [feature('F-0001', { state: 'approved' })] }
    render(<Kanban />)
    await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
    expect(cardOf('F-0001')?.querySelector('.badge-stale')).toBeNull()
  })
})

// F-0342: coluna Backlog recolhível à esquerda do board, com as candidatas.
describe('Kanban — coluna Backlog recolhível (F-0342)', () => {
  const withCandidates = (): StateResponse => ({
    ...state(),
    features: [
      feature('F-0010', { state: 'candidate', priority: 'p2', components: ['ui'] }),
      feature('F-0011', { state: 'candidate', priority: 'p0', components: ['cli'] }),
      feature('F-0012', { state: 'approved', components: ['api'] }),
    ],
  })
  const backlog = () => document.querySelector('.backlog-column') as HTMLDetailsElement | null
  const backlogIds = () =>
    Array.from(backlog()?.querySelectorAll('.card-id') ?? []).map((el) => el.textContent)
  // fireEvent devolve !defaultPrevented: false prova que o toggle nativo do
  // <summary> foi cancelado — sem isso o browser reabriria o <details> por
  // cima do estado do React, e o jsdom pode não reproduzir esse toggle.
  const toggle = () => expect(fireEvent.click(backlog()!.querySelector('summary')!)).toBe(false)

  afterEach(() => vi.restoreAllMocks())

  // Critério 1: primeira coluna do board, só candidatas, por prioridade.
  it('mostra as candidatas por prioridade na primeira coluna do board', async () => {
    payload = withCandidates()
    render(<Kanban />)
    await waitFor(() => expect(backlogIds()).toEqual(['F-0011', 'F-0010']))
    expect(document.querySelector('.board')?.firstElementChild).toBe(backlog())
    expect(backlog()?.querySelector('summary .column-count')).toHaveTextContent('2')
    expect(cardOf('F-0011')).toHaveAttribute('href', '#/f/F-0011')
    expect(backlog()?.textContent).not.toContain('F-0012')
    // Critério 8: as colunas de ciclo seguem as mesmas e a candidata só aparece uma vez.
    const lifecycle = Array.from(document.querySelectorAll('section.column > h2')).map(
      (h) => h.childNodes[0].textContent,
    )
    expect(lifecycle).toEqual(['Aprovadas', 'Em desenvolvimento', 'Prontas', 'Concluídas'])
    expect(document.querySelectorAll('a[href="#/f/F-0011"]')).toHaveLength(1)
  })

  // Critério 2: recolher tira os cards do DOM e mantém título + contagem.
  it('recolhe e expande pelo cabeçalho', async () => {
    payload = withCandidates()
    render(<Kanban />)
    await waitFor(() => expect(backlogIds()).toHaveLength(2))

    toggle()
    expect(backlog()?.open).toBe(false)
    expect(backlog()?.querySelectorAll('.card')).toHaveLength(0)
    expect(backlog()?.querySelector('summary')).toHaveTextContent('Backlog')
    expect(backlog()?.querySelector('summary .column-count')).toHaveTextContent('2')

    toggle()
    expect(backlog()?.open).toBe(true)
    expect(backlogIds()).toHaveLength(2)
  })

  // Critério 3: a escolha persiste no navegador; sem escolha ou sem storage, expandida.
  it('nasce recolhida quando a escolha salva é recolher', async () => {
    localStorage.setItem('cerne.kanban.backlogOpen', 'false')
    payload = withCandidates()
    render(<Kanban />)
    await waitFor(() => expect(backlog()).toBeInTheDocument())
    expect(backlog()?.open).toBe(false)
    expect(backlog()?.querySelectorAll('.card')).toHaveLength(0)
  })

  it('nasce expandida sem escolha salva e grava a escolha ao alternar', async () => {
    payload = withCandidates()
    render(<Kanban />)
    await waitFor(() => expect(backlog()?.open).toBe(true))
    toggle()
    expect(localStorage.getItem('cerne.kanban.backlogOpen')).toBe('false')
    toggle()
    expect(localStorage.getItem('cerne.kanban.backlogOpen')).toBe('true')
  })

  it('nasce expandida e não quebra quando o localStorage lança', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('SecurityError')
    })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('SecurityError')
    })
    payload = withCandidates()
    render(<Kanban />)
    await waitFor(() => expect(backlogIds()).toHaveLength(2))
    expect(backlog()?.open).toBe(true)
    toggle()
    expect(backlog()?.open).toBe(false)
  })

  // Critério 4: o filtro do board vale para a coluna e para a contagem.
  it('aplica o filtro de componente às candidatas', async () => {
    payload = withCandidates()
    render(<Kanban />)
    await waitFor(() => expect(backlogIds()).toHaveLength(2))
    fireEvent.click(screen.getByRole('button', { name: /^ui/ }))
    await waitFor(() => expect(backlogIds()).toEqual(['F-0010']))
    expect(backlog()?.querySelector('summary .column-count')).toHaveTextContent('1')
  })

  // Critério 5: sem candidatas, estado vazio apontando para o Backlog — um link só.
  it('mostra estado vazio com link para o Backlog', async () => {
    render(<Kanban />)
    await waitFor(() => expect(backlog()).toBeInTheDocument())
    const empty = backlog()?.querySelector('.column-empty a[href="#/backlog"]')
    expect(empty).toHaveTextContent('Nenhuma candidata — criar no Brainstorming')
    expect(backlog()?.querySelectorAll('a[href="#/backlog"]')).toHaveLength(1)
  })

  // Critérios 4+5: filtro que esconde todas as candidatas não diz que não há nenhuma.
  it('distingue "nenhuma no filtro" de "nenhuma candidata"', async () => {
    payload = withCandidates()
    render(<Kanban />)
    await waitFor(() => expect(backlogIds()).toHaveLength(2))
    fireEvent.click(screen.getByRole('button', { name: /^api/ }))
    await waitFor(() => expect(backlogIds()).toHaveLength(0))
    expect(backlog()?.querySelector('.column-empty')).toHaveTextContent('Nenhuma candidata no filtro')
    expect(backlog()?.querySelector('.column-empty a')).toBeNull()
    expect(screen.getByRole('link', { name: 'Abrir no Brainstorming' })).toHaveAttribute('href', '#/backlog')
  })

  // Critério 6: atalho para o Backlog; criação não vem para o Kanban.
  it('tem o link "Abrir no Backlog" e nenhum compositor', async () => {
    payload = withCandidates()
    render(<Kanban />)
    await waitFor(() => expect(backlogIds()).toHaveLength(2))
    expect(screen.getByRole('link', { name: 'Abrir no Brainstorming' })).toHaveAttribute('href', '#/backlog')
    expect(
      document.querySelector(
        'textarea, form, [contenteditable], input[type="text"], .ideas-panel, [class^="backlog-chat"]',
      ),
    ).toBeNull()
  })

  // Critério 7: agrupado por épico, a coluna some (as raias já mostram candidatas).
  it('não renderiza a coluna Backlog no modo agrupado por épico', async () => {
    payload = withCandidates()
    render(<Kanban />)
    const group = await screen.findByLabelText(/agrupar por épico/i)
    await waitFor(() => expect(backlog()).toBeInTheDocument())
    fireEvent.click(group)
    await waitFor(() => expect(backlog()).toBeNull())
  })
})

describe('Kanban — card ligado a uma issue (B-0063)', () => {
  // B-0063
  it('o card com mirror mostra a etiqueta da issue; o card comum não', async () => {
    payload = {
      ...state(),
      features: [feature('F-0001', { mirror: { tracker: 'gl', kind: 'gitlab', id: '7', url: 'https://example.test/7' } }), feature('F-0002')],
    }
    render(<Kanban />)
    await waitFor(() => expect(cardOf('F-0001')?.querySelector('.badge-mirror')).toHaveTextContent('issue do GitLab #7'))
    expect(cardOf('F-0002')?.querySelector('.badge-mirror')).toBeNull()
  })
})

// F-0515 crit. 9: o card que passou por um gate sem ato humano leva o selo.
describe('Kanban — selos de gate sem ato humano (F-0515)', () => {
  for (const [lang, approved, accepted] of [
    ['pt-BR', 'Aprovada sem revisão humana', 'Aceita sem revisão humana'],
    ['en', 'Approved without human review', 'Accepted without human review'],
  ] as const) {
    it(`${lang}: um selo por marca; o card sem marca não tem nenhum`, async () => {
      localStorage.setItem('cerne-lang', lang)
      payload = {
        ...state(),
        features: [
          feature('F-0001', { approved_via: 'auto' }),
          feature('F-0002', { state: 'done', approved_via: 'auto', accepted_via: 'auto' }),
          feature('F-0003', { state: 'done', accepted_via: 'merge' }),
        ],
      }
      render(
        <I18nProvider>
          <Kanban />
        </I18nProvider>,
      )
      await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
      const badges = (id: string) => [...(cardOf(id)?.querySelectorAll('.badge-auto') ?? [])].map((b) => b.textContent)
      expect(badges('F-0001')).toEqual([approved])
      expect(badges('F-0002')).toEqual([approved, accepted])
      expect(badges('F-0003')).toEqual([])
    })
  }
})

// F-0567 crit. 7: o card que o Jira aprovou leva o selo com a chave da issue,
// e o status de aprovação no title.
describe('Kanban — selo da aprovação pelo tracker (F-0567)', () => {
  const jira = { tracker: 'jira', kind: 'jira', id: 'PROJ-12', url: 'https://acme.atlassian.net/browse/PROJ-12' }
  for (const [lang, label] of [
    ['pt-BR', 'Aprovada no Jira (PROJ-12)'],
    ['en', 'Approved in Jira (PROJ-12)'],
  ] as const) {
    it(`${lang}: o selo no card aprovado pelo Jira, e só nele`, async () => {
      localStorage.setItem('cerne-lang', lang)
      payload = {
        ...state(),
        features: [
          feature('F-0001', { state: 'approved', approved_via: 'tracker', approved_status: 'Ready for Dev', mirror: jira }),
          feature('F-0002', { state: 'approved', mirror: jira }),
        ],
      }
      render(
        <I18nProvider>
          <Kanban />
        </I18nProvider>,
      )
      await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
      const badge = within(cardOf('F-0001') as HTMLElement).getByText(label)
      expect(badge).toHaveAttribute('title', 'Ready for Dev')
      expect(within(cardOf('F-0002') as HTMLElement).queryByText(label)).toBeNull()
    })
  }
})

// F-0516 crit. 10: o card aceito pelo gate de risco leva o selo, com as três
// medições ao passar o cursor.
describe('Kanban — selo do aceite por baixo risco (F-0516)', () => {
  const measured = "touches no sensitive path or facet; the Gauntlet's last round is a win; 2/2 criteria with a test"
  for (const [lang, label] of [
    ['pt-BR', 'Aceita por baixo risco'],
    ['en', 'Accepted as low risk'],
  ] as const) {
    it(`${lang}: o selo com as medições no title; outro aceite não o leva`, async () => {
      localStorage.setItem('cerne-lang', lang)
      payload = {
        ...state(),
        features: [
          feature('F-0001', { state: 'done', accepted_via: 'risk', accepted_risk: measured }),
          feature('F-0002', { state: 'done', accepted_via: 'merge' }),
        ],
      }
      render(
        <I18nProvider>
          <Kanban />
        </I18nProvider>,
      )
      await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
      const badge = cardOf('F-0001')?.querySelector('.badge-risk')
      expect(badge).toHaveTextContent(label)
      expect(badge).toHaveAttribute('title', measured)
      expect(cardOf('F-0002')?.querySelector('.badge-risk')).toBeNull()
    })
  }
})

// F-0518 crit. 14: the owner's mark shows on the card, in both languages;
// passing alone is the warning badge, a card with no mark shows neither.
describe('Kanban — a marca de aceite do dono (F-0518)', () => {
  for (const [lang, human, auto] of [
    ['pt-BR', 'Pede validação humana', 'Pode passar sozinho'],
    ['en', 'Needs human validation', 'May pass alone'],
  ] as const) {
    it(`${lang}: a marca no card`, async () => {
      localStorage.setItem('cerne-lang', lang)
      payload = {
        ...state(),
        features: [
          feature('F-0001', { state: 'in_development', accept_mode: 'human' }),
          feature('F-0002', { state: 'approved', accept_mode: 'auto' }),
          feature('F-0003', { state: 'approved' }),
        ],
      }
      render(
        <I18nProvider>
          <Kanban />
        </I18nProvider>,
      )
      await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
      expect(cardOf('F-0001')).toHaveTextContent(human)
      expect(cardOf('F-0002')?.querySelector('.badge-auto')).toHaveTextContent(auto)
      expect(cardOf('F-0003')).not.toHaveTextContent(human)
      expect(cardOf('F-0003')).not.toHaveTextContent(auto)
    })
  }
})

// F-0521 crit. 5, 7: a card the risk gate held shows why on hover and in its
// accessible name; in done, or with no held_risk, no badge.
describe('Kanban — selo da retenção pelo risco (F-0521)', () => {
  const reasons = ['touches a sensitive path: go.mod', "the Gauntlet's last round is a tie, not a win"]
  for (const [lang, label] of [
    ['pt-BR', 'Segurada pelo risco'],
    ['en', 'Held by risk'],
  ] as const) {
    it(`${lang}: o selo com os motivos; done e sem campo não o levam`, async () => {
      localStorage.setItem('cerne-lang', lang)
      payload = {
        ...state(),
        features: [
          feature('F-0001', { state: 'implemented', held_risk: reasons }),
          feature('F-0002', { state: 'done', held_risk: reasons }),
          feature('F-0003', { state: 'implemented' }),
          feature('F-0004', { state: 'done', accepted_via: 'risk', accepted_risk: 'low' }),
        ],
      }
      render(
        <I18nProvider>
          <Kanban />
        </I18nProvider>,
      )
      await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
      const badge = cardOf('F-0001')?.querySelector('.badge-held') as HTMLElement
      expect(badge).toHaveTextContent(label)
      expect(badge).toHaveAttribute('title', reasons.join('\n'))
      expect(badge).toHaveAccessibleName(`${label}: ${reasons.join('; ')}`)
      for (const id of ['F-0002', 'F-0003', 'F-0004']) expect(cardOf(id)?.querySelector('.badge-held')).toBeNull()
      expect(cardOf('F-0004')?.querySelector('.badge-risk')).not.toBeNull()
    })
  }
})

// F-0674: um card aprovado com W- ativo mostra, sem passar o mouse, que um agente
// já o planejou; o selo genérico fica nos outros estados.
describe('Kanban — marca do card aprovado já planejado (F-0674)', () => {
  const hoursAgo = (h: number) => new Date(Date.now() - h * 3600_000).toISOString()
  const work: ActiveWorkItem = { id: 'W-1204', actor: 'm-9994a981', session: 'fedd3bd2', last_signal: hoursAgo(3) }
  const withApproved = (lang: 'pt-BR' | 'en', aw: Record<string, ActiveWorkItem[]>) => {
    localStorage.setItem('cerne-lang', lang)
    payload = state(undefined, aw)
    payload.features = [feature('F-0001', { state: 'approved' }), feature('F-0002', { state: 'approved' }), feature('F-0003')]
    render(
      <I18nProvider>
        <Kanban />
      </I18nProvider>,
    )
  }

  // F-0674 crit. 12, 15
  it('troca o selo por uma bolinha no canto, sem texto no card, com os dados no title e no foco (pt-BR)', async () => {
    withApproved('pt-BR', { 'F-0001': [work] })
    const mark = await waitFor(() => {
      const el = cardOf('F-0001')?.querySelector('.planned-dot')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    // A bolinha não tem texto nem é lida (o leitor de tela lê a .planned-tip).
    expect(mark).toBeEmptyDOMElement()
    expect(mark).toHaveAttribute('aria-hidden', 'true')
    expect(cardOf('F-0001')?.querySelector('.badge-planned')).toBeNull()
    // O card inteiro é um link: a marca não é focável (nada interativo dentro
    // de um <a>). Os dados vão no title (mouse) e numa linha do card que entra
    // no nome acessível do link e aparece com o foco do teclado (.planned-tip,
    // .card:focus-visible no app.css).
    expect(mark).not.toHaveAttribute('tabindex')
    const card = cardOf('F-0001') as HTMLElement
    const tip = card.querySelector('.planned-tip') as HTMLElement
    expect(mark).not.toContainElement(tip)
    for (const want of ['Planejado por agente', 'W-1204', 'm-9994a981', 'fedd3bd2', 'último sinal há 3 horas']) {
      expect(card).toHaveAccessibleName(expect.stringContaining(want))
      expect(mark.getAttribute('title')).toContain(want)
      expect(tip).toHaveTextContent(want)
    }
    expect(cardOf('F-0001')?.querySelector('.badge-work')).toBeNull()
  })

  // B-0159
  it.each([
    ['pt-BR', 'Um agente vai implementar', 'Planejado'],
    ['en', 'An agent will implement it', 'Planned'],
  ] as const)('card sem plano não diz que foi planejado (%s)', async (lang, want, never) => {
    withApproved(lang, { 'F-0001': [{ ...work, no_plan: true }] })
    const dot = await waitFor(() => {
      const el = cardOf('F-0001')?.querySelector('.planned-dot')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    const tip = cardOf('F-0001')?.querySelector('.planned-tip') as HTMLElement
    for (const text of [tip.textContent, dot.getAttribute('title')]) {
      expect(text).toContain(want)
      expect(text).not.toContain(never)
    }
  })

  // F-0674 crit. 12
  it('um clique na bolinha abre a legenda no card sem abrir a página; outro clique a recolhe', async () => {
    withApproved('pt-BR', { 'F-0001': [work] })
    const dot = await waitFor(() => {
      const el = cardOf('F-0001')?.querySelector('.planned-dot')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    const tip = cardOf('F-0001')?.querySelector('.planned-tip') as HTMLElement
    expect(tip).not.toHaveClass('planned-tip-open')
    // fireEvent devolve false quando o handler chamou preventDefault: o link
    // do card não navega.
    expect(fireEvent.click(dot)).toBe(false)
    expect(tip).toHaveClass('planned-tip-open')
    expect(tip).toHaveTextContent('Planejado por agente')
    fireEvent.click(dot)
    expect(tip).not.toHaveClass('planned-tip-open')
  })

  // F-0674 crit. 15
  it('tem os mesmos dados em inglês', async () => {
    withApproved('en', { 'F-0001': [work] })
    const mark = await waitFor(() => {
      const el = cardOf('F-0001')?.querySelector('.planned-dot')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    expect(mark.getAttribute('title')).toContain('Planned by an agent')
    expect(cardOf('F-0001')?.querySelector('.planned-tip')).toHaveTextContent('Planned by an agent')
    expect(cardOf('F-0001')?.querySelector('.planned-tip')).toHaveTextContent('last signal 3 hours ago')
    expect(mark.getAttribute('title')).toContain('last signal 3 hours ago')
  })

  // F-0674 crit. 12
  it('sem sinal conhecido, o rótulo diz que não há sinal nesta máquina', async () => {
    withApproved('en', { 'F-0001': [{ id: 'W-1204', actor: 'm-9994a981', session: 'fedd3bd2' }] })
    const mark = await waitFor(() => {
      const el = cardOf('F-0001')?.querySelector('.planned-dot')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    expect(mark.getAttribute('title')).toContain('no signal on this machine')
    expect(cardOf('F-0001')?.querySelector('.planned-tip')).toHaveTextContent('no signal on this machine')
  })

  // F-0674 crit. 14
  it('aprovado sem W- fica como hoje; em desenvolvimento mantém o selo', async () => {
    withApproved('pt-BR', { 'F-0003': [{ id: 'W-0001', actor: 'alice@host' }] })
    await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
    expect(document.querySelectorAll('.planned-dot, .badge-planned')).toHaveLength(0)
    expect(cardOf('F-0001')?.querySelector('.badge-work')).toBeNull()
    expect(cardOf('F-0003')?.querySelector('.badge-work')).toBeInTheDocument()
  })

  // B-0140: o W- que segura o card foi passado (HO- pendente) e ninguém o tomou.
  // A marca vira um anel e a legenda diz que o card espera quem tome a passagem,
  // distinta de um card que uma sessão está segurando.
  const handed: ActiveWorkItem = {
    id: 'W-1192',
    actor: 'agent:m-9994a981',
    handoff: { id: 'HO-0034', at: hoursAgo(17), next: 'implementar F-0659' },
  }
  const dotOf = (id: string) =>
    waitFor(() => {
      const el = cardOf(id)?.querySelector('.planned-dot')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })

  // B-0140
  it('card com passagem pendente mostra um anel e diz que espera quem a tome (pt-BR)', async () => {
    withApproved('pt-BR', { 'F-0001': [handed], 'F-0002': [work] })
    const dot = await dotOf('F-0001')
    expect(dot).toHaveClass('planned-dot-waiting')
    expect(await dotOf('F-0002')).not.toHaveClass('planned-dot-waiting')
    const tip = cardOf('F-0001')?.querySelector('.planned-tip') as HTMLElement
    for (const want of ['Aguardando agente', 'passagem HO-0034 de agent:m-9994a981 há 17 horas, ninguém pegou ainda']) {
      expect(tip).toHaveTextContent(want)
      expect(dot.getAttribute('title')).toContain(want)
    }
    // O próximo passo da passagem vai no title; a linha do card fica curta.
    expect(dot.getAttribute('title')).toContain('Próximo passo: implementar F-0659')
    expect(tip).not.toHaveTextContent('Planejado por agente')
  })

  // B-0140
  it('card com passagem pendente diz o mesmo em inglês', async () => {
    withApproved('en', { 'F-0001': [handed] })
    const dot = await dotOf('F-0001')
    const tip = cardOf('F-0001')?.querySelector('.planned-tip') as HTMLElement
    for (const want of ['Waiting for an agent', 'handoff HO-0034 from agent:m-9994a981 17 hours ago, nobody has taken it yet']) {
      expect(tip).toHaveTextContent(want)
      expect(dot.getAttribute('title')).toContain(want)
    }
  })

  // B-0140
  it('com uma sessão ainda no card, a bolinha fica cheia e a passagem aparece só no W- passado', async () => {
    withApproved('pt-BR', { 'F-0001': [handed, work] })
    const dot = await dotOf('F-0001')
    expect(dot).not.toHaveClass('planned-dot-waiting')
    const tip = cardOf('F-0001')?.querySelector('.planned-tip') as HTMLElement
    expect(tip).toHaveTextContent('Planejado por agente')
    expect(tip).toHaveTextContent('W-1204')
    expect(tip).toHaveTextContent('passagem HO-0034 de agent:m-9994a981')
  })
})

// F-0789 crit. 9: o bug aprovado pela conferência leva um selo próprio, que não
// é o da aprovação automática.
describe('Kanban — selo da conferência independente (F-0789)', () => {
  for (const [lang, label] of [
    ['pt-BR', 'Aprovada por conferência'],
    ['en', 'Approved by a check'],
  ] as const) {
    it(`${lang}: o selo no card conferido, e só nele`, async () => {
      localStorage.setItem('cerne-lang', lang)
      payload = { ...state(), features: [feature('F-0001', { approved_via: 'check' }), feature('F-0002', { approved_via: 'auto' })] }
      render(
        <I18nProvider>
          <Kanban />
        </I18nProvider>,
      )
      await waitFor(() => expect(cardOf('F-0001')).toBeInTheDocument())
      expect(cardOf('F-0001')).toHaveTextContent(label)
      expect(cardOf('F-0001')?.querySelector('.badge-auto')).toBeNull()
      expect(cardOf('F-0002')).not.toHaveTextContent(label)
    })
  }
})

// F-0810 crit. 5: a coluna Backlog mostra a marca e não tem o botão.
describe('Kanban — marca de espera na coluna Backlog (F-0810)', () => {
  it('mostra as duas marcas, sem botão de segurar ou liberar', async () => {
    payload = {
      ...state(),
      features: [feature('F-0001', { state: 'candidate' }), feature('F-0002', { state: 'candidate' })],
      on_hold: { 'F-0001': 'marked', 'F-0002': 'unsaid' },
    }
    render(<Kanban />)
    await screen.findByText('F-0001')
    expect(cardOf('F-0001')).toHaveTextContent('Em espera')
    expect(cardOf('F-0002')).toHaveTextContent('Aguarda liberação')
    expect(screen.queryByRole('button', { name: /Liberar|em espera/ })).toBeNull()
  })
})
