import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import FeatureAgents from './FeatureAgents'
import { I18nProvider } from './i18n'
import type { AgentSession, DreamOrigin, FeatureAgents as Agents } from './api'

const fetchFeatureAgents = vi.fn<(id: string) => Promise<Agents>>()

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchFeatureAgents: (id: string) => fetchFeatureAgents(id),
}))
vi.mock('./live', () => ({ useLiveVersion: () => 0 }))

const tl: AgentSession = {
  session: '3af179af-b53e-478f-b253-616991b06680',
  harness: 'claude-code',
  roles: [
    { kind: 'opened', at: '2026-11-20T10:00:00Z' },
    { kind: 'spec', at: '2026-11-20T10:00:00Z' },
  ],
  info: { title: 'TL do lote', cwd: '/w/tl', branch: 'claude/tl', last: '2026-11-20T12:00:00Z', found: true },
}
const dev: AgentSession = {
  session: 'b3847c8c-b097-44cd-b804-835dc8e1ae4d',
  harness: 'claude-code',
  roles: [
    { kind: 'plan', at: '2026-11-20T10:30:00Z' },
    { kind: 'implemented', agent: 'a1', agent_type: 'dev', at: '2026-11-20T11:00:00Z' },
    { kind: 'result', at: '2026-11-20T11:30:00Z' },
  ],
  info: { title: 'HO-0008', cwd: '/w/ho', branch: 'feat/x', pr: 'https://github.com/o/r/pull/7', found: true },
}
const codex: AgentSession = {
  session: 'c0dexc0d-0000-0000-0000-000000000000',
  harness: 'other',
  roles: [{ kind: 'work', work: 'W-0010', work_title: 'revisão', at: '2026-11-20T11:40:00Z' }],
  info: { found: false },
}

afterEach(() => {
  vi.restoreAllMocks()
  localStorage.removeItem('cerne-time-zone')
})

beforeEach(() => {
  cleanup()
  localStorage.setItem('cerne-lang', 'pt-BR')
  fetchFeatureAgents.mockReset()
})

const renderPanel = (dreamed?: DreamOrigin) =>
  render(
    <I18nProvider>
      <FeatureAgents id="F-0486" dreamed={dreamed} />
    </I18nProvider>,
  )

describe('FeatureAgents (F-0486)', () => {
  it('lista cada sessão com o que fez, onde está e o comando de retomar (critérios 2, 3 e 4)', async () => {
    fetchFeatureAgents.mockResolvedValue({ sessions: [tl, dev, codex] })
    renderPanel()
    await waitFor(() => expect(screen.getByText('TL do lote')).toBeInTheDocument())
    expect(fetchFeatureAgents).toHaveBeenCalledWith('F-0486')
    expect(screen.getByText('abriu · escreveu a spec')).toBeInTheDocument()
    expect(screen.getByText('escreveu o plano · implementou (subagente dev) · escreveu o result')).toBeInTheDocument()
    expect(screen.getByText('/w/ho')).toBeInTheDocument()
    expect(screen.getByText('feat/x')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'https://github.com/o/r/pull/7' })).toBeInTheDocument()
    expect(screen.getByText(`cd '/w/tl' && claude --resume ${tl.session}`)).toBeInTheDocument()
    expect(screen.getByText(/trabalho W-0010 — revisão/)).toBeInTheDocument()
    expect(screen.getByText(/transcript não encontrado nesta máquina/)).toBeInTheDocument()
    expect(screen.getByText('Sessão c0dexc0d (sem título)')).toBeInTheDocument()
    expect(screen.queryByText(/claude --resume c0dex/)).toBeNull() // not a Claude Code session
  })

  // F-0493 crit. 1, 2
  it('F-0493 crit. 1: a última atividade segue o locale do navegador, no fuso escolhido, e diz o fuso', async () => {
    localStorage.setItem('cerne-time-zone', 'UTC')
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['en-US'])
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('en-US')
    fetchFeatureAgents.mockResolvedValue({ sessions: [tl] })
    renderPanel()
    await waitFor(() => expect(screen.getByText('TL do lote')).toBeInTheDocument())
    // A interface está em pt-BR (o texto), o computador diz en-US (a data).
    expect(screen.getByText(/última atividade 11\/20\/2026, 12:00:00 PM UTC/)).toBeInTheDocument()
  })

  it('sem sessão: diz isso e não oferece mandar mensagem (F-0486 critério 6, B-0171)', async () => {
    fetchFeatureAgents.mockResolvedValue({ sessions: [] })
    renderPanel()
    await waitFor(() => expect(screen.getByText(/nenhuma sessão desta máquina trabalhou neste card/i)).toBeInTheDocument())
    expect(screen.queryByRole('button', { name: /mandar mensagem/i })).toBeNull()
  })

  // B-0171
  it('B-0171: card do dreaming sem sessão diz quem o criou e o trabalho da passada, sem oferecer mensagem', async () => {
    fetchFeatureAgents.mockResolvedValue({ sessions: [] })
    const { container } = renderPanel({ work: 'W-2060', work_title: 'Dreaming das notas' })
    expect(await screen.findByText(/criado pelo agente do dreaming/i, { selector: 'summary *' })).toBeInTheDocument()
    expect(container.querySelector('.column-count')).toHaveTextContent('1')
    expect(screen.getByRole('link', { name: 'W-2060' })).toHaveAttribute('href', '#/activity')
    expect(screen.getByText(/Dreaming das notas/)).toBeInTheDocument()
    expect(screen.getByText(/nenhuma sessão desta máquina trabalhou neste card/i)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /mensagem/i })).toBeNull()
    expect(screen.queryByRole('checkbox')).toBeNull()
  })

  it('B-0171: sem a passada conhecida, diz só que veio do dreaming', async () => {
    fetchFeatureAgents.mockResolvedValue({ sessions: [] })
    renderPanel({})
    expect(await screen.findByText(/criado pelo agente do dreaming/i, { selector: '.agents > p' })).toBeInTheDocument()
    expect(screen.queryByRole('link')).toBeNull()
  })

  it('B-0171: com sessões depois do dreaming, mostra a origem e as sessões', async () => {
    fetchFeatureAgents.mockResolvedValue({ sessions: [tl] })
    const { container } = renderPanel({ work: 'W-2060' })
    expect(await screen.findByText(/criado pelo agente do dreaming/i, { selector: '.agents > p' })).toBeInTheDocument()
    // the origin shows before the sessions load: wait for the count, not only for the phrase
    await waitFor(() => expect(container.querySelector('.column-count')).toHaveTextContent('2'))
    expect(screen.getByText('TL do lote')).toBeInTheDocument()
  })

  // B-0179: the answer comes late, after the origin is on screen
  it('B-0171: visto de outro computador (cerne serve), diz a origem e não oferece mensagem', async () => {
    fetchFeatureAgents.mockImplementation(() => new Promise((done) => setTimeout(() => done({ unavailable: true }), 50)))
    renderPanel({ work: 'W-2060' })
    expect(await screen.findByText(/criado pelo agente do dreaming/i, { selector: '.agents > p' })).toBeInTheDocument()
    expect(await screen.findByText(/só existe no cerne ui local/i)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /mensagem/i })).toBeNull()
  })

  it('sob o cerne serve (rota ausente) diz que o painel é só do cerne ui (critério 14)', async () => {
    fetchFeatureAgents.mockResolvedValue({ unavailable: true })
    renderPanel()
    expect(await screen.findByText(/só existe no cerne ui local/i)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /mandar mensagem/i })).toBeNull()
  })

  // F-0769 crit. 6
  it('F-0769 crit. 6: sessões sem caixa de marcar, botão de mensagem nem conversa', async () => {
    fetchFeatureAgents.mockResolvedValue({ sessions: [tl, dev, codex] })
    renderPanel()
    await waitFor(() => expect(screen.getByText('HO-0008')).toBeInTheDocument())
    expect(screen.queryByRole('checkbox')).toBeNull()
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('button', { name: /mensagem|conversa/i })).toBeNull()
  })

  it('aspas simples na pasta: o comando colado nunca expande o nome (achado 4 do crítico)', async () => {
    fetchFeatureAgents.mockResolvedValue({ sessions: [{ ...tl, info: { ...tl.info, cwd: "/w/it's $(rm -rf x)" } }] })
    renderPanel()
    expect(await screen.findByText(`cd '/w/it'\\''s $(rm -rf x)' && claude --resume ${tl.session}`)).toBeInTheDocument()
  })

  it('F-0769 crit. 6: sessão de outro agente mostra a sessão, sem comando de retomar', async () => {
    fetchFeatureAgents.mockResolvedValue({
      sessions: [{ ...codex, info: { found: true, cwd: '/w/cx', branch: 'feat/cx' } }],
    })
    renderPanel()
    expect(await screen.findByText('/w/cx')).toBeInTheDocument()
    expect(screen.getByText('feat/cx')).toBeInTheDocument()
    expect(screen.getByText('Sessão c0dexc0d (sem título)')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /copiar/i })).toBeNull()
  })

  // F-0494 crit. 1, 2
  it('abre recolhido, com a contagem de sessões no título (F-0494)', async () => {
    fetchFeatureAgents.mockResolvedValue({ sessions: [tl, dev] })
    const { container } = renderPanel()
    const panel = container.querySelector('details.agents') as HTMLDetailsElement
    expect(panel).not.toBeNull()
    expect(panel.open).toBe(false)
    const summary = panel.querySelector('summary') as HTMLElement
    await waitFor(() => expect(within(summary).getByText('2')).toBeInTheDocument())
    expect(within(summary).getByRole('heading', { name: 'Agentes' })).toBeInTheDocument()
    expect(within(summary).getByText(/^última atividade .+: TL do lote$/)).toBeInTheDocument()
  })

  // F-0494 crit. 2
  it('a última atividade do título é a da sessão mais recente, e some sem atividade registrada (F-0494)', async () => {
    const later = { ...dev, info: { ...dev.info, last: '2026-11-20T13:00:00Z' } }
    fetchFeatureAgents.mockResolvedValue({ sessions: [tl, later] })
    const { container, unmount } = renderPanel()
    const summary = () => container.querySelector('details.agents summary') as HTMLElement
    await waitFor(() => expect(within(summary()).getByText(/^última atividade .+: HO-0008$/)).toBeInTheDocument())
    unmount()
    fetchFeatureAgents.mockResolvedValue({ sessions: [dev, codex] })
    const again = renderPanel()
    const s2 = again.container.querySelector('details.agents summary') as HTMLElement
    await waitFor(() => expect(within(s2).getByText('2')).toBeInTheDocument())
    expect(within(s2).queryByText(/última atividade/)).toBeNull()
  })

  // F-0494 crit. 3, 4
  it('o título abre e fecha o painel, e a escolha sobrevive à carga (F-0494)', async () => {
    fetchFeatureAgents.mockResolvedValue({ sessions: [tl, dev] })
    const { container } = renderPanel()
    const panel = container.querySelector('details.agents') as HTMLDetailsElement
    const summary = panel.querySelector('summary') as HTMLElement
    fireEvent.click(summary) // opened while still loading
    await waitFor(() => expect(screen.getByText('HO-0008')).toBeInTheDocument())
    expect(container.querySelector('details.agents')).toBe(panel) // same node: the choice outlives the load
    expect(panel.open).toBe(true)
    fireEvent.click(summary)
    expect(panel.open).toBe(false)
  })

  it('fala inglês quando o leitor escolheu inglês (critério 15)', async () => {
    localStorage.setItem('cerne-lang', 'en')
    fetchFeatureAgents.mockResolvedValue({ sessions: [tl] })
    renderPanel()
    expect(await screen.findByText('opened it · wrote the spec')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Agents' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /message/i })).toBeNull()
  })
})
