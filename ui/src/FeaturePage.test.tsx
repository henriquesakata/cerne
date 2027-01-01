import { readFileSync } from 'node:fs'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import FeaturePage from './FeaturePage'
import { DATE_LOCALE_KEY } from './datetime'
import { I18nProvider } from './i18n'
import type { ActiveWorkItem, AgentSession, Feature, FeatureDetail, FeatureState, LLMMode, Pending } from './api'
import {
  answerClarification,
  correctClarification,
  fetchArtifactText,
  putHold,
  fetchFeature,
  fetchFeatureAgents,
  fetchPendings,
  generateDiagram,
  postRiskFeedback,
  postTransition,
  putAcceptMode,
  roastSpec,
  saveFeatureDoc,
  unpromoteIdea,
} from './api'
import { yieldingClock } from './yieldingClock'

// B-0134: every test here runs on a clock that makes React's Scheduler yield.
yieldingClock()

const detail = (state: FeatureState): FeatureDetail => ({
  feature: {
    id: 'F-0221',
    title: 'Feature de teste',
    module: '',
    state,
    created_at: '2026-08-06T00:00:00Z',
    updated_at: '2026-08-06T00:00:00Z',
  } as Feature,
  docs: { spec: '', plan: '', result: '' },
  docs_real: { spec: false, plan: false, result: false },
  docs_updated: { spec: null, plan: null, result: null },
  artifacts: [],
  informed_by: [],
  children: [],
  errata: '',
  spec_changed_after_approval: false,
  roast_rounds: [],
})

let payload: FeatureDetail = detail('candidate')
let llmMode: LLMMode = 'byo-key'
let pendings: Pending[] = []
let acceptGate = 'human'

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchFeature: vi.fn(async () => payload),
  fetchLLMMode: vi.fn(async () => llmMode),
  fetchPendings: vi.fn(async () => pendings),
  fetchFeatureAgents: vi.fn(async () => ({ sessions: [] })),
  saveFeatureDoc: vi.fn(async () => ({ ok: true as const })),
  answerClarification: vi.fn(async () => ({ ok: true as const })),
  correctClarification: vi.fn(async () => ({ ok: true as const })),
  generateDiagram: vi.fn(async () => ({ ok: false as const, error: 'boom' })),
  postTransition: vi.fn(async () => ({
    ok: true as const,
    data: { id: 'F-0221', from: 'approved', to: 'candidate' },
  })),
  roastSpec: vi.fn(async () => ({
    ok: true as const,
    generated: true as const,
    partial: false,
    report: '# Roast da spec',
  })),
  fetchArtifactText: vi.fn(async () => '# Roast da spec\n\n- [alta] achado'),
  unpromoteIdea: vi.fn(),
  postRiskFeedback: vi.fn(async () => ({})),
  putAcceptMode: vi.fn(async () => ({})),
  putHold: vi.fn(async () => ({ approved: false })),
  fetchSettings: vi.fn(async () => ({ settings: [{ id: 'gates.accept', value: acceptGate }], files: {} })),
}))

// Versão ao vivo controlável (F-0300): a página re-busca quando ela muda.
const live = vi.hoisted(() => ({ version: 0 }))
vi.mock('./MermaidView', () => ({
  default: ({ name }: { name: string }) => <div data-testid="mermaid-view">{name}</div>,
}))

// Draws the first document's diagram; the next one is still being drawn.
const renderMermaid = vi.hoisted(() => vi.fn())
vi.mock('./mermaidRender', () => ({ renderMermaid }))

vi.mock('./live', () => ({
  useLiveVersion: () => live.version,
}))

afterEach(() => {
  vi.restoreAllMocks()
  localStorage.removeItem('cerne-time-zone')
})

beforeEach(() => {
  cleanup()
  live.version = 0
  llmMode = 'byo-key'
  pendings = []
  vi.mocked(fetchPendings).mockClear()
  vi.mocked(postTransition).mockClear()
  vi.mocked(generateDiagram).mockClear()
})

// F-0221: link "voltar" contextual — candidate vive no Backlog, demais
// estados vivem no Kanban.
// The card page also has the hold reason box (F-0811): the document editor is
// read by its own class.
const docBox = () => document.querySelector('.doc-textarea') as HTMLTextAreaElement
const findDocBox = () =>
  waitFor(() => {
    expect(docBox()).not.toBeNull()
    return docBox()
  })

describe('FeaturePage back link (F-0221)', () => {
  it.each<[FeatureState, string, string]>([
    ['candidate', '#/backlog', '← Brainstorming'],
    ['approved', '#/kanban', '← Kanban'],
    ['in_development', '#/kanban', '← Kanban'],
    ['implemented', '#/kanban', '← Kanban'],
    ['rejected', '#/kanban', '← Kanban'],
  ])('estado %s aponta para %s', async (state, href, label) => {
    payload = detail(state)
    render(<FeaturePage id="F-0221" />)

    await waitFor(() => expect(screen.getByText(label)).toBeInTheDocument())
    expect(screen.getByText(label).closest('a')).toHaveAttribute('href', href)
  })
})

// B-0104: the back link returns to the page the person came from, by name —
// a candidate opened from the Kanban goes back to the Kanban.
describe('FeaturePage back link to the previous page (B-0104)', () => {
  afterEach(() => history.replaceState(null, ''))

  it.each<[string, string, string]>([
    ['#/kanban', '#/kanban', '← Kanban'],
    ['#/backlog', '#/backlog', '← Brainstorming'],
    ['#/f/F-0100', '#/f/F-0100', '← F-0100'],
    ['#/search/abc', '#/search/abc', '← Busca'],
    ['', '#/', '← Dashboard'],
  ])('came from %j: link to %s named %s', async (from, href, label) => {
    payload = detail('candidate')
    history.replaceState({ from }, '')
    render(<FeaturePage id="F-0221" />)

    await waitFor(() => expect(screen.getByText(label)).toBeInTheDocument())
    expect(screen.getByText(label).closest('a')).toHaveAttribute('href', href)
  })

  it('a click goes back in history, a modified click is left to the browser', async () => {
    payload = detail('candidate')
    history.replaceState({ from: '#/kanban' }, '')
    const back = vi.spyOn(history, 'back').mockImplementation(() => {})
    render(<FeaturePage id="F-0221" />)
    const link = await screen.findByText('← Kanban')

    fireEvent.click(link, { metaKey: true })
    expect(back).not.toHaveBeenCalled()
    expect(fireEvent.click(link)).toBe(false) // default prevented: no new entry
    expect(back).toHaveBeenCalledTimes(1)
  })

  it('opened directly (origin null): falls back to the card home', async () => {
    payload = detail('candidate')
    history.replaceState({ from: null }, '')
    render(<FeaturePage id="F-0221" />)

    await waitFor(() => expect(screen.getByText('← Brainstorming')).toBeInTheDocument())
    expect(screen.getByText('← Brainstorming').closest('a')).toHaveAttribute('href', '#/backlog')
  })
})

// F-0262: reverter a aprovação é a saída deliberada de approved (F-0169) e
// precisa de botão; a spec editada depois de aprovada precisa de aviso.
describe('FeaturePage revert action (F-0262)', () => {
  // F-0499 crit. 10: também em Pronta e Concluída, um passo para trás.
  // F-0617 crit. 10: e em Em desenvolvimento, de volta para Aprovada.
  it('oferece Reverter em approved, in_development, implemented e done', async () => {
    for (const state of ['approved', 'in_development', 'implemented', 'done'] as FeatureState[]) {
      cleanup()
      payload = detail(state)
      render(<FeaturePage id="F-0221" />)
      await waitFor(() => expect(screen.getByText('Reverter')).toBeInTheDocument())
    }

    for (const state of ['candidate'] as FeatureState[]) {
      cleanup()
      payload = detail(state)
      render(<FeaturePage id="F-0221" />)
      await waitFor(() => expect(screen.getByText('F-0221')).toBeInTheDocument())
      expect(screen.queryByText('Reverter')).not.toBeInTheDocument()
    }
  })

  // F-0713 crit. 9: o caminho por teclado do gesto, com as mesmas opções e a mesma razão.
  it('em approved, Reverter oferece as opções do motivo e envia a razão montada', async () => {
    payload = detail('approved')
    render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByText('Reverter')).toBeInTheDocument())

    fireEvent.click(screen.getByText('Reverter'))
    const radios = (await screen.findAllByRole('radio')) as HTMLInputElement[]
    expect(radios.map((r) => r.closest('label')!.textContent)).toEqual([
      'Adiar o desenvolvimento',
      'Rever a spec antes de começar',
      'Falta uma decisão ou informação',
      'Depende de outro card ou entrega',
      'Aprovado por engano',
      'Outro',
    ])
    expect(radios.some((r) => r.checked)).toBe(false)
    expect(radios[0]).toHaveFocus()

    fireEvent.click(screen.getByText('Confirmar reverter'))
    expect(screen.getByRole('alert')).toHaveTextContent('Escolha um motivo.')
    expect(postTransition).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('radio', { name: 'Depende de outro card ou entrega' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Detalhe (opcional)' }), { target: { value: 'F-0712' } })
    fireEvent.click(screen.getByText('Confirmar reverter'))
    await waitFor(() =>
      expect(postTransition).toHaveBeenCalledWith('F-0221', {
        action: 'revert',
        by: undefined,
        reason: 'Depende de outro card ou entrega: F-0712',
        from: 'approved',
      }),
    )
  })

  // F-0713 crit. 6, 9
  it('em approved, Cancelar fecha sem enviar e a opção volta desmarcada', async () => {
    payload = detail('approved')
    render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByText('Reverter')).toBeInTheDocument())
    fireEvent.click(screen.getByText('Reverter'))
    fireEvent.click(await screen.findByRole('radio', { name: 'Outro' }))
    fireEvent.click(screen.getByText('Cancelar'))
    expect(screen.queryByRole('radio')).not.toBeInTheDocument()
    fireEvent.click(screen.getByText('Reverter'))
    for (const r of screen.getAllByRole('radio')) expect(r).not.toBeChecked()
    expect(postTransition).not.toHaveBeenCalled()
  })

  // F-0713 crit. 9
  it('nos outros estados o Reverter continua só com o campo obrigatório', async () => {
    for (const state of ['in_development', 'implemented', 'done'] as FeatureState[]) {
      cleanup()
      payload = detail(state)
      render(<FeaturePage id="F-0221" />)
      await waitFor(() => expect(screen.getByText('Reverter')).toBeInTheDocument())
      fireEvent.click(screen.getByText('Reverter'))
      expect(screen.queryByRole('radio')).not.toBeInTheDocument()
      expect(screen.getByLabelText('Motivo (obrigatório)')).toBeInTheDocument()
      expect(screen.getByText('Confirmar reverter')).toBeDisabled()
    }
  })

  // F-0617 crit. 10: em desenvolvimento, o mesmo formulário de razão, ao lado de Concluir e Substituir.
  it('em desenvolvimento, Reverter pede razão e envia revert; Concluir e Substituir seguem', async () => {
    payload = detail('in_development')
    render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByText('Reverter')).toBeInTheDocument())
    expect(screen.getByText('Concluir')).toBeInTheDocument()
    expect(screen.getByText('Substituir')).toBeInTheDocument()

    expect(screen.getByText('Reverter')).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(screen.getByText('Reverter'))
    const confirm = await screen.findByText('Confirmar reverter')
    expect(confirm).toBeDisabled()
    // o formulário aberto é anunciado e recebe o foco; Cancelar fecha sem enviar
    expect(screen.getByText('Reverter')).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByLabelText('Motivo (obrigatório)')).toHaveFocus()
    fireEvent.click(screen.getByText('Cancelar'))
    expect(screen.queryByText('Confirmar reverter')).not.toBeInTheDocument()

    fireEvent.click(screen.getByText('Reverter'))
    fireEvent.change(screen.getByLabelText('Motivo (obrigatório)'), { target: { value: 'card errado' } })
    fireEvent.click(screen.getByText('Confirmar reverter'))
    await waitFor(() =>
      expect(postTransition).toHaveBeenCalledWith('F-0221', { action: 'revert', by: undefined, reason: 'card errado', from: 'in_development' }),
    )
  })

  it('avisa quando a spec mudou depois da aprovação', async () => {
    payload = { ...detail('approved'), spec_changed_after_approval: true, approval_delta: { approved: '', current: '' } }
    render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByText(/aprovação venceu/i)).toBeInTheDocument())

    cleanup()
    payload = detail('approved')
    render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByText('Reverter')).toBeInTheDocument())
    expect(screen.queryByText(/aprovação venceu/i)).not.toBeInTheDocument()
  })
})

// F-0318: aprovação vencida mostra só o delta desde a aprovação (critério 9),
// absorve o aviso da F-0262 numa mensagem só, bloqueia o Iniciar e oferece o
// Reaprovar (critério 7); aprovação limpa não mostra nada disso.
describe('FeaturePage aprovação vencida (F-0318)', () => {
  const stale = (): FeatureDetail => ({
    ...detail('approved'),
    spec_changed_after_approval: true,
    approval_delta: {
      approved: '# Spec\n\n1. QUANDO envia\n2. QUANDO comenta\n3. QUANDO excede',
      current: '# Spec\n\n1. QUANDO envia\n2. QUANDO comenta e cita\n3. QUANDO excede\n4. QUANDO repete',
    },
    docs: { spec: '# Spec\n\n1. QUANDO envia\n2. QUANDO comenta e cita\n3. QUANDO excede\n4. QUANDO repete\n', plan: '', result: '' },
    docs_real: { spec: true, plan: false, result: false },
  })

  it('diff só com as linhas alteradas, adições e remoções distinguíveis', async () => {
    payload = stale()
    const { container } = render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(container.querySelector('.approval-delta')).toBeInTheDocument())
    const delta = container.querySelector('.approval-delta') as HTMLElement
    expect([...delta.querySelectorAll('.diff-del')].map((e) => e.textContent)).toEqual([
      '- 2. QUANDO comenta',
    ])
    expect([...delta.querySelectorAll('.diff-add')].map((e) => e.textContent)).toEqual([
      '+ 2. QUANDO comenta e cita',
      '+ 4. QUANDO repete',
    ])
    expect(delta).not.toHaveTextContent('QUANDO envia')
    expect(delta.querySelector('.diff-same')).toBeNull()
    // Uma mensagem só: o aviso da F-0262 virou o título do bloco.
    expect(screen.getAllByText(/aprovação venceu/i)).toHaveLength(1)
  })

  // C3: o delta vem dos textos que o servidor comparou (approval_delta, já
  // normalizados), nunca do docs.spec cru — senão CRLF, frontmatter OKF ou
  // espaço no fim viravam pares −/+ idênticos a olho nu.
  it('diff lê o approval_delta normalizado, não o docs.spec cru', async () => {
    payload = {
      ...stale(),
      approval_delta: { approved: 'A\nB', current: 'A\nB.' },
      docs: { spec: '---\r\ntype: spec\r\ntimestamp: "x"\r\n---\r\n\r\nA  \r\nB.\r\n', plan: '', result: '' },
    }
    const { container } = render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(container.querySelector('.approval-delta')).toBeInTheDocument())
    const lines = [...(container.querySelector('.approval-delta pre') as HTMLElement).children].map(
      (e) => `${e.className}|${e.textContent}`,
    )
    expect(lines).toEqual(['diff-del|- B', 'diff-add|+ B.'])
  })

  it('Iniciar bloqueado e Reaprovar envia o approve', async () => {
    payload = stale()
    render(<FeaturePage id="F-0221" />)
    const reapprove = await screen.findByRole('button', { name: 'Reaprovar' })
    expect(screen.getByRole('button', { name: 'Iniciar' })).toBeDisabled()
    fireEvent.click(reapprove)
    await waitFor(() =>
      expect(postTransition).toHaveBeenCalledWith('F-0221', {
        action: 'approve',
        by: undefined,
        reason: undefined,
      }),
    )
  })

  // C10: o aviso depois de reaprovar diz o que aconteceu, não "Aprovada → Aprovada".
  it('Reaprovar mostra "Aprovação renovada"', async () => {
    payload = stale()
    vi.mocked(postTransition).mockResolvedValueOnce({
      ok: true,
      data: { id: 'F-0221', from: 'approved', to: 'approved', approval: 'renewed' },
    })
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Reaprovar' }))
    expect(await screen.findByText('Aprovação renovada')).toBeInTheDocument()
    expect(screen.queryByText(/Aprovada → Aprovada/)).not.toBeInTheDocument()
  })

  // F-0449: the tracker round's failure reaches the page as a notice.
  it('aviso do espelho: a linha aparece depois da transição', async () => {
    const w = "cerne: mirror F-0221 -> pub: tracker down; run 'cerne mirror sync'"
    payload = stale()
    vi.mocked(postTransition).mockResolvedValueOnce({
      ok: true,
      data: { id: 'F-0221', from: 'approved', to: 'approved', approval: 'renewed', warnings: [w] },
    })
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Reaprovar' }))
    expect(await screen.findByText('Aprovação renovada')).toBeInTheDocument()
    expect(screen.getByText(w)).toBeInTheDocument()
    // F-0496 crit. 4: a warning wears the amber notice, the success stays green.
    expect(screen.getByText(w).closest('.notice')).toHaveClass('notice-warning')
    expect(screen.getByText('Aprovação renovada').closest('.notice')).not.toHaveClass('notice-warning')
  })

  // Critério 14: aprovação anterior à F-0318 (sem versão aprovada) nunca vence;
  // o botão grava a linha de base, e o aviso diz isso.
  it('aprovação legada: Gravar linha de base envia o approve e avisa', async () => {
    payload = { ...detail('approved'), approval_baseline_missing: true }
    vi.mocked(postTransition).mockResolvedValueOnce({
      ok: true,
      data: { id: 'F-0221', from: 'approved', to: 'approved', approval: 'baseline' },
    })
    const { container } = render(<FeaturePage id="F-0221" />)
    const record = await screen.findByRole('button', { name: 'Gravar linha de base' })
    expect(screen.getByRole('button', { name: 'Iniciar' })).toBeEnabled()
    expect(container.querySelector('.approval-delta')).toBeNull()
    fireEvent.click(record)
    await waitFor(() =>
      expect(postTransition).toHaveBeenCalledWith('F-0221', { action: 'approve', by: undefined, reason: undefined }),
    )
    expect(await screen.findByText('Linha de base da aprovação gravada')).toBeInTheDocument()
  })

  it('aprovação limpa: sem delta, sem Reaprovar, Iniciar livre', async () => {
    payload = detail('approved')
    const { container } = render(<FeaturePage id="F-0221" />)
    const start = await screen.findByRole('button', { name: 'Iniciar' })
    expect(start).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Reaprovar' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Gravar linha de base' })).not.toBeInTheDocument()
    expect(container.querySelector('.approval-delta')).toBeNull()
  })
})

// F-0308: o painel de ações mostra, antes de qualquer clique, a barra que o
// approve aceita e os impedimentos; havendo impedimento duro, Aprovar fica
// desabilitado com o motivo visível.
describe('FeaturePage approve readiness (F-0308)', () => {
  it('conselhos do approve ao lado da barra, em estilo neutro, sem bloquear Aprovar (F-0390)', async () => {
    payload = {
      ...detail('candidate'),
      bar: 'Barra: cerne push --dry-run — ensaio com gate',
      approve_advice: [
        { code: 'gauntlet-cost', message: 'Gauntlet cost measured in this project (critic + judge): median 252.7k weighted tokens per feature, 10% of its cost, over 12 delivered features' },
        { code: 'light-with-bar', message: 'level light with a named bar: when the tests suffice, a light change can use "Barra: não aplicável (<por que os testes bastam>)"' },
      ],
    }
    const { container } = render(<FeaturePage id="F-0221" />)
    const approve = await screen.findByRole('button', { name: 'Aprovar' })
    expect(approve).toBeEnabled()
    expect(screen.getByText('Conselhos (não bloqueiam a aprovação):')).toBeInTheDocument()
    expect(screen.getByText('Custo medido do Gauntlet neste projeto')).toBeInTheDocument()
    expect(screen.getByText(/Nível leve com barra nomeada/)).toBeInTheDocument()
    expect(screen.getByText(/median 252.7k weighted tokens/)).toBeInTheDocument()
    const items = container.querySelectorAll('.approve-advice li')
    expect(items).toHaveLength(2)
    items.forEach((li) => expect(li.className).not.toMatch(/impediment/))
    // F-0481: a prontidão mora no card Aprovação, logo depois do card Ações.
    expect(items[0].closest('section')).toHaveClass('approval')
    // Conselho não é impedimento: nem o título dos impedimentos aparece.
    expect(screen.queryByText('O que impede a aprovação:')).not.toBeInTheDocument()
  })

  it('conselhos em inglês: título e rótulo do dicionário en (F-0390)', async () => {
    localStorage.setItem('cerne-lang', 'en')
    try {
      payload = {
        ...detail('candidate'),
        bar: 'Barra: não aplicável (efeito local, coberto por TestX)',
        approve_advice: [
          { code: 'standard-without-bar', message: 'level standard with "Barra: não aplicável": a behaviour or contract change usually goes through the Gauntlet — it took 7% of a standard feature\'s cost here; approving accepts the declared justification: "efeito local, coberto por TestX"' },
        ],
      }
      render(
        <I18nProvider>
          <FeaturePage id="F-0221" />
        </I18nProvider>,
      )
      expect(await screen.findByText('Advice (it never blocks the approve):')).toBeInTheDocument()
      expect(screen.getByText('Standard or advanced level without a bar: confirm the declared justification')).toBeInTheDocument()
      expect(screen.getByText(/it took 7% of a standard feature/)).toBeInTheDocument()
    } finally {
      localStorage.removeItem('cerne-lang')
    }
  })

  it('sem conselho: a página não mostra a seção (F-0390)', async () => {
    payload = { ...detail('candidate'), bar: 'Barra: cerne push --dry-run — ensaio com gate' }
    const { container } = render(<FeaturePage id="F-0221" />)
    await screen.findByRole('button', { name: 'Aprovar' })
    expect(container.querySelector('.approve-advice')).toBeNull()
    expect(screen.queryByText('Conselhos (não bloqueiam a aprovação):')).not.toBeInTheDocument()
  })

  it('impedimento duro: Aprovar desabilitado e a lista renderizada', async () => {
    payload = {
      ...detail('candidate'),
      approve_readiness: [
        { code: 'bar-missing', message: 'no "Barra:" line', hard: true },
        { code: 'open-clarification', message: 'qual o limite?', hard: false },
      ],
    }
    render(<FeaturePage id="F-0221" />)
    const approve = await screen.findByRole('button', { name: 'Aprovar' })
    expect(approve).toBeDisabled()
    expect(screen.getByText('O que impede a aprovação:')).toBeInTheDocument()
    expect(screen.getByText(/Spec sem linha "Barra:"/)).toBeInTheDocument()
    expect(screen.getByText(/Esclarecimento aberto: qual o limite\?/)).toBeInTheDocument()
    // Rejeitar segue disponível: o impedimento só bloqueia o approve.
    expect(screen.getByRole('button', { name: 'Rejeitar' })).toBeEnabled()
  })

  it('mostra a pergunta ao juiz junto à barra e ao Aprovar (F-0381)', async () => {
    payload = {
      ...detail('candidate'),
      bar: 'Barra: cerne push --dry-run — ensaio com gate',
      judge_question: 'qual ensaio é mais claro?',
    }
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('button', { name: 'Aprovar' })
    const q = screen.getByText('qual ensaio é mais claro?')
    expect(q.closest('section')).toHaveClass('approval')
    expect(screen.getByText(/e esta pergunta ao juiz/)).toBeInTheDocument()
  })

  it('impedimento judge-question-misplaced: rótulo pt-BR, bloqueia Aprovar e mostra a forma literal (F-0381)', async () => {
    payload = {
      ...detail('candidate'),
      approve_readiness: [{ code: 'judge-question-misplaced', message: 'judge question found outside ## Verificação (line 5) — move it under the bar', hard: true }],
    }
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText(/Pergunta ao juiz fora da seção Verificação \(linha 5\)/)).toBeInTheDocument()
    expect(screen.getByText(/Question for the judge: <the question the blind judge answers>/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Aprovar' })).toBeDisabled()
  })

  it('impedimento judge-question-missing: o rótulo pt-BR aparece e bloqueia Aprovar (F-0381)', async () => {
    payload = {
      ...detail('candidate'),
      approve_readiness: [{ code: 'judge-question-missing', message: 'x', hard: true }],
    }
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText(/Spec com barra mas sem linha "Pergunta ao juiz:"/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Aprovar' })).toBeDisabled()
  })

  // F-0611 crit. 1: o impedimento leve do nível tem rótulo pt-BR e não bloqueia Aprovar.
  it('impedimento level-missing: rótulo pt-BR com a forma do servidor, Aprovar habilitado', async () => {
    payload = {
      ...detail('candidate'),
      approve_readiness: [{ code: 'level-missing', message: 'the spec has no valid level line — add `**Nível:** leve | padrão | avançado` (pick one value)', hard: false }],
      bar: 'Barra: cerne push --dry-run — ensaio com gate',
    }
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText(/Spec sem linha de nível — escreva \*\*Nível:\*\* leve \| padrão \| avançado/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Aprovar' })).toBeEnabled()
  })

  // F-0611 crit. 1: a forma vem da mensagem do servidor (idioma do projeto), não do idioma de quem olha.
  it('impedimento level-missing de projeto en visto em pt-BR mostra a forma em inglês', async () => {
    payload = {
      ...detail('candidate'),
      approve_readiness: [{ code: 'level-missing', message: 'the spec has no valid level line — add `**Level:** light | standard | advanced` (pick one value)', hard: false }],
    }
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText(/Spec sem linha de nível — escreva \*\*Level:\*\* light \| standard \| advanced/)).toBeInTheDocument()
    expect(screen.queryByText(/\*\*Nível:\*\*/)).not.toBeInTheDocument()
  })

  it('impedimento de barra: mostra as três formas literais aceitas', async () => {
    payload = {
      ...detail('candidate'),
      approve_readiness: [{ code: 'bar-malformed', message: 'malformed', hard: true }],
    }
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('button', { name: 'Aprovar' })
    const forms = screen.getByText(/Barra: <referência nomeada \+ acesso/)
    expect(forms).toHaveTextContent('Barra: não aplicável (<justificativa de 1 linha>) — padrão alternativo: <teste/benchmark/invariante>')
    expect(forms).toHaveTextContent('Barra: dispensada por decisão humana (<citação curta da fala que dispensou>)')
    // F-0772 crit. 1
    expect(forms).toHaveTextContent('Barra: só o crítico (<motivo>)')

    cleanup()
    payload = {
      ...detail('candidate'),
      approve_readiness: [{ code: 'open-clarification', message: 'qual o limite?', hard: false }],
    }
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('button', { name: 'Aprovar' })
    expect(screen.queryByText(/Barra: <referência nomeada/)).not.toBeInTheDocument()
  })

  it('só impedimento não duro: Aprovar habilitado, esclarecimento listado', async () => {
    payload = {
      ...detail('candidate'),
      approve_readiness: [{ code: 'open-clarification', message: 'qual o limite?', hard: false }],
      bar: 'Barra: cerne push --dry-run — ensaio com gate',
    }
    render(<FeaturePage id="F-0221" />)
    const approve = await screen.findByRole('button', { name: 'Aprovar' })
    expect(approve).toBeEnabled()
    expect(screen.getByText(/Esclarecimento aberto: qual o limite\?/)).toBeInTheDocument()
    // Nada impede o clique na UI (F-0175): o título não diz "impede".
    expect(screen.getByText('Pendente antes de aprovar:')).toBeInTheDocument()
    expect(screen.queryByText('O que impede a aprovação:')).not.toBeInTheDocument()
  })

  it('mostra a barra junto ao Aprovar: aprovar é aceitá-la', async () => {
    payload = { ...detail('candidate'), bar: 'Barra: cerne push --dry-run — ensaio com gate' }
    render(<FeaturePage id="F-0221" />)
    const approve = await screen.findByRole('button', { name: 'Aprovar' })
    expect(approve).toBeEnabled()
    const bar = screen.getByText('Barra: cerne push --dry-run — ensaio com gate')
    expect(bar.closest('section')).toHaveClass('approval')
    expect(screen.getByText(/Aprovar é aceitar esta barra/)).toBeInTheDocument()
  })

  it('recusa pós-clique recarrega e reusa a lista em vez do texto cru', async () => {
    payload = { ...detail('candidate'), bar: 'Barra: x — y' }
    vi.mocked(postTransition).mockResolvedValueOnce({
      ok: false as const,
      error: 'spec has no valid Gauntlet bar: no "Barra:" line — run ...',
    })
    render(<FeaturePage id="F-0221" />)
    const approve = await screen.findByRole('button', { name: 'Aprovar' })
    payload = {
      ...detail('candidate'),
      approve_readiness: [{ code: 'bar-missing', message: 'no "Barra:" line', hard: true }],
    }
    fireEvent.click(approve)
    await waitFor(() => expect(screen.getByText(/Spec sem linha "Barra:"/)).toBeInTheDocument())
    expect(screen.queryByText(/spec has no valid Gauntlet bar/)).not.toBeInTheDocument()
  })
})

// F-0517 crit. 6: the advice for a clarification without options has a label
// in the UI language, not the raw code.
describe('FeaturePage clarify-without-options advice (F-0517)', () => {
  it('shows the label, not the code', async () => {
    payload = {
      ...detail('candidate'),
      bar: 'Barra: cerne push --dry-run — ensaio com gate',
      approve_advice: [{ code: 'clarify-without-options', message: '"qual?" has no proposed options' }],
    }
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('button', { name: 'Aprovar' })
    expect(screen.getByText('Esclarecimento sem opções propostas')).toBeInTheDocument()
    expect(screen.queryByText('clarify-without-options')).toBeNull()
  })
})

// F-0481: o card Ações tem só as ações; o que diz se a feature pode ser
// aprovada vai para um card Aprovação logo depois dele.
describe('FeaturePage card Aprovação (F-0481)', () => {
  const busy = (): FeatureDetail => ({
    ...detail('candidate'),
    bar: 'Barra: cerne push --dry-run — ensaio com gate',
    approve_advice: [{ code: 'gauntlet-cost', message: 'median 252.7k weighted tokens' }],
    approve_readiness: [{ code: 'bar-malformed', message: 'malformed', hard: true }],
  })

  it('card Ações só com botões; a prontidão fica fora dele (critério 1)', async () => {
    payload = busy()
    const { container } = render(<FeaturePage id="F-0221" />)
    const approve = await screen.findByRole('button', { name: 'Aprovar' })
    const actions = container.querySelector('section.actions') as HTMLElement
    expect(actions).toContainElement(approve)
    expect(actions).toContainElement(screen.getByRole('button', { name: 'Rejeitar' }))
    expect(actions).not.toHaveTextContent('ensaio com gate')
    expect(actions).not.toHaveTextContent('median 252.7k')
    expect(actions).not.toHaveTextContent('O que impede a aprovação:')
    expect(actions.querySelector('.approve-readiness, .approval-delta, .bar-forms')).toBeNull()
  })

  it('card Aprovação com título, logo depois do card Ações (critério 2)', async () => {
    payload = busy()
    const { container } = render(<FeaturePage id="F-0221" />)
    await screen.findByRole('button', { name: 'Aprovar' })
    const approval = container.querySelector('section.approval') as HTMLElement
    expect(approval).not.toBeNull()
    expect(approval.querySelector('h2')).toHaveTextContent('Aprovação')
    expect(container.querySelector('section.actions')?.nextElementSibling).toBe(approval)
    expect(approval).toHaveTextContent('ensaio com gate')
    expect(approval).toHaveTextContent('median 252.7k')
    expect(approval).toHaveTextContent('O que impede a aprovação:')
  })

  it('aprovação vencida: o delta vai para o card Aprovação, Reaprovar fica em Ações (critério 2)', async () => {
    payload = {
      ...detail('approved'),
      spec_changed_after_approval: true,
      approval_delta: { approved: 'A', current: 'B' },
    }
    const { container } = render(<FeaturePage id="F-0221" />)
    const reapprove = await screen.findByRole('button', { name: 'Reaprovar' })
    expect(reapprove.closest('section')).toHaveClass('actions')
    expect(container.querySelector('.approval-delta')?.closest('section')).toHaveClass('approval')
  })

  it('nada a mostrar: sem card Aprovação (critério 3)', async () => {
    payload = detail('candidate')
    const { container } = render(<FeaturePage id="F-0221" />)
    await screen.findByRole('button', { name: 'Aprovar' })
    expect(container.querySelector('section.approval')).toBeNull()

    cleanup()
    payload = detail('approved')
    const second = render(<FeaturePage id="F-0221" />)
    await screen.findByRole('button', { name: 'Iniciar' })
    expect(second.container.querySelector('section.approval')).toBeNull()
  })

  it('formas literais num <details> recolhido (critério 4)', async () => {
    payload = {
      ...detail('candidate'),
      approve_readiness: [
        { code: 'bar-malformed', message: 'malformed', hard: true },
        { code: 'judge-question-missing', message: 'x', hard: true },
      ],
    }
    const { container } = render(<FeaturePage id="F-0221" />)
    await screen.findByRole('button', { name: 'Aprovar' })
    const forms = [...container.querySelectorAll('pre.bar-forms')]
    expect(forms).toHaveLength(2)
    forms.forEach((pre) => {
      const details = pre.closest('details') as HTMLDetailsElement
      expect(details).not.toBeNull()
      expect(details.open).toBe(false)
      expect(details.querySelector('summary')).not.toBeNull()
    })
  })

  it('"Resolva os impedimentos" só no title do Aprovar, não no corpo (critério 5)', async () => {
    payload = busy()
    render(<FeaturePage id="F-0221" />)
    const approve = await screen.findByRole('button', { name: 'Aprovar' })
    expect(approve).toBeDisabled()
    expect(approve).toHaveAttribute('title', 'Resolva os impedimentos marcados antes de aprovar.')
    expect(screen.queryByText('Resolva os impedimentos marcados antes de aprovar.')).not.toBeInTheDocument()
  })
})

// F-0271/F-0277: seção do roast — lateral lista as rodadas (nunca o relatório
// inteiro); rodada com spec mudada ganha badge; o corpo abre num modal de
// leitura, buscado sob demanda, fechável por Esc.
describe('FeaturePage roast section (F-0271/F-0277)', () => {
  it('sem roast: mostra explicação e o botão dispara roastSpec', async () => {
    payload = detail('candidate')
    render(<FeaturePage id="F-0221" />)
    await waitFor(() =>
      expect(screen.getByText(/Nenhum roast ainda/i)).toBeInTheDocument(),
    )
    fireEvent.click(screen.getByText('Rodar roast'))
    await waitFor(() => expect(vi.mocked(roastSpec)).toHaveBeenCalledWith('F-0221'))
  })

  it('com rodadas: lista com badge de spec mudada, sem relatório inline', async () => {
    payload = {
      ...detail('candidate'),
      roast_rounds: [
        { name: 'roast-2.md', at: '2026-02-01T00:00:00Z', spec_changed: false },
        { name: 'roast-1.md', at: '2026-01-01T00:00:00Z', spec_changed: true },
      ],
    }
    const { container } = render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByTitle('roast-2.md')).toBeInTheDocument())
    expect(screen.getByTitle('roast-1.md')).toBeInTheDocument()
    // badge só na rodada cuja spec mudou (critério 4)
    expect(screen.getAllByText('Spec mudou depois desta rodada')).toHaveLength(1)
    // critério 1: a lateral não renderiza nenhum corpo de relatório — nem o
    // markdown (article.doc) nem o modal existem antes do clique
    expect(container.querySelector('.artifacts article.doc')).toBeNull()
    expect(container.querySelector('.roast-overlay')).toBeNull()
    expect(screen.queryByText(/Nenhum roast ainda/i)).not.toBeInTheDocument()
  })

  // F-0493 crit. 1
  it('F-0493 crit. 1: o rótulo da rodada segue o locale do navegador, no fuso escolhido', async () => {
    localStorage.setItem('cerne-time-zone', 'UTC')
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['en-US'])
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('en-US')
    payload = {
      ...detail('candidate'),
      roast_rounds: [{ name: 'roast-2.md', at: '2026-02-01T13:05:00Z', spec_changed: false }],
    }
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    expect(await screen.findByTitle('roast-2.md')).toHaveTextContent('2/1/26, 1:05 PM')
  })

  it('clique na rodada abre modal com o markdown; Esc fecha (critério 2)', async () => {
    payload = {
      ...detail('candidate'),
      roast_rounds: [{ name: 'roast-2.md', at: '2026-02-01T00:00:00Z', spec_changed: false }],
    }
    render(<FeaturePage id="F-0221" />)
    const item = await screen.findByTitle('roast-2.md')
    fireEvent.click(item)
    await waitFor(() =>
      expect(vi.mocked(fetchArtifactText)).toHaveBeenCalledWith('F-0221', 'roast-2.md'),
    )
    await waitFor(() =>
      expect(screen.getByText(/\[alta\] achado/)).toBeInTheDocument(),
    )
    fireEvent.keyDown(window, { key: 'Escape' })
    await waitFor(() =>
      expect(screen.queryByText(/\[alta\] achado/)).not.toBeInTheDocument(),
    )
  })
})

// F-0803: the plan tab of a card that needs no plan and has none is disabled,
// in place, with the reason at hand. The server says who needs one (the rule of
// the start gate), for each row of the spec's table.
describe('FeaturePage plan tab of a card that needs no plan', () => {
  const open = 'Este card não precisa de plano. Para escrever um mesmo assim: cerne plan draft '
  const concluded = 'Este card não precisou de plano.'
  const planTab = () => screen.findByRole('button', { name: 'Plano' })
  const page = (id: string, state: FeatureState, waived: boolean, plan: boolean): FeatureDetail => ({
    ...detail(state),
    feature: { ...detail(state).feature, id },
    plan_not_required: waived || undefined,
    docs: { spec: '# Spec\n\nTexto da spec.', plan: plan ? '# Plano\n\nTexto do plano.' : '', result: '' },
    docs_real: { spec: true, plan, result: false },
  })

  // F-0803 crit. 7, 8
  it.each([
    ['bug', 'B-0001', 'in_development', true, open + 'B-0001'],
    ['task', 'T-0001', 'approved', true, open + 'T-0001'],
    ['light feature', 'F-0221', 'candidate', true, open + 'F-0221'],
    ['standard feature freed by gates.plan', 'F-0221', 'implemented', true, open + 'F-0221'],
    ['concluded light feature', 'F-0221', 'done', true, concluded],
    ['rejected bug', 'B-0001', 'rejected', true, concluded],
  ] as const)('%s without a plan: disabled with its reason', async (_, id, state, waived, reason) => {
    payload = page(id, state, waived, false)
    render(<FeaturePage id={id} />)
    const tab = await planTab()
    expect(tab).toHaveAttribute('aria-disabled', 'true')
    expect(tab).not.toBeDisabled() // focusable
    expect(tab).toHaveAccessibleDescription(reason)
    expect(screen.getByRole('tooltip', { hidden: true })).toHaveTextContent(reason)
    fireEvent.click(tab)
    expect(screen.getByText('Texto da spec.')).toBeInTheDocument()
    expect(tab).not.toHaveClass('active')
    tab.focus()
    fireEvent.keyDown(tab, { key: 'Escape' }) // the reason goes with the focus
    expect(tab).not.toHaveFocus()
  })

  // F-0803 crit. 8: a written plan, or a card that needs one, keeps the tab on.
  it.each([
    ['bug with a plan', 'B-0001', 'in_development', true, true],
    ['concluded light feature with a plan', 'F-0221', 'done', true, true],
    ['standard feature owing a plan', 'F-0221', 'approved', false, false],
    ['concluded epic owing a plan', 'E-0001', 'done', false, false],
  ] as const)('%s: enabled', async (_, id, state, waived, plan) => {
    payload = page(id, state, waived, plan)
    render(<FeaturePage id={id} />)
    const tab = await planTab()
    expect(tab).not.toHaveAttribute('aria-disabled')
    fireEvent.click(tab)
    expect(tab).toHaveClass('active')
  })

  // F-0803 crit. 7: the open tab that turns disabled sends the page to the spec
  // and does not come back when the tab turns on again.
  it('goes to the spec when the open tab turns disabled', async () => {
    payload = page('F-0221', 'approved', false, false)
    const { rerender } = render(<FeaturePage id="F-0221" />)
    fireEvent.click(await planTab())
    payload = page('F-0221', 'approved', true, false)
    live.version = 1
    rerender(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByRole('button', { name: /^Spec/ })).toHaveClass('active'))
    payload = page('F-0221', 'approved', false, false)
    live.version = 2
    rerender(<FeaturePage id="F-0221" />)
    await waitFor(async () => expect(await planTab()).not.toHaveAttribute('aria-disabled'))
    expect(screen.getByRole('button', { name: /^Spec/ })).toHaveClass('active')
  })

  // F-0803 crit. 8: an open draft keeps the tab on.
  it('stays on while a draft is open', async () => {
    payload = page('F-0221', 'approved', false, false)
    const { rerender } = render(<FeaturePage id="F-0221" />)
    fireEvent.click(await planTab())
    fireEvent.click(screen.getByRole('button', { name: 'Editar' }))
    payload = page('F-0221', 'approved', true, false)
    live.version = 1
    rerender(<FeaturePage id="F-0221" />)
    await findDocBox()
    expect(await planTab()).not.toHaveAttribute('aria-disabled')
    expect(await planTab()).toHaveClass('active')
  })
})

// F-0803 crit. 14: the card page offers no plan roast.
describe('FeaturePage without the plan roast', () => {
  it('offers the spec roast only', async () => {
    payload = { ...detail('approved'), docs_real: { spec: true, plan: true, result: false } }
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Gerar com IA')
    expect(screen.queryByText(/roast do plano/i)).toBeNull()
  })
})

// DiagramsSection: o botão "Gerar com IA" dispara generateDiagram; em
// delegação (modo do agente, sem provider no servidor) fica desabilitado.
describe('FeaturePage diagrams section', () => {
  it('botão Gerar com IA chama generateDiagram', async () => {
    payload = detail('candidate')
    render(<FeaturePage id="F-0221" />)
    const btn = await screen.findByText('Gerar com IA')
    expect(btn).toBeEnabled()

    fireEvent.click(btn)
    await waitFor(() =>
      expect(generateDiagram).toHaveBeenCalledWith('F-0221'),
    )
    // O erro devolvido pelo mock aparece; nada abre sem diagrama gerado.
    await waitFor(() => expect(screen.getByText('boom')).toBeInTheDocument())
  })

  const withArtifacts = () => {
    payload = {
      ...detail('candidate'),
      artifacts: [
        { name: 'fluxo.mmd', path: 'content/artifacts/F-0221/fluxo.mmd' },
        { name: 'velho.excalidraw', path: 'content/artifacts/F-0221/velho.excalidraw' },
      ],
    }
  }

  it('F-0400: .mmd abre renderizado; não há Novo diagrama', async () => {
    withArtifacts()
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'fluxo.mmd' }))
    expect(await screen.findByTestId('mermaid-view')).toHaveTextContent('fluxo.mmd')
    cleanup()
    payload = detail('candidate')
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Gerar com IA')
    expect(screen.queryByText('Novo diagrama')).toBeNull()
    expect(screen.queryByText(/Excalidraw/)).toBeNull()
  })

  it('F-0400: .excalidraw existente vira link de download com aviso, sem editor', async () => {
    withArtifacts()
    render(<FeaturePage id="F-0221" />)
    const link = await screen.findByRole('link', { name: 'velho.excalidraw' })
    expect(link.getAttribute('href')).toMatch(/\/artifacts\/F-0221\/velho\.excalidraw$/)
    expect(link).toHaveAttribute('download', 'velho.excalidraw')
    expect(screen.getByText(/não abre mais o editor/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'velho.excalidraw' })).toBeNull()
  })

  it('F-0400: diagrama gerado com IA abre renderizado em Mermaid', async () => {
    vi.mocked(generateDiagram).mockResolvedValueOnce({
      ok: true,
      generated: true,
      name: 'novo.mmd',
      mermaid: 'graph TD\n  A-->B',
    })
    payload = detail('candidate')
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByText('Gerar com IA'))
    expect(await screen.findByTestId('mermaid-view')).toHaveTextContent('novo.mmd')
  })

  it('delegação desabilita o botão de gerar', async () => {
    llmMode = 'delegation'
    payload = detail('candidate')
    render(<FeaturePage id="F-0221" />)
    const btn = await screen.findByText('Gerar com IA')
    await waitFor(() => expect(btn).toBeDisabled())
    fireEvent.click(btn)
    expect(generateDiagram).not.toHaveBeenCalled()
  })
})

// F-0300: uma re-busca que falha não apaga a página — vira aviso com
// "Tentar de novo"; sem página ainda, o erro oferece o mesmo botão.
describe('FeaturePage — falha de carga (F-0300)', () => {
  it('mantém a página e mostra o aviso quando a re-busca ao vivo falha', async () => {
    payload = detail('approved')
    const { rerender } = render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText('Feature de teste')).toBeInTheDocument()

    vi.mocked(fetchFeature).mockRejectedValueOnce(new Error('HTTP 502'))
    live.version = 1
    rerender(<FeaturePage id="F-0221" />)
    // The actions card keeps its own (empty) status region since F-0498, so
    // the load notice is found by its text, then checked as a status region.
    const notice = await screen.findByText(/Não foi possível atualizar: HTTP 502/)
    expect(notice.closest('[role="status"]')).not.toBeNull()
    expect(screen.getByText('Feature de teste')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(screen.queryByText(/Não foi possível atualizar/)).toBeNull())
    expect(screen.getByText('Feature de teste')).toBeInTheDocument()
  })

  it('oferece "Tentar de novo" na página de erro da primeira carga', async () => {
    payload = detail('approved')
    vi.mocked(fetchFeature).mockRejectedValueOnce(new Error('offline'))
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Tentar de novo' }))
    expect(await screen.findByText('Feature de teste')).toBeInTheDocument()
  })
})

// F-0312 C3: a feature promoted from an idea names it — the link is the
// entity's from_idea, not the spec's prose.
describe('FeaturePage from_idea (F-0312)', () => {
  it('mostra a ideia de origem', async () => {
    payload = detail('candidate')
    payload.feature.from_idea = 'I-0007'
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText('Nasceu da ideia I-0007')).toBeInTheDocument()
  })

  // B-0076 crit. 6: a candidata que nasceu de uma ideia desfaz a promoção e
  // leva a pessoa de volta a Ideias.
  it('candidata: Desfazer promoção devolve a ideia e abre Ideias', async () => {
    payload = detail('candidate')
    payload.feature.from_idea = 'I-0007'
    vi.mocked(unpromoteIdea).mockResolvedValue({ idea: {} as never, feature: {} as never })
    window.location.hash = '#/f/F-0221'
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Desfazer promoção' }))
    await waitFor(() => expect(window.location.hash).toBe('#/ideas'))
    expect(unpromoteIdea).toHaveBeenCalledWith('I-0007')
  })

  it('a recusa aparece e a página fica', async () => {
    payload = detail('candidate')
    payload.feature.from_idea = 'I-0007'
    vi.mocked(unpromoteIdea).mockRejectedValue(new Error('the promotion cannot be undone: F-0221 is approved'))
    window.location.hash = '#/f/F-0221'
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Desfazer promoção' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('the promotion cannot be undone: F-0221 is approved')
    expect(window.location.hash).toBe('#/f/F-0221')
  })

  it('fora de candidate não oferece o desfazer', async () => {
    payload = detail('approved')
    payload.feature.from_idea = 'I-0007'
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText('Nasceu da ideia I-0007')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Desfazer promoção' })).toBeNull()
  })
})

// F-0334 crit. 4 e 6: a página da feature mostra as pendências abertas que a
// entrega deixou, com o link para a tela filtrada; sem elas, nada aparece.
describe('FeaturePage — pendências desta entrega (F-0334)', () => {
  const pending = (id: string, title: string): Pending => ({
    id,
    title,
    from: 'F-0221',
    state: 'open',
    created_at: '2026-11-01T00:00:00Z',
    updated_at: '2026-11-01T00:00:00Z',
  })

  it('lista as abertas da origem e liga a tela filtrada', async () => {
    payload = detail('implemented')
    pendings = [pending('P-0007', 'Cobrir caso X')]
    render(<FeaturePage id="F-0221" />)
    const heading = await screen.findByRole('heading', { name: 'Pendências desta entrega' })
    const section = (heading.closest('.backlinks-section') as HTMLElement)
    expect(section).toHaveTextContent('P-0007')
    expect(section).toHaveTextContent('Cobrir caso X')
    expect(screen.getByRole('link', { name: 'Ver na tela de pendências' })).toHaveAttribute('href', '#/pendings?from=F-0221')
    expect(fetchPendings).toHaveBeenCalledWith({ from: 'F-0221' })
  })

  it('sem pendências abertas, a seção não aparece', async () => {
    payload = detail('implemented')
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    await waitFor(() => expect(fetchPendings).toHaveBeenCalled())
    expect(screen.queryByRole('heading', { name: 'Pendências desta entrega' })).toBeNull()
  })

  it('um avanço do backend traz a pendência nova sem recarregar', async () => {
    payload = detail('implemented')
    const { rerender } = render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    await waitFor(() => expect(fetchPendings).toHaveBeenCalled())
    pendings = [pending('P-0008', 'Cobrir caso Y')]
    live.version = 1
    rerender(<FeaturePage id="F-0221" />)
    const heading = await screen.findByRole('heading', { name: 'Pendências desta entrega' })
    expect(heading.closest('.backlinks-section')).toHaveTextContent('P-0008')
  })
})

// F-0375 crit. 8/11: o rodapé de cada documento diz quem o escreveu — o
// primeiro autor e, quando houve outra escrita, a última alteração; um
// documento sem escrita gravada (anterior à F-0375) não tem rodapé.
describe('FeaturePage doc authors (F-0375)', () => {
  it('mostra primeiro autor e última alteração por documento', async () => {
    payload = {
      ...detail('approved'),
      docs: { spec: '# Spec\n\nCorpo.', plan: '# Plano\n\nCorpo.', result: '# Resultado\n\nCorpo.' },
      docs_real: { spec: true, plan: true, result: true },
      writes: [
        { doc: 'spec', provider: 'anthropic', model: 'claude-opus-5-5', source: 'transcript', at: '2026-11-02T12:00:00Z' },
        { doc: 'plan', provider: '', model: '', source: 'human', at: '2026-11-03T12:00:00Z' },
        { doc: 'spec', provider: 'openai', model: 'gpt-x', source: 'declared', at: '2026-11-04T12:00:00Z' },
      ],
    }
    render(<FeaturePage id="F-0221" />)
    expect(
      await screen.findByText(
        'Escrito por anthropic/claude-opus-5-5 em 02/11/2026 · última alteração: openai/gpt-x em 04/11/2026',
      ),
    ).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Plano' }))
    expect(await screen.findByText('Escrito por humano em 03/11/2026')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Resultado' }))
    await waitFor(() => expect(screen.getByText('Corpo.', { selector: 'p' })).toBeInTheDocument())
    expect(document.querySelector('.doc-authors')).not.toBeInTheDocument()
  })

  it('servidor antigo sem writes: nenhum rodapé', async () => {
    payload = { ...detail('candidate'), docs: { spec: '# Spec\n\nCorpo.', plan: '', result: '' }, docs_real: { spec: true, plan: false, result: false } }
    render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByText('Corpo.', { selector: 'p' })).toBeInTheDocument())
    expect(document.querySelector('.doc-authors')).not.toBeInTheDocument()
  })
})

// Critic round 1, item 5: "última alteração" só quando outro autor escreveu
// (critério 8: "quando mais de um modelo escreveu"), e a data em UTC — a
// mesma que o `cerne show` imprime, em qualquer fuso do navegador.
describe('FeaturePage doc authors: mesmo autor e UTC (F-0375)', () => {
  it('a mesma autoria de novo não vira última alteração; a data é a de UTC', async () => {
    const tz = process.env.TZ
    process.env.TZ = 'America/Sao_Paulo'
    try {
      payload = {
        ...detail('candidate'),
        docs: { spec: '# Spec\n\nCorpo.', plan: '', result: '' },
        docs_real: { spec: true, plan: false, result: false },
        writes: [
          { doc: 'spec', provider: 'anthropic', model: 'claude-opus-5-5', source: 'transcript', at: '2026-11-03T01:00:00Z' },
          { doc: 'spec', provider: 'anthropic', model: 'claude-opus-5-5', source: 'transcript', at: '2026-11-05T12:00:00Z' },
        ],
      }
      render(<FeaturePage id="F-0221" />)
      expect(await screen.findByText('Escrito por anthropic/claude-opus-5-5 em 03/11/2026')).toBeInTheDocument()
    } finally {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    }
  })
})

// F-0449 crit. 4: a mirrored card links to its issue, next to the delivery links.
describe('FeaturePage issue link (F-0449)', () => {
  const issue = 'https://github.com/o/r/issues/12'
  const mirrored = (): FeatureDetail => {
    const d = detail('in_development')
    return { ...d, feature: { ...d.feature, mirror: { tracker: 'pub', kind: 'github', id: '12', url: issue } } as Feature }
  }

  it('mirror link: o card espelhado mostra o link da issue', async () => {
    payload = mirrored()
    render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByText('F-0221')).toBeInTheDocument())
    expect(screen.getAllByRole('link').filter((a) => a.getAttribute('href') === issue)).toHaveLength(1)
  })

  it('mirror link: sem espelho, nenhum link de issue', async () => {
    payload = detail('in_development')
    render(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByText('F-0221')).toBeInTheDocument())
    expect(screen.queryAllByRole('link').filter((a) => (a.getAttribute('href') ?? '').includes('/issues/'))).toHaveLength(0)
  })
})

// B-0064: a página não tinha botão-base — cada seção estilizava o seu, e as
// que esqueceram ("Definir épico", os dois roasts, o lápis do título) caíam no
// estilo do navegador (fundo #efefef, borda 2px outset, raio 0).
describe('acabamento da página (B-0064)', () => {
  it('B-0064: todo botão da página herda o botão-base do sistema', () => {
    const css = readFileSync('src/app.css', 'utf8')
    const base = /:where\(\.feature\) :where\(button, select\) \{[^}]*\}/.exec(css)?.[0] ?? ''
    expect(base).toMatch(/font: inherit/)
    expect(base).toMatch(/color: var\(--fg\)/)
    expect(base).toMatch(/border: 1px solid var\(--border-strong\)/)
    expect(base).toMatch(/border-radius: 6px/)
  })

  it('B-0064: o lápis do título é um ícone desenhado com nome acessível', async () => {
    payload = detail('candidate')
    render(<FeaturePage id="F-0221" />)
    const btn = await screen.findByRole('button', { name: 'Editar título' })
    expect(btn.querySelector('svg')).not.toBeNull()
    expect(btn).not.toHaveTextContent('✎')
  })
})

// F-0711 crit. 7: encerrar um card cabe em qualquer estado antes de Concluída.
describe('FeaturePage reject action (F-0711)', () => {
  it('oferece Rejeitar até o card ser concluído', async () => {
    for (const state of ['candidate', 'approved', 'in_development', 'implemented'] as FeatureState[]) {
      cleanup()
      payload = detail(state)
      render(<FeaturePage id="F-0221" />)
      expect(await screen.findByRole('button', { name: 'Rejeitar' })).not.toHaveClass('queue-btn-primary')
    }
    for (const state of ['done', 'rejected', 'superseded'] as FeatureState[]) {
      cleanup()
      payload = detail(state)
      render(<FeaturePage id="F-0221" />)
      await waitFor(() => expect(screen.getByText('F-0221')).toBeInTheDocument())
      expect(screen.queryByRole('button', { name: 'Rejeitar' })).not.toBeInTheDocument()
    }
  })

  it.each<FeatureState>(['approved', 'in_development', 'implemented'])('em %s, exige razão e envia reject', async (state) => {
    payload = detail(state)
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Rejeitar' }))
    const confirm = await screen.findByRole('button', { name: 'Rejeitar de vez' })
    expect(confirm).toBeDisabled()
    expect(confirm).toHaveClass('queue-btn-danger')
    // o ato não tem volta, e quem quer devolver a entrega é mandado ao Reverter
    const field = screen.getByLabelText('Motivo (obrigatório)')
    expect(field).toHaveFocus()
    expect(field).toHaveAccessibleDescription(/não reabre.*use Reverter/)
    fireEvent.change(field, { target: { value: 'ninguém vai fazer' } })
    fireEvent.click(confirm)
    // from: um card que andou enquanto a razão era escrita é recusado
    await waitFor(() =>
      expect(postTransition).toHaveBeenCalledWith('F-0221', { action: 'reject', by: undefined, reason: 'ninguém vai fazer', from: state }),
    )
  })

  it('candidata avisa que é de vez, sem citar o Reverter que ela não tem', async () => {
    payload = detail('candidate')
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Rejeitar' }))
    const field = await screen.findByLabelText('Motivo (obrigatório)')
    expect(field).toHaveAccessibleDescription(/não reabre/)
    expect(field).not.toHaveAccessibleDescription(/Reverter/)
  })

  it('a razão escrita para Reverter não segue para o Rejeitar', async () => {
    payload = detail('in_development')
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Reverter' }))
    fireEvent.change(await screen.findByLabelText('Motivo (obrigatório)'), { target: { value: 'card errado' } })
    fireEvent.click(screen.getByRole('button', { name: 'Rejeitar' }))
    expect(screen.getByLabelText('Motivo (obrigatório)')).toHaveValue('')
    expect(screen.getByLabelText('Motivo (obrigatório)')).toHaveFocus()
    expect(screen.getByRole('button', { name: 'Rejeitar de vez' })).toBeDisabled()
  })
})

// F-0495: the forward action is the page's primary control, and a closed
// record shows no live control besides what it already holds.
describe('FeaturePage gate hierarchy (F-0495)', () => {
  // F-0495 crit. 1
  it.each<[FeatureState, string, string[]]>([
    ['candidate', 'Aprovar', ['Rejeitar', 'Substituir']],
    ['approved', 'Iniciar', ['Reverter', 'Rejeitar', 'Substituir']],
    ['in_development', 'Concluir', ['Rejeitar', 'Substituir']],
    ['implemented', 'Aceitar', ['Rejeitar', 'Substituir']],
  ])('em %s, %s é o primário e o resto fica no contorno', async (state, primary, others) => {
    payload = detail(state)
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByRole('button', { name: primary })).toHaveClass('queue-btn-primary')
    for (const o of others) expect(screen.getByRole('button', { name: o })).not.toHaveClass('queue-btn-primary')
  })

  // F-0495 crit. 1
  it('aprovação vencida: Reaprovar é o primário, não o Iniciar', async () => {
    payload = { ...detail('approved'), spec_changed_after_approval: true }
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByRole('button', { name: 'Reaprovar' })).toHaveClass('queue-btn-primary')
    expect(screen.getByRole('button', { name: 'Iniciar' })).not.toHaveClass('queue-btn-primary')
  })

  // F-0495 crit. 3
  it.each<[FeatureState, boolean]>([
    ['candidate', true],
    ['approved', true],
    ['in_development', false],
    ['implemented', false],
    ['done', false],
  ])('em %s o cartão Roast aparece: %s', async (state, shown) => {
    payload = detail(state)
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('heading', { name: 'Ações' })
    expect(screen.queryByText('Rodar roast') !== null).toBe(shown)
  })

  // F-0495 crit. 4
  it.each<FeatureState>(['done', 'rejected', 'superseded'])('%s sem pai nem filhos: sem cartão Épico', async (state) => {
    payload = detail(state)
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    expect(screen.queryByRole('heading', { name: 'Épico' })).toBeNull()
  })

  // F-0495 crit. 4, 5
  it('concluída só com pai: o cartão Épico fica, em leitura', async () => {
    payload = { ...detail('done'), feature: { ...detail('done').feature, parent: 'F-0200' } }
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByRole('heading', { name: 'Épico' })).toBeInTheDocument()
    expect(screen.queryByText('Sem filhos.')).toBeNull()
    expect(screen.queryByRole('button', { name: /definir épico|trocar épico/i })).toBeNull()
  })

  // F-0495 crit. 5
  it.each<FeatureState>(['done', 'rejected', 'superseded'])('%s: épico em leitura, diagramas existentes abrem, nada novo se cria', async (state) => {
    payload = {
      ...detail(state),
      children: [{ ...detail('done').feature, id: 'F-0222', title: 'Filha' }],
      artifacts: [{ name: 'fluxo.mmd', path: 'content/artifacts/F-0221/fluxo.mmd' }],
    }
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByRole('heading', { name: 'Épico' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'F-0222' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /definir épico|trocar épico/i })).toBeNull()
    expect(screen.getByRole('button', { name: 'fluxo.mmd' })).toBeInTheDocument()
    expect(screen.queryByText('Gerar com IA')).toBeNull()
  })

  // F-0495 crit. 5
  it.each<FeatureState>(['done', 'rejected', 'superseded'])('%s sem diagrama: sem cartão Diagramas', async (state) => {
    payload = detail(state)
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    expect(screen.queryByRole('heading', { name: 'Diagramas' })).toBeNull()
  })
})

// F-0496 crit. 6: the state leads the meta row, ahead of the tags.
describe('FeaturePage meta row (F-0496)', () => {
  it('o chip de estado é o primeiro item, antes das tags', async () => {
    payload = { ...detail('approved'), feature: { ...detail('approved').feature, facets: ['code'], components: ['ui'] } }
    const { container } = render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    const meta = container.querySelector('.feature-meta') as HTMLElement
    expect(meta.firstElementChild).toHaveClass('chip', 'chip-approved')
    expect(meta.firstElementChild).toHaveClass('feature-state')
  })
})

// F-0497 crit. 3: the document's own title repeats the page's h1, so it goes.
describe('FeaturePage repeated document title (F-0497)', () => {
  it('não renderiza o # título igual ao da feature, e mantém um título diferente', async () => {
    payload = {
      ...detail('approved'),
      docs: { spec: '---\ncerne_id: F-0221\n---\n\n# Feature  de TESTE\n\nCorpo da spec.', plan: '', result: '' },
      docs_real: { spec: true, plan: false, result: false },
    }
    const { container } = render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText('Corpo da spec.')).toBeInTheDocument()
    expect(container.querySelector('.doc h1')).toBeNull()
    cleanup()
    payload = {
      ...detail('approved'),
      docs: { spec: '# Outro título\n\nCorpo.', plan: '', result: '' },
      docs_real: { spec: true, plan: false, result: false },
    }
    const second = render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText('Corpo.')).toBeInTheDocument()
    expect(second.container.querySelector('.doc h1')).toHaveTextContent('Outro título')
  })
})

// F-0497 crit. 3: cutting the repeated title must not move a clarification:
// the answer lands on the stored marker, frontmatter and title intact.
describe('FeaturePage answer after the cut title (F-0497)', () => {
  it.each([
    ['LF', '\n'],
    ['CRLF', '\r\n'],
  ])('%s: a resposta resolve o marcador no documento guardado', async (_, nl) => {
    const spec = ['---', 'cerne_id: F-0221', '---', '', '# Feature de teste', '', 'Texto [ESCLARECER: qual formato?] fim.', ''].join(nl)
    payload = { ...detail('approved'), docs: { spec, plan: '', result: '' }, docs_real: { spec: true, plan: false, result: false } }
    vi.mocked(answerClarification).mockClear()
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: /qual formato\?/ }))
    fireEvent.change(screen.getByPlaceholderText('Escreva a resposta…'), { target: { value: 'tabela' } })
    fireEvent.click(screen.getByRole('button', { name: 'Responder' }))
    await waitFor(() => expect(answerClarification).toHaveBeenCalled())
    // F-0556: the anchor goes to the clarify endpoint, which rewrites the
    // stored marker; it must point at the marker in the STORED document.
    const [id, docPath, content, raw, offset, answer] = vi.mocked(answerClarification).mock.calls[0]
    expect([id, docPath, content, raw, answer]).toEqual(['F-0221', 'content/features/F-0221/spec.md', spec, '[ESCLARECER: qual formato?]', 'tabela'])
    expect(spec.slice(offset).startsWith(raw)).toBe(true)
  })
})

// F-0556 crit. 1, 7: a chip answer goes through the clarify endpoint — the core
// that keeps an approval over a listed option — and where it left the approval
// shows next to the answered question.
describe('FeaturePage answer and the approval (F-0556)', () => {
  const open = '[ESCLARECER: sincrona ou assincrona? | sincrona | assincrona]'
  const done = '[ESCLARECIDO: sincrona ou assincrona? → sincrona]'
  const spec = (marker: string) => ['---', 'cerne_id: F-0221', '---', '', 'Modo: ' + marker + ' fim.', ''].join('\n')
  const withSpec = (marker: string): FeatureDetail => ({
    ...detail('approved'),
    docs: { spec: spec(marker), plan: '', result: '' },
    docs_real: { spec: true, plan: false, result: false },
  })

  it.each([
    ['kept', /^Aprovação segue válida$/],
    ['stale', /^Aprovação vencida: a spec mudou desde a aprovação/],
  ] as const)('%s: a linha aparece ao lado da pergunta respondida', async (approval, line) => { // F-0556 crit. 7
    payload = withSpec(open)
    vi.mocked(saveFeatureDoc).mockClear()
    vi.mocked(answerClarification).mockClear()
    vi.mocked(answerClarification).mockImplementationOnce(async () => {
      payload = withSpec(done)
      return { ok: true as const, approval }
    })
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: /sincrona ou assincrona\?/ }))
    fireEvent.click(screen.getByRole('button', { name: 'sincrona' }))
    const note = await screen.findByText(line)
    expect(note.previousElementSibling).toHaveTextContent('✓ sincrona ou assincrona? → sincrona')
    expect(vi.mocked(answerClarification).mock.calls[0].slice(0, 2)).toEqual(['F-0221', 'content/features/F-0221/spec.md'])
    expect(saveFeatureDoc).not.toHaveBeenCalled()
  })

  it('a correção vai pela rota irmã e mostra a mesma linha', async () => { // F-0556 crit. 7
    payload = withSpec(done)
    vi.mocked(correctClarification).mockClear()
    vi.mocked(correctClarification).mockImplementationOnce(async () => ({ ok: true as const, approval: 'kept' as const }))
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: /sincrona ou assincrona\? → sincrona/ }))
    fireEvent.change(screen.getByPlaceholderText('Escreva a resposta corrigida…'), { target: { value: 'assincrona' } })
    fireEvent.click(screen.getByRole('button', { name: 'Responder' }))
    expect(await screen.findByText('Aprovação segue válida')).toBeInTheDocument()
    const [id, docPath, content, raw, offset, answer] = vi.mocked(correctClarification).mock.calls[0]
    expect([id, docPath, raw, answer]).toEqual(['F-0221', 'content/features/F-0221/spec.md', done, 'assincrona'])
    expect(content.slice(offset).startsWith(done)).toBe(true)
  })

  it('sem desfecho (feature não aprovada), nenhuma linha', async () => { // F-0556 crit. 7
    payload = withSpec(open)
    vi.mocked(answerClarification).mockClear()
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: /sincrona ou assincrona\?/ }))
    fireEvent.click(screen.getByRole('button', { name: 'sincrona' }))
    await waitFor(() => expect(answerClarification).toHaveBeenCalled())
    expect(screen.queryByText(/Aprovação (segue|vencida)/)).toBeNull()
  })
})

// F-0497 crit. 5, 6: the delivery's pendings collapse like Backlinks, and the
// collapsed reference panels share one row.
describe('FeaturePage reference row (F-0497)', () => {
  it('pendências abrem recolhidas com a contagem, e os painéis ficam na mesma linha', async () => {
    payload = detail('implemented')
    const p = (id: string, title: string): Pending => ({ id, title, from: 'F-0221', state: 'open' }) as Pending
    pendings = [p('P-0007', 'Cobrir caso X'), p('P-0009', 'Outro')]
    const { container } = render(<FeaturePage id="F-0221" />)
    const heading = await screen.findByRole('heading', { name: 'Pendências desta entrega' })
    const panel = heading.closest('details') as HTMLDetailsElement
    expect(panel.open).toBe(false)
    expect(panel.querySelector('summary')).toHaveTextContent('2')
    const row = container.querySelector('.feature-refs') as HTMLElement
    expect(row).toContainElement(panel)
    expect(row).toContainElement(container.querySelector('details.agents') as HTMLElement)
  })
})

// F-0498: the final gates confirm, the page opens on the evidence, and what
// the person wrote is never dropped in silence.
describe('FeaturePage gate safety (F-0498)', () => {
  const withDocs = (state: FeatureState, real: Partial<Record<'spec' | 'plan' | 'result', boolean>>): FeatureDetail => ({
    ...detail(state),
    docs: { spec: 'Corpo da spec.', plan: 'Corpo do plano.', result: 'Corpo do result.' },
    docs_real: { spec: false, plan: false, result: false, ...real },
  })

  // F-0498 crit. 1
  it.each([
    ['implemented', 'Aceitar', 'Confirmar aceite (final)'],
    ['in_development', 'Concluir', 'Confirmar conclusão'],
  ] as [FeatureState, string, string][])('%s: %s só envia na confirmação, e Cancelar volta', async (state, label, confirm) => {
    payload = detail(state)
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: label }))
    expect(postTransition).not.toHaveBeenCalled()
    // One filled control at a time: the confirmation, not its opener.
    expect(screen.getByRole('button', { name: label })).not.toHaveClass('queue-btn-primary')
    expect(screen.getByRole('button', { name: confirm })).toHaveClass('queue-btn-primary')
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    expect(screen.queryByRole('button', { name: confirm })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: label }))
    fireEvent.click(screen.getByRole('button', { name: confirm }))
    await waitFor(() => expect(postTransition).toHaveBeenCalledTimes(1))
  })

  // F-0498 crit. 2
  it.each([
    ['candidate', { spec: true }, 'Spec'],
    ['approved', { spec: true, plan: true }, 'Spec'],
    ['in_development', { spec: true, plan: true }, 'Plano'],
    ['implemented', { spec: true, plan: true, result: true }, 'Resultado'],
    ['done', { spec: true, plan: true, result: true }, 'Resultado'],
    ['implemented', { spec: true, plan: true }, 'Spec'],
  ] as [FeatureState, Partial<Record<'spec' | 'plan' | 'result', boolean>>, string][])(
    '%s abre na aba do estágio (%o → %s)',
    async (state, real, tab) => {
      payload = withDocs(state, real)
      const { container } = render(<FeaturePage id="F-0221" />)
      await screen.findByText('Feature de teste')
      expect(container.querySelector('.tab.active')).toHaveTextContent(tab)
    },
  )

  // F-0498 crit. 3
  it('durante a transição o botão clicado diz que está trabalhando', async () => {
    payload = detail('approved')
    vi.mocked(postTransition).mockImplementationOnce(() => new Promise(() => {}))
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Iniciar' }))
    expect(await screen.findByRole('button', { name: 'Iniciando…' })).toBeDisabled()
  })

  // F-0498 crit. 4
  it('o aviso do resultado aparece no card Ações, numa região de status', async () => {
    payload = detail('approved')
    const { container } = render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Iniciar' }))
    const status = await waitFor(() => {
      const el = container.querySelector('.actions [role="status"]')
      expect(el).toHaveTextContent('Aprovada → Candidata')
      return el
    })
    expect(status).not.toBeNull()
    expect(container.querySelector('.feature-header .notice')).toBeNull()
  })

  // F-0498 crit. 5
  it('conteúdo novo durante a edição mantém o rascunho e avisa; descartar carrega a versão nova', async () => {
    payload = withDocs('approved', { spec: true })
    const { rerender } = render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Editar' }))
    fireEvent.change(docBox(), { target: { value: 'meu rascunho' } })
    payload = { ...withDocs('approved', { spec: true }), docs: { spec: 'Versão nova do agente.', plan: '', result: '' } }
    live.version = 1
    rerender(<FeaturePage id="F-0221" />)
    expect(await screen.findByText(/o documento mudou enquanto você editava/i)).toBeInTheDocument()
    expect(docBox()).toHaveValue('meu rascunho')
    fireEvent.click(screen.getByRole('button', { name: /descartar o rascunho/i }))
    expect(await screen.findByText('Versão nova do agente.')).toBeInTheDocument()
  })

  // F-0498 crit. 6
  it('trocar de aba guarda o rascunho e volta em edição', async () => {
    payload = withDocs('approved', { spec: true, plan: true })
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Editar' }))
    fireEvent.change(docBox(), { target: { value: 'rascunho da spec' } })
    fireEvent.click(screen.getByRole('button', { name: 'Plano' }))
    expect(await screen.findByText('Corpo do plano.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Spec' }))
    expect(docBox()).toHaveValue('rascunho da spec')
  })

  // F-0498 crit. 1, 3: the confirm button itself says it is working; a refused
  // final gate asks both clicks again.
  it('na confirmação: rótulo de espera no botão de confirmar, e uma recusa fecha a confirmação', async () => {
    payload = detail('implemented')
    let finish: (v: Awaited<ReturnType<typeof postTransition>>) => void = () => {}
    vi.mocked(postTransition).mockImplementationOnce(() => new Promise((r) => (finish = r)))
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Aceitar' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar aceite (final)' }))
    expect(await screen.findByRole('button', { name: 'Aceitando…' })).toBeDisabled()
    finish({ ok: false, error: 'recusado pelo gate' })
    expect(await screen.findByText('recusado pelo gate')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Confirmar aceite (final)' })).toBeNull()
  })

  // F-0498 crit. 2, 6: an open draft pins its tab against a live state change,
  // and another feature starts clean.
  it('um rascunho aberto prende a aba quando o estado muda, e outra feature começa limpa', async () => {
    payload = withDocs('in_development', { spec: true, plan: true })
    const { rerender } = render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Editar' }))
    fireEvent.change(docBox(), { target: { value: 'rascunho do plano' } })
    payload = { ...withDocs('implemented', { spec: true, plan: true, result: true }), docs: { spec: 'Corpo da spec.', plan: 'Corpo do plano.', result: 'Corpo do result.' } }
    live.version = 1
    rerender(<FeaturePage id="F-0221" />)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Aceitar' })).toBeInTheDocument())
    expect(docBox()).toHaveValue('rascunho do plano')
    rerender(<FeaturePage id="F-0222" />)
    await waitFor(() => expect(docBox()).toBeNull())
  })

  // F-0498 crit. 7
  it.each(['implemented', 'done', 'rejected', 'superseded'] as FeatureState[])('%s: sem lápis no título', async (state) => {
    payload = detail(state)
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    expect(screen.queryByRole('button', { name: 'Editar título' })).toBeNull()
  })
})

// F-0515 crit. 9: a página da feature leva um selo por gate cruzado sem ato
// humano; o aceite no merge (F-0488) segue com o rótulo dele.
describe('FeaturePage — selos de gate sem ato humano (F-0515)', () => {
  const marked = (over: Partial<Feature>): FeatureDetail => {
    const d = detail('done')
    return { ...d, feature: { ...d.feature, ...over } }
  }
  for (const [lang, approved, accepted] of [
    ['pt-BR', 'Aprovada sem revisão humana', 'Aceita sem revisão humana'],
    ['en', 'Approved without human review', 'Accepted without human review'],
  ] as const) {
    it(`${lang}: os dois selos no cabeçalho`, async () => {
      localStorage.setItem('cerne-lang', lang)
      payload = marked({ approved_via: 'auto', accepted_via: 'auto' })
      render(
        <I18nProvider>
          <FeaturePage id="F-0221" />
        </I18nProvider>,
      )
      await screen.findByText('Feature de teste')
      expect(screen.getByText(approved)).toHaveClass('badge')
      expect(screen.getByText(accepted)).toHaveClass('badge')
    })
  }

  it('sem marca, nenhum selo; o aceite no merge não vira selo automático', async () => {
    payload = marked({ accepted_via: 'merge', delivery_mr_url: 'https://github.com/o/r/pull/158' })
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    expect(screen.queryByText(/sem revisão humana/)).toBeNull()
    expect(screen.getByText('Aceita no merge · PR #158')).toBeInTheDocument()
  })
})

// F-0567 crit. 7: o card que o Jira aprovou leva o selo com a chave da issue,
// e o status de aprovação no title.
describe('FeaturePage — aprovação pelo tracker (F-0567)', () => {
  const jira = { tracker: 'jira', kind: 'jira', id: 'PROJ-12', url: 'https://acme.atlassian.net/browse/PROJ-12' }
  for (const [lang, label] of [
    ['pt-BR', 'Aprovada no Jira (PROJ-12)'],
    ['en', 'Approved in Jira (PROJ-12)'],
  ] as const) {
    it(`${lang}: o selo com a chave, e o status no title`, async () => {
      localStorage.setItem('cerne-lang', lang)
      const d = detail('approved')
      payload = { ...d, feature: { ...d.feature, approved_via: 'tracker', approved_status: 'Ready for Dev', mirror: jira } }
      render(
        <I18nProvider>
          <FeaturePage id="F-0221" />
        </I18nProvider>,
      )
      await screen.findByText('Feature de teste')
      const badge = screen.getByText(label)
      expect(badge).toHaveClass('badge')
      expect(badge).toHaveAttribute('title', 'Ready for Dev')
    })
  }
})

// F-0516 crit. 10: a página do card aceito pelo gate de risco leva o selo e
// mostra as três medições; outro aceite não as mostra.
describe('FeaturePage — aceite por baixo risco (F-0516)', () => {
  const measured = "touches no sensitive path or facet; the Gauntlet's last round is a win; 2/2 criteria with a test"
  const marked = (over: Partial<Feature>): FeatureDetail => {
    const d = detail('done')
    return { ...d, feature: { ...d.feature, ...over } }
  }
  for (const [lang, label, line] of [
    ['pt-BR', 'Aceita por baixo risco', `Aceita por baixo risco: ${measured}`],
    ['en', 'Accepted as low risk', `Accepted as low risk: ${measured}`],
  ] as const) {
    it(`${lang}: o selo e as medições`, async () => {
      localStorage.setItem('cerne-lang', lang)
      payload = marked({ accepted_via: 'risk', accepted_risk: measured })
      render(
        <I18nProvider>
          <FeaturePage id="F-0221" />
        </I18nProvider>,
      )
      await screen.findByText('Feature de teste')
      expect(screen.getByText(label)).toHaveClass('badge-risk')
      expect(screen.getByText(line)).toBeInTheDocument()
    })
  }

  it('aceite automático: nem selo nem medições de risco', async () => {
    payload = marked({ accepted_via: 'auto' })
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    expect(screen.queryByText(/baixo risco/)).toBeNull()
  })
})

// F-0518: the owner answers the risk gate from the card's page.
describe('FeaturePage — o dono responde ao gate de risco (F-0518)', () => {
  const decided = (over: Partial<Feature>, decision: FeatureDetail['risk_decision']): FeatureDetail => {
    const d = detail('done')
    return { ...d, feature: { ...d.feature, facets: ['code'], ...over }, risk_decision: decision }
  }
  const low = { risk: 'low' as const, files: ['internal/x/x.go'], dirs: ['internal/x/**'], facets: [], at: '2026-11-26T00:00:00Z' }
  const held = { ...low, risk: 'held' as const, files: ['go.mod'], dirs: ['go.mod'] }
  const show = async (lang: string) => {
    localStorage.setItem('cerne-lang', lang)
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    await screen.findByText('Feature de teste')
  }
  beforeEach(() => {
    vi.mocked(postRiskFeedback).mockClear()
    vi.mocked(putAcceptMode).mockClear()
    acceptGate = 'human'
  })

  // F-0518 crit. 1
  for (const [lang, should, notNeeded] of [
    ['pt-BR', 'Devia ter me chamado', 'Não precisava de mim'],
    ['en', 'Should have asked me', 'Did not need me'],
  ] as const) {
    it(`${lang}: a ação que discorda de cada decisão`, async () => {
      payload = decided({ accepted_via: 'risk' }, low)
      await show(lang)
      expect(screen.getByRole('button', { name: should })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: notNeeded })).toBeNull()
      cleanup()
      payload = decided({ accepted_via: 'merge' }, held)
      await show(lang)
      expect(screen.getByRole('button', { name: notNeeded })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: should })).toBeNull()
    })
  }

  // F-0518 crit. 1
  it('o card aceito à mão não pede resposta nenhuma', async () => {
    payload = decided({ accepted_via: '' }, undefined)
    await show('pt-BR')
    expect(screen.queryByRole('button', { name: 'Devia ter me chamado' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Não precisava de mim' })).toBeNull()
  })

  // F-0518 crit. 5
  it('«Devia ter me chamado» mostra as pastas e as facetas para marcar, com o motivo opcional', async () => {
    payload = decided({ accepted_via: 'risk' }, low)
    await show('pt-BR')
    fireEvent.click(screen.getByRole('button', { name: 'Devia ter me chamado' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'internal/x/**' }))
    fireEvent.change(screen.getByLabelText('Motivo (opcional)'), { target: { value: 'mexeu no parser' } })
    fireEvent.click(screen.getByRole('button', { name: 'Enviar' }))
    await waitFor(() => expect(vi.mocked(postRiskFeedback)).toHaveBeenCalledWith('F-0221', 'should_have_asked', 'mexeu no parser', ['internal/x/**'], []))
  })

  // F-0518 crit. 5
  for (const [lang, added, commit] of [
    ['pt-BR', 'Entrou na lista: internal/x/**', 'lembre de commitar'],
    ['en', 'Added to the list: internal/x/**', 'remember to commit'],
  ] as const) {
    it(`${lang}: o que a resposta apertou foi gravado no .cernerc, a commitar`, async () => {
      payload = decided({ accepted_via: 'risk' }, { ...low, feedback: { answer: 'should_have_asked', at: '2026-11-26T00:00:00Z', added_paths: ['internal/x/**'] } })
      await show(lang)
      const note = screen.getByText((_, el) => el?.tagName === 'P' && (el.textContent ?? '').includes(added))
      expect(note).toHaveTextContent(commit)
    })
  }

  // F-0518 crit. 12
  for (const [lang, question, yes, no] of [
    ['pt-BR', 'Esta entrega precisava de você?', 'Precisava', 'Não precisava'],
    ['en', 'Did this delivery need you?', 'It did', 'It did not'],
  ] as const) {
    it(`${lang}: na calibração, a pergunta no card aceito no merge`, async () => {
      payload = decided({ accepted_via: 'merge' }, { ...held, calibration: true, calibrating: true, would: 'low' })
      await show(lang)
      expect(screen.getByText(question)).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: no }))
      fireEvent.click(screen.getByRole('button', { name: lang === 'en' ? 'Send' : 'Enviar' }))
      await waitFor(() => expect(vi.mocked(postRiskFeedback)).toHaveBeenCalledWith('F-0221', 'not_needed', '', [], []))
      // B-0134: the form gives way to the question once the answer resolves, after the call.
      expect(await screen.findByText(yes)).toBeInTheDocument()
    })
  }

  // F-0518 crit. 12
  it('na calibração, um card ainda não aceito não pergunta', async () => {
    payload = { ...decided({}, { ...held, calibration: true, calibrating: true, would: 'low' }), feature: { ...detail('implemented').feature } }
    await show('en')
    expect(screen.queryByText('Did this delivery need you?')).toBeNull()
  })

  // F-0518 crit. 12
  it('terminada a calibração, o card segurado nela não pergunta mais', async () => {
    payload = decided({ accepted_via: 'merge' }, { ...held, calibration: true, calibrating: false, would: 'low' })
    await show('en')
    expect(screen.queryByText('Did this delivery need you?')).toBeNull()
    expect(screen.queryByRole('button', { name: 'It did' })).toBeNull()
  })

  // F-0518 crit. 14 — impeccable pass: "may pass alone" loosens the gate for
  // this card, so it asks first; the other marks write at once.
  it('pt-BR: Pode passar sozinho pergunta antes de gravar', async () => {
    acceptGate = 'risk'
    payload = detail('in_development')
    await show('pt-BR')
    const select = await screen.findByLabelText('Aceite')
    fireEvent.change(select, { target: { value: 'auto' } })
    expect(vi.mocked(putAcceptMode)).not.toHaveBeenCalled()
    expect(select).toHaveValue('auto')
    const group = screen.getByRole('group', { name: /^Com «Pode passar sozinho», este card dispensa as listas de áreas sensíveis/ })
    fireEvent.click(within(group).getByRole('button', { name: 'Cancelar' }))
    expect(vi.mocked(putAcceptMode)).not.toHaveBeenCalled()
    expect(select).toHaveValue('gate')
    fireEvent.change(select, { target: { value: 'auto' } })
    fireEvent.click(within(screen.getByRole('group', { name: /Pode passar sozinho/ })).getByRole('button', { name: 'Mudar' }))
    await waitFor(() => expect(vi.mocked(putAcceptMode)).toHaveBeenCalledWith('F-0221', 'auto'))
  })

  // F-0518 crit. 14
  for (const [lang, label, human] of [
    ['pt-BR', 'Aceite', 'Pede validação humana'],
    ['en', 'Acceptance', 'Needs human validation'],
  ] as const) {
    it(`${lang}: a marca de aceite na página de um card vivo`, async () => {
      acceptGate = 'risk'
      payload = { ...detail('in_development'), feature: { ...detail('in_development').feature, accept_mode: 'auto' } }
      await show(lang)
      const select = await screen.findByLabelText(label)
      fireEvent.change(select, { target: { value: 'human' } })
      await waitFor(() => expect(vi.mocked(putAcceptMode)).toHaveBeenCalledWith('F-0221', 'human'))
      expect(screen.getByRole('option', { name: human })).toBeInTheDocument()
    })
  }

  // F-0518 crit. 14
  it('fora do gate de risco e sem marca, não há controle de aceite', async () => {
    payload = detail('in_development')
    await show('pt-BR')
    await waitFor(() => expect(screen.queryByLabelText('Aceite')).toBeNull())
  })
})

// F-0521: the page of a card the risk gate held says why, in both languages.
describe('FeaturePage — o motivo da retenção pelo risco (F-0521)', () => {
  const reasons = ['touches a sensitive path: go.mod', "the Gauntlet's last round is a tie, not a win"]
  const held = (state: FeatureState, over: Partial<Feature> = {}): FeatureDetail => {
    const d = detail(state)
    return { ...d, feature: { ...d.feature, held_risk: reasons, ...over } }
  }
  const show = async () => {
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    await screen.findByText('Feature de teste')
  }
  // F-0521 crit. 4
  for (const [lang, ready, done] of [
    ['pt-BR', 'Segurada pelo gate de risco — espera uma pessoa', 'Segurada pelo gate de risco antes do aceite'],
    ['en', 'Held by the risk gate — waits for a person', 'Held by the risk gate before the accept'],
  ] as const) {
    it(`${lang}: o rótulo de implemented e de done, com uma linha por motivo`, async () => {
      localStorage.setItem('cerne-lang', lang)
      payload = held('implemented')
      await show()
      const note = screen.getByText(ready).closest('.feature-held-risk') as HTMLElement
      expect(within(note).getAllByRole('listitem').map((li) => li.textContent)).toEqual(reasons)
      expect(screen.queryByText(done)).toBeNull()
      cleanup()
      payload = held('done')
      await show()
      const noteDone = screen.getByText(done).closest('.feature-held-risk') as HTMLElement
      expect(within(noteDone).getAllByRole('listitem')).toHaveLength(2)
      expect(screen.queryByText(ready)).toBeNull()
    })
  }

  // F-0521 crit. 4: the list sits after the badges and before the F-0518 block.
  it('a lista fica depois dos selos e antes do bloco do dono', async () => {
    localStorage.setItem('cerne-lang', 'pt-BR')
    const decision = { risk: 'held' as const, files: ['go.mod'], dirs: ['go.mod'], facets: [], at: '2026-11-26T00:00:00Z' }
    payload = { ...held('implemented'), risk_decision: decision }
    const { container } = render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    await screen.findByText('Feature de teste')
    const badge = container.querySelector('.badge-held') as HTMLElement
    const list = container.querySelector('.feature-held-risk') as HTMLElement
    expect(badge.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    cleanup()
    payload = { ...held('done'), risk_decision: decision }
    const done = render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    await screen.findByText('Feature de teste')
    const feedback = done.container.querySelector('.risk-feedback') as HTMLElement
    expect(feedback).not.toBeNull()
    const doneList = done.container.querySelector('.feature-held-risk') as HTMLElement
    expect(doneList.compareDocumentPosition(feedback) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  // F-0521 crit. 7
  it('sem held_risk, ou aceito por baixo risco: sem a linha nova', async () => {
    localStorage.setItem('cerne-lang', 'pt-BR')
    payload = detail('implemented')
    await show()
    expect(screen.queryByText(/Segurada pelo gate de risco/)).toBeNull()
    cleanup()
    payload = { ...detail('done'), feature: { ...detail('done').feature, accepted_via: 'risk', accepted_risk: 'low' } }
    await show()
    expect(screen.queryByText(/Segurada pelo gate de risco/)).toBeNull()
    expect(screen.queryByText('Segurada pelo risco')).toBeNull()
  })

  // F-0521 crit. 6: the complete from the button; the card the page reloads
  // brings the reasons, with no browser reload.
  it('o complete pelo botão: o motivo aparece com a resposta, sem recarregar', async () => {
    localStorage.setItem('cerne-lang', 'pt-BR')
    payload = detail('in_development')
    await show()
    expect(screen.queryByText(/Segurada pelo gate de risco/)).toBeNull()
    vi.mocked(postTransition).mockImplementationOnce(async () => {
      payload = held('implemented')
      return { ok: true, data: { id: 'F-0221', from: 'in_development', to: 'implemented' } }
    })
    fireEvent.click(await screen.findByRole('button', { name: 'Concluir' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Confirmar conclusão' }))
    expect(await screen.findByText('Segurada pelo gate de risco — espera uma pessoa')).toBeInTheDocument()
    expect(screen.getByText(reasons[0])).toBeInTheDocument()
  })
})

// F-0554 crit. 6: uma entrega em mais de um PR liga todos os PRs e commits na
// página da feature; um card gravado antes das listas liga os campos únicos.
describe('FeaturePage — entrega em mais de um PR (F-0554)', () => {
  const c1 = 'https://github.com/o/r/commit/aaaaaaa'
  const c2 = 'https://github.com/o/r/commit/bbbbbbb'
  const p1 = 'https://github.com/o/r/pull/11'
  const p2 = 'https://github.com/o/r/pull/13'
  const delivered = (over: Partial<Feature>): FeatureDetail => {
    const d = detail('implemented')
    return { ...d, feature: { ...d.feature, ...over } }
  }
  const hrefs = () =>
    Array.from(document.querySelectorAll('.feature-delivery a')).map((a) => a.getAttribute('href'))

  it('dois PRs e dois commits viram quatro links', async () => {
    payload = delivered({
      delivery_commit_urls: [c1, c2],
      delivery_mr_urls: [p1, p2],
      delivery_commit_url: c2,
      delivery_mr_url: p2,
    })
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    expect(hrefs()).toEqual([c1, c2, p1, p2])
  })

  it('feature antiga, só com os campos únicos, vira dois links', async () => {
    payload = delivered({ delivery_commit_url: c1, delivery_mr_url: p1 })
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    expect(hrefs()).toEqual([c1, p1])
  })
})

// F-0612: o ajuste de uma entrega volta o mesmo cartão aos agentes.
describe('FeaturePage ajuste da entrega (F-0612)', () => {
  const withDocs = (state: FeatureState): FeatureDetail => ({
    ...detail(state),
    docs: { spec: '---\ncerne_id: F-0221\n---\n\n# T\n\nSpec entregue.\n', plan: '', result: '' },
    docs_real: { spec: true, plan: false, result: false },
  })
  const startEdit = async () => {
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Editar' }))
    fireEvent.change(await findDocBox(), { target: { value: 'Spec nova.' } })
    return screen.getByRole('button', { name: 'Salvar' })
  }

  it('salvar numa Pronta pergunta e manda a razão digitada', async () => { // F-0612 crit. 3
    payload = withDocs('implemented')
    vi.mocked(saveFeatureDoc).mockClear()
    const prompt = vi.spyOn(window, 'prompt').mockReturnValue('  faltou o botão ')
    fireEvent.click(await startEdit())
    await waitFor(() => expect(saveFeatureDoc).toHaveBeenCalled())
    expect(prompt).toHaveBeenCalledTimes(1)
    expect(vi.mocked(saveFeatureDoc).mock.calls[0][4]).toBe('faltou o botão')
    prompt.mockRestore()
  })

  it('razão vazia grava o texto padrão; cancelar não chama a API', async () => { // F-0612 crit. 3
    payload = withDocs('implemented')
    vi.mocked(saveFeatureDoc).mockClear()
    const prompt = vi.spyOn(window, 'prompt').mockReturnValueOnce('')
    const save = await startEdit()
    fireEvent.click(save)
    await waitFor(() => expect(saveFeatureDoc).toHaveBeenCalledTimes(1))
    expect(vi.mocked(saveFeatureDoc).mock.calls[0][4]).toBe('spec ajustada após a entrega')

    vi.mocked(saveFeatureDoc).mockClear()
    cleanup()
    prompt.mockReturnValueOnce(null)
    fireEvent.click(await startEdit())
    expect(prompt).toHaveBeenCalledTimes(2)
    expect(saveFeatureDoc).not.toHaveBeenCalled()
    prompt.mockRestore()
  })

  it('numa feature em desenvolvimento o salvar não pergunta', async () => { // F-0612 crit. 3
    payload = withDocs('in_development')
    vi.mocked(saveFeatureDoc).mockClear()
    const prompt = vi.spyOn(window, 'prompt')
    fireEvent.click(await startEdit())
    await waitFor(() => expect(saveFeatureDoc).toHaveBeenCalled())
    expect(prompt).not.toHaveBeenCalled()
    expect(vi.mocked(saveFeatureDoc).mock.calls[0][4]).toBeUndefined()
    prompt.mockRestore()
  })

  it.each(['done', 'rejected', 'superseded'] as const)('%s: sem botão Editar', async (state) => { // F-0612 crit. 8
    payload = withDocs(state)
    render(<FeaturePage id="F-0221" />)
    await screen.findByText(/Spec entregue/)
    expect(screen.queryByRole('button', { name: 'Editar' })).toBeNull()
  })

  it('devolvida: mostra a razão e o comando da spec entregue', async () => { // F-0612 crit. 5
    payload = { ...withDocs('in_development'), sent_back: { reason: 'faltou o botão', rev: 2 } }
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText(/Devolvida após a entrega: faltou o botão/)).toBeInTheDocument()
    expect(screen.getByText(/cerne show F-0221 --doc spec --rev 2/)).toBeInTheDocument()
  })

  it('de volta em Pronta com a spec mudada: mostra o delta', async () => { // F-0612 crit. 6
    payload = { ...withDocs('implemented'), delivery_delta: { delivered: 'linha velha', current: 'linha nova', rev: 1 } }
    render(<FeaturePage id="F-0221" />)
    expect(await screen.findByText(/A spec mudou desde a entrega anterior \(revisão 1\)/)).toBeInTheDocument()
    expect(screen.getByText('- linha velha')).toBeInTheDocument()
    expect(screen.getByText('+ linha nova')).toBeInTheDocument()
  })
})

// F-0613: selecting an excerpt of the document opens a box that sends the
// change request to the card's most recent agent session.
describe('FeaturePage caixa de pedido no trecho (F-0613)', () => {
  const session = (id: string, title: string, last: string): AgentSession => ({
    session: id,
    harness: 'claude-code',
    roles: [{ kind: 'spec', at: last }],
    info: { title, last, found: true },
  })
  const older = session('aaaaaaaa-0000', 'Sessão antiga', '2026-12-01T10:00:00Z')
  const newer = session('bbbbbbbb-0000', 'Sessão nova', '2026-12-13T10:00:00Z')

  const withSpec = (spec: string) => {
    payload = { ...detail('approved'), docs: { spec, plan: '', result: '' }, docs_real: { spec: true, plan: false, result: false } }
  }
  const select = (start: Node, so: number, end: Node, eo: number) => {
    const range = document.createRange()
    range.setStart(start, so)
    range.setEnd(end, eo)
    const sel = window.getSelection()!
    sel.removeAllRanges()
    sel.addRange(range)
    fireEvent.mouseUp(start.parentElement!)
  }
  const ask = (text: string) => {
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: text } })
    fireEvent.keyDown(screen.getByPlaceholderText(/ajustar/i), { key: 'Enter' })
  }

  const writeText = vi.fn<(text: string) => Promise<void>>()
  const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
  beforeEach(() => {
    window.getSelection()?.removeAllRanges()
    writeText.mockReset()
    writeText.mockResolvedValue()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    vi.mocked(fetchFeatureAgents).mockClear()
    vi.mocked(fetchFeatureAgents).mockImplementation(async () => ({ sessions: [older, newer] }))
  })
  afterEach(() => {
    vi.mocked(fetchFeatureAgents).mockImplementation(async () => ({ sessions: [] }))
    if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
    else delete (navigator as { clipboard?: unknown }).clipboard
  })

  // F-0769 crit. 7
  it('F-0769 crit. 7: com sessão no card, o pedido é copiado e a caixa diz que é para colar no agente', async () => {
    withSpec('Corpo da spec.')
    render(<FeaturePage id="F-0221" />)
    const p = await screen.findByText('Corpo da spec.')
    await screen.findByText('Sessão nova', { selector: 'strong' })
    select(p.firstChild!, 0, p.firstChild!, 13)
    expect(screen.getByRole('dialog')).toHaveTextContent(/cole no agente/i)
    expect(screen.queryByRole('button', { name: 'Enviar' })).not.toBeInTheDocument()
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'dividir em dois' } })
    fireEvent.click(screen.getByRole('button', { name: 'Copiar' }))
    await waitFor(() =>
      expect(writeText).toHaveBeenCalledWith(
        'Change request on F-0221 (spec)\nExcerpt: "Corpo da spec"\nRequest: dividir em dois',
      ),
    )
    // The outcome shows where the person is: the form gives way to it, and a
    // press outside closes it.
    await waitFor(() => expect(screen.queryByPlaceholderText(/ajustar/i)).not.toBeInTheDocument())
    expect(screen.getByRole('dialog')).toHaveTextContent(/Pedido copiado/)
    fireEvent.mouseDown(document.body)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  // F-0769 crit. 7
  it('F-0769 crit. 7: com a cópia falhando, a caixa fica aberta com o texto e o erro', async () => {
    writeText.mockRejectedValue(new Error('cópia recusada'))
    withSpec('Corpo da spec.')
    render(<FeaturePage id="F-0221" />)
    const p = await screen.findByText('Corpo da spec.')
    select(p.firstChild!, 0, p.firstChild!, 13)
    ask('dividir')
    expect(await screen.findByRole('alert')).toHaveTextContent('cópia recusada')
    expect(screen.getByPlaceholderText(/ajustar/i)).toHaveValue('dividir')
  })

  // F-0613 crit. 5
  it('Esc fecha a caixa sem copiar', async () => {
    withSpec('Corpo da spec.')
    render(<FeaturePage id="F-0221" />)
    const p = await screen.findByText('Corpo da spec.')
    select(p.firstChild!, 0, p.firstChild!, 13)
    fireEvent.change(screen.getByPlaceholderText(/ajustar/i), { target: { value: 'dividir' } })
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(writeText).not.toHaveBeenCalled()
  })

  // F-0613 crit. 6
  it('trecho que atravessa negrito e código chega sem markup, e trecho longo é elidido no meio', async () => {
    withSpec('Texto com **negrito** e `código` aqui.\n\nINICIO' + 'x'.repeat(600) + 'FIM')
    const { container } = render(<FeaturePage id="F-0221" />)
    await screen.findByText('negrito')
    await screen.findByText('Sessão nova', { selector: 'strong' })
    const first = container.querySelector('.doc p')!
    select(first.firstChild!, 0, first.lastChild!, 5)
    ask('ok')
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1))
    expect(writeText.mock.calls[0][0]).toContain('\nExcerpt: "Texto com negrito e código aqui"\n')
    // B-0134: nothing dismisses the box while the copy is in flight; press outside once its outcome shows.
    await waitFor(() => expect(screen.queryByPlaceholderText(/ajustar/i)).not.toBeInTheDocument())
    fireEvent.mouseDown(document.body)
    const long = container.querySelectorAll('.doc p')[1]
    select(long.firstChild!, 0, long.firstChild!, long.textContent!.length)
    ask('ok')
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(2))
    const quoted = writeText.mock.calls[1][0].split('\n')[1]
    expect(quoted).toMatch(/^Excerpt: "INICIOx* … x*FIM"$/)
    expect(quoted.length).toBeLessThanOrEqual(280 + 'Excerpt: ""'.length)
  })

  // F-0613 crit. 7
  it('no modo Editar e no campo de um [ESCLARECER] a seleção não abre a caixa', async () => {
    withSpec('Texto [ESCLARECER: qual formato?] fim.')
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('button', { name: /qual formato\?/ })
    // The agents load re-renders the document, and a re-render remounts the
    // chip (Markdown's inline `a` renderer): open it once the load landed.
    await waitFor(() => expect(fetchFeatureAgents).toHaveBeenCalled())
    await new Promise((r) => setTimeout(r, 0))
    fireEvent.click(screen.getByRole('button', { name: /qual formato\?/ }))
    const answer = screen.getByPlaceholderText('Escreva a resposta…') as HTMLTextAreaElement
    fireEvent.change(answer, { target: { value: 'tabela de saída' } })
    answer.focus()
    answer.setSelectionRange(0, 6)
    fireEvent.mouseUp(answer)
    expect(screen.queryByPlaceholderText(/ajustar/i)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Editar' }))
    const ta = document.querySelector('.doc-textarea') as HTMLTextAreaElement
    ta.focus()
    ta.setSelectionRange(0, 5)
    fireEvent.mouseUp(ta)
    expect(screen.queryByPlaceholderText(/ajustar/i)).not.toBeInTheDocument()
  })
})

// B-0128: um clique que chega antes de o React rodar os efeitos da montagem do
// painel de ações não pode ser desfeito por eles. O observador clica no mesmo
// instante em que o botão entra no DOM, antes dos efeitos passivos, que é o
// momento em que a CI carregada derrubava os testes F-0262 e F-0498.
describe('FeaturePage: clique logo depois de montar a ação (B-0128)', () => {
  it('o formulário aberto pelo primeiro clique continua aberto', async () => {
    payload = detail('in_development')
    const clicked = new Promise<void>((resolve) => {
      const obs = new MutationObserver(() => {
        const b = screen.queryByRole('button', { name: 'Reverter' })
        if (!b) return
        obs.disconnect()
        fireEvent.click(b)
        resolve()
      })
      obs.observe(document.body, { subtree: true, childList: true })
    })
    render(<FeaturePage id="F-0221" />)
    await clicked
    expect(await screen.findByText('Confirmar reverter')).toBeInTheDocument()
  })
})

// F-0674: a página do card aprovado já planejado escreve na tela quem o segura.
describe('FeaturePage: marca do card aprovado já planejado (F-0674)', () => {
  const work: ActiveWorkItem = {
    id: 'W-1204',
    actor: 'm-9994a981',
    session: 'fedd3bd2',
    last_signal: new Date(Date.now() - 3 * 3600_000).toISOString(),
  }
  const open = (lang: 'pt-BR' | 'en', state: FeatureState, active?: ActiveWorkItem[]) => {
    localStorage.setItem('cerne-lang', lang)
    payload = { ...detail(state), ...(active ? { active_work: active } : {}) }
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
  }

  // F-0674 crit. 13, 15
  it('mostra no cabeçalho a marca com W-, ator, sessão e sinal escritos (pt-BR)', async () => {
    open('pt-BR', 'approved', [work])
    const mark = await waitFor(() => {
      const el = document.querySelector('.feature-meta .badge-planned')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    expect(mark).toHaveTextContent('Planejado por agente')
    // A mesma bolinha do kanban abre o rótulo: a página é a legenda do símbolo.
    expect(mark.firstElementChild).toHaveClass('planned-glyph')
    expect(mark.firstElementChild).toHaveAttribute('aria-hidden', 'true')
    const meta = document.querySelector('.feature-meta') as HTMLElement
    for (const want of ['W-1204', 'm-9994a981', 'fedd3bd2', 'último sinal há 3 horas']) {
      expect(meta).toHaveTextContent(want)
    }
  })

  // F-0674 crit. 13, 15
  it('mostra os mesmos dados em inglês', async () => {
    open('en', 'approved', [work])
    await waitFor(() => expect(document.querySelector('.feature-meta .badge-planned')).toBeInTheDocument())
    const meta = document.querySelector('.feature-meta') as HTMLElement
    expect(meta).toHaveTextContent('Planned by an agent')
    expect(meta).toHaveTextContent('last signal 3 hours ago')
  })

  // B-0159
  it.each([
    ['pt-BR', 'Um agente vai implementar', 'Planejado'],
    ['en', 'An agent will implement it', 'Planned'],
  ] as const)('sem plano, a página não diz que o card foi planejado (%s)', async (lang, want, never) => {
    open(lang, 'approved', [{ ...work, no_plan: true }])
    const mark = await waitFor(() => {
      const el = document.querySelector('.feature-meta .badge-planned')
      expect(el).toBeInTheDocument()
      return el as HTMLElement
    })
    expect(mark).toHaveTextContent(want)
    expect(mark).not.toHaveTextContent(never)
  })

  // F-0674 crit. 14
  it('sem W- ativo, ou fora de aprovada, o cabeçalho fica como hoje', async () => {
    open('pt-BR', 'approved', [])
    await waitFor(() => expect(document.querySelector('.feature-meta')).toBeInTheDocument())
    expect(document.querySelector('.badge-planned')).toBeNull()
    cleanup()
    open('pt-BR', 'in_development', [work])
    await waitFor(() => expect(document.querySelector('.feature-meta')).toBeInTheDocument())
    expect(document.querySelector('.badge-planned')).toBeNull()
  })

  // B-0140; F-0811 crit. 9: o relógio toma o lugar do rótulo "Aguardando agente".
  it('com a passagem pendente, o relógio fica no lugar do rótulo e a passagem é um link', async () => {
    const at = new Date(Date.now() - 17 * 3600_000).toISOString()
    payload = {
      ...detail('approved'),
      active_work: [{ id: 'W-1192', actor: 'agent:m-9994a981', handoff: { id: 'HO-0034', at, next: 'implementar F-0659' } }],
      pending_handoff: { id: 'HO-0034', at, next: 'implementar F-0659' },
    }
    render(<FeaturePage id="F-0221" />)
    const link = await screen.findByRole('link', { name: 'HO-0034' })
    expect(link).toHaveAttribute('href', '#/handoffs/HO-0034')
    const note = document.querySelector('.feature-wait') as HTMLElement
    expect(note.querySelector('svg')).toBeInTheDocument()
    expect(note).toHaveTextContent('passagem HO-0034 de agent:m-9994a981 há 17 horas, ninguém pegou ainda')
    expect(note).toHaveTextContent('Próximo passo: implementar F-0659')
    expect(document.querySelector('.badge-planned')).toBeNull()
    expect(screen.queryByText('Aguardando agente')).toBeNull()
  })
})

// F-0811 crit. 9, 10: a página escreve a espera sem clique.
describe('FeaturePage: a espera por extenso (F-0811)', () => {
  const at = new Date(Date.now() - 3 * 3600_000).toISOString()

  it.each([
    ['pt-BR', ['Em espera: esperar o piloto', 'data alvo 1 de jan. de 2000 · a data passou', 'posta por henrique · há 3 horas']],
    ['en', ['On hold: esperar o piloto', 'target date Jan 1, 2000 · the date has passed', 'set by henrique · 3 hours ago']],
  ] as const)('escreve a marca (%s), sem o selo repetido', async (lang, wants) => {
    localStorage.setItem('cerne-lang', lang)
    localStorage.setItem(DATE_LOCALE_KEY, lang === 'en' ? 'en-US' : lang)
    payload = {
      ...detail('in_development'),
      hold_mark: { reason: 'esperar o piloto', until: '2000-01-01', by: 'henrique', for: 'person', at },
      pending_handoff: { id: 'HO-0061', at, next: 'medir' },
    }
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    await screen.findByRole('link', { name: 'HO-0061' })
    const note = document.querySelector('.feature-wait') as HTMLElement
    for (const want of wants) expect(note).toHaveTextContent(want)
    expect(note.querySelector('svg')).toBeInTheDocument()
    expect(document.querySelector('.feature-meta .badge[title]')).toBeNull()
  })

  // F-0827 crit. 3, 4: a fila com a bolinha e o texto do kanban; com a marca, o relógio.
  it.each([
    ['pt-BR', false, 'na fila da passagem HO-0061, feita há 3 horas, ninguém pegou ainda', 'Próximo passo da fila: medir'],
    ['en', false, 'in the queue of handoff HO-0061, made 3 hours ago, nobody has taken it yet', "The queue's next step: medir"],
    ['pt-BR', true, 'Próximo passo: medir', 'passagem HO-0061 de agent:m-1 há 3 horas, ninguém pegou ainda'],
  ] as const)('F-0827: escreve a fila da passagem (%s, com marca: %s)', async (lang, marked, first, then) => {
    localStorage.setItem('cerne-lang', lang)
    payload = {
      ...detail('approved'),
      active_work: [{ id: 'W-1192', actor: 'agent:m-1', handoff: { id: 'HO-0061', at, next: 'medir' } }],
      hold_mark: marked ? { reason: 'esperar o piloto', by: 'henrique', for: 'person', at } : undefined,
      pending_handoff: { id: 'HO-0061', at, next: 'medir', queue: true },
    }
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    expect(await screen.findByRole('link', { name: 'HO-0061' })).toHaveAttribute('href', '#/handoffs/HO-0061')
    const note = document.querySelector('.feature-wait') as HTMLElement
    const lines = [...note.querySelectorAll('p')].map((p) => p.textContent)
    expect(lines.slice(-2)).toEqual([first, then])
    expect(note.querySelectorAll('.planned-glyph')).toHaveLength(marked ? 0 : 1)
    expect(note.querySelectorAll('svg.clock')).toHaveLength(marked ? 1 : 0)
  })

  it('não escreve nada no card que não espera', async () => {
    payload = detail('approved')
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('heading', { level: 1 })
    expect(document.querySelector('.feature-wait')).toBeNull()
  })
})

describe('FeaturePage diagrams in the documents (F-0761)', () => {
  // F-0761 crit. 6
  it('does not keep the diagram of one tab of a concluded card on another', async () => {
    renderMermaid.mockReset()
    renderMermaid.mockResolvedValueOnce({ id: 'm1', svg: '<svg data-testid="diagram"></svg>' })
    renderMermaid.mockReturnValue(new Promise(() => {}))
    const block = (name: string) => '```mermaid\ngraph TD\n  ' + name + '\n```'
    payload = detail('done')
    payload.docs = { spec: block('spec'), plan: block('plan'), result: block('result') }
    payload.docs_real = { spec: true, plan: true, result: true }
    render(<FeaturePage id="F-0221" />)
    await screen.findByTestId('diagram')

    fireEvent.click(screen.getByRole('button', { name: /^Plano/ }))
    expect(screen.queryByTestId('diagram')).not.toBeInTheDocument()
    expect(document.querySelector('article.doc pre')).toHaveTextContent('plan')
  })
})

// F-0789 crit. 9: o selo da conferência no cabeçalho, nos dois idiomas.
describe('FeaturePage — selo da conferência independente (F-0789)', () => {
  for (const [lang, label] of [
    ['pt-BR', 'Aprovada por conferência'],
    ['en', 'Approved by a check'],
  ] as const) {
    it(`${lang}: o selo, sem o da aprovação automática`, async () => {
      localStorage.setItem('cerne-lang', lang)
      const d = detail('approved')
      payload = { ...d, feature: { ...d.feature, approved_via: 'check' } }
      render(
        <I18nProvider>
          <FeaturePage id="F-0221" />
        </I18nProvider>,
      )
      await screen.findByText('Feature de teste')
      expect(screen.getByText(label)).toHaveClass('badge')
      expect(screen.getByText(label)).not.toHaveClass('badge-auto')
    })
  }
})

// F-0789: o relatório da conferência é leitura, não diagrama.
describe('FeaturePage — relatório da conferência (F-0789)', () => {
  it('fica numa seção própria e abre para ler, fora dos diagramas', async () => {
    localStorage.setItem('cerne-lang', 'pt-BR')
    const name = 'bug-check-20261229T065604.593Z.md'
    vi.mocked(fetchArtifactText).mockResolvedValueOnce(
      '---\nchecked_at: 2026-12-29T06:56:04Z\nverdict: unsure\nsource: spec F-0001 critério 2\ndigest: abc\n---\n\nNão reproduzi.\n',
    )
    payload = {
      ...detail('candidate'),
      artifacts: [
        { name, path: `content/artifacts/F-0221/${name}` },
        { name: 'fluxo.mmd', path: 'content/artifacts/F-0221/fluxo.mmd' },
      ],
    }
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    const section = (await screen.findByRole('heading', { name: 'Conferência independente' })).closest('section')!
    fireEvent.click(within(section).getByRole('button'))
    expect(await screen.findByText('Veredito: sem certeza. Fonte: spec F-0001 critério 2')).toBeInTheDocument()
    expect(screen.getByRole('dialog', { name })).toHaveTextContent('Não reproduzi.')
    const diagrams = screen.getByRole('heading', { name: 'Diagramas' }).closest('section')!
    expect(diagrams).toHaveTextContent('fluxo.mmd')
    expect(diagrams).not.toHaveTextContent('bug-check')
  })

  it('sem fonte gravada, mostra só o veredito', async () => {
    localStorage.setItem('cerne-lang', 'en')
    const name = 'bug-check-20261229T065604.593Z.md'
    vi.mocked(fetchArtifactText).mockResolvedValueOnce(
      '---\nchecked_at: 2026-12-29T06:56:04Z\nverdict: not-a-bug\nsource: \ndigest: abc\n---\n\nBy design.\n',
    )
    payload = { ...detail('rejected'), artifacts: [{ name, path: `content/artifacts/F-0221/${name}` }] }
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    const section = (await screen.findByRole('heading', { name: 'Independent check' })).closest('section')!
    fireEvent.click(within(section).getByRole('button'))
    expect(await screen.findByText('Verdict: not a bug.')).toBeInTheDocument()
  })

  // F-0802 crit. 8
  it.each([
    ['pt-BR', 'second_vote', 'Reprovado por uma conferência: quem registrou o bug pede um segundo voto a outro agente.'],
    ['pt-BR', 'reject', 'Reprovado: o agente que registrou o bug rejeita o card.'],
    ['pt-BR', 'person', 'Conferência sem conclusão: uma pessoa aprova ou rejeita o card.'],
    ['en', 'second_vote', 'Refuted by one check: whoever registered the bug asks another agent for a second vote.'],
    ['en', 'reject', 'Refuted: the agent that registered the bug rejects the card.'],
    ['en', 'person', 'Inconclusive check: a person approves or rejects the card.'],
  ] as const)('%s: diz a situação %s e quem age', async (lang, situation, line) => {
    localStorage.setItem('cerne-lang', lang)
    const name = 'bug-check-20261229T065604.593Z.md'
    payload = { ...detail('candidate'), bug_vote: situation, artifacts: [{ name, path: `content/artifacts/F-0221/${name}` }] }
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    const heading = lang === 'en' ? 'Independent check' : 'Conferência independente'
    const section = (await screen.findByRole('heading', { name: heading })).closest('section')!
    expect(within(section).getByText(line)).toBeInTheDocument()
  })

  it('sem situação, a seção fica como está', async () => {
    localStorage.setItem('cerne-lang', 'pt-BR')
    const name = 'bug-check-20261229T065604.593Z.md'
    payload = { ...detail('candidate'), artifacts: [{ name, path: `content/artifacts/F-0221/${name}` }] }
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    const section = (await screen.findByRole('heading', { name: 'Conferência independente' })).closest('section')!
    expect(section.querySelector('p')).toBeNull()
  })

  it('sem conferência, não há seção', async () => {
    localStorage.setItem('cerne-lang', 'pt-BR')
    payload = detail('candidate')
    render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    await screen.findByText('Feature de teste')
    expect(screen.queryByRole('heading', { name: 'Conferência independente' })).toBeNull()
  })
})

// F-0785 crit. 8
describe('F-0785: a revisão da spec no painel de aprovação', () => {
  const at = '2026-12-28T18:02:00Z'
  const show = async (extra: Partial<FeatureDetail>) => {
    payload = { ...detail('candidate'), ...extra }
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('heading', { name: 'Aprovação' })
    return document.querySelector('.approval') as HTMLElement
  }

  it.each([
    ['none', {}, /nenhuma rodada gravada.*cerne spec review F-0221.*cerne guide "spec review"/],
    ['same', { at, verdict: 'approve' }, /rodada de .+, veredito: aprova; o texto é o mesmo/],
    ['changed', { at, verdict: 'request-changes' }, /veredito: pede mudanças; a spec mudou depois dela/],
    ['same', { at, screen: true }, /pelos críticos da tela, sem veredito; o texto é o mesmo/],
    ['unknown', { screen: true }, /rodada sem data pelos críticos da tela, sem veredito; não dá para saber se o texto mudou/],
  ] as const)('estado %s mostra a linha, sem barra nenhuma', async (state, rest, line) => {
    const panel = await show({ spec_review: { state, ...rest } })
    expect(panel.querySelector('.spec-review')).toHaveTextContent(line)
    // a command is code, so the card id never breaks in two lines
    if (state === 'none') expect(panel.querySelector('.spec-review code')).toHaveTextContent('cerne spec review F-0221')
  })

  it('a linha aparece junto da barra e rotula o impedimento', async () => {
    const panel = await show({
      spec_review: { state: 'none' },
      bar: 'Barra: x',
      approve_readiness: [{ code: 'spec-unreviewed', message: 'no spec review recorded', hard: false }],
    })
    expect(panel.querySelector('.spec-review')).toBeInTheDocument()
    expect(panel).toHaveTextContent('Nenhuma rodada do crítico aprova o texto atual da spec')
  })

  it('a lista de rodadas traz as do agente com data, veredito e marca', async () => {
    await show({
      spec_review: { state: 'changed', at, verdict: 'request-changes' },
      roast_rounds: [
        { name: 'spec-review-1.md', at, spec_changed: true, verdict: 'request-changes' },
        { name: 'roast-1.md', at, spec_changed: false },
      ],
    })
    const agent = screen.getByTitle('spec-review-1.md').closest('li') as HTMLElement
    expect(agent).toHaveTextContent('pede mudanças')
    expect(agent).toHaveTextContent('Spec mudou depois desta rodada')
    expect(screen.getByTitle('roast-1.md').closest('li')).toHaveTextContent('sem veredito')
  })
})

// F-0812: the agent level shows next to the state, in the screen's language.
describe('FeaturePage agent level badge (F-0812)', () => {
  afterEach(() => localStorage.removeItem('cerne-lang'))

  // F-0812 crit. 1, 2
  it.each<[string, 'leve' | 'padrão' | 'avançado', string]>([
    ['pt-BR', 'leve', 'Nível do agente: leve'],
    ['pt-BR', 'padrão', 'Nível do agente: padrão'],
    ['pt-BR', 'avançado', 'Nível do agente: avançado'],
    ['en', 'leve', 'Agent level: light'],
    ['en', 'padrão', 'Agent level: standard'],
    ['en', 'avançado', 'Agent level: advanced'],
  ])('%s, %s: right after the state, on any tab', async (lang, level, text) => {
    localStorage.setItem('cerne-lang', lang)
    payload = { ...detail('implemented'), level }
    const { container } = render(
      <I18nProvider>
        <FeaturePage id="F-0221" />
      </I18nProvider>,
    )
    const badge = await screen.findByText(text)
    expect(badge).toHaveClass('badge')
    expect(badge.previousElementSibling).toHaveClass('feature-state')
    const tabs = container.querySelectorAll('button.tab')
    expect(tabs).toHaveLength(3)
    for (const tab of tabs) {
      fireEvent.click(tab)
      expect(screen.getByText(text)).toBeInTheDocument()
    }
  })

  // F-0812 crit. 3
  it('no level: no badge', async () => {
    payload = detail('candidate')
    render(<FeaturePage id="F-0221" />)
    await screen.findByText('Feature de teste')
    expect(screen.queryByText(/Nível do agente/)).not.toBeInTheDocument()
  })
})

// F-0810 crit. 5: a marca de espera na página do card, lida de on_hold.
describe('FeaturePage hold mark (F-0810)', () => {
  for (const [on_hold, words] of [
    ['marked', 'Em espera'],
    ['unsaid', 'Aguarda liberação'],
  ] as const) {
    it(`mostra "${words}" no card ${on_hold}`, async () => {
      payload = { ...detail('candidate'), on_hold }
      render(<FeaturePage id="F-0221" />)
      expect(await screen.findByText(words)).toBeInTheDocument()
    })
  }

  it('não mostra marca quando o servidor não diz que o card espera', async () => {
    payload = detail('candidate')
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('heading', { level: 1 })
    expect(screen.queryByText(/Em espera|Aguarda liberação/)).toBeNull()
  })
})

describe('FeaturePage hold button (F-0810)', () => {
  it('libera o card em espera e diz que a revisão aprovou, depois de o botão sumir', async () => {
    payload = { ...detail('candidate'), on_hold: 'unsaid' }
    vi.mocked(putHold).mockImplementationOnce(async () => {
      payload = detail('approved')
      return { approved: true }
    })
    render(<FeaturePage id="F-0221" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Liberar F-0221' }))
    expect(await screen.findByText('F-0221 liberado e aprovado pela revisão da spec.')).toBeInTheDocument()
    expect(putHold).toHaveBeenCalledWith('F-0221', false)
    // F-0811: approved keeps the control; what is gone is the release.
    await waitFor(() => expect(screen.queryByRole('button', { name: /Liberar/ })).toBeNull())
  })

  it('segura o candidato liberado e mostra a recusa', async () => {
    payload = detail('candidate')
    vi.mocked(putHold).mockRejectedValueOnce(new Error('hold refused: no'))
    render(<FeaturePage id="F-0221" />)
    // Mora no painel Ações, com as outras escolhas sobre o candidato.
    const panel = (await screen.findByRole('heading', { name: 'Ações' })).closest('section') as HTMLElement
    fireEvent.click(within(panel).getByRole('button', { name: 'Pôr em espera F-0221' }))
    expect(await within(panel).findByText('hold refused: no')).toHaveAttribute('role', 'alert')
    expect(putHold).toHaveBeenCalledWith('F-0221', true)
  })

  // F-0811 crit. 9: fora de candidato o controle vale em approved e
  // in_development; num card entregue, não.
  it('não oferece o controle num card entregue', async () => {
    payload = detail('done')
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('heading', { level: 1 })
    expect(screen.queryByRole('button', { name: /Liberar|em espera/ })).toBeNull()
    expect(screen.queryByLabelText('Motivo da espera')).toBeNull()
  })
})

// F-0811 crit. 4, 9: o motivo e a data, escritos na página.
describe('FeaturePage: motivo e data da espera (F-0811)', () => {
  const stored = { reason: 'esperar o piloto', until: '2000-01-01', by: 'henrique', for: 'person' as const, at: '2026-12-01T00:00:00Z' }
  const reason = () => screen.getByLabelText('Motivo da espera') as HTMLTextAreaElement
  const until = () => screen.getByLabelText('Data alvo (opcional)') as HTMLInputElement
  const open = async (p: FeatureDetail) => {
    vi.mocked(putHold).mockClear()
    payload = p
    render(<FeaturePage id="F-0221" />)
    await screen.findByRole('heading', { name: 'Ações' })
  }

  it.each(['candidate', 'approved', 'in_development'] as const)('marca com motivo e data em %s', async (state) => {
    await open(detail(state))
    expect(reason()).toHaveAttribute('maxlength', '500')
    expect(until()).toHaveAttribute('type', 'date')
    fireEvent.change(reason(), { target: { value: 'versão nova' } })
    fireEvent.change(until(), { target: { value: '2027-02-09' } })
    fireEvent.click(screen.getByRole('button', { name: 'Pôr em espera F-0221' }))
    expect(putHold).toHaveBeenCalledWith('F-0221', true, { reason: 'versão nova', until: '2027-02-09' })
  })

  it('oferece o controle à task', async () => {
    const p = detail('in_development')
    p.feature = { ...p.feature, id: 'T-0001' }
    vi.mocked(putHold).mockClear()
    payload = p
    render(<FeaturePage id="T-0001" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Pôr em espera T-0001' }))
    expect(putHold).toHaveBeenCalledWith('T-0001', true)
  })

  it('corrigir só o motivo de uma espera vencida manda só o motivo', async () => {
    await open({ ...detail('approved'), hold_mark: stored })
    expect(reason()).toHaveValue('esperar o piloto')
    expect(until()).toHaveValue('2000-01-01')
    fireEvent.change(reason(), { target: { value: 'esperar mais um pouco' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar espera F-0221' }))
    expect(putHold).toHaveBeenCalledWith('F-0221', true, { reason: 'esperar mais um pouco' })
  })

  it('apagar a data manda a data vazia', async () => {
    await open({ ...detail('approved'), hold_mark: stored })
    fireEvent.change(until(), { target: { value: '' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar espera F-0221' }))
    expect(putHold).toHaveBeenCalledWith('F-0221', true, { until: '' })
  })

  it('uma data incompleta não apaga a guardada', async () => {
    await open({ ...detail('approved'), hold_mark: stored })
    // O jsdom não calcula badInput: o navegador o liga com a data pela metade.
    fireEvent.change(until(), { target: { value: '' } })
    Object.defineProperty(until(), 'validity', { value: { badInput: true } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar espera F-0221' }))
    expect(putHold).not.toHaveBeenCalled()
    expect(screen.getByRole('alert')).toHaveTextContent('data incompleta')
  })

  it('uma data nova já passada é recusada no idioma da tela, e o texto digitado fica', async () => {
    await open(detail('approved'))
    fireEvent.change(reason(), { target: { value: 'meu texto' } })
    fireEvent.change(until(), { target: { value: '2000-01-01' } })
    fireEvent.click(screen.getByRole('button', { name: 'Pôr em espera F-0221' }))
    expect(putHold).not.toHaveBeenCalled()
    expect(screen.getByRole('alert')).toHaveTextContent('A data já passou: escolha hoje ou um dia depois.')
    expect(reason()).toHaveValue('meu texto')
  })

  it('mostra a recusa junto do controle e o texto digitado fica', async () => {
    await open(detail('approved'))
    vi.mocked(putHold).mockRejectedValueOnce(new Error('hold refused: no'))
    fireEvent.change(reason(), { target: { value: 'meu texto' } })
    fireEvent.change(until(), { target: { value: '2999-01-01' } })
    fireEvent.click(screen.getByRole('button', { name: 'Pôr em espera F-0221' }))
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('hold refused: no')
    expect(reason().closest('section')).toContainElement(alert)
    expect(reason()).toHaveValue('meu texto')
    expect(until()).toHaveValue('2999-01-01')
  })

  it('um campo já salvo segue a troca feita por outro, e só a data editada é mandada', async () => {
    payload = detail('approved')
    vi.mocked(putHold).mockClear()
    const { rerender } = render(<FeaturePage id="F-0221" />)
    await screen.findByRole('heading', { name: 'Ações' })
    const arrives = async (text: string) => {
      payload = { ...detail('approved'), hold_mark: { ...stored, reason: text, until: undefined } }
      live.version += 1
      rerender(<FeaturePage id="F-0221" />)
      await screen.findByText(`Em espera: ${text}`)
    }
    fireEvent.change(reason(), { target: { value: 'motivo A ' } })
    await arrives('motivo A') // o que esta página salvou
    await arrives('motivo B') // outro trocou
    expect(reason()).toHaveValue('motivo B')
    fireEvent.change(until(), { target: { value: '2999-01-01' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar espera F-0221' }))
    expect(putHold).toHaveBeenCalledWith('F-0221', true, { until: '2999-01-01' })
  })

  it('a troca feita por outro não apaga o que está sendo digitado', async () => {
    payload = { ...detail('approved'), hold_mark: stored }
    const { rerender } = render(<FeaturePage id="F-0221" />)
    await screen.findByRole('heading', { name: 'Ações' })
    fireEvent.change(reason(), { target: { value: 'digitando' } })
    payload = { ...detail('approved'), hold_mark: { ...stored, reason: 'motivo B' } }
    live.version = 1
    rerender(<FeaturePage id="F-0221" />)
    await screen.findByText('Em espera: motivo B')
    expect(reason()).toHaveValue('digitando')
  })

  it('liberar tira o aviso da data', async () => {
    await open({ ...detail('approved'), hold_mark: stored })
    fireEvent.change(until(), { target: { value: '2000-01-02' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar espera F-0221' }))
    expect(screen.getByRole('alert')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Liberar F-0221' }))
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('libera o card marcado e esvazia os campos', async () => {
    await open({ ...detail('approved'), hold_mark: stored })
    vi.mocked(putHold).mockImplementationOnce(async () => {
      payload = detail('approved')
      return { approved: false }
    })
    fireEvent.click(screen.getByRole('button', { name: 'Liberar F-0221' }))
    expect(putHold).toHaveBeenCalledWith('F-0221', false)
    await waitFor(() => expect(reason()).toHaveValue(''))
    expect(until()).toHaveValue('')
  })
})

// F-0821 crit. 7: a página do card escreve a conferência sem clique.
describe('FeaturePage: conferência em andamento (F-0821)', () => {
  it('escreve o que roda e há quanto tempo, com o símbolo ao lado', async () => {
    payload = {
      ...detail('candidate'),
      running_checks: [{ kind: 'bug_check', at: new Date(Date.now() - 5 * 60_000).toISOString() }],
    }
    render(<FeaturePage id="F-0221" />)
    const text = await screen.findByText('Um agente está conferindo se o bug existe · começou há 5 minutos')
    const note = text.closest('.feature-running') as HTMLElement
    expect(note.querySelector('svg.glass')).toBeInTheDocument()
  })

  it.each([
    [5, false],
    [61, true],
  ])('com um crítico lendo há %s min, o painel manda rodar outro: %s', async (min, asks) => {
    payload = {
      ...detail('candidate'),
      spec_review: { state: 'none' },
      running_checks: [{ kind: 'spec_review', at: new Date(Date.now() - min * 60_000).toISOString() }],
    }
    render(<FeaturePage id="F-0221" />)
    await screen.findByText(/lendo a spec|sem resposta/)
    expect(!!screen.queryByText(/nenhuma rodada gravada/)).toBe(asks)
  })
})
