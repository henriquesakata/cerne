import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Settings from './Settings'
import { I18nProvider, useInstant } from './i18n'
import type { ResolvedSetting, SettingScope, SettingsView } from './api'

// F-0493: a seção "Data e hora" do grupo Interface. É preferência de quem
// olha, guardada no navegador: não passa pelo registro do servidor.

const fetchSettings = vi.fn<() => Promise<SettingsView>>()
const putSetting = vi.fn<(id: string, scope: SettingScope, value: unknown) => Promise<SettingsView>>()
const unsetSetting = vi.fn<(id: string, scope: SettingScope) => Promise<SettingsView>>()
const renameProject = vi.fn<(name: string) => Promise<string>>()

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchSettings: () => fetchSettings(),
  putSetting: (id: string, scope: SettingScope, value: unknown) => putSetting(id, scope, value),
  unsetSetting: (id: string, scope: SettingScope) => unsetSetting(id, scope),
  renameProject: (name: string) => renameProject(name),
}))

vi.mock('./live', () => ({
  useProjects: () => ({ projects: [{ pid: 'p1', name: 'Projeto A' }], activePid: 'p1' }),
  useLiveVersion: () => 0,
}))

const NOW = new Date('2026-11-21T14:43:37Z')
const AT = '2026-11-21T14:50:00Z'
const FORMATS = ['pt-BR', 'pt-PT', 'en-US', 'en-GB', 'es-ES', 'es-MX', 'fr-FR', 'de-DE', 'it-IT', 'ja-JP', 'zh-CN']

const view = (): SettingsView => ({
  files: { project: '/repo/.cernerc', host: '/home/u/.config/cerne/settings.toml' },
  settings: [
    {
      id: 'graph.enabled',
      title: 'Graph',
      type: 'bool',
      default: true,
      scopes: ['project', 'host'],
      description: 'Shows the Graph tab in the UI. Off hides it.',
      group: 'interface',
      value: true,
      origin: 'default',
    } satisfies ResolvedSetting,
  ],
})

// A screen beside the Settings that shows an instant, as the lists do.
function Stamp() {
  const instant = useInstant()
  return (
    <time dateTime={AT} title={instant(AT, 'full')}>
      {instant(AT, 'short')}
    </time>
  )
}

// O computador diz pt-BR e America/Sao_Paulo, salvo quando o teste muda.
function computer(languages: string[] = ['pt-BR', 'en'], timeZone: string | undefined = 'America/Sao_Paulo') {
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages)
  vi.spyOn(navigator, 'language', 'get').mockReturnValue(languages[0] ?? '')
  const real = Intl.DateTimeFormat.prototype.resolvedOptions
  vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions').mockImplementation(function (this: Intl.DateTimeFormat) {
    return { ...real.call(this), timeZone } as Intl.ResolvedDateTimeFormatOptions
  })
}

function open(extra?: React.ReactNode, group: 'interface' | 'general' = 'interface') {
  return render(
    <I18nProvider>
      <Settings group={group} />
      {extra}
    </I18nProvider>,
  )
}

const section = async () => screen.findByRole('region', { name: 'Data e hora' })
// B-0135 (N-0252): a test asks for each select once and keeps it. After every
// change the page renders again, and a role query then recomputes, in jsdom,
// the style of each match and of its ancestors, next to ~420 time zone options.
const field = (name: string) => screen.getByRole('combobox', { name }) as HTMLSelectElement
const chosen = (select: HTMLSelectElement) => select.selectedOptions[0].textContent

// B-0135: the file's first getComputedStyle parses jsdom's default stylesheet
// (~125 ms idle, ten times that under load), and the first role query of the
// file pays it. It is the environment's one-time cost, not the screen's: pay it
// here, so the first test's 5 s cover only what it checks.
beforeAll(() => {
  getComputedStyle(document.body)
})

beforeEach(() => {
  cleanup()
  localStorage.clear()
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  fetchSettings.mockReset().mockResolvedValue(view())
  putSetting.mockReset()
  unsetSetting.mockReset()
  renameProject.mockReset()
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  localStorage.clear()
})

describe('Settings — Data e hora (F-0493 crit. 6)', () => {
  // F-0493 crit. 6
  it('F-0493 crit. 6: dois selects nativos, com "Automático (do computador)" e o valor detectado escolhidos', async () => {
    computer()
    open()
    const region = await section()
    const selects = within(region).getAllByRole('combobox')
    expect(selects).toHaveLength(2)
    expect(selects.every((s) => s.tagName === 'SELECT')).toBe(true)
    const [format, zone] = [field('Formato'), field('Fuso horário')] // B-0135: each role once
    expect(format.value).toBe('')
    expect(chosen(format)).toBe('Automático (do computador) — português (Brasil)')
    expect(zone.value).toBe('')
    expect(chosen(zone)).toBe('Automático (do computador) — America/Sao_Paulo')
    // A primeira opção de cada um é o automático.
    expect(format.options[0].value).toBe('')
    expect(zone.options[0].value).toBe('')
  })

  // F-0493 crit. 6
  it('F-0493 crit. 6: a seção só aparece no grupo Interface', async () => {
    computer()
    open(undefined, 'general')
    await screen.findByRole('heading', { name: 'Geral' })
    expect(screen.queryByRole('region', { name: 'Data e hora' })).toBeNull()
  })

  // F-0493 crit. 6
  it('F-0493 crit. 6: a linha "Efetivo" repete o valor em uso e diz de onde vem', async () => {
    computer()
    open()
    const region = await section()
    expect(within(region).getByText('Efetivo: português (Brasil), do computador')).toBeInTheDocument()
    expect(within(region).getByText('Efetivo: America/Sao_Paulo, do computador')).toBeInTheDocument()
    fireEvent.change(field('Formato'), { target: { value: 'en-GB' } })
    expect(within(region).getByText('Efetivo: inglês (Reino Unido), neste navegador')).toBeInTheDocument()
    // A chave do localStorage vai em mono, onde as outras linhas põem o id.
    expect(within(region).getByText('cerne-date-locale').tagName).toBe('CODE')
    expect(within(region).getByText('cerne-time-zone').tagName).toBe('CODE')
  })
})

describe('Settings — Automático na região (F-0677)', () => {
  // F-0677 crit. 4
  it('F-0677 crit. 4: com o navegador em en-BR o Automático nomeia pt-BR e a amostra usa esse formato', async () => {
    computer(['en-BR', 'pt-BR'])
    localStorage.setItem('cerne-lang', 'pt-BR')
    localStorage.setItem('cerne-time-zone', 'UTC')
    open()
    const region = await section()
    const format = field('Formato')
    expect(chosen(format)).toBe('Automático (do computador) — português (Brasil)')
    expect(within(region).getByText('Efetivo: português (Brasil), do computador')).toBeInTheDocument()
    expect(within(region).getByText(/\d{4}.*\d:\d{2}:\d{2}/, { selector: 'time' })).toHaveTextContent('21/11/2026, 14:43:37 UTC')
  })
})

describe('Settings — listas (F-0493 crit. 7)', () => {
  // F-0493 crit. 7
  it('F-0493 crit. 7: onze formatos, cada um com o nome no idioma da interface e uma amostra do instante', async () => {
    computer()
    localStorage.setItem('cerne-time-zone', 'UTC')
    open()
    await section()
    const options = [...field('Formato').options].slice(1)
    expect(options.map((o) => o.value)).toEqual(FORMATS)
    const names = new Intl.DisplayNames(['pt-BR'], { type: 'language' })
    for (const o of options) expect(o.textContent, o.value).toContain(names.of(o.value)!)
    expect(options[0].textContent).toContain('português (Brasil)')
    // A amostra mostra a diferença que o nome não mostra.
    const sample = (code: string) => options.find((o) => o.value === code)!.textContent
    expect(sample('en-US')).toContain('11/21/26, 2:43 PM')
    expect(sample('en-GB')).toContain('21/11/2026, 14:43')
    expect(sample('pt-BR')).toContain('21/11/2026, 14:43')
    expect(sample('ja-JP')).toContain('2026/11/21 14:43')
  })

  // F-0493 crit. 7
  it('F-0493 crit. 7: o nome das opções segue o idioma da interface', async () => {
    computer()
    localStorage.setItem('cerne-lang', 'en')
    open()
    await screen.findByRole('region', { name: 'Date and time' })
    const names = new Intl.DisplayNames(['en'], { type: 'language' })
    const gb = [...screen.getByRole('combobox', { name: 'Format' }).querySelectorAll('option')].find((o) => o.value === 'en-GB')!
    expect(gb.textContent).toContain(names.of('en-GB')!)
    expect(chosen(screen.getByRole('combobox', { name: 'Format' }) as HTMLSelectElement)).toBe(
      'Automatic (from this computer) — Brazilian Portuguese',
    )
  })

  // F-0493 crit. 7
  it('F-0493 crit. 7: os fusos que o navegador conhece, agrupados por região em optgroup', async () => {
    computer()
    open()
    await section()
    const zones = field('Fuso horário')
    const groups = [...zones.querySelectorAll('optgroup')]
    const labels = groups.map((g) => g.label)
    for (const region of ['Africa', 'America', 'Asia', 'Atlantic', 'Australia', 'Europe', 'Indian', 'Pacific']) {
      expect(labels, region).toContain(region)
    }
    const america = groups.find((g) => g.label === 'America')!
    expect([...america.querySelectorAll('option')].map((o) => o.value)).toContain('America/Sao_Paulo')
    const all = [...zones.querySelectorAll('option')].map((o) => o.value).filter((v) => v !== '')
    for (const z of Intl.supportedValuesOf('timeZone')) expect(all, z).toContain(z)
    expect(all).toContain('UTC')
  })

  // F-0493 crit. 7
  it('F-0493 crit. 7: sem Intl.supportedValuesOf, só o fuso detectado e UTC', async () => {
    computer()
    const real = Intl.supportedValuesOf
    Object.defineProperty(Intl, 'supportedValuesOf', { value: undefined, configurable: true, writable: true })
    try {
      open()
      await section()
      const zones = field('Fuso horário')
      expect([...zones.options].map((o) => o.value)).toEqual(['', 'America/Sao_Paulo', 'UTC'])
      expect(zones.querySelectorAll('optgroup')).toHaveLength(0)
    } finally {
      Object.defineProperty(Intl, 'supportedValuesOf', { value: real, configurable: true, writable: true })
    }
  })

  // F-0493 crit. 7
  it('F-0493 crit. 7: um valor guardado que a lista não traz continua escolhível', async () => {
    computer()
    localStorage.setItem('cerne-date-locale', 'pt-AO')
    open()
    await section()
    expect(field('Formato').value).toBe('pt-AO')
  })
})

describe('Settings — gravação e aplicação (F-0493 crit. 8)', () => {
  // F-0493 crit. 8
  it('F-0493 crit. 8: escolher grava nas chaves ao lado do cerne-lang e aplica às outras telas sem recarregar', async () => {
    computer(['pt-BR'], 'UTC')
    const { container } = open(<Stamp />)
    await section()
    const stamp = () => container.querySelector(`time[datetime="${AT}"]`)!
    expect(stamp()).toHaveTextContent('21/11, 14:50')

    fireEvent.change(field('Formato'), { target: { value: 'en-US' } })
    expect(localStorage.getItem('cerne-date-locale')).toBe('en-US')
    expect(stamp()).toHaveTextContent('11/21, 02:50 PM')
    // O idioma da interface não mudou: o texto segue em português.
    expect(document.documentElement.lang).toBe('pt-BR')

    fireEvent.change(field('Fuso horário'), { target: { value: 'Asia/Tokyo' } })
    expect(localStorage.getItem('cerne-time-zone')).toBe('Asia/Tokyo')
    expect(stamp()).toHaveTextContent('11/21, 11:50 PM')
    expect(stamp()).toHaveAttribute('title', expect.stringContaining('GMT+9'))
  })

  // F-0493 crit. 8
  it('F-0493 crit. 8: voltar a "Automático" apaga a chave e devolve o valor do computador', async () => {
    computer(['pt-BR'], 'UTC')
    localStorage.setItem('cerne-date-locale', 'en-US')
    localStorage.setItem('cerne-time-zone', 'Asia/Tokyo')
    const { container } = open(<Stamp />)
    await section()
    const [format, zone] = [field('Formato'), field('Fuso horário')] // B-0135: each role once
    expect(format.value).toBe('en-US')
    expect(zone.value).toBe('Asia/Tokyo')

    fireEvent.change(format, { target: { value: '' } })
    fireEvent.change(zone, { target: { value: '' } })
    expect(localStorage.getItem('cerne-date-locale')).toBeNull()
    expect(localStorage.getItem('cerne-time-zone')).toBeNull()
    expect(container.querySelector(`time[datetime="${AT}"]`)).toHaveTextContent('21/11, 14:50')
    expect(chosen(format)).toContain('Automático (do computador)')
  })
})

describe('Settings — valor inválido e storage que falha (F-0493 crit. 9)', () => {
  // F-0493 crit. 9
  it('F-0493 crit. 9: fuso inexistente e locale desconhecido caem no automático, sem erro', async () => {
    computer()
    const errors = vi.spyOn(console, 'error').mockImplementation(() => {})
    localStorage.setItem('cerne-time-zone', 'Lua/Base')
    localStorage.setItem('cerne-date-locale', 'xx-INVALID')
    open(<Stamp />)
    await section()
    const [format, zone] = [field('Formato'), field('Fuso horário')] // B-0135: each role once
    expect(format.value).toBe('')
    expect(zone.value).toBe('')
    expect(chosen(zone)).toContain('Automático (do computador)')
    expect(errors).not.toHaveBeenCalled()
  })

  // F-0493 crit. 9
  it('F-0493 crit. 9: localStorage que lança na leitura e na gravação cai no automático, sem erro', async () => {
    computer()
    const errors = vi.spyOn(console, 'error').mockImplementation(() => {})
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new DOMException('negado', 'SecurityError')
    })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('cheio', 'QuotaExceededError')
    })
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => {
      throw new DOMException('negado', 'SecurityError')
    })
    open()
    await section()
    const [format, zone] = [field('Formato'), field('Fuso horário')] // B-0135: each role once
    expect(format.value).toBe('')
    fireEvent.change(format, { target: { value: 'en-GB' } })
    fireEvent.change(zone, { target: { value: 'Asia/Tokyo' } })
    expect(format.value).toBe('')
    expect(zone.value).toBe('')
    expect(errors).not.toHaveBeenCalled()
  })
})

describe('Settings — prévia (F-0493 crit. 10)', () => {
  // F-0493 crit. 10
  it('F-0493 crit. 10: a prévia mostra o instante atual no formato do title, com o fuso, e muda com a escolha', async () => {
    computer(['pt-BR'], 'UTC')
    open()
    const region = await section()
    const [format, zone] = [field('Formato'), field('Fuso horário')] // B-0135: each role once
    const preview = () => within(region).getByText(/\d{4}.*\d:\d{2}:\d{2}/, { selector: 'time' })
    expect(preview()).toHaveTextContent('21/11/2026, 14:43:37 UTC')
    expect(preview()).toHaveAttribute('datetime', NOW.toISOString())

    fireEvent.change(format, { target: { value: 'en-US' } })
    expect(preview()).toHaveTextContent('11/21/2026, 02:43:37 PM UTC')

    fireEvent.change(zone, { target: { value: 'Asia/Tokyo' } })
    expect(preview()).toHaveTextContent('11/21/2026, 11:43:37 PM GMT+9')

    fireEvent.change(format, { target: { value: 'en-GB' } })
    fireEvent.change(zone, { target: { value: 'Europe/Lisbon' } })
    expect(preview()).toHaveTextContent('21/11/2026, 14:43:37 WET')
  })
})

describe('Settings — prévia e linha Efetivo, casos de borda (F-0493 crit. 6, 10)', () => {
  // F-0493 crit. 10
  it('F-0493 crit. 10: a prévia é o instante de agora a cada escolha, não o do primeiro render', async () => {
    computer(['pt-BR'], 'UTC')
    open()
    const region = await section()
    const preview = () => within(region).getByText(/\d{4}.*\d:\d{2}:\d{2}/, { selector: 'time' })
    expect(preview()).toHaveTextContent('21/11/2026, 14:43:37 UTC')
    vi.setSystemTime(new Date(NOW.getTime() + 5000))
    fireEvent.change(field('Fuso horário'), { target: { value: 'UTC' } })
    expect(preview()).toHaveTextContent('21/11/2026, 14:43:42 UTC')
  })

  // F-0493 crit. 6
  it('F-0493 crit. 6: sem fuso do navegador, "Efetivo" não inventa um (nem UTC)', async () => {
    const real = Intl.DateTimeFormat.prototype.resolvedOptions
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['pt-BR'])
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('pt-BR')
    vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions').mockImplementation(function (this: Intl.DateTimeFormat) {
      const { timeZone: _omit, ...rest } = real.call(this)
      return rest as Intl.ResolvedDateTimeFormatOptions
    })
    open()
    const region = await section()
    expect(within(region).getByText('Efetivo: —, do computador')).toBeInTheDocument()
    expect(within(region).queryByText(/Efetivo: UTC/)).toBeNull()
  })

  // F-0493 crit. 6
  it('F-0493 crit. 6: o título da seção é um nível acima dos títulos das linhas', async () => {
    computer()
    open()
    const region = await section()
    expect(within(region).getByRole('heading', { level: 3, name: 'Data e hora' })).toBeInTheDocument()
    expect(within(region).getByRole('heading', { level: 4, name: /^Formato/ })).toBeInTheDocument()
    expect(within(region).getByRole('heading', { level: 4, name: /^Fuso horário/ })).toBeInTheDocument()
  })
})

describe('Settings — busca (F-0493 crit. 6)', () => {
  // F-0493 crit. 6
  it('F-0493 crit. 6: a busca das Configurações acha a seção, de qualquer grupo, e some quando não casa', async () => {
    computer()
    open(undefined, 'general')
    await screen.findByRole('heading', { name: 'Geral' })
    const box = screen.getByRole('searchbox', { name: 'Buscar configurações' })
    expect(screen.queryByRole('region', { name: 'Data e hora' })).toBeNull()
    fireEvent.change(box, { target: { value: 'fuso' } })
    expect(await screen.findByRole('region', { name: 'Data e hora' })).toBeInTheDocument()
    fireEvent.change(box, { target: { value: 'nome do projeto zzz' } })
    expect(screen.queryByRole('region', { name: 'Data e hora' })).toBeNull()
  })
})

describe('Settings — só este navegador (F-0493 crit. 11)', () => {
  // F-0493 crit. 11
  it('F-0493 crit. 11: cada linha traz o selo "este navegador", no lugar do escopo', async () => {
    computer()
    open()
    const region = await section()
    for (const title of ['Formato', 'Fuso horário']) {
      const row = within(region).getByRole('listitem', { name: title })
      expect(within(row).getByText('este navegador')).toBeInTheDocument()
      expect(within(row).queryByText('Host')).toBeNull()
    }
    expect(region).toHaveTextContent(/só (vale )?(para )?este navegador/i)
  })

  // F-0493 crit. 11
  it('F-0493 crit. 11: a seção fica acima do seletor Projeto | Host, fora dele', async () => {
    computer()
    open()
    const region = await section()
    const chooser = await screen.findByRole('group', { name: /escopo/i })
    expect(region.compareDocumentPosition(chooser) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(chooser.contains(region)).toBe(false)
    expect(region.contains(chooser)).toBe(false)
  })

  // F-0493 crit. 11
  it('F-0493 crit. 11: nenhuma escolha chama a API de configurações do servidor', async () => {
    computer()
    open()
    await section()
    const [format, zone] = [field('Formato'), field('Fuso horário')] // B-0135: each role once
    fireEvent.change(format, { target: { value: 'en-GB' } })
    fireEvent.change(zone, { target: { value: 'Europe/Lisbon' } })
    fireEvent.change(format, { target: { value: '' } })
    expect(putSetting).not.toHaveBeenCalled()
    expect(unsetSetting).not.toHaveBeenCalled()
    expect(renameProject).not.toHaveBeenCalled()
  })
})
