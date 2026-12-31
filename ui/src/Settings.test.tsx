import { readFileSync } from 'node:fs'
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushSync } from 'react-dom'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Settings from './Settings'
import { I18nProvider } from './i18n'
import { HTTPError, type ResolvedSetting, type RiskGateView, type SettingScope, type SettingsView } from './api'
import { yieldingClock } from './yieldingClock'

// B-0134: every test here runs on a clock that makes React's Scheduler yield.
yieldingClock()

// B-0135: the file's first getComputedStyle parses jsdom's default stylesheet
// (~125 ms idle, ten times that under load), and the first role query of the
// file pays it. It is the environment's one-time cost, not the screen's: pay it
// here, so the first test's 5 s cover only what it checks.
beforeAll(() => {
  getComputedStyle(document.body)
})

// F-0315: a tela de Settings é derivada do registro de F-0314 — nenhuma chave
// é conhecida pela tela; título, descrição, tipo e escopos vêm do payload.

const fetchSettings = vi.fn<() => Promise<SettingsView>>()
const putSetting = vi.fn<(id: string, scope: SettingScope, value: unknown) => Promise<SettingsView>>()
const unsetSetting = vi.fn<(id: string, scope: SettingScope) => Promise<SettingsView>>()
const renameProject = vi.fn<(name: string) => Promise<string>>()
const fetchRiskGate = vi.fn<(days: number) => Promise<RiskGateView>>()
const decideGateProposal = vi.fn<(id: string, decision: string, days: number) => Promise<RiskGateView>>()

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchRiskGate: (days: number) => fetchRiskGate(days),
  decideGateProposal: (id: string, decision: string, days: number) => decideGateProposal(id, decision, days),
  fetchSettings: () => fetchSettings(),
  putSetting: (id: string, scope: SettingScope, value: unknown) => putSetting(id, scope, value),
  unsetSetting: (id: string, scope: SettingScope) => unsetSetting(id, scope),
  renameProject: (name: string) => renameProject(name),
}))

let liveVersion = 0
// Estável entre renders, como no LiveProvider: só muda de identidade quando a
// lista é relida (o evento SSE "projects").
let mockProjects = [{ pid: 'p1', name: 'Projeto A' }]
let mockPid = 'p1'
vi.mock('./live', () => ({
  useProjects: () => ({ projects: mockProjects, activePid: mockPid }),
  useLiveVersion: () => liveVersion,
}))

const both: SettingScope[] = ['project', 'host']

const key = (over: Partial<ResolvedSetting> & Pick<ResolvedSetting, 'id'>): ResolvedSetting => ({
  title: over.id,
  type: 'bool',
  default: true,
  scopes: both,
  description: '',
  value: true,
  origin: 'default',
  ...over,
})

// As 4 chaves reais (textos iguais aos do registro Go) + duas que a tela
// nunca viu: test.extra (bool) e test.count (tipo sem editor).
function fixture(over: Partial<SettingsView> = {}): SettingsView {
  return {
    files: { project: '/repo/.cernerc', host: '/home/u/.config/cerne/settings.toml' },
    settings: [
      key({
        id: 'test.name',
        title: 'Test name',
        type: 'string',
        default: '',
        scopes: ['host'],
        description:
          "A text only this host holds, for every project of the usuário.",
        value: '',
      }),
      key({
        id: 'graph.enabled',
        title: 'Graph',
        description: 'Shows the Graph tab in the UI. Off hides it.',
        value: false,
        origin: 'project',
        stored: { project: false },
      }),
      key({ id: 'mindmap.enabled', title: 'Mindmap', description: 'Shows the Mindmap tab in the UI. Off hides it.' }),
      key({
        id: 'wiki.enabled',
        title: 'Wiki',
        description:
          'Not wired yet (F-0316): off will stop compiling the wiki on push and counting its debt as pending work. Today it changes nothing.',
      }),
      key({
        id: 'test.extra',
        title: 'Extra toggle',
        default: false,
        description: 'An injected key the screen never heard of.',
        value: true,
        origin: 'host',
        stored: { host: true },
      }),
      key({
        id: 'test.count',
        title: 'Retry count',
        type: 'int',
        default: 3,
        scopes: ['project'],
        description: 'A key whose type has no editor on screen.',
        value: 3,
      }),
    ],
    ...over,
  }
}

// row devolve o <li> da chave pelo título exibido.
const row = (title: string) => screen.getByRole('listitem', { name: title })

// B-0135 (N-0252): the Interface page shows the ~420 time zone <option>s of
// "Data e hora" before the registry arrives. Each failed try of a findBy*
// builds its error with prettyDOM of that whole page (16–37 ms idle), on every
// DOM change, and on the yielding clock under load these waits ran past the
// 5 s timeout. Wait for the row's title with a query that answers null (the
// row titles are h3, F-0413), then ask the row's role once.
async function interfaceRow(title: string) {
  await waitFor(() => expect(screen.queryByText(title, { selector: 'h3 > span' })).not.toBeNull())
  return row(title)
}

beforeEach(() => {
  cleanup()
  localStorage.clear()
  liveVersion = 0
  mockPid = 'p1'
  mockProjects = [{ pid: 'p1', name: 'Projeto A' }]
  fetchSettings.mockReset()
  putSetting.mockReset()
  unsetSetting.mockReset()
  renameProject.mockReset()
  fetchSettings.mockResolvedValue(fixture())
  putSetting.mockResolvedValue(fixture())
  unsetSetting.mockResolvedValue(fixture())
})

describe('Settings — leitura derivada do registro (F-0315)', () => {
  it('c1: cada chave mostra título, descrição, efetivo com a origem, padrão e o indicador de modificado', async () => {
    render(<Settings />)
    const graph = await screen.findByRole('listitem', { name: 'Grafo' })
    expect(within(graph).getByText('Mostra a aba Grafo na UI. Desligado a esconde.')).toBeInTheDocument()
    expect(within(graph).getByText('Efetivo: desligado, de Projeto')).toBeInTheDocument()
    expect(within(graph).getByText('Padrão: ligado')).toBeInTheDocument()
    expect(within(graph).getByText('Modificado')).toBeInTheDocument()

    const mindmap = row('Mapa mental')
    expect(within(mindmap).getByText('Efetivo: ligado (padrão)')).toBeInTheDocument()
    expect(within(mindmap).queryByText('Modificado')).toBeNull()
    // O id fica visível e selecionável, como o "Copy Setting ID" da barra.
    expect(within(mindmap).getByText('mindmap.enabled')).toBeInTheDocument()
  })

  it('c2: chave que a tela não conhece aparece derivada do payload, com o controle do seu tipo', async () => {
    render(<Settings />)
    const extra = await screen.findByRole('listitem', { name: 'Extra toggle' })
    expect(within(extra).getByText('An injected key the screen never heard of.')).toBeInTheDocument()
    const box = within(extra).getByRole('checkbox', { name: 'Extra toggle' })
    expect(box).toBeChecked()
    expect(box).toHaveAccessibleDescription('An injected key the screen never heard of.')
    // Valor de outro escopo não é "modificado" no escopo em edição (Projeto).
    expect(within(extra).queryByText('Modificado')).toBeNull()
    expect(within(extra).getByText('Efetivo: ligado, de Host')).toBeInTheDocument()

    const count = row('Retry count')
    expect(within(count).queryByRole('checkbox')).toBeNull()
    expect(within(count).queryByRole('textbox')).toBeNull()
    const num = within(count).getByRole('spinbutton', { name: 'Retry count' })
    expect(num).toHaveValue(3)
    expect(num).toHaveAttribute('min', '1')
    expect(num).toHaveAttribute('step', '1')
  })

  it('c3: a busca filtra por título e descrição, sem caixa nem diacrítico', async () => {
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Grafo' })
    const search = screen.getByRole('searchbox', { name: 'Buscar configurações' })
    expect(screen.getByText('6 configurações')).toBeInTheDocument()

    fireEvent.change(search, { target: { value: 'mapa' } })
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
    expect(row('Mapa mental')).toBeInTheDocument()
    expect(screen.getByText('1 de 6 configurações')).toBeInTheDocument()

    // Só a descrição de Test name tem "usuário": sem acento nem caixa, acha mesmo assim.
    fireEvent.change(search, { target: { value: 'USUARIO' } })
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
    expect(row('Test name')).toBeInTheDocument()

    fireEvent.change(search, { target: { value: 'zzz' } })
    expect(screen.queryAllByRole('listitem')).toHaveLength(0)
    expect(screen.getByText('Nenhuma configuração corresponde a “zzz”.')).toBeInTheDocument()
  })

  it('c8: chave de escopo host leva o selo "Host (global)"; o cabeçalho nomeia o projeto ativo', async () => {
    render(<Settings />)
    const channel = await screen.findByRole('listitem', { name: 'Test name' })
    const badge = within(channel).getByText('Host (global)')
    expect(badge).toHaveAttribute('title', expect.stringMatching(/todos os projetos/))
    expect(within(row('Grafo')).queryByText('Host (global)')).toBeNull()
    expect(screen.getByText('Projeto A')).toBeInTheDocument()
  })

  it('c9: falha na 1ª carga mostra o erro acessível com nova tentativa, que carrega a tela', async () => {
    fetchSettings.mockRejectedValueOnce(new Error('boom'))
    render(<Settings />)
    const status = await screen.findByRole('status')
    expect(status).toHaveTextContent('Erro ao carregar as configurações: boom')
    fireEvent.click(within(status).getByRole('button', { name: 'Tentar de novo' }))
    expect(await screen.findByRole('listitem', { name: 'Grafo' })).toBeInTheDocument()
  })

  it('c9: falha numa recarga mantém o conteúdo e avisa', async () => {
    const { rerender } = render(<Settings />)
    await screen.findByRole('listitem', { name: 'Grafo' })
    fetchSettings.mockRejectedValueOnce(new Error('offline'))
    liveVersion = 1
    rerender(<Settings />)
    expect(await screen.findByRole('status')).toHaveTextContent('offline')
    expect(row('Grafo')).toBeInTheDocument()
  })

  it('c9: arquivo de escopo ilegível vira um aviso por arquivo, com nova tentativa', async () => {
    fetchSettings.mockResolvedValue(
      fixture({ errors: [{ scope: 'host', file: '/home/u/.config/cerne/settings.toml', error: 'toml: bare keys…' }] }),
    )
    render(<Settings />)
    const status = await screen.findByRole('status')
    expect(status).toHaveTextContent('/home/u/.config/cerne/settings.toml')
    expect(status).toHaveTextContent('toml: bare keys…')
    expect(row('Grafo')).toBeInTheDocument()
    fireEvent.click(within(status).getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(fetchSettings).toHaveBeenCalledTimes(2))
  })

  it('c10: com o I18nProvider (jsdom = en), a tela e os textos do registro saem em inglês', async () => {
    render(
      <I18nProvider>
        <Settings />
      </I18nProvider>,
    )
    expect(await screen.findByRole('heading', { level: 1, name: 'Settings' })).toBeInTheDocument()
    // B-0134: the title renders before the registry arrives; the search box comes with it.
    expect(await screen.findByRole('searchbox', { name: 'Search settings' })).toBeInTheDocument()
    const graph = row('Graph')
    expect(within(graph).getByText('Shows the Graph tab in the UI. Off hides it.')).toBeInTheDocument()
    expect(within(graph).getByText('Effective: off, from Project')).toBeInTheDocument()
  })
})

// with reescreve uma chave da fixture (o resto fica igual).
const withKey = (id: string, over: Partial<ResolvedSetting>) =>
  fixture({ settings: fixture().settings.map((s) => (s.id === id ? { ...s, ...over } : s)) })

const scopeGroup = () => screen.getByRole('group', { name: 'Escopo de edição' })

describe('Settings — edição por escopo (F-0315)', () => {
  it('c4: valor nos dois escopos mostra o vencedor e o seletor troca o escopo editado', async () => {
    fetchSettings.mockResolvedValue(
      withKey('mindmap.enabled', { value: false, origin: 'project', stored: { project: false, host: true } }),
    )
    render(<Settings />)
    const mm = await screen.findByRole('listitem', { name: 'Mapa mental' })
    expect(within(mm).getByText('Efetivo: desligado, de Projeto')).toBeInTheDocument()
    expect(within(mm).getByText('Também modificado em Host')).toBeInTheDocument()
    expect(within(mm).getByRole('checkbox', { name: 'Mapa mental' })).not.toBeChecked()

    const project = within(scopeGroup()).getByRole('button', { name: /Projeto/ })
    const host = within(scopeGroup()).getByRole('button', { name: /Host/ })
    expect(project).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(host)
    expect(host).toHaveAttribute('aria-pressed', 'true')
    expect(project).toHaveAttribute('aria-pressed', 'false')
    // Em Host, a linha mostra o valor do host e quem o sobrescreve.
    expect(within(row('Mapa mental')).getByRole('checkbox')).toBeChecked()
    expect(within(row('Mapa mental')).getByText('Sobrescrito por Projeto')).toBeInTheDocument()
    expect(within(row('Mapa mental')).getByText('Efetivo: desligado, de Projeto')).toBeInTheDocument()

    // O atalho volta o seletor e entrega o foco ao controle da linha (o botão some).
    fireEvent.click(within(row('Mapa mental')).getByRole('button', { name: 'Editar em Projeto' }))
    expect(project).toHaveAttribute('aria-pressed', 'true')
    expect(within(row('Mapa mental')).queryByRole('button', { name: 'Editar em Projeto' })).toBeNull()
    expect(within(row('Mapa mental')).getByRole('checkbox')).toHaveFocus()
  })

  it('c5: alternar grava no escopo selecionado, com booleano, e o novo efetivo aparece sem reload', async () => {
    render(<Settings />)
    const box = within(await screen.findByRole('listitem', { name: 'Mapa mental' })).getByRole('checkbox')
    putSetting.mockResolvedValue(withKey('mindmap.enabled', { value: false, origin: 'project', stored: { project: false } }))
    fireEvent.click(box)
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('mindmap.enabled', 'project', false))
    expect(await within(row('Mapa mental')).findByText('Efetivo: desligado, de Projeto')).toBeInTheDocument()
    expect(within(row('Mapa mental')).getByText('Modificado')).toBeInTheDocument()
    // A view vem na resposta da escrita: nada de reler (crítica C5).
    expect(fetchSettings).toHaveBeenCalledTimes(1)
  })

  it('c5: com o seletor em Host, a escrita vai ao host', async () => {
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Grafo' })
    fireEvent.click(within(scopeGroup()).getByRole('button', { name: /Host/ }))
    fireEvent.click(within(row('Wiki')).getByRole('checkbox'))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('wiki.enabled', 'host', false))
  })

  it('c5: chave só-host grava no host mesmo com o seletor em Projeto, pelo submit', async () => {
    render(<Settings />)
    const channel = await screen.findByRole('listitem', { name: 'Test name' })
    expect(within(channel).getByText('Grava em Host (global)')).toBeInTheDocument()
    const input = within(channel).getByRole('textbox', { name: 'Test name' })
    fireEvent.change(input, { target: { value: 'Ana' } })
    fireEvent.click(within(channel).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('test.name', 'host', 'Ana'))
  })

  it('c5: redefinir só existe com valor no escopo, remove dele e devolve o foco ao controle', async () => {
    render(<Settings />)
    const graph = await screen.findByRole('listitem', { name: 'Grafo' })
    expect(within(row('Mapa mental')).queryByRole('button', { name: 'Redefinir neste escopo' })).toBeNull()
    // test.extra só tem valor no host: em Projeto não há o que redefinir.
    expect(within(row('Extra toggle')).queryByRole('button', { name: 'Redefinir neste escopo' })).toBeNull()
    const reset = within(graph).getByRole('button', { name: 'Redefinir neste escopo' })
    unsetSetting.mockResolvedValue(withKey('graph.enabled', { value: true, origin: 'default', stored: undefined }))
    reset.focus()
    fireEvent.click(reset)
    await waitFor(() => expect(unsetSetting).toHaveBeenCalledWith('graph.enabled', 'project'))
    await waitFor(() => expect(within(row('Grafo')).getByRole('checkbox')).toHaveFocus())
    expect(within(row('Grafo')).queryByRole('button', { name: 'Redefinir neste escopo' })).toBeNull()
    expect(within(row('Grafo')).getByText('Efetivo: ligado (padrão)')).toBeInTheDocument()
  })

  it('c8: o escopo Host é marcado como global, com a dica de que vale para todos os projetos', async () => {
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Grafo' })
    // O selo entra no nome com espaço: "Host (global)".
    const host = within(scopeGroup()).getByRole('button', { name: 'Host (global)' })
    expect(host).toHaveAttribute('title', expect.stringMatching(/todos os projetos/))
    expect(screen.getByText(/versionado/)).toBeInTheDocument()
    fireEvent.click(host)
    expect(screen.getByText(/vale para todos os projetos/)).toBeInTheDocument()
    expect(within(row('Grafo')).getByText('Host (global)')).toBeInTheDocument()
  })

  it('c9: escrita recusada mantém a lista, mostra o erro na linha e a nova tentativa reenvia o mesmo PUT', async () => {
    putSetting.mockRejectedValueOnce(new Error('config file is locked by another writer'))
    render(<Settings />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Mapa mental' })).getByRole('checkbox'))
    const status = await within(row('Mapa mental')).findByRole('status')
    expect(status).toHaveTextContent('Não foi possível gravar: config file is locked by another writer')
    expect(row('Grafo')).toBeInTheDocument()
    fireEvent.click(within(status).getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledTimes(2))
    expect(putSetting.mock.calls[1]).toEqual(putSetting.mock.calls[0])
    await waitFor(() => expect(within(row('Mapa mental')).queryByRole('status')).toBeNull())
  })

  it('c9: durante a escrita o controle fica aria-disabled (nunca disabled) e a linha aria-busy', async () => {
    let release = () => {}
    putSetting.mockImplementationOnce(() => new Promise<SettingsView>((r) => (release = () => r(fixture()))))
    render(<Settings />)
    const box = within(await screen.findByRole('listitem', { name: 'Mapa mental' })).getByRole('checkbox')
    fireEvent.click(box)
    await waitFor(() => expect(row('Mapa mental')).toHaveAttribute('aria-busy', 'true'))
    expect(box).toHaveAttribute('aria-disabled', 'true')
    expect(box).toBeEnabled()
    fireEvent.click(box) // pressionar de novo durante a escrita não grava nada
    expect(putSetting).toHaveBeenCalledTimes(1)
    release()
    await waitFor(() => expect(row('Mapa mental')).not.toHaveAttribute('aria-busy'))
  })
})

// topFile: o "Arquivo:" do topo (escopo selecionado), fora das linhas — uma
// linha que grava em outro escopo mostra o seu próprio.
const topFile = () => screen.queryAllByText('Arquivo:').find((e) => e.closest('li') === null)

describe('Settings — escape para o arquivo cru (F-0315, barra R-0042)', () => {
  it('mostra o arquivo do escopo selecionado, copiável, e troca com o seletor', async () => {
    const writeText = vi.fn(async () => {})
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Grafo' })
    expect(topFile()).toBeInTheDocument()
    expect(screen.getByText('/repo/.cernerc')).toBeInTheDocument()
    fireEvent.click(within(topFile()!.parentElement!).getByRole('button', { name: 'Copiar bloco de código' }))
    expect(writeText).toHaveBeenCalledWith('/repo/.cernerc')

    fireEvent.click(within(scopeGroup()).getByRole('button', { name: /Host/ }))
    const top = topFile()!.parentElement!
    expect(within(top).getByText('/home/u/.config/cerne/settings.toml')).toBeInTheDocument()
    expect(within(top).queryByText('/repo/.cernerc')).toBeNull()
    // test.count só aceita Projeto: em Host, a linha mostra o arquivo em que ela vive.
    expect(within(row('Retry count')).getByText('/repo/.cernerc')).toBeInTheDocument()
  })

  it('sem arquivo para o escopo (fora de um projeto), não há bloco', async () => {
    fetchSettings.mockResolvedValue(fixture({ files: { host: '/home/u/.config/cerne/settings.toml' } }))
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Grafo' })
    expect(topFile()).toBeUndefined()
  })

  it('valor inválido guardado num escopo é dito na linha — é onde o usuário vai ao arquivo', async () => {
    fetchSettings.mockResolvedValue(
      withKey('wiki.enabled', {
        invalid: [{ scope: 'host', file: '/home/u/.config/cerne/settings.toml', raw: '"no"', error: 'want a bool' }],
      }),
    )
    render(<Settings />)
    const wiki = await screen.findByRole('listitem', { name: 'Wiki' })
    expect(
      within(wiki).getByText('Valor inválido em Host (/home/u/.config/cerne/settings.toml): "no" — ignorado.'),
    ).toHaveClass('form-error')
  })
})

// deferred devolve uma promessa e as alavancas para resolvê-la/rejeitá-la no teste.
function deferred<T>() {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

describe('Settings — escritas simultâneas (F-0315, crítica C1)', () => {
  it('cada linha guarda o próprio ocupado e a própria falha: uma escrita não destrava nem engole a outra', async () => {
    const wiki = deferred<SettingsView>()
    const graph = deferred<SettingsView>()
    putSetting.mockImplementation((id) => (id === 'wiki.enabled' ? wiki.promise : graph.promise))
    render(<Settings />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Wiki' })).getByRole('checkbox'))
    fireEvent.click(within(row('Grafo')).getByRole('checkbox'))
    await waitFor(() => expect(row('Grafo')).toHaveAttribute('aria-busy', 'true'))
    expect(row('Wiki')).toHaveAttribute('aria-busy', 'true')

    graph.resolve(fixture())
    await waitFor(() => expect(row('Grafo')).not.toHaveAttribute('aria-busy'))
    // A Wiki segue em voo: continua ocupada e um novo clique não grava de novo.
    expect(row('Wiki')).toHaveAttribute('aria-busy', 'true')
    fireEvent.click(within(row('Wiki')).getByRole('checkbox'))
    expect(putSetting.mock.calls.filter(([id]) => id === 'wiki.enabled')).toHaveLength(1)

    wiki.reject(new Error('config file is locked by another writer'))
    expect(await within(row('Wiki')).findByRole('status')).toHaveTextContent('config file is locked by another writer')
    expect(row('Wiki')).not.toHaveAttribute('aria-busy')
    expect(within(row('Grafo')).queryByRole('status')).toBeNull()
  })
})

describe('Settings — falha de escrita por chave e escopo (F-0315, crítica C6)', () => {
  it('o erro de Projeto não aparece em Host, e a nova tentativa reenvia ao escopo que falhou', async () => {
    fetchSettings.mockResolvedValue(
      withKey('mindmap.enabled', { value: true, origin: 'project', stored: { project: true, host: false } }),
    )
    putSetting.mockRejectedValueOnce(new Error('config file is locked by another writer'))
    render(<Settings />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Mapa mental' })).getByRole('checkbox'))
    expect(await within(row('Mapa mental')).findByRole('status')).toHaveTextContent('locked')
    expect(putSetting).toHaveBeenLastCalledWith('mindmap.enabled', 'project', false)

    fireEvent.click(within(row('Mapa mental')).getByRole('button', { name: 'Editar em Host' }))
    expect(within(scopeGroup()).getByRole('button', { name: 'Host (global)' })).toHaveAttribute('aria-pressed', 'true')
    expect(within(row('Mapa mental')).queryByRole('status')).toBeNull()

    fireEvent.click(within(row('Mapa mental')).getByRole('button', { name: 'Editar em Projeto' }))
    const status = within(row('Mapa mental')).getByRole('status')
    fireEvent.click(within(status).getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledTimes(2))
    expect(putSetting).toHaveBeenLastCalledWith('mindmap.enabled', 'project', false)
  })
})

describe('Settings — a escrita aplica a view da própria resposta (F-0315, crítica C5)', () => {
  it('escrita que gravou mostra o valor novo mesmo se uma releitura falharia', async () => {
    render(<Settings />)
    const wiki = await screen.findByRole('listitem', { name: 'Wiki' })
    fetchSettings.mockRejectedValue(new Error('offline'))
    putSetting.mockResolvedValue(withKey('wiki.enabled', { value: false, origin: 'project', stored: { project: false } }))
    fireEvent.click(within(wiki).getByRole('checkbox'))
    expect(await within(row('Wiki')).findByText('Efetivo: desligado, de Projeto')).toBeInTheDocument()
    expect(within(row('Wiki')).getByRole('checkbox')).not.toBeChecked()
    expect(screen.queryByRole('status')).toBeNull()
  })
})

describe('Settings — escuta o evento projects (F-0315, crítica C3)', () => {
  it('a lista de projetos relida (escrita em outra aba) relê a tela aberta', async () => {
    const { rerender } = render(<Settings />)
    await screen.findByRole('listitem', { name: 'Mapa mental' })
    rerender(<Settings />)
    expect(fetchSettings).toHaveBeenCalledTimes(1)

    fetchSettings.mockResolvedValue(withKey('mindmap.enabled', { value: false, origin: 'host', stored: { host: false } }))
    mockProjects = [{ pid: 'p1', name: 'Projeto A' }]
    rerender(<Settings />)
    expect(await within(row('Mapa mental')).findByText('Efetivo: desligado, de Host')).toBeInTheDocument()
    expect(fetchSettings).toHaveBeenCalledTimes(2)
  })
})

describe('Settings — texto vazio é redefinir (F-0315, crítica C7)', () => {
  const ana = () => withKey('test.name', { value: 'Ana', origin: 'host', stored: { host: 'Ana' } })

  it('salvar vazio ou só espaços remove o valor do escopo (DELETE), como diz "Vazio usa o nome do sistema"', async () => {
    fetchSettings.mockResolvedValue(ana())
    unsetSetting.mockResolvedValue(fixture())
    render(<Settings />)
    const channel = await screen.findByRole('listitem', { name: 'Test name' })
    const input = within(channel).getByRole('textbox', { name: 'Test name' })
    expect(input).toHaveValue('Ana')
    fireEvent.change(input, { target: { value: '   ' } })
    fireEvent.click(within(channel).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(unsetSetting).toHaveBeenCalledWith('test.name', 'host'))
    expect(putSetting).not.toHaveBeenCalled()
    await waitFor(() => expect(within(row('Test name')).getByText('Efetivo: (vazio) (padrão)')).toBeInTheDocument())
    expect(within(row('Test name')).getByRole('textbox')).toHaveValue('')
  })

  it('o valor sai aparado, o campo limita 64 caracteres e mostra o valor gravado depois de salvar', async () => {
    fetchSettings.mockResolvedValue(ana())
    putSetting.mockResolvedValue(ana())
    render(<Settings />)
    const input = within(await screen.findByRole('listitem', { name: 'Test name' })).getByRole('textbox')
    expect(input).toHaveAttribute('maxLength', '64')
    fireEvent.change(input, { target: { value: '  Ana  ' } })
    fireEvent.click(within(row('Test name')).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('test.name', 'host', 'Ana'))
    await waitFor(() => expect(within(row('Test name')).getByRole('textbox')).toHaveValue('Ana'))
  })
})

describe('Settings — nova tentativa só quando tentar de novo ajuda (F-0315, crítica C8)', () => {
  it('400 e 422 mostram a mensagem e o arquivo cru, sem "Tentar de novo"', async () => {
    for (const status of [400, 422]) {
      cleanup()
      putSetting.mockRejectedValueOnce(new HTTPError('refused', status))
      render(<Settings />)
      fireEvent.click(within(await screen.findByRole('listitem', { name: 'Grafo' })).getByRole('checkbox'))
      const status_ = await within(row('Grafo')).findByRole('status')
      expect(within(status_).queryByRole('button', { name: 'Tentar de novo' })).toBeNull()
      expect(within(status_).getByText('/repo/.cernerc')).toBeInTheDocument()
    }
  })

  it('409 (travado), 5xx e falha de rede oferecem "Tentar de novo"', async () => {
    for (const err of [new HTTPError('busy', 409), new HTTPError('boom', 503), new TypeError('Failed to fetch')]) {
      cleanup()
      putSetting.mockRejectedValueOnce(err)
      render(<Settings />)
      fireEvent.click(within(await screen.findByRole('listitem', { name: 'Grafo' })).getByRole('checkbox'))
      const status = await within(row('Grafo')).findByRole('status')
      expect(within(status).getByRole('button', { name: 'Tentar de novo' })).toBeInTheDocument()
    }
  })
})

describe('Settings — recusas conhecidas do servidor em pt-BR/en (F-0315, crítica C17)', () => {
  const failWith = async (err: Error) => {
    cleanup()
    putSetting.mockRejectedValueOnce(err)
    render(<Settings />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Grafo' })).getByRole('checkbox'))
    return within(row('Grafo')).findByRole('status')
  }

  it('409 travado, 422 e 400 viram mensagens traduzidas; erro desconhecido mantém o texto cru', async () => {
    const locked = await failWith(
      new HTTPError('/repo/.cernerc: config file is locked by another writer; if no cerne is running, remove /repo/.cernerc.lock', 409),
    )
    expect(locked).toHaveTextContent('O arquivo está travado por outra escrita')
    expect(locked).toHaveTextContent('/repo/.cernerc.lock')
    expect(locked).not.toHaveTextContent('locked by another writer')

    expect(await failWith(new HTTPError('cannot safely edit [graph] enabled; edit the file by hand', 422))).toHaveTextContent(
      'Não é possível editar este valor com segurança no arquivo',
    )
    expect(await failWith(new HTTPError('invalid setting value "x"', 400))).toHaveTextContent(
      'O servidor recusou o valor ou o escopo',
    )
    expect(await failWith(new HTTPError('boom', 500))).toHaveTextContent('Não foi possível gravar: boom')
  })

  it('em inglês, a mesma recusa sai no dicionário en', async () => {
    putSetting.mockRejectedValueOnce(new HTTPError('config file is locked by another writer', 409))
    render(
      <I18nProvider>
        <Settings />
      </I18nProvider>,
    )
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Graph' })).getByRole('checkbox'))
    expect(await within(row('Graph')).findByRole('status')).toHaveTextContent('The file is locked by another writer')
  })
})

describe('Settings — valor inválido visível e removível (F-0315, crítica C9)', () => {
  it('o problema diz escopo, arquivo e valor em texto, e "Remover valor inválido" apaga daquele escopo', async () => {
    fetchSettings.mockResolvedValue(
      withKey('wiki.enabled', { invalid: [{ scope: 'project', file: '/repo/.cernerc', raw: '"yes"', error: 'want a bool' }] }),
    )
    render(<Settings />)
    const wiki = await screen.findByRole('listitem', { name: 'Wiki' })
    const problem = within(wiki).getByText(/Valor inválido em Projeto/)
    expect(problem).toHaveTextContent('/repo/.cernerc')
    expect(problem).toHaveTextContent('"yes"')
    expect(problem).not.toHaveAttribute('title')
    fireEvent.click(within(wiki).getByRole('button', { name: 'Remover valor inválido' }))
    await waitFor(() => expect(unsetSetting).toHaveBeenCalledWith('wiki.enabled', 'project'))
    await waitFor(() => expect(within(row('Wiki')).queryByText(/Valor inválido/)).toBeNull())
  })

  it('valor inválido de outro escopo leva a ele, onde a remoção age', async () => {
    fetchSettings.mockResolvedValue(
      withKey('wiki.enabled', {
        invalid: [{ scope: 'host', file: '/home/u/.config/cerne/settings.toml', raw: '"no"', error: 'want a bool' }],
      }),
    )
    render(<Settings />)
    const wiki = await screen.findByRole('listitem', { name: 'Wiki' })
    expect(within(wiki).queryByRole('button', { name: 'Remover valor inválido' })).toBeNull()
    fireEvent.click(within(wiki).getByRole('button', { name: 'Editar em Host' }))
    fireEvent.click(within(row('Wiki')).getByRole('button', { name: 'Remover valor inválido' }))
    await waitFor(() => expect(unsetSetting).toHaveBeenCalledWith('wiki.enabled', 'host'))
  })
})

describe('Settings — a linha diz o escopo em que age (F-0315, críticas C10 e C18)', () => {
  it('chave só-host com Projeto selecionado: o redefinir nomeia Host (global) e o arquivo é o do host', async () => {
    fetchSettings.mockResolvedValue(withKey('test.name', { value: 'Ana', origin: 'host', stored: { host: 'Ana' } }))
    render(<Settings />)
    const channel = await screen.findByRole('listitem', { name: 'Test name' })
    expect(within(scopeGroup()).getByRole('button', { name: 'Projeto' })).toHaveAttribute('aria-pressed', 'true')
    expect(within(channel).queryByRole('button', { name: 'Redefinir neste escopo' })).toBeNull()
    expect(within(channel).getByRole('button', { name: 'Redefinir em Host (global)' })).toBeInTheDocument()
    expect(within(channel).getByText('Arquivo:')).toBeInTheDocument()
    expect(within(channel).getByText('/home/u/.config/cerne/settings.toml')).toBeInTheDocument()
    // Linhas que gravam no escopo selecionado não repetem o arquivo do topo.
    expect(within(row('Grafo')).queryByText('Arquivo:')).toBeNull()
  })
})

describe('Settings — chave só-host grava e redefine no host (F-0315, crítica C11)', () => {
  const hostOnly = () =>
    fixture({
      settings: [
        ...fixture().settings,
        key({ id: 'test.hostflag', title: 'Host flag', scopes: ['host'], value: true, origin: 'host', stored: { host: true } }),
      ],
    })

  it('com Projeto selecionado, o checkbox de uma chave só-host grava no host', async () => {
    fetchSettings.mockResolvedValue(hostOnly())
    render(<Settings />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Host flag' })).getByRole('checkbox'))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('test.hostflag', 'host', false))
  })

  it('com Projeto selecionado, o redefinir de uma chave só-host remove do host', async () => {
    fetchSettings.mockResolvedValue(hostOnly())
    render(<Settings />)
    const flag = await screen.findByRole('listitem', { name: 'Host flag' })
    fireEvent.click(within(flag).getByRole('button', { name: 'Redefinir em Host (global)' }))
    await waitFor(() => expect(unsetSetting).toHaveBeenCalledWith('test.hostflag', 'host'))
  })
})

// Contraste WCAG (crítica C13): o texto pequeno da tela — Efetivo/Padrão, a dica
// do escopo, "Arquivo:" — usa um token com 4.5:1 sobre o fundo da página e o da
// linha em foco, nos dois temas; nunca a classe .muted (--faint, 3.08:1 no claro).
describe('Settings — contraste do texto secundário (F-0315, crítica C13)', () => {
  const css = readFileSync('src/app.css', 'utf8')
  const tokens = (block: string) =>
    Object.fromEntries([...block.matchAll(/--([\w-]+):\s*(#[0-9a-f]{3,6})/gi)].map((m) => [m[1], m[2]]))
  const light = tokens(/:root \{[^}]*\}/.exec(css)![0])
  const dark = tokens(/\[data-theme='dark'\] \{[^}]*\}/.exec(css)![0])
  const lum = (hex: string) => {
    const h = hex.length === 4 ? hex.replace(/\w/g, (c) => c + c).slice(1) : hex.slice(1)
    const [r, g, b] = [0, 2, 4].map((i) => {
      const c = parseInt(h.slice(i, i + 2), 16) / 255
      return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
    })
    return 0.2126 * r + 0.7152 * g + 0.0722 * b
  }
  const contrast = (a: string, b: string) => {
    const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x)
    return (hi + 0.05) / (lo + 0.05)
  }

  it.each(['.settings-meta', '.settings-hint', '.settings-file > span'])('%s alcança 4.5:1 nos dois temas', (sel) => {
    const rule = new RegExp(`${sel.replace(/[.>]/g, (c) => `\\${c}`)} \\{([^}]*)\\}`).exec(css)?.[1] ?? ''
    const token = /color: var\(--([\w-]+)\)/.exec(rule)?.[1]
    expect(token, `${sel} has no color token`).toBeDefined()
    for (const theme of [light, { ...light, ...dark }]) {
      for (const bg of ['bg', 'surface-2']) {
        expect(contrast(theme[token!], theme[bg])).toBeGreaterThanOrEqual(4.5)
      }
    }
  })

  it('nenhum desses textos usa a classe .muted', async () => {
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Grafo' })
    const nodes = [
      within(row('Grafo')).getByText('Padrão: ligado').parentElement!,
      screen.getByText(/versionado/),
      topFile()!,
    ]
    for (const n of nodes) expect(n).not.toHaveClass('muted')
  })
})

describe('Settings — cópia que falha avisa e seleciona o caminho (F-0315, crítica C14)', () => {
  it.each([
    ['sem navigator.clipboard', undefined],
    ['com a escrita recusada', { writeText: vi.fn(async () => Promise.reject(new Error('denied'))) }],
  ])('%s', async (_, clipboard) => {
    Object.defineProperty(navigator, 'clipboard', { value: clipboard, configurable: true })
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Grafo' })
    const top = topFile()!.parentElement!
    fireEvent.click(within(top).getByRole('button', { name: 'Copiar bloco de código' }))
    expect(await within(top).findByText('Não foi possível copiar — selecione o caminho')).toBeInTheDocument()
    expect(window.getSelection()?.toString()).toBe('/repo/.cernerc')
  })
})

describe('Settings — nome do projeto (F-0331)', () => {
  const region = async () => {
    render(<Settings />)
    return screen.findByRole('region', { name: 'Nome do projeto' })
  }
  const submit = (r: HTMLElement, value: string) => {
    fireEvent.change(within(r).getByRole('textbox', { name: 'Nome do projeto' }), { target: { value } })
    fireEvent.click(within(r).getByRole('button', { name: 'Salvar' }))
  }

  it('mostra o nome atual, o destino e grava o nome sem os espaços das pontas', async () => {
    renameProject.mockResolvedValue('Núcleo')
    const r = await region()
    expect(within(r).getByRole('textbox', { name: 'Nome do projeto' })).toHaveValue('Projeto A')
    expect(within(r).getByText('Grava no backend do projeto: vale para todo clone.')).toBeInTheDocument()
    submit(r, '  Núcleo ')
    await waitFor(() => expect(renameProject).toHaveBeenCalledWith('Núcleo'))
  })

  it.each([
    ['   ', 'O nome do projeto não pode ficar vazio.'],
    ['é'.repeat(65), 'O nome do projeto tem no máximo 64 caracteres.'],
    ['a\tb', 'O nome do projeto não pode ter quebra de linha nem caractere de controle.'],
  ])('crit. 4: %j é recusado na tela, com a regra, sem pedido', async (value, msg) => {
    const r = await region()
    submit(r, value)
    expect(within(r).getByRole('alert')).toHaveTextContent(msg)
    expect(renameProject).not.toHaveBeenCalled()
  })

  it.each([
    [new HTTPError('could not acquire backend lock: /repo/.cerne.lock', 409), 'O backend está ocupado ou mudou por outro caminho. Tente de novo.'],
    [new HTTPError('push rejected', 500), 'Não foi possível gravar o nome: push rejected'],
  ])('crit. 7: a falha %s fica junto do campo, mantém o texto e o nome do backend', async (err, msg) => {
    renameProject.mockRejectedValueOnce(err)
    const r = await region()
    submit(r, 'Novo nome')
    expect(await within(r).findByRole('alert')).toHaveTextContent(msg)
    expect(within(r).getByRole('textbox', { name: 'Nome do projeto' })).toHaveValue('Novo nome')
    expect(document.querySelector('.settings-project strong')).toHaveTextContent('Projeto A')

    renameProject.mockResolvedValueOnce('Novo nome')
    fireEvent.click(within(r).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(renameProject).toHaveBeenCalledTimes(2))
    expect(renameProject).toHaveBeenLastCalledWith('Novo nome')
  })

  it('crítica C9: da mensagem do servidor (stderr do git, multilinha) o alerta mostra só a primeira linha', async () => {
    renameProject.mockRejectedValueOnce(
      new HTTPError(
        "git push --porcelain origin refs/heads/main: exit status 1\nremote: denied\nerror: failed to push some refs to '/private/tmp/x/backend.git'",
        500,
      ),
    )
    const r = await region()
    submit(r, 'Novo nome')
    const alert = await within(r).findByRole('alert')
    expect(alert).toHaveTextContent(
      /^Não foi possível gravar o nome: git push --porcelain origin refs\/heads\/main: exit status 1$/,
    )
  })

  it('crit. 7: durante a escrita o botão diz Salvando… e um segundo clique não grava de novo', async () => {
    const write = deferred<string>()
    renameProject.mockReturnValue(write.promise)
    const r = await region()
    submit(r, 'Novo nome')
    const btn = await within(r).findByRole('button', { name: 'Salvando…' })
    expect(btn).toHaveAttribute('aria-disabled', 'true')
    expect(btn).not.toBeDisabled()
    fireEvent.click(btn)
    expect(renameProject).toHaveBeenCalledTimes(1)
    // Crítica C6: o que se digitasse agora sumiria na remontagem do sucesso.
    const input = within(r).getByRole('textbox', { name: 'Nome do projeto' })
    expect(input).toHaveAttribute('readonly')
    write.resolve('Novo nome')
    expect(await within(r).findByRole('button', { name: 'Salvar' })).not.toHaveAttribute('aria-disabled')
    expect(input).not.toHaveAttribute('readonly')
  })

  // Crítica C5: a lista relida remonta o campo com o nome novo; o foco não pode
  // cair no <body>, e o sucesso precisa ser anunciado. As duas ordens são
  // reais: o servidor emite "projects" antes de responder ao PUT.
  it.each([
    ['a resposta chega antes da lista relida', false],
    ['a lista relida chega antes da resposta', true],
  ])('crítica C5: %s — o foco volta ao campo remontado e o sucesso é anunciado', async (_, listFirst) => {
    const write = deferred<string>()
    renameProject.mockReturnValue(write.promise)
    const { rerender } = render(<Settings />)
    const r = await screen.findByRole('region', { name: 'Nome do projeto' })
    const input = within(r).getByRole('textbox', { name: 'Nome do projeto' })
    input.focus()
    fireEvent.change(input, { target: { value: 'Núcleo' } })
    fireEvent.submit(input.closest('form')!)
    const reread = () => {
      mockProjects = [{ pid: 'p1', name: 'Núcleo' }]
      rerender(<Settings />)
    }
    if (listFirst) reread()
    write.resolve('Núcleo')
    expect(await within(r).findByRole('status')).toHaveTextContent('Nome gravado.')
    if (!listFirst) reread()
    const fresh = within(r).getByRole('textbox', { name: 'Nome do projeto' })
    expect(fresh).not.toBe(input)
    expect(fresh).toHaveValue('Núcleo')
    await waitFor(() => expect(fresh).toHaveFocus())
  })

  it('crítica C5: a recusa fica ligada ao campo (aria-invalid e aria-describedby)', async () => {
    const r = await region()
    const input = within(r).getByRole('textbox', { name: 'Nome do projeto' })
    expect(input).not.toHaveAttribute('aria-invalid')
    submit(r, '   ')
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(input).toHaveAccessibleDescription(expect.stringContaining('O nome do projeto não pode ficar vazio.'))
    expect(within(r).queryByRole('status')).toBeNull()
  })

  it('crítica C13: o bloco do nome não depende da carga dos settings, e o texto digitado sobrevive a ela', async () => {
    fetchSettings.mockRejectedValueOnce(new Error('boom'))
    render(<Settings />)
    const status = await screen.findByRole('status')
    expect(status).toHaveTextContent('Erro ao carregar as configurações: boom')
    const field = () =>
      within(screen.getByRole('region', { name: 'Nome do projeto' })).getByRole('textbox', { name: 'Nome do projeto' })
    expect(field()).toHaveValue('Projeto A')
    fireEvent.change(field(), { target: { value: 'Digitado' } })
    fireEvent.click(within(status).getByRole('button', { name: 'Tentar de novo' }))
    await screen.findByRole('listitem', { name: 'Grafo' })
    expect(field()).toHaveValue('Digitado')
  })

  it('crit. 10: com o I18nProvider (jsdom = en), rótulo, destino e regra saem em inglês', async () => {
    render(
      <I18nProvider>
        <Settings />
      </I18nProvider>,
    )
    const r = await screen.findByRole('region', { name: 'Project name' })
    expect(within(r).getByText("Saved to the project's backend: applies to every clone.")).toBeInTheDocument()
    fireEvent.change(within(r).getByRole('textbox', { name: 'Project name' }), { target: { value: ' ' } })
    fireEvent.click(within(r).getByRole('button', { name: 'Save' }))
    expect(within(r).getByRole('alert')).toHaveTextContent('The project name cannot be empty.')
  })
})

// F-0392: a string key with declared values is a choice, not free text.
describe('Settings: chave de texto com valores declarados', () => {
  const gauntletDesc =
    "Turns the Gauntlet on or off for this project. With off (light mode), approve accepts a spec without a bar, complete accepts a result without a ## Gauntlet section, and lint stops charging both. Only the literal off turns it off; any other stored value counts as on. An agent cannot change this key through cerne settings: it is the project owner's decision."
  const gauntlet = (over: Partial<ResolvedSetting> = {}) =>
    key({
      id: 'gates.gauntlet',
      title: 'Gauntlet',
      type: 'string',
      default: 'on',
      enum: ['on', 'off'],
      scopes: ['project'],
      description: gauntletDesc,
      value: 'off',
      origin: 'project',
      stored: { project: 'off' },
      ...over,
    })
  const withGauntlet = (g = gauntlet()) => fixture({ settings: [...fixture().settings, g] })

  beforeEach(() => {
    cleanup()
    fetchSettings.mockReset()
    putSetting.mockReset()
  })

  it('enum exatamente on/off vira um checkbox rotulado pelo título, desmarcado quando o efetivo é off', async () => {
    fetchSettings.mockResolvedValue(withGauntlet())
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    expect(within(r).queryByRole('combobox')).toBeNull()
    expect(within(r).getByRole('checkbox', { name: 'Gauntlet' })).not.toBeChecked()
    expect(within(r).queryByRole('textbox')).toBeNull()
    expect(within(r).getByText(/Liga ou desliga o Gauntlet/)).toBeInTheDocument()
  })

  it('marcar o checkbox grava a string on no escopo editado; desmarcar grava off', async () => {
    fetchSettings.mockResolvedValue(withGauntlet())
    putSetting.mockResolvedValue(withGauntlet(gauntlet({ value: 'on', stored: { project: 'on' } })))
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    fireEvent.click(within(r).getByRole('checkbox', { name: 'Gauntlet' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.gauntlet', 'project', 'on'))
  })

  it('chave on/off que NÃO é só-humano: desmarcar grava off direto, sem pergunta', async () => {
    fetchSettings.mockResolvedValue(withGauntlet(gauntlet({ value: 'on', origin: 'default', stored: undefined })))
    putSetting.mockResolvedValue(withGauntlet())
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    const box = within(r).getByRole('checkbox', { name: 'Gauntlet' })
    expect(box).toBeChecked()
    fireEvent.click(box)
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.gauntlet', 'project', 'off'))
  })

  it('no I18nProvider (en) continua um checkbox rotulado pelo título', async () => {
    fetchSettings.mockResolvedValue(withGauntlet())
    render(
      <I18nProvider>
        <Settings />
      </I18nProvider>,
    )
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    expect(within(r).getByRole('checkbox', { name: 'Gauntlet' })).not.toBeChecked()
  })

  it('a linha Efetivo/Padrão traduz o valor: ligado/desligado em pt-BR, on/off em en', async () => {
    fetchSettings.mockResolvedValue(withGauntlet())
    const { unmount } = render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    expect(within(r).getByText('Efetivo: desligado, de Projeto')).toBeInTheDocument()
    expect(within(r).getByText('Padrão: ligado')).toBeInTheDocument()
    unmount()
    render(
      <I18nProvider>
        <Settings />
      </I18nProvider>,
    )
    const en = await screen.findByRole('listitem', { name: 'Gauntlet' })
    expect(within(en).getByText('Effective: off, from Project')).toBeInTheDocument()
    expect(within(en).getByText('Default: on')).toBeInTheDocument()
  })

  it('durante a escrita o checkbox fica aria-disabled e clicar de novo não grava', async () => {
    fetchSettings.mockResolvedValue(withGauntlet())
    let release = () => {}
    putSetting.mockImplementationOnce(() => new Promise<SettingsView>((r) => (release = () => r(withGauntlet()))))
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    const box = within(r).getByRole('checkbox', { name: 'Gauntlet' })
    fireEvent.click(box)
    await waitFor(() => expect(row('Gauntlet')).toHaveAttribute('aria-busy', 'true'))
    expect(box).toHaveAttribute('aria-disabled', 'true')
    fireEvent.click(box)
    expect(putSetting).toHaveBeenCalledTimes(1)
    release()
    await waitFor(() => expect(row('Gauntlet')).not.toHaveAttribute('aria-busy'))
  })

  it('lint.cli_output_language também é um select: o padrão vazio e en', async () => {
    const lang = key({
      id: 'lint.cli_output_language',
      title: 'CLI output language',
      type: 'string',
      default: '',
      enum: ['en'],
      scopes: ['project'],
      description: 'x',
      value: '',
    })
    fetchSettings.mockResolvedValue(fixture({ settings: [...fixture().settings, lang] }))
    putSetting.mockResolvedValue(fixture())
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Idioma da saída da CLI' })
    const select = within(r).getByRole('combobox') as HTMLSelectElement
    expect(select.value).toBe('')
    fireEvent.change(select, { target: { value: 'en' } })
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('lint.cli_output_language', 'project', 'en'))
  })
})

describe('Settings — grupos (F-0413)', () => {
  const grouped = () =>
    fixture({
      settings: [
        key({ id: 'test.name', title: 'Test name', type: 'string', default: '', scopes: ['host'], value: '', group: 'general' }),
        key({ id: 'gates.gauntlet', title: 'Gauntlet', type: 'string', default: 'on', scopes: ['project'], value: 'on', group: 'process' }),
        key({ id: 'graph.enabled', title: 'Graph', group: 'interface' }),
        key({ id: 'wiki.enabled', title: 'Wiki', group: 'interface' }),
      ],
    })
  const nav = () => within(screen.getByRole('navigation', { name: 'Grupos de configurações' }))

  beforeEach(() => {
    window.location.hash = '#/settings'
    fetchSettings.mockResolvedValue(grouped())
  })

  // F-0769 crit. 8
  it('F-0769 crit. 8: a descrição do grupo Geral não fala de canal', async () => {
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Test name' })
    expect(screen.getByText('Nome e tipo do projeto.')).toBeInTheDocument()
    expect(screen.queryByText(/canal/i)).toBeNull()
  })

  it('c4: a navegação lista só grupos com chave, e o nome do projeto conta para Geral', async () => {
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Test name' })
    expect(nav().getAllByRole('link').map((a) => a.textContent)).toEqual(['Geral', 'Processo', 'Interface'])
    cleanup()
    fetchSettings.mockResolvedValue(fixture({ settings: [key({ id: 'graph.enabled', title: 'Graph', group: 'interface' })] }))
    render(<Settings group="interface" />)
    await interfaceRow('Grafo')
    expect(nav().getAllByRole('link').map((a) => a.textContent)).toEqual(['Geral', 'Interface'])
  })

  it('c4: um grupo aberto mostra só as suas chaves; o aberto tem aria-current', async () => {
    render(<Settings group="process" />)
    await screen.findByRole('listitem', { name: 'Gauntlet' })
    expect(screen.queryByRole('listitem', { name: 'Grafo' })).toBeNull()
    expect(screen.queryByRole('listitem', { name: 'Wiki' })).toBeNull()
    expect(screen.queryByRole('textbox', { name: 'Nome do projeto' })).toBeNull()
    expect(nav().getByRole('link', { name: 'Processo' })).toHaveAttribute('aria-current', 'page')
    expect(nav().getByRole('link', { name: 'Interface' })).not.toHaveAttribute('aria-current')
    expect(nav().getByRole('link', { name: 'Interface' })).toHaveAttribute('href', '#/settings/interface')
  })

  it('c4: chave sem grupo (payload antigo) cai em Geral', async () => {
    fetchSettings.mockResolvedValue(fixture())
    render(<Settings group="general" />)
    expect(await screen.findByRole('listitem', { name: 'Grafo' })).toBeInTheDocument()
  })

  it('c4: abaixo de 640 px a navegação é um select rotulado que troca o hash', async () => {
    render(<Settings group="process" />)
    await screen.findByRole('listitem', { name: 'Gauntlet' })
    const select = screen.getByRole('combobox', { name: 'Grupos de configurações' })
    expect(select).toHaveValue('process')
    fireEvent.change(select, { target: { value: 'interface' } })
    expect(window.location.hash).toBe('#/settings/interface')
  })

  it('c5: com texto na busca aparecem chaves de todos os grupos, cada uma com o nome do grupo; limpar volta ao grupo aberto', async () => {
    render(<Settings group="process" />)
    await screen.findByRole('listitem', { name: 'Gauntlet' })
    const box = screen.getByRole('searchbox', { name: 'Buscar configurações' })
    fireEvent.change(box, { target: { value: 'enabled' } })
    const graph = screen.getByRole('listitem', { name: 'Grafo' })
    expect(within(graph).getByText('Interface')).toBeInTheDocument()
    expect(screen.getByRole('listitem', { name: 'Wiki' })).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: 'Gauntlet' })).toBeNull()
    fireEvent.change(box, { target: { value: '' } })
    expect(screen.getByRole('listitem', { name: 'Gauntlet' })).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: 'Grafo' })).toBeNull()
  })

  it('c6: o seletor Projeto | Host aparece em toda página de grupo', async () => {
    render(<Settings group="interface" />)
    await interfaceRow('Grafo')
    expect(screen.getByRole('group', { name: /escopo/i })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /^Host/ })).toBeInTheDocument()
  })
})

describe('Settings — livro-razão (F-0413)', () => {
  beforeEach(() => {
    window.location.hash = '#/settings'
  })

  it('checkbox afirmativo: o rótulo visível ao lado da caixa é o título; a descrição fica abaixo, por aria-describedby', async () => {
    render(<Settings />)
    const extra = await screen.findByRole('listitem', { name: 'Extra toggle' })
    const box = within(extra).getByRole('checkbox', { name: 'Extra toggle' })
    // F-0413 (crítica de fechamento): a caixa vive na coluna direita, sob o efetivo.
    const right = box.closest('.settings-row-control') as HTMLElement
    expect(right).not.toBeNull()
    expect(right.firstElementChild).toHaveTextContent('Efetivo: ligado, de Host')
    const desc = within(extra).getByText('An injected key the screen never heard of.')
    expect(right).not.toContainElement(desc)
    expect(box).toHaveAccessibleDescription('An injected key the screen never heard of.')
  })

  it('escopo visto sem valor e outro com valor: "Herdado de Host", sem "Também modificado em"', async () => {
    render(<Settings />)
    const extra = await screen.findByRole('listitem', { name: 'Extra toggle' })
    expect(within(extra).getByText('Herdado de Host')).toBeInTheDocument()
    expect(within(extra).queryByText(/Também modificado em/)).toBeNull()
  })

  it('en: "Inherited from Host"', async () => {
    render(
      <I18nProvider>
        <Settings />
      </I18nProvider>,
    )
    const extra = await screen.findByRole('listitem', { name: 'Extra toggle' })
    expect(within(extra).getByText('Inherited from Host')).toBeInTheDocument()
  })

  it('a precedência é dita junto do seletor de escopo', async () => {
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Extra toggle' })
    const sel = screen.getByRole('group', { name: /escopo/i })
    expect(within(sel.parentElement as HTMLElement).getByText('Projeto vence Host, que vence o padrão.')).toBeInTheDocument()
  })

  it('o chip do escopo de escrita é a exceção: só quando a chave grava fora do escopo visto', async () => {
    render(<Settings />)
    const extra = await screen.findByRole('listitem', { name: 'Extra toggle' })
    // O chip só aparece como exceção: a chave que grava fora do escopo visto.
    expect(within(extra).queryByText('Grava em Projeto')).toBeNull()
    expect(within(row('Test name')).getByText('Grava em Host (global)')).toBeInTheDocument()
  })
})

describe('Settings — nome do projeto na coluna (F-0413)', () => {
  it('o nome do projeto fica na mesma coluna de conteúdo do seletor de escopo, ao lado da navegação', async () => {
    render(<Settings group="general" />)
    await screen.findByRole('listitem', { name: 'Grafo' })
    const body = screen.getByRole('group', { name: /escopo/i }).closest('.settings-body') as HTMLElement
    expect(within(body).getByRole('textbox', { name: 'Nome do projeto' })).toBeInTheDocument()
    expect(body.parentElement).toContainElement(screen.getByRole('navigation', { name: 'Grupos de configurações' }))
  })
})

describe('Settings — editor numérico (F-0413)', () => {
  const withCount = () => fixture()
  it('Salvar grava o inteiro no escopo editado', async () => {
    fetchSettings.mockResolvedValue(withCount())
    putSetting.mockResolvedValue(withCount())
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Retry count' })
    fireEvent.change(within(r).getByRole('spinbutton'), { target: { value: '7' } })
    fireEvent.click(within(r).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('test.count', 'project', 7))
  })
  it('vazio redefine, como a chave de texto', async () => {
    fetchSettings.mockResolvedValue(withCount())
    unsetSetting.mockResolvedValue(withCount())
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Retry count' })
    fireEvent.change(within(r).getByRole('spinbutton'), { target: { value: '' } })
    fireEvent.click(within(r).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(unsetSetting).toHaveBeenCalledWith('test.count', 'project'))
  })
  it('não inteiro é recusado no cliente, sem escrita', async () => {
    fetchSettings.mockResolvedValue(withCount())
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Retry count' })
    fireEvent.change(within(r).getByRole('spinbutton'), { target: { value: '2.5' } })
    fireEvent.click(within(r).getByRole('button', { name: 'Salvar' }))
    expect(putSetting).not.toHaveBeenCalled()
    expect(await within(r).findByRole('alert')).toBeInTheDocument()
  })
})

describe('Settings — cabeçalho de escopo, busca e confirmação (F-0413)', () => {
  const onlyProject = () =>
    fixture({
      settings: [
        key({ id: 'gates.gauntlet', title: 'Gauntlet', type: 'string', default: 'on', enum: ['on', 'off'], scopes: ['project'], value: 'on', group: 'process' }),
        key({ id: 'test.name', title: 'Test name', type: 'string', default: '', scopes: ['host'], value: '', group: 'general' }),
        key({ id: 'graph.enabled', title: 'Graph', group: 'interface' }),
      ],
    })
  beforeEach(() => {
    fetchSettings.mockResolvedValue(onlyProject())
  })

  it('página em que nenhuma chave aceita os dois escopos: sem seletor, o escopo dito uma vez, sem chip por linha', async () => {
    render(<Settings group="process" />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    expect(screen.queryByRole('group', { name: /escopo/i })).toBeNull()
    expect(screen.getByText(/ficam no \.cernerc do projeto/)).toBeInTheDocument()
    expect(within(r).queryByText(/^Grava em/)).toBeNull()
  })

  it('General só-host: o texto fala do settings.toml do host', async () => {
    render(<Settings group="general" />)
    await screen.findByRole('listitem', { name: 'Test name' })
    expect(screen.queryByRole('group', { name: /escopo/i })).toBeNull()
    expect(screen.getByText(/ficam no settings\.toml deste host, fora de qualquer repositório, e valem para todos os projetos\./)).toBeInTheDocument()
  })

  it('página com chave dos dois escopos mantém o seletor', async () => {
    render(<Settings group="interface" />)
    await interfaceRow('Grafo')
    expect(screen.getByRole('group', { name: /escopo/i })).toBeInTheDocument()
  })

  it('o grupo aberto tem título e descrição visíveis; com busca ninguém é a página atual', async () => {
    render(<Settings group="process" />)
    await screen.findByRole('listitem', { name: 'Gauntlet' })
    expect(screen.getByRole('heading', { name: 'Processo' })).toBeInTheDocument()
    expect(screen.getByText('Portões do ciclo de vida e regras do lint.')).toBeInTheDocument()
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar configurações' }), { target: { value: 'graph' } })
    const nav = within(screen.getByRole('navigation', { name: 'Grupos de configurações' }))
    expect(nav.queryByRole('link', { current: 'page' })).toBeNull()
  })

  it('clicar num grupo com busca ativa limpa a busca', async () => {
    render(<Settings group="process" />)
    await screen.findByRole('listitem', { name: 'Gauntlet' })
    const box = screen.getByRole('searchbox', { name: 'Buscar configurações' })
    fireEvent.change(box, { target: { value: 'graph' } })
    fireEvent.click(within(screen.getByRole('navigation', { name: 'Grupos de configurações' })).getByRole('link', { name: 'Interface' }))
    expect(box).toHaveValue('')
  })

  it('escrita com sucesso: confirmação em região aria-live (não role=status: os testes de escrita da F-0315 exigem nenhum status após o sucesso), com o lembrete do .cernerc no escopo Projeto', async () => {
    putSetting.mockResolvedValue(onlyProject())
    render(<Settings group="interface" />)
    const r = await interfaceRow('Grafo')
    fireEvent.click(within(r).getByRole('checkbox', { name: 'Grafo' }))
    // F-0728 crit. 1: the write reached this copy only.
    expect(await within(r).findByText('Salvo só no .cernerc desta cópia — lembre de commitar: as outras recebem depois do merge.')).toHaveAttribute('aria-live', 'polite')
  })

  it('a confirmação some na próxima interação com a linha', async () => {
    putSetting.mockResolvedValueOnce(onlyProject())
    render(<Settings group="interface" />)
    const r = await interfaceRow('Grafo')
    const box = within(r).getByRole('checkbox', { name: 'Grafo' })
    fireEvent.click(box)
    await within(r).findByText(/^Salvo/)
    putSetting.mockImplementationOnce(() => new Promise<SettingsView>(() => {}))
    fireEvent.click(box)
    expect(within(r).queryByText(/^Salvo/)).toBeNull()
  })

  it('o erro do campo numérico entra no aria-describedby do campo', async () => {
    fetchSettings.mockResolvedValue(fixture())
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Retry count' })
    const num = within(r).getByRole('spinbutton')
    fireEvent.change(num, { target: { value: '2.5' } })
    fireEvent.click(within(r).getByRole('button', { name: 'Salvar' }))
    await within(r).findByRole('alert')
    expect(num).toHaveAccessibleDescription(/Informe um número inteiro/)
  })
})

describe('Settings — alvo do toggle, busca estável e textos (F-0413)', () => {
  beforeEach(() => {
    window.location.hash = '#/settings'
  })

  it('clicar (ou duplo clique) no título não grava: só o toggle da coluna direita é alvo', async () => {
    putSetting.mockResolvedValue(fixture())
    render(<Settings />)
    const extra = await screen.findByRole('listitem', { name: 'Extra toggle' })
    const box = within(extra).getByRole('checkbox', { name: 'Extra toggle' })
    const title = within(extra).getByText('Extra toggle')
    expect(title.closest('label')).toBeNull()
    expect(box).toBeChecked()
    fireEvent.click(title)
    fireEvent.doubleClick(title)
    expect(putSetting).not.toHaveBeenCalled()
    expect(box).toBeChecked()
  })

  it('a caixa fica num label.settings-toggle com a palavra de estado visível, fora do nome acessível', async () => {
    render(<Settings />)
    const extra = await screen.findByRole('listitem', { name: 'Extra toggle' })
    const box = within(extra).getByRole('checkbox', { name: 'Extra toggle' })
    const toggle = box.closest('label.settings-toggle') as HTMLElement
    expect(toggle).not.toBeNull()
    expect(within(toggle).getByText('Ligado')).toBeInTheDocument()
    expect(box).toHaveAccessibleName('Extra toggle')
  })

  it('a região aria-live da confirmação fica sempre montada, vazia quando não há o que dizer', async () => {
    render(<Settings />)
    const extra = await screen.findByRole('listitem', { name: 'Extra toggle' })
    const live = extra.querySelector('[aria-live="polite"]')
    expect(live).not.toBeNull()
    expect(live).toBeEmptyDOMElement()
  })

  it('com busca, o cabeçalho do grupo fica no lugar e troca o texto; sem resultado, o seletor de escopo continua', async () => {
    render(<Settings />)
    await screen.findByRole('listitem', { name: 'Extra toggle' })
    const box = screen.getByRole('searchbox', { name: 'Buscar configurações' })
    fireEvent.change(box, { target: { value: 'extra' } })
    expect(screen.getByRole('heading', { name: 'Resultados em todos os grupos' })).toBeInTheDocument()
    fireEvent.change(box, { target: { value: 'zzz' } })
    // O seletor de escopo fica montado: o campo de busca nunca pula.
    expect(screen.getByRole('group', { name: /escopo/i })).toBeInTheDocument()
  })

  it('enum com valor vazio mostra "Nenhum" (en: "None") em vez de "(vazio)"', async () => {
    const lang = key({ id: 'lint.cli_output_language', title: 'CLI output language', type: 'string', default: '', enum: ['en'], scopes: ['project'], description: 'x', value: '' })
    fetchSettings.mockResolvedValue(fixture({ settings: [...fixture().settings, lang] }))
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Idioma da saída da CLI' })
    expect(within(within(r).getByRole('combobox')).getAllByRole('option').map((o) => o.textContent)).toEqual(['Nenhum', 'en'])
  })

  it('o título da linha e o do bloco do nome do projeto são h3 sob o h2 do grupo', async () => {
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Grafo' })
    expect(within(r).getByRole('heading', { level: 3 })).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 3, name: 'Nome do projeto' })).toBeInTheDocument()
  })
})

describe('Settings — chave só-humano (F-0413)', () => {
  const gate = (over: Partial<ResolvedSetting> = {}) =>
    key({ id: 'gates.gauntlet', title: 'Gauntlet', type: 'string', default: 'on', enum: ['on', 'off'], scopes: ['project'], value: 'on', human_only: true, ...over })
  const load = (g = gate()) => fetchSettings.mockResolvedValue(fixture({ settings: [...fixture().settings, g] }))
  const box = (r: HTMLElement) => within(r).getByRole('checkbox', { name: 'Gauntlet' })

  beforeEach(() => {
    window.location.hash = '#/settings'
    putSetting.mockResolvedValue(fixture())
  })

  it('o selo "Só humano" aparece só na chave só-humano', async () => {
    load()
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    expect(within(r).getByText('Só humano')).toBeInTheDocument()
    expect(within(row('Grafo')).queryByText('Só humano')).toBeNull()
  })

  it('desligar pergunta antes; só grava off depois de Desligar', async () => {
    load()
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    fireEvent.click(box(r))
    expect(putSetting).not.toHaveBeenCalled()
    const group = within(r).getByRole('group', { name: /^Esta chave é só do dono do projeto\. Desligar Gauntlet grava off no \.cernerc, versionado — lembre de commitar; dá para religar aqui\./ })
    // O foco abre no Cancelar, a escolha segura.
    expect(within(group).getByRole('button', { name: 'Cancelar' })).toHaveFocus()
    fireEvent.click(within(group).getByRole('button', { name: 'Desligar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.gauntlet', 'project', 'off'))
  })

  it('Cancelar não grava, mantém a caixa marcada e devolve o foco a ela', async () => {
    load()
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    fireEvent.click(box(r))
    fireEvent.click(within(r).getByRole('button', { name: 'Cancelar' }))
    expect(putSetting).not.toHaveBeenCalled()
    expect(box(r)).toBeChecked()
    expect(box(r)).toHaveFocus()
    expect(within(r).queryByRole('button', { name: 'Desligar' })).toBeNull()
  })

  it('Esc cancela', async () => {
    load()
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    fireEvent.click(box(r))
    fireEvent.keyDown(within(r).getByRole('button', { name: 'Desligar' }), { key: 'Escape' })
    expect(putSetting).not.toHaveBeenCalled()
    expect(within(r).queryByRole('button', { name: 'Desligar' })).toBeNull()
  })

  it('ligar grava direto, sem pergunta', async () => {
    load(gate({ value: 'off', stored: { project: 'off' }, origin: 'project' }))
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    fireEvent.click(box(r))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.gauntlet', 'project', 'on'))
  })

  it('en: texto e botões em inglês', async () => {
    load()
    render(
      <I18nProvider>
        <Settings />
      </I18nProvider>,
    )
    const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
    expect(within(r).getByText('Human only')).toBeInTheDocument()
    fireEvent.click(box(r))
    expect(within(r).getByRole('group', { name: /^This key is the project owner's alone\. Turning Gauntlet off writes off to \.cernerc, versioned — remember to commit; you can turn it back on here\./ })).toBeInTheDocument()
    expect(within(r).getByRole('button', { name: 'Turn off' })).toBeInTheDocument()
    expect(within(r).getByRole('button', { name: 'Cancel' })).toBeInTheDocument()
  })
})

describe('Settings — proveniência na descrição do controle (F-0413)', () => {
  it('o select tem o efetivo e a origem na descrição acessível', async () => {
    const lang = key({ id: 'lint.cli_output_language', title: 'CLI output language', type: 'string', default: '', enum: ['en'], scopes: ['project'], description: 'x', value: '' })
    fetchSettings.mockResolvedValue(fixture({ settings: [lang] }))
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Idioma da saída da CLI' })
    expect(within(r).getByRole('combobox')).toHaveAccessibleDescription(/^x.*Efetivo: Nenhum \(padrão\)/)
  })
})

describe('Settings — achados do crítico (F-0413)', () => {
  beforeEach(() => {
    window.location.hash = '#/settings'
  })

  it('#1 número que o navegador não consegue ler (badInput) não grava nem apaga: mostra o erro', async () => {
    fetchSettings.mockResolvedValue(fixture())
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Retry count' })
    const num = within(r).getByRole('spinbutton')
    Object.defineProperty(num, 'validity', { value: { badInput: true, valid: false } })
    fireEvent.change(num, { target: { value: '' } })
    fireEvent.click(within(r).getByRole('button', { name: 'Salvar' }))
    expect(putSetting).not.toHaveBeenCalled()
    expect(unsetSetting).not.toHaveBeenCalled()
    expect(await within(r).findByRole('alert')).toBeInTheDocument()
  })

  it('#4 a confirmação "Salvo" não atravessa a troca de projeto', async () => {
    putSetting.mockResolvedValue(fixture())
    const { rerender } = render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Grafo' })
    fireEvent.click(within(r).getByRole('checkbox', { name: 'Grafo' }))
    await within(r).findByText(/^Salvo/)
    mockPid = 'p2'
    rerender(<Settings />)
    const r2 = await screen.findByRole('listitem', { name: 'Grafo' })
    expect(within(r2).queryByText(/^Salvo/)).toBeNull()
  })

  it('#7 a busca vem antes do cabeçalho do grupo e do escopo, numa página de escopo único', async () => {
    fetchSettings.mockResolvedValue(
      fixture({ settings: [key({ id: 'gates.gauntlet', title: 'Gauntlet', type: 'string', default: 'on', enum: ['on', 'off'], scopes: ['project'], value: 'on', group: 'process' })] }),
    )
    render(<Settings group="process" />)
    await screen.findByRole('listitem', { name: 'Gauntlet' })
    const box = screen.getByRole('searchbox', { name: 'Buscar configurações' })
    const before = box
    expect(box.compareDocumentPosition(screen.getByRole('heading', { name: 'Processo' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(box.compareDocumentPosition(screen.getByText(/ficam no \.cernerc/)) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    fireEvent.change(box, { target: { value: 'gaunt' } })
    expect(screen.getByRole('searchbox', { name: 'Buscar configurações' })).toBe(before)
  })

  it('#9 grupo sem chave na URL abre Geral', async () => {
    fetchSettings.mockResolvedValue(fixture({ settings: [key({ id: 'test.name', title: 'Test name', type: 'string', default: '', scopes: ['host'], value: '', group: 'general' })] }))
    render(<Settings group="ai" />)
    expect(await screen.findByRole('listitem', { name: 'Test name' })).toBeInTheDocument()
    expect(within(screen.getByRole('navigation', { name: 'Grupos de configurações' })).getByRole('link', { name: 'Geral' })).toHaveAttribute('aria-current', 'page')
  })

  describe('confirmação genérica e trava de escrita', () => {
    const gate = (over: Partial<ResolvedSetting> = {}) =>
      key({ id: 'gates.gauntlet', title: 'Gauntlet', type: 'string', default: 'on', enum: ['on', 'off'], scopes: ['project'], value: 'on', human_only: true, ...over })
    const load = (g = gate()) => fetchSettings.mockResolvedValue(fixture({ settings: [...fixture().settings, g] }))

    it('#11 chave só-humano do host: a pergunta cita o título e o settings.toml, sem "versionado"', async () => {
      load(gate({ id: 'test.hostgate', title: 'Host gate', type: 'bool', default: true, enum: undefined, scopes: ['host'], value: true }))
      render(<Settings />)
      const r = await screen.findByRole('listitem', { name: 'Host gate' })
      fireEvent.click(within(r).getByRole('checkbox', { name: 'Host gate' }))
      const g = within(r).getByRole('group')
      expect(g).toHaveTextContent('Desligar Host gate grava off no settings.toml; dá para religar aqui.')
      expect(g).not.toHaveTextContent(/versionado/)
    })

    it('#6 "Desligar" respeita a trava: com a linha ocupada não grava e fica aria-disabled', async () => {
      load(gate({ origin: 'project', stored: { project: 'on' } }))
      unsetSetting.mockImplementation(() => new Promise<SettingsView>(() => {}))
      render(<Settings />)
      const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
      fireEvent.click(within(r).getByRole('checkbox', { name: 'Gauntlet' }))
      fireEvent.click(within(r).getByRole('button', { name: 'Redefinir neste escopo' }))
      await waitFor(() => expect(row('Gauntlet')).toHaveAttribute('aria-busy', 'true'))
      const yes = within(r).getByRole('button', { name: 'Desligar' })
      expect(yes).toHaveAttribute('aria-disabled', 'true')
      fireEvent.click(yes)
      expect(putSetting).not.toHaveBeenCalled()
    })

    it('#13 depois de Desligar o foco volta à caixa, também quando a escrita falha', async () => {
      load()
      putSetting.mockRejectedValue(new Error('boom'))
      render(<Settings />)
      const r = await screen.findByRole('listitem', { name: 'Gauntlet' })
      fireEvent.click(within(r).getByRole('checkbox', { name: 'Gauntlet' }))
      fireEvent.click(within(r).getByRole('button', { name: 'Desligar' }))
      await waitFor(() => expect(putSetting).toHaveBeenCalled())
      expect(within(r).getByRole('checkbox', { name: 'Gauntlet' })).toHaveFocus()
    })
  })
})

// B-0025: a browser dispatching a real click runs a microtask checkpoint
// between React's capture-phase and bubble-phase root listeners. A row state
// update in the capture phase re-renders there, the controlled control snaps
// back to its old value, and onChange (bubble) never sees the new one.
// fireEvent dispatches from JS and has no checkpoint; flushSync at the target
// stands in for it.
describe('Settings — a real click reaches the write (B-0025)', () => {
  const checkpointAt = (el: Element, type: string) => el.addEventListener(type, () => flushSync(() => {}))

  it('a toggle writes when a re-render runs between capture and bubble', async () => {
    render(<Settings />)
    const box = within(await screen.findByRole('listitem', { name: 'Mapa mental' })).getByRole('checkbox')
    checkpointAt(box, 'click')
    fireEvent.click(box)
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('mindmap.enabled', 'project', false))
  })
})

// F-0449: the integration keys as the registry serves them (criteria 1 to 3).
// Titles are fixture-only, outside the pt-BR catalog, so they render as given.
describe('Settings — integration keys (F-0449)', () => {
  const field = (id: string, title: string, over: Record<string, unknown> = {}) =>
    ({ id, title, type: 'string', default: '', scopes: ['project'], description: '', ...over }) as NonNullable<
      ResolvedSetting['fields']
    >[number]
  const gh = { name: 'gh', kind: 'github', url: 'https://github.com/o/issues' }
  const other = { name: 'other', kind: 'github', url: 'https://github.com/o/other' }
  const integration = (over: Partial<ResolvedSetting> & Pick<ResolvedSetting, 'id'>) =>
    key({ scopes: ['project'], group: 'integrations', description: `What ${over.id} does.`, ...over })
  const trackers = (rows: Record<string, string>[]) =>
    integration({
      id: 'mirror.trackers',
      title: 'Issue trackers (fixture)',
      type: 'records',
      default: [],
      human_only: true,
      fields: [field('name', 'Tracker name'), field('kind', 'Tracker kind', { enum: ['github'] }), field('url', 'Issues URL'), field('label', 'Import label')],
      value: rows,
      origin: 'project',
      stored: { project: rows },
    })
  const view = (rows: Record<string, string>[] = [gh]): SettingsView => ({
    files: { project: '/repo/.cernerc', host: '/home/u/.config/cerne/settings.toml' },
    settings: [
      key({ id: 'graph.enabled', title: 'Graph', group: 'interface', description: 'Shows the Graph tab in the UI. Off hides it.' }),
      integration({ id: 'delivery.commit_url', title: 'Commit URL (fixture)', type: 'string', default: '', value: 'https://github.com/o/r/commit/{sha}', origin: 'project', stored: { project: 'https://github.com/o/r/commit/{sha}' } }),
      integration({ id: 'delivery.forge', title: 'Delivery forge (fixture)', type: 'string', default: '', enum: ['github', 'gitlab', 'gitea'], value: 'github', origin: 'project', stored: { project: 'github' } }),
      integration({ id: 'delivery.pr_url', title: 'PR URL (fixture)', type: 'string', default: '', value: '' }),
      integration({ id: 'mirror.close_on', title: 'Close issues on (fixture)', type: 'string', default: 'accept', enum: ['accept', 'merge'], value: 'accept' }),
      integration({ id: 'mirror.enabled', title: 'Mirror (fixture)', type: 'bool', default: false, value: false, human_only: true }),
      trackers(rows),
    ],
  })
  const titles = ['Commit URL (fixture)', 'Delivery forge (fixture)', 'PR URL (fixture)', 'Close issues on (fixture)', 'Mirror (fixture)', 'Issue trackers (fixture)']
  const trackerRow = () => row('Issue trackers (fixture)')
  // The table's data rows: the ones with a field to type in.
  const dataRows = () =>
    within(within(trackerRow()).getByRole('table'))
      .getAllByRole('row')
      .filter((tr) => within(tr).queryAllByRole('textbox').length > 0)
  const text = (tr: HTMLElement, name: RegExp) => within(tr).getByRole('textbox', { name }) as HTMLInputElement
  const kind = (tr: HTMLElement) => within(tr).getByRole('combobox', { name: /Tracker kind/ }) as HTMLSelectElement
  const save = () => fireEvent.click(within(trackerRow()).getByRole('button', { name: /salvar|save/i }))
  // An omitted label and an empty one are the same record.
  const sent = () => {
    const call = putSetting.mock.calls.at(-1)
    if (!call) throw new Error('putSetting was not called')
    const [id, scope, value] = call
    const rows = (value as Record<string, string>[]).map((r) => Object.fromEntries(Object.entries(r).filter(([, v]) => v !== '')))
    return { id, scope, rows }
  }

  beforeEach(() => {
    fetchSettings.mockResolvedValue(view())
    putSetting.mockResolvedValue(view())
  })

  it('integrations: as seis chaves aparecem no grupo, com o forge num select e os trackers numa tabela', async () => {
    render(<Settings group="integrations" />)
    for (const title of titles) expect(await screen.findByRole('listitem', { name: title })).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: 'Grafo' })).toBeNull()
    const forge = within(row('Delivery forge (fixture)')).getByRole('combobox') as HTMLSelectElement
    expect([...forge.options].map((o) => o.value)).toEqual(expect.arrayContaining(['github', 'gitlab', 'gitea']))
    expect(forge.value).toBe('github')
    expect(within(trackerRow()).getByRole('table')).toBeInTheDocument()
  })

  it('human-only: o selo aparece em mirror.enabled e mirror.trackers, e só nelas', async () => {
    render(<Settings group="integrations" />)
    await screen.findByRole('listitem', { name: 'Issue trackers (fixture)' })
    for (const title of titles) {
      const human = title === 'Mirror (fixture)' || title === 'Issue trackers (fixture)'
      expect(within(row(title)).queryByText('Só humano') !== null).toBe(human)
    }
  })

  it('records: cada registro é uma linha da tabela, com um campo por coluna e o tipo num select', async () => {
    render(<Settings group="integrations" />)
    await screen.findByRole('listitem', { name: 'Issue trackers (fixture)' })
    const rows = dataRows()
    expect(rows).toHaveLength(1)
    expect(text(rows[0], /Tracker name/).value).toBe('gh')
    expect(text(rows[0], /Issues URL/).value).toBe('https://github.com/o/issues')
    expect(text(rows[0], /Import label/).value).toBe('')
    expect(kind(rows[0]).value).toBe('github')
  })

  it('records: incluir e editar linhas envia a lista inteira', async () => {
    render(<Settings group="integrations" />)
    await screen.findByRole('listitem', { name: 'Issue trackers (fixture)' })
    fireEvent.change(text(dataRows()[0], /Import label/), { target: { value: 'public' } })
    fireEvent.click(within(trackerRow()).getByRole('button', { name: /incluir|adicionar|add/i }))
    const rows = dataRows()
    expect(rows).toHaveLength(2)
    fireEvent.change(text(rows[1], /Tracker name/), { target: { value: 'other' } })
    fireEvent.change(kind(rows[1]), { target: { value: 'github' } })
    fireEvent.change(text(rows[1], /Issues URL/), { target: { value: 'https://github.com/o/other' } })
    save()
    await waitFor(() => expect(putSetting).toHaveBeenCalled())
    expect(sent()).toEqual({ id: 'mirror.trackers', scope: 'project', rows: [{ ...gh, label: 'public' }, other] })
  })

  it('records: remover uma linha envia a lista sem ela', async () => {
    fetchSettings.mockResolvedValue(view([gh, other]))
    render(<Settings group="integrations" />)
    await screen.findByRole('listitem', { name: 'Issue trackers (fixture)' })
    expect(dataRows()).toHaveLength(2)
    fireEvent.click(within(dataRows()[0]).getByRole('button', { name: /remover|excluir|remove|delete/i }))
    expect(dataRows()).toHaveLength(1)
    save()
    await waitFor(() => expect(putSetting).toHaveBeenCalled())
    expect(sent()).toEqual({ id: 'mirror.trackers', scope: 'project', rows: [other] })
  })

  it('records: a recusa do servidor aparece na linha dos trackers', async () => {
    putSetting.mockRejectedValue(new HTTPError('mirror.trackers: invalid setting value: unknown tracker kind "jira" (supported: github)', 400))
    render(<Settings group="integrations" />)
    await screen.findByRole('listitem', { name: 'Issue trackers (fixture)' })
    fireEvent.change(text(dataRows()[0], /Import label/), { target: { value: 'public' } })
    save()
    expect(
      await within(trackerRow()).findByText('Não foi possível gravar: O servidor recusou o valor ou o escopo desta configuração.'),
    ).toBeInTheDocument()
  })

  // F-0567 crit. 2: the records editor shows the approval statuses column in
  // both languages, sends the field, and a non-Jira record's refusal shows.
  describe('approved_statuses (F-0567)', () => {
    const withStatuses = (rows: Record<string, string>[]) => {
      const v = view(rows)
      const t = v.settings.find((s) => s.id === 'mirror.trackers')!
      t.fields = [...t.fields!, field('approved_statuses', 'Approval statuses')]
      return v
    }
    for (const [lang, header] of [
      ['pt-BR', 'Status de aprovação'],
      ['en', 'Approval statuses'],
    ] as const) {
      it(`${lang}: a coluna dos status de aprovação`, async () => {
        localStorage.setItem('cerne-lang', lang)
        fetchSettings.mockResolvedValue(withStatuses([gh]))
        render(
          <I18nProvider>
            <Settings group="integrations" />
          </I18nProvider>,
        )
        await screen.findByRole('listitem', { name: 'Issue trackers (fixture)' })
        expect(within(within(trackerRow()).getByRole('table')).getByRole('columnheader', { name: header })).toBeInTheDocument()
      })
    }

    it('o campo vai no registro, e a recusa num tracker que não é Jira aparece na linha', async () => {
      fetchSettings.mockResolvedValue(withStatuses([gh]))
      putSetting.mockRejectedValue(
        new HTTPError('mirror.trackers: invalid setting value: approved_statuses on a tracker that lists no issue status: kind "github"; leave the field empty', 400),
      )
      render(<Settings group="integrations" />)
      await screen.findByRole('listitem', { name: 'Issue trackers (fixture)' })
      fireEvent.change(text(dataRows()[0], /Status de aprovação/), { target: { value: 'Ready for Dev' } })
      save()
      await waitFor(() => expect(putSetting).toHaveBeenCalled())
      expect(sent()).toEqual({ id: 'mirror.trackers', scope: 'project', rows: [{ ...gh, approved_statuses: 'Ready for Dev' }] })
      expect(
        await within(trackerRow()).findByText('Não foi possível gravar: O servidor recusou o valor ou o escopo desta configuração.'),
      ).toBeInTheDocument()
    })
  })
})

// F-0477 crit. 12: the registry's hooks.auto_refresh shows in the integrations
// group with its title in both languages, and the switch writes it.
describe('Settings — hooks.auto_refresh (F-0477)', () => {
  const autoRefresh = key({
    id: 'hooks.auto_refresh',
    title: 'Refresh hooks and guide',
    group: 'integrations',
    description:
      "On renews an agent's hooks and authoring guide by themselves, at the session start and in cerne next, when every managed file is one a past cerne release wrote and none was edited; the change applies from the next session. Off leaves them alone and only warns that they are out of date (cerne update renews them).",
  })
  const view = (k = autoRefresh): SettingsView => ({ files: { project: '/repo/.cernerc', host: '/h/settings.toml' }, settings: [k] })

  it('appears in the integrations group in pt-BR and in English', async () => {
    fetchSettings.mockResolvedValue(view())
    render(<Settings group="integrations" />)
    expect(await screen.findByRole('listitem', { name: 'Renovar ganchos e guia' })).toBeInTheDocument()
    cleanup()
    render(
      <I18nProvider>
        <Settings group="integrations" />
      </I18nProvider>,
    )
    expect(await screen.findByRole('listitem', { name: 'Refresh hooks and guide' })).toBeInTheDocument()
  })

  it('toggling it off writes the key to the selected scope', async () => {
    fetchSettings.mockResolvedValue(view())
    putSetting.mockResolvedValue(view({ ...autoRefresh, value: false, origin: 'project', stored: { project: false } }))
    render(<Settings group="integrations" />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Renovar ganchos e guia' })).getByRole('checkbox'))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('hooks.auto_refresh', 'project', false))
  })
})

// F-0548 crit. 15: the registry's hooks.research_reminder shows in the
// integrations group with its title in both languages, and the switch writes it.
describe('Settings — hooks.research_reminder (F-0548)', () => {
  const reminder = key({
    id: 'hooks.research_reminder',
    title: 'Research reminder',
    group: 'integrations',
    description:
      'On reminds the agent, at the end of a Claude Code turn with 3 or more web searches or fetches and no research recorded, to record it with cerne research new, once per session. Off drops only that reminder; the rest of the stop check stays.',
  })
  const view = (k = reminder): SettingsView => ({ files: { project: '/repo/.cernerc', host: '/h/settings.toml' }, settings: [k] })

  it('appears in the integrations group in pt-BR and in English', async () => {
    fetchSettings.mockResolvedValue(view())
    render(<Settings group="integrations" />)
    expect(await screen.findByRole('listitem', { name: 'Lembrete de pesquisa' })).toBeInTheDocument()
    cleanup()
    render(
      <I18nProvider>
        <Settings group="integrations" />
      </I18nProvider>,
    )
    expect(await screen.findByRole('listitem', { name: 'Research reminder' })).toBeInTheDocument()
  })

  it('toggling it off writes the key to the selected scope', async () => {
    fetchSettings.mockResolvedValue(view())
    putSetting.mockResolvedValue(view({ ...reminder, value: false, origin: 'project', stored: { project: false } }))
    render(<Settings group="integrations" />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Lembrete de pesquisa' })).getByRole('checkbox'))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('hooks.research_reminder', 'project', false))
  })
})

// F-0614 crit. 10: hooks.work_reminder shows in the integrations group with
// its title in both languages and the switch writes it.
describe('Settings — hooks.work_reminder (F-0614)', () => {
  const reminder = key({
    id: 'hooks.work_reminder',
    title: 'Work reminder',
    group: 'integrations',
    description:
      "On reminds the agent at the end of a Claude Code turn, in two cases. In a session bound to no work, after a turn of more than two tool calls or with a file edit, to open one with cerne work start, so its tokens and time are recorded when it closes (once per session). On a work whose log is still empty, after a turn of five or more tool calls, to record its findings with cerne work log (once per session and work). In a knowledge project both wait for a turn that edited a file. Each reminder continues the turn, so it costs one turn continuation. Off drops both; the rest of the stop check stays.",
  })
  const view = (k = reminder): SettingsView => ({ files: { project: '/repo/.cernerc', host: '/h/settings.toml' }, settings: [k] })

  it('appears in the integrations group in pt-BR and in English', async () => {
    fetchSettings.mockResolvedValue(view())
    render(<Settings group="integrations" />)
    const item = await screen.findByRole('listitem', { name: 'Lembrete de trabalho' })
    // F-0646 crit. 7: the registry's description, translated.
    expect(within(item).getByText(/mais de duas chamadas de ferramenta ou com edição de arquivo/)).toBeInTheDocument()
    cleanup()
    render(
      <I18nProvider>
        <Settings group="integrations" />
      </I18nProvider>,
    )
    expect(await screen.findByRole('listitem', { name: 'Work reminder' })).toBeInTheDocument()
  })

  it('toggling it off writes the key to the selected scope', async () => {
    fetchSettings.mockResolvedValue(view())
    putSetting.mockResolvedValue(view({ ...reminder, value: false, origin: 'project', stored: { project: false } }))
    render(<Settings group="integrations" />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Lembrete de trabalho' })).getByRole('checkbox'))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('hooks.work_reminder', 'project', false))
  })
})

// F-0515 crit. 5: os gates de aprovação e de aceite, com rótulo de chave e de
// valor nos dois idiomas, o selo só-humano e a pergunta ao sair do padrão.
describe('Settings — gates de aprovação e de aceite (F-0515)', () => {
  const approve = (over: Partial<ResolvedSetting> = {}) =>
    key({ id: 'gates.approve', title: 'Spec approval', type: 'string', default: 'human', enum: ['human', 'auto'], scopes: ['project'], value: 'human', human_only: true, ...over })
  const accept = (over: Partial<ResolvedSetting> = {}) =>
    key({ id: 'gates.accept', title: 'Delivery acceptance', type: 'string', default: 'human', enum: ['human', 'merge', 'auto'], scopes: ['project'], value: 'human', human_only: true, ...over })
  const load = (a = approve(), c = accept()) => fetchSettings.mockResolvedValue(fixture({ settings: [a, c] }))
  const options = (r: HTMLElement) => within(r).getAllByRole('option').map((o) => o.textContent)

  beforeEach(() => {
    window.location.hash = '#/settings'
    putSetting.mockResolvedValue(fixture())
    unsetSetting.mockResolvedValue(fixture())
  })

  for (const [lang, names, labels, badge] of [
    ['pt-BR', ['Aprovação da spec', 'Aceite da entrega'], [['Uma pessoa', 'Automático'], ['Uma pessoa', 'No merge do PR', 'Automático']], 'Só humano'],
    ['en', ['Spec approval', 'Delivery acceptance'], [['A person', 'Automatic'], ['A person', 'On the PR merge', 'Automatic']], 'Human only'],
  ] as const) {
    it(`${lang}: rótulos das chaves e dos valores, e o selo`, async () => {
      localStorage.setItem('cerne-lang', lang)
      load()
      render(
        <I18nProvider>
          <Settings />
        </I18nProvider>,
      )
      for (const [i, name] of names.entries()) {
        const r = await screen.findByRole('listitem', { name })
        expect(within(r).getByText(badge)).toBeInTheDocument()
        expect(options(r)).toEqual(labels[i])
      }
    })
  }

  it('sair do padrão pergunta antes; só grava depois de Mudar', async () => {
    load()
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Aceite da entrega' })
    fireEvent.change(within(r).getByRole('combobox'), { target: { value: 'auto' } })
    expect(putSetting).not.toHaveBeenCalled()
    const group = within(r).getByRole('group', { name: /Esta chave é só do dono do projeto\. Mudar Aceite da entrega para Automático grava no \.cernerc, versionado — lembre de commitar; dá para voltar aqui\./ })
    expect(within(group).getByRole('button', { name: 'Cancelar' })).toHaveFocus()
    fireEvent.click(within(group).getByRole('button', { name: 'Mudar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.accept', 'project', 'auto'))
  })

  // impeccable pass (F-0515): the question names what changes, and the select
  // shows the value the question is about while it is open.
  it('a pergunta diz a consequência e o select mostra o valor escolhido', async () => {
    load()
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Aceite da entrega' })
    const select = within(r).getByRole('combobox')
    fireEvent.change(select, { target: { value: 'auto' } })
    expect(select).toHaveValue('auto')
    expect(
      within(r).getByRole('group', { name: /^Daqui em diante, o card que um agente conclui vai direto a concluído, marcado como aceito sem revisão humana\. Esta chave/ }),
    ).toBeInTheDocument()
  })

  it('en: a consequência da aprovação automática', async () => {
    localStorage.setItem('cerne-lang', 'en')
    load()
    render(
      <I18nProvider>
        <Settings />
      </I18nProvider>,
    )
    const r = await screen.findByRole('listitem', { name: 'Spec approval' })
    fireEvent.change(within(r).getByRole('combobox'), { target: { value: 'auto' } })
    expect(
      within(r).getByRole('group', { name: /^From now on an agent may approve specs too, and each card it approves is marked approved without human review\. This key/ }),
    ).toBeInTheDocument()
  })

  // impeccable pass (F-0516): the risk value says what it does before it is written.
  it('a pergunta do valor por risco diz a consequência', async () => {
    load(undefined, accept({ enum: ['human', 'merge', 'auto', 'risk'] }))
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Aceite da entrega' })
    fireEvent.change(within(r).getByRole('combobox'), { target: { value: 'risk' } })
    expect(
      within(r).getByRole('group', { name: /^Daqui em diante, o card que não toca área sensível, venceu o Gauntlet e tem teste para cada critério vai direto a concluído/ }),
    ).toBeInTheDocument()
  })

  // F-0567 crit. 1: the tracker value, its label and its consequence in both languages.
  for (const [lang, name, label, consequence] of [
    ['pt-BR', 'Aprovação da spec', 'Pelo tracker', /^Daqui em diante, mover a issue do Jira ligada ao card para um dos status de aprovação do tracker aprova o card/],
    ['en', 'Spec approval', 'By the tracker', /^From now on moving the card's linked Jira issue to one of the tracker's approval statuses approves the card/],
  ] as const) {
    it(`${lang}: o valor pelo tracker, com o rótulo e a consequência`, async () => {
      localStorage.setItem('cerne-lang', lang)
      load(approve({ enum: ['human', 'auto', 'tracker'] }))
      render(
        <I18nProvider>
          <Settings />
        </I18nProvider>,
      )
      const r = await screen.findByRole('listitem', { name })
      expect(options(r)).toContain(label)
      fireEvent.change(within(r).getByRole('combobox'), { target: { value: 'tracker' } })
      expect(within(r).getByRole('group', { name: consequence })).toBeInTheDocument()
    })
  }

  it('Cancelar não grava e devolve o foco ao select', async () => {
    load()
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Aprovação da spec' })
    const select = within(r).getByRole('combobox')
    fireEvent.change(select, { target: { value: 'auto' } })
    fireEvent.click(within(r).getByRole('button', { name: 'Cancelar' }))
    expect(putSetting).not.toHaveBeenCalled()
    expect(select).toHaveValue('human')
    expect(select).toHaveFocus()
  })

  it('voltar ao padrão grava direto, sem pergunta', async () => {
    load(approve({ value: 'auto', stored: { project: 'auto' }, origin: 'project' }))
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Aprovação da spec' })
    fireEvent.change(within(r).getByRole('combobox'), { target: { value: 'human' } })
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.approve', 'project', 'human'))
  })

  it('com a pergunta aberta, voltar ao padrão grava e fecha a pergunta', async () => {
    load(undefined, accept({ value: 'merge', stored: { project: 'merge' }, origin: 'project' }))
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Aceite da entrega' })
    const select = within(r).getByRole('combobox')
    fireEvent.change(select, { target: { value: 'auto' } })
    expect(within(r).getByRole('button', { name: 'Mudar' })).toBeInTheDocument()
    fireEvent.change(select, { target: { value: 'human' } })
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.accept', 'project', 'human'))
    expect(within(r).queryByRole('button', { name: 'Mudar' })).toBeNull()
    expect(putSetting).not.toHaveBeenCalledWith('gates.accept', 'project', 'auto')
  })

  it('en: a pergunta e os botões em inglês', async () => {
    localStorage.setItem('cerne-lang', 'en')
    load()
    render(
      <I18nProvider>
        <Settings />
      </I18nProvider>,
    )
    const r = await screen.findByRole('listitem', { name: 'Spec approval' })
    fireEvent.change(within(r).getByRole('combobox'), { target: { value: 'auto' } })
    expect(within(r).getByRole('group', { name: /This key is the project owner's alone\. Changing Spec approval to Automatic writes to \.cernerc, versioned — remember to commit; you can change it back here\./ })).toBeInTheDocument()
    expect(within(r).getByRole('button', { name: 'Change' })).toBeInTheDocument()
  })
})

// F-0516 crit. 12 e 14: o valor «Por risco» do aceite, a descrição com as três
// condições e as duas listas que sempre pedem uma pessoa, nos dois idiomas.
// Títulos e descrições saem do registro Go, como o servidor os manda.
describe('Settings — aceite por risco e as listas sensíveis (F-0516)', () => {
  const goSrc = readFileSync('../internal/project/settings.go', 'utf8')
  const reg = (id: string) => {
    const m = /Title: "([^"]*)"[\s\S]*?Description: ("(?:[^"\\]|\\.)*")/.exec(goSrc.slice(goSrc.indexOf(`ID: "${id}"`)))!
    return { title: m[1], description: JSON.parse(m[2]) as string }
  }
  const load = () =>
    fetchSettings.mockResolvedValue(
      fixture({
        settings: [
          key({ id: 'gates.accept', ...reg('gates.accept'), type: 'string', default: 'human', enum: ['human', 'merge', 'auto', 'risk'], scopes: ['project'], value: 'human', human_only: true }),
          key({ id: 'gates.risk_human_paths', ...reg('gates.risk_human_paths'), type: 'list', default: ['go.mod', '.github/workflows/**'], scopes: ['project'], value: ['go.mod', '.github/workflows/**'], human_only: true }),
          key({ id: 'gates.risk_human_facets', ...reg('gates.risk_human_facets'), type: 'list', default: ['auth', 'infra', 'data'], scopes: ['project'], value: ['auth', 'infra', 'data'], human_only: true }),
        ],
      }),
    )

  beforeEach(() => {
    window.location.hash = '#/settings'
    putSetting.mockResolvedValue(fixture())
  })

  for (const [lang, acceptName, risk, conditions, pathsName, facetsName] of [
    ['pt-BR', 'Aceite da entrega', 'Por risco', ['Por risco (risk)', 'não toca em caminho nem em faceta sensível', 'o Gauntlet terminou em vitória', 'todo critério tem teste'], 'Caminhos que sempre pedem uma pessoa', 'Facetas que sempre pedem uma pessoa'],
    ['en', 'Delivery acceptance', 'By risk', ['By risk (risk)', 'touches no sensitive path or facet', 'its Gauntlet ended in a win', 'every criterion has a test'], 'Paths that always need a person', 'Facets that always need a person'],
  ] as const) {
    it(`${lang}: o valor, as três condições e as duas listas`, async () => {
      localStorage.setItem('cerne-lang', lang)
      load()
      render(
        <I18nProvider>
          <Settings />
        </I18nProvider>,
      )
      const acc = await screen.findByRole('listitem', { name: acceptName })
      expect(within(acc).getAllByRole('option').map((o) => o.textContent)).toContain(risk)
      for (const c of conditions) expect(acc).toHaveTextContent(c)
      const paths = screen.getByRole('listitem', { name: pathsName })
      expect(within(paths).getByRole('textbox')).toHaveValue('go.mod\n.github/workflows/**')
      const facets = screen.getByRole('listitem', { name: facetsName })
      expect(within(facets).getByRole('textbox')).toHaveValue('auth\ninfra\ndata')
    })
  }

  // F-0516 crit. 14: as listas são só do dono — sair do padrão pergunta antes.
  it('sair do padrão pergunta antes; Mudar envia a lista, sem as linhas vazias', async () => {
    load()
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Facetas que sempre pedem uma pessoa' })
    fireEvent.change(within(r).getByRole('textbox'), { target: { value: 'auth\n\n billing \n' } })
    fireEvent.click(within(r).getByRole('button', { name: 'Salvar' }))
    expect(putSetting).not.toHaveBeenCalled()
    const group = within(r).getByRole('group', { name: /Facetas que sempre pedem uma pessoa/ })
    expect(group).toHaveTextContent('auth, billing')
    expect(within(group).getByRole('button', { name: 'Cancelar' })).toHaveFocus()
    fireEvent.click(within(group).getByRole('button', { name: 'Mudar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.risk_human_facets', 'project', ['auth', 'billing']))
  })

  it('voltar ao padrão grava direto, sem pergunta', async () => {
    load()
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Facetas que sempre pedem uma pessoa' })
    fireEvent.change(within(r).getByRole('textbox'), { target: { value: 'auth\ninfra\ndata' } })
    fireEvent.click(within(r).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.risk_human_facets', 'project', ['auth', 'infra', 'data']))
    expect(within(r).queryByRole('button', { name: 'Mudar' })).toBeNull()
  })
})

// F-0518: beside the two lists, what the risk gate learned, the calibration
// and the proposals only the owner applies.
describe('Settings — o que o gate de risco aprendeu (F-0518)', () => {
  const view = (over: Partial<RiskGateView> = {}): RiskGateView => ({
    calibration: { target: 20, answers: 12, remaining: 8, answered: 10, matched: 7, missed: 2 },
    questions: [],
    proposals: [],
    stats: { accepted: { cards: 5, feedback: 1, fixed: 2, reverted: 0 }, held: { cards: 9, feedback: 4, fixed: 0, reverted: 1 } },
    ...over,
  })
  const proposal = {
    id: 'relax:gates.risk_human_paths:go.mod',
    kind: 'relax' as const,
    setting: 'gates.risk_human_paths',
    remove: ['go.mod'],
    after: ['.github/workflows/**'],
    cards: ['F-0001', 'F-0002', 'F-0003'],
    signals: ['F-0001 was held by go.mod and did not need the owner'],
    command: "cerne settings set gates.risk_human_paths '[\".github/workflows/**\"]' --scope project",
  }
  const load = (gate: string) =>
    fetchSettings.mockResolvedValue(
      fixture({
        settings: [
          key({ id: 'gates.accept', group: 'process', type: 'string', default: 'human', enum: ['human', 'merge', 'auto', 'risk'], scopes: ['project'], value: gate, human_only: true }),
          key({ id: 'gates.risk_calibration', title: 'Risk gate calibration', group: 'process', type: 'int', default: 20, scopes: ['project'], value: 20, human_only: true, allow_zero: true }),
        ],
      }),
    )
  const show = async (lang: string) => {
    localStorage.setItem('cerne-lang', lang)
    render(
      <I18nProvider>
        <Settings group="process" />
      </I18nProvider>,
    )
  }
  beforeEach(() => {
    window.location.hash = '#/settings/process'
    fetchRiskGate.mockReset()
    decideGateProposal.mockReset()
    putSetting.mockResolvedValue(fixture())
  })

  // F-0518 crit. 10
  for (const [lang, accepted, held, period7] of [
    ['pt-BR', '5 cards · 1 com resposta sua · 2 com correção · 0 revertidos', '9 cards · 4 com resposta sua · 0 com correção · 1 revertido', 'últimos 7 dias'],
    ['en', '5 cards · 1 with your answer · 2 fixed · 0 reverted', '9 cards · 4 with your answer · 0 fixed · 1 reverted', 'last 7 days'],
  ] as const) {
    it(`${lang}: os números do período, trinta dias por padrão, e a troca de período`, async () => {
      load('risk')
      fetchRiskGate.mockResolvedValue(view())
      await show(lang)
      expect(await screen.findByText(accepted)).toBeInTheDocument()
      expect(screen.getByText(held)).toBeInTheDocument()
      expect(fetchRiskGate).toHaveBeenCalledWith(30)
      fireEvent.change(screen.getByRole('combobox', { name: lang === 'en' ? 'Period' : 'Período' }), { target: { value: '7' } })
      await waitFor(() => expect(fetchRiskGate).toHaveBeenLastCalledWith(7))
      expect(screen.getByRole('option', { name: period7 })).toBeInTheDocument()
    })
  }

  // F-0518 crit. 13
  for (const [lang, left, match] of [
    ['pt-BR', 'faltam 8 respostas de 20', 'Das 10 respostas da calibração, o gate teria acertado 7. Em 2, ele teria deixado passar e você disse que precisava de você.'],
    ['en', '8 answers left of 20', 'Of the 10 answers in calibration, the gate would have got 7 right. In 2, it would have let the delivery pass and you said it needed you.'],
  ] as const) {
    it(`${lang}: o andamento da calibração`, async () => {
      load('risk')
      fetchRiskGate.mockResolvedValue(view())
      await show(lang)
      const p = await screen.findByText((_, el) => el?.tagName === 'P' && (el.textContent ?? '').includes(left))
      expect(p).toHaveTextContent(match)
    })
  }

  // F-0518 crit. 8
  it('a proposta pede o dono: Aplicar pergunta antes, Recusar grava a recusa', async () => {
    load('risk')
    fetchRiskGate.mockResolvedValue(view({ proposals: [proposal] }))
    decideGateProposal.mockResolvedValue(view())
    await show('pt-BR')
    expect(await screen.findByText('Tirar go.mod de gates.risk_human_paths')).toBeInTheDocument()
    expect(screen.getByText('F-0001 was held by go.mod and did not need the owner')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Aplicar' }))
    expect(decideGateProposal).not.toHaveBeenCalled()
    expect(screen.getByText(/Grava no \.cernerc/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    fireEvent.click(screen.getByRole('button', { name: 'Recusar' }))
    await waitFor(() => expect(decideGateProposal).toHaveBeenCalledWith(proposal.id, 'dismissed', 30))
    expect(await screen.findByText('Nenhuma proposta aberta. Nada muda nas listas sem você.')).toBeInTheDocument()
  })

  // F-0518 crit. 8
  it('Aplicar, confirmado, aplica a proposta', async () => {
    load('risk')
    fetchRiskGate.mockResolvedValue(view({ proposals: [proposal] }))
    decideGateProposal.mockResolvedValue(view())
    await show('en')
    fireEvent.click(await screen.findByRole('button', { name: 'Apply' }))
    const box = screen.getByRole('group', { name: /Drop go\.mod from gates\.risk_human_paths\?/ })
    fireEvent.click(within(box).getByRole('button', { name: 'Apply' }))
    await waitFor(() => expect(decideGateProposal).toHaveBeenCalledWith(proposal.id, 'accepted', 30))
  })

  // F-0518 crit. 10
  it('fora do gate de risco, o painel não aparece', async () => {
    load('human')
    fetchRiskGate.mockResolvedValue(view())
    await show('pt-BR')
    await screen.findByRole('listitem', { name: 'Calibração do gate de risco' })
    expect(screen.queryByText('O que o gate de risco aprendeu')).toBeNull()
    expect(fetchRiskGate).not.toHaveBeenCalled()
  })

  // F-0518 crit. 12
  it('a calibração aceita 0, que desliga, e pergunta antes de sair do padrão', async () => {
    load('risk')
    fetchRiskGate.mockResolvedValue(view())
    await show('pt-BR')
    const row = await screen.findByRole('listitem', { name: 'Calibração do gate de risco' })
    fireEvent.change(within(row).getByRole('spinbutton'), { target: { value: '0' } })
    fireEvent.click(within(row).getByRole('button', { name: 'Salvar' }))
    expect(putSetting).not.toHaveBeenCalled()
    expect(within(row).getByText(/o gate de risco decide sozinho já na próxima entrega/)).toBeInTheDocument()
    fireEvent.click(within(row).getByRole('button', { name: 'Mudar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.risk_calibration', 'project', 0))
  })
})

describe('Settings — skills.superpowers (F-0544)', () => {
  // F-0544 crit. 4
  it('a pasta que não sai mostra a recusa do servidor, com o caminho, e oferece tentar de novo', async () => {
    const superpowers = key({
      id: 'skills.superpowers',
      title: 'Superpowers skills',
      group: 'integrations',
      default: false,
      scopes: ['project'],
      value: true,
      origin: 'project',
      stored: { project: true },
    })
    fetchSettings.mockResolvedValue(fixture({ settings: [...fixture().settings, superpowers] }))
    putSetting.mockRejectedValueOnce(
      new HTTPError(
        'optional skill folder left in place: .claude/skills/cerne-brainstorming: .claude/skills is a symlink — not removed through; delete .claude/skills/cerne-brainstorming by hand; the choice stays in .cernerc until every folder is gone, then turn skills.superpowers off again (or run `cerne skill install --superpowers=false`)',
        409,
      ),
    )
    render(<Settings group="integrations" />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Skills do Superpowers' })).getByRole('checkbox'))
    expect(putSetting).toHaveBeenCalledWith('skills.superpowers', 'project', false)
    const status = await within(row('Skills do Superpowers')).findByRole('status')
    expect(status).toHaveTextContent('delete .claude/skills/cerne-brainstorming by hand')
    expect(within(status).getByRole('button', { name: 'Tentar de novo' })).toBeInTheDocument()
  })
})

describe('Settings — skills.learned (F-0663)', () => {
  // F-0663 crit. 7
  it('lists the learned skills switch in Integrations with its pt-BR text and turns it off', async () => {
    const learned = key({
      id: 'skills.learned',
      title: 'Learned skills',
      description: 'On gives the agent a skill for each note or runbook a person promoted with cerne skill promote: a learned-* folder that cerne skill sync and cerne pull write. Nothing is written until someone promotes one. Off deletes every learned-* folder cerne wrote, in .claude/skills, .cursor/skills and .github/skills, and stops writing them; no other skill is touched. Changing it here writes or deletes them right away.',
      group: 'integrations',
      default: true,
      scopes: ['project'],
      value: true,
      origin: 'default',
      stored: {},
    })
    fetchSettings.mockResolvedValue(fixture({ settings: [...fixture().settings, learned] }))
    render(<Settings group="integrations" />)
    const item = await screen.findByRole('listitem', { name: 'Skills aprendidas' })
    expect(within(item).getByText(/Desligado, apaga toda pasta learned-\*/)).toBeInTheDocument()
    fireEvent.click(within(item).getByRole('checkbox'))
    expect(putSetting).toHaveBeenCalledWith('skills.learned', 'project', false)
  })
})

// F-0728 crit. 8: the value another worktree keeps shows on the key's row,
// where "Também modificado em" is, up to 3 with the rest counted.
describe('Settings — valor em outra worktree (F-0728)', () => {
  const elsewhere = (n: number) =>
    Array.from({ length: n }, (_, i) => ({ value: true, dir: `/w/${i}`, branch: i === 1 ? undefined : `b${i}` }))
  const withElsewhere = (n: number) =>
    fixture({
      settings: [
        key({ id: 'dream.enabled', title: 'Dream', default: false, value: false, elsewhere: elsewhere(n) }),
        key({ id: 'wiki.enabled', title: 'Outra' }),
      ],
    })

  it('diz o valor, a pasta e a branch, só na chave que difere', async () => {
    fetchSettings.mockResolvedValue(withElsewhere(5))
    render(<Settings />)
    const dream = await screen.findByRole('listitem', { name: 'Dream' })
    expect(within(dream).getByText('Em 5 outras worktrees, sem valer aqui:')).toBeInTheDocument()
    expect(within(dream).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      'ligado em /w/0 (branch b0)',
      'ligado em /w/1 (HEAD destacado)',
      'ligado em /w/2 (branch b2)',
      'e mais 2',
    ])
    expect(row('Outra').textContent).not.toContain('outra worktree')
  })

  it('en', async () => {
    localStorage.setItem('cerne-ui-locale', 'en')
    fetchSettings.mockResolvedValue(withElsewhere(1))
    render(
      <I18nProvider>
        <Settings />
      </I18nProvider>,
    )
    const dream = await screen.findByRole('listitem', { name: 'Dream' })
    expect(within(dream).getByText('In another worktree, not in effect here:')).toBeInTheDocument()
    expect(within(dream).getByRole('listitem').textContent).toBe('on in /w/0 (branch b0)')
  })
})

// F-0728 crit. 8: several worktrees are said in the plural, one in the singular.
describe('Settings — plural das outras worktrees (F-0728)', () => {
  it.each([
    ['pt-BR', 'Em outra worktree, sem valer aqui', 'Em 2 outras worktrees, sem valer aqui'],
    ['en', 'In another worktree, not in effect here', 'In 2 other worktrees, not in effect here'],
  ])('%s', async (locale, one, two) => {
    if (locale === 'en') localStorage.setItem('cerne-ui-locale', locale)
    const at = (dir: string) => ({ value: true, dir, branch: 'b' })
    fetchSettings.mockResolvedValue(
      fixture({
        settings: [
          key({ id: 'a.one', title: 'Um', elsewhere: [at('/w/1')] }),
          key({ id: 'a.two', title: 'Dois', elsewhere: [at('/w/1'), at('/w/2')] }),
        ],
      }),
    )
    // Without the provider the screen speaks Portuguese.
    render(locale === 'en' ? <I18nProvider><Settings /></I18nProvider> : <Settings />)
    expect((await screen.findByRole('listitem', { name: 'Um' })).textContent).toContain(one)
    expect(screen.getByRole('listitem', { name: 'Dois' }).textContent).toContain(two)
  })
})

// F-0789 crit. 1: a conferência é um seletor Automático/Manual, e a pergunta é
// para voltar ao automático, que tira a pessoa.
describe('Settings — conferência de bug (F-0789)', () => {
  const check = (value: string) =>
    key({ id: 'gates.bug_check', title: 'Bug check', type: 'string', default: 'on', enum: ['on', 'off'], scopes: ['project'], value, human_only: true })
  const load = (value: string) => fetchSettings.mockResolvedValue(fixture({ settings: [check(value)] }))

  beforeEach(() => {
    window.location.hash = '#/settings'
    putSetting.mockResolvedValue(fixture())
  })

  for (const [lang, name, labels] of [
    ['pt-BR', 'Conferência de bug', ['Automático', 'Manual']],
    ['en', 'Bug check', ['Automatic', 'Manual']],
  ] as const) {
    it(`${lang}: um seletor com os dois rótulos`, async () => {
      localStorage.setItem('cerne-lang', lang)
      load('on')
      render(
        <I18nProvider>
          <Settings />
        </I18nProvider>,
      )
      const r = await screen.findByRole('listitem', { name })
      expect(within(r).getAllByRole('option').map((o) => o.textContent)).toEqual(labels)
      expect(within(r).queryByRole('checkbox')).toBeNull()
    })
  }

  it('passar para manual grava direto, sem pergunta', async () => {
    load('on')
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Conferência de bug' })
    fireEvent.change(within(r).getByRole('combobox'), { target: { value: 'off' } })
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.bug_check', 'project', 'off'))
  })

  it('passar para automático pergunta antes', async () => {
    load('off')
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Conferência de bug' })
    fireEvent.change(within(r).getByRole('combobox'), { target: { value: 'on' } })
    expect(putSetting).not.toHaveBeenCalled()
    const group = within(r).getByRole('group', { name: /agente independente confere/ })
    fireEvent.click(within(group).getByRole('button', { name: 'Mudar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.bug_check', 'project', 'on'))
  })

  // "Redefinir" volta ao padrão, que é o automático: tira a pessoa do mesmo jeito.
  it('redefinir a partir de manual pergunta antes', async () => {
    fetchSettings.mockResolvedValue(fixture({ settings: [{ ...check('off'), origin: 'project', stored: { project: 'off' } }] }))
    render(<Settings />)
    const r = await screen.findByRole('listitem', { name: 'Conferência de bug' })
    fireEvent.click(within(r).getByRole('button', { name: 'Redefinir neste escopo' }))
    expect(unsetSetting).not.toHaveBeenCalled()
    const group = within(r).getByRole('group', { name: /agente independente confere/ })
    fireEvent.click(within(group).getByRole('button', { name: 'Mudar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.bug_check', 'project', 'on'))
  })
})

// F-0810 crit. 1: a revisão da spec é o padrão, e a pergunta é sobre tirar a
// pessoa: ir para review, auto ou tracker pergunta; ir para human grava direto.
describe('Settings — aprovação pela revisão da spec (F-0810)', () => {
  const approve = (value: string, stored = false) =>
    key({
      id: 'gates.approve', title: 'Spec approval', type: 'string', default: 'review',
      enum: ['review', 'human', 'auto', 'tracker'], scopes: ['project'], value, human_only: true,
      ...(stored ? { origin: 'project', stored: { project: value } } : {}),
    })
  const load = (value: string, stored = false) => fetchSettings.mockResolvedValue(fixture({ settings: [approve(value, stored)] }))
  const open = async (name = 'Aprovação da spec') => screen.findByRole('listitem', { name })

  beforeEach(() => {
    window.location.hash = '#/settings'
    putSetting.mockClear().mockResolvedValue(fixture())
    unsetSetting.mockClear().mockResolvedValue(fixture())
  })

  for (const [lang, name, label, consequence] of [
    ['pt-BR', 'Aprovação da spec', 'Pela revisão da spec', /^Daqui em diante, o card que uma pessoa pediu é aprovado sem ela/],
    ['en', 'Spec approval', 'By the spec review', /^From now on a card a person asked for is approved with no person/],
  ] as const) {
    it(`${lang}: o rótulo do valor e a consequência da volta à revisão`, async () => {
      localStorage.setItem('cerne-lang', lang)
      load('human', true)
      render(<I18nProvider><Settings /></I18nProvider>)
      const r = await open(name)
      expect(within(r).getByRole('option', { name: label })).toBeInTheDocument()
      fireEvent.change(within(r).getByRole('combobox'), { target: { value: 'review' } })
      expect(putSetting).not.toHaveBeenCalled()
      expect(within(r).getByRole('group', { name: consequence })).toBeInTheDocument()
    })
  }

  for (const [from, to] of [['review', 'human'], ['auto', 'human']]) {
    it(`de ${from} para ${to} grava direto`, async () => {
      load(from)
      render(<Settings />)
      fireEvent.change(within(await open()).getByRole('combobox'), { target: { value: to } })
      await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.approve', 'project', to))
    })
  }

  for (const [from, to] of [['human', 'review'], ['review', 'auto'], ['review', 'tracker'], ['human', 'auto']]) {
    it(`de ${from} para ${to} pergunta antes`, async () => {
      load(from)
      render(<Settings />)
      const r = await open()
      fireEvent.change(within(r).getByRole('combobox'), { target: { value: to } })
      expect(putSetting).not.toHaveBeenCalled()
      expect(within(r).getByRole('button', { name: 'Mudar' })).toBeInTheDocument()
    })
  }

  it('redefinir um human gravado pergunta antes, porque volta à revisão', async () => {
    load('human', true)
    render(<Settings />)
    const r = await open()
    fireEvent.click(within(r).getByRole('button', { name: 'Redefinir neste escopo' }))
    expect(unsetSetting).not.toHaveBeenCalled()
    fireEvent.click(within(r).getByRole('button', { name: 'Mudar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.approve', 'project', 'review'))
  })
})

// F-0797 crit. 2: título, frase, nome de cada opção e frase de confirmação nos
// dois idiomas; a pergunta é para sair da regra de hoje.
describe('Settings — nível que exige plano (F-0797)', () => {
  const plan = key({
    id: 'gates.plan',
    title: 'Features that need a plan',
    type: 'string',
    default: 'standard',
    enum: ['standard', 'advanced'],
    scopes: ['project'],
    value: 'standard',
    human_only: true,
    description:
      'The level from which a feature needs a plan.md before feature start. Standard (standard): a standard and an advanced feature need one. Advanced (advanced): only an advanced one does, and a standard feature starts from its spec. An epic and a card with no readable level always need one; a light feature, a bug and a task never do. A card already started keeps the rule it started under. Only the literal advanced changes the rule; any other stored value counts as standard. An agent cannot change this key through cerne settings: it is the project owner\'s decision.',
  })

  beforeEach(() => {
    window.location.hash = '#/settings'
    fetchSettings.mockResolvedValue(fixture({ settings: [plan] }))
    putSetting.mockResolvedValue(fixture())
  })

  for (const [lang, name, labels, sentence, asks, change] of [
    ['pt-BR', 'Features que precisam de plano', ['Padrão e avançada', 'Só a avançada'], /O nível a partir do qual/, /a feature de nível padrão começa sem plano/, 'Mudar'],
    ['en', 'Features that need a plan', ['Standard and advanced', 'Advanced only'], /The level from which/, /a standard feature starts without a plan/, 'Change'],
  ] as const) {
    it(`${lang}: textos e pergunta antes de dispensar o plano`, async () => {
      localStorage.setItem('cerne-lang', lang)
      render(
        <I18nProvider>
          <Settings />
        </I18nProvider>,
      )
      const r = await screen.findByRole('listitem', { name })
      expect(within(r).getByText(sentence)).toBeInTheDocument()
      expect(within(r).getAllByRole('option').map((o) => o.textContent)).toEqual(labels)
      fireEvent.change(within(r).getByRole('combobox'), { target: { value: 'advanced' } })
      expect(putSetting).not.toHaveBeenCalled()
      const group = within(r).getByRole('group', { name: asks })
      fireEvent.click(within(group).getByRole('button', { name: change }))
      await waitFor(() => expect(putSetting).toHaveBeenCalledWith('gates.plan', 'project', 'advanced'))
    })
  }
})
