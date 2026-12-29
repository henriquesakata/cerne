import { fireEvent, render, renderHook, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { BaseError, type BasesView, type LinkedBaseView, type SettingsView } from './api'
import { I18nProvider, useT, type Lang } from './i18n'
import LinkedBases from './LinkedBases'
import Settings from './Settings'

const api = vi.hoisted(() => ({
  fetchSettings: vi.fn(),
  fetchBases: vi.fn(),
  refreshBase: vi.fn(),
  linkBase: vi.fn(),
  unlinkBase: vi.fn(),
  orderBases: vi.fn(),
  setBaseComponents: vi.fn(),
  fetchBaseCitations: vi.fn(),
}))
vi.mock('./api', async (importOriginal) => ({ ...(await importOriginal<typeof import('./api')>()), ...api }))
vi.mock('./live', () => ({
  useProjects: () => ({ projects: [{ pid: 'p1', name: 'A' }], activePid: 'p1' }),
  useLiveVersion: () => 0,
}))

const plat: LinkedBaseView = {
  name: 'plat',
  address: 'host.example:team/plat.git',
  branch: 'main',
  synced_at: '2026-12-28T12:00:00Z',
  counts: { note: 3, decision: 1, runbook: 2 },
  available: [{ name: 'api', count: 2 }],
}
const ops: LinkedBaseView = { name: 'ops', address: '../ops.git', branch: 'main', state: 'no_copy', reason: 'ls-remote: repository not found' }
const view = (bases: LinkedBaseView[] = [plat, ops], over: Partial<BasesView> = {}): BasesView => ({ bases, writable: true, ...over })

const settings: SettingsView = {
  files: { project: '/repo/.cernerc' },
  settings: [
    {
      id: 'knowledge.bases',
      title: 'Linked bases',
      type: 'records',
      group: 'knowledge',
      scopes: ['project'],
      default: [],
      value: [],
      origin: 'default',
      human_only: true,
      description: 'The documentation backends of other projects.',
    },
  ],
}

const row = (name: string) => screen.findByRole('listitem', { name })

beforeEach(() => {
  localStorage.clear()
  vi.clearAllMocks()
  api.fetchSettings.mockResolvedValue(settings)
  api.fetchBases.mockResolvedValue(view())
})

describe('Linked bases in Settings', () => {
  // F-0768 crit. 1
  it('has a page of its own, with an address and a menu entry, in place of the generic table', async () => {
    render(<Settings group="knowledge" />)
    await row('plat')
    const link = within(screen.getByRole('navigation', { name: 'Grupos de configurações' })).getByRole('link', { name: 'Bases ligadas' })
    expect(link.getAttribute('href')).toBe('#/settings/knowledge')
    expect(link.getAttribute('aria-current')).toBe('page')
    expect(screen.getByRole('heading', { level: 2, name: 'Bases ligadas' })).toBeTruthy()
    expect(screen.queryByRole('table')).toBeNull()
    // The counter of rows means nothing on a page with none.
    expect(screen.queryByText(/^1 configuração$/)).toBeNull()
  })

  // F-0768 crit. 1
  it('leads a search for "bases" to the page, with no table row', async () => {
    render(<Settings group="general" />)
    fireEvent.change(await screen.findByRole('searchbox'), { target: { value: 'bases' } })
    const item = await screen.findByRole('listitem', { name: 'Bases ligadas' })
    expect(within(item).getByRole('link', { name: 'Abrir Bases ligadas' }).getAttribute('href')).toBe('#/settings/knowledge')
    expect(within(item).queryByRole('table')).toBeNull()
  })

  // F-0768 crit. 2
  it('shows each base with its address, what it holds and the date of the copy', async () => {
    render(<LinkedBases />)
    const item = await row('plat')
    expect(within(item).getByText('host.example:team/plat.git')).toBeTruthy()
    expect(within(item).getByText('3 notas · 1 decisão · 2 runbooks')).toBeTruthy()
    expect(within(item).getByText(/^Cópia de .*28/)).toBeTruthy()
    expect(within(await row('ops')).getByText('Sem cópia')).toBeTruthy()
  })

  // F-0768 crit. 7
  it('says what a base is for when there is none, and where to start', async () => {
    api.fetchBases.mockResolvedValue(view([]))
    render(<LinkedBases />)
    expect(await screen.findByText(/sem copiar nada/)).toBeTruthy()
    expect(screen.getByText(/Comece/)).toBeTruthy()
    expect(screen.queryByRole('list')).toBeNull()
  })

  // F-0768 crit. 6
  it('shows why a base does not answer, the copy in use and a retry', async () => {
    const stale: LinkedBaseView = { ...plat, state: 'update_failed', reason: 'ls-remote: could not resolve host', failed_at: '2026-12-30T12:00:00Z' }
    api.fetchBases.mockResolvedValueOnce(view([stale])).mockResolvedValue(view([plat]))
    api.refreshBase.mockResolvedValue(undefined)
    render(<LinkedBases />)
    const item = await row('plat')
    expect(within(item).getByText(/não pôde ser atualizada/)).toBeTruthy()
    expect(within(item).getByText('Não atualizou')).toBeTruthy()
    // In the viewer's language; git's own words stay under Details.
    expect(within(item).getByText(/O servidor do endereço não foi encontrado/)).toBeTruthy()
    expect(within(item).getByText('ls-remote: could not resolve host').tagName).toBe('PRE')
    expect(within(item).queryByRole('button', { name: 'Atualizar plat' })).toBeNull()
    expect(within(item).getByText(/^Cópia de .*28/)).toBeTruthy()
    expect(within(item).getByText(/^Última tentativa em .*30/)).toBeTruthy()
    fireEvent.click(within(item).getByRole('button', { name: 'Tentar de novo: plat' }))
    await waitFor(() => expect(within(item).queryByText(/não pôde ser atualizada/)).toBeNull())
    expect(api.refreshBase).toHaveBeenCalledWith('plat')
  })

  // F-0768 crit. 6
  it('says a retry that fails again in one line, the reason being already there', async () => {
    api.refreshBase.mockRejectedValue(new BaseError('ls-remote: repository not found', 'access', 'backend'))
    render(<LinkedBases />)
    const item = await row('ops')
    fireEvent.click(within(item).getByRole('button', { name: 'Tentar de novo: ops' }))
    const alert = await within(item).findByRole('alert')
    expect(alert.textContent).toBe('Tentamos de novo agora e ops continua sem atualizar.')
  })

  // F-0768 crit. 6
  it('keeps a retry refused for another reason on the row, with what to do', async () => {
    api.refreshBase.mockRejectedValue(new BaseError('another update of this base is running: ops', 'busy'))
    render(<LinkedBases />)
    const item = await row('ops')
    fireEvent.click(within(item).getByRole('button', { name: 'Tentar de novo: ops' }))
    const alert = await within(item).findByRole('alert')
    expect(alert.textContent).toContain('Não foi possível atualizar ops.')
    expect(alert.textContent).toContain('Espere um pouco')
  })

  // F-0768 crit. 6: git says why on its "fatal:" line, not on its last one.
  it('takes the reason from the line where git says it', async () => {
    const reason = "git ls-remote: fatal: '/srv/ops.git' does not appear to be a git repository fatal: Could not read from remote repository. Please make sure you have the correct access rights and the repository exists. (exit status 128)"
    api.fetchBases.mockResolvedValue(view([{ ...ops, reason }]))
    render(<LinkedBases />)
    const item = await row('ops')
    expect(within(item).getByText(/^A base não foi consultada\. Não há repositório git nesse endereço/)).toBeTruthy()
  })

  // F-0768 crit. 6, 10
  it.each([
    ["remote: Repository not found. fatal: repository 'https://host.example/a.git/' not found", /Não há repositório git nesse endereço/, /^Confira o endereço/],
    ["fatal: unable to access 'https://host.example/a.git/': Could not resolve host: host.example", /O servidor do endereço não foi encontrado/, /^Confira a rede/],
    ['git@host.example: Permission denied (publickey). fatal: Could not read from remote repository.', /recusou a credencial/, /^Renove a credencial/],
    ["fatal: could not read Username for 'https://host.example': terminal prompts disabled", /recusou a credencial/, /^Renove a credencial/],
    ['ssh: connect to host host.example port 22: Connection refused fatal: Could not read from remote repository.', /O servidor não está atendendo/, /^Espere um pouco/],
    // The server is what failed: git's access has nothing to be checked.
    ["fatal: unable to access 'https://host.example/a.git/': The requested URL returned error: 503", /O servidor não está atendendo/, /^Espere um pouco/],
    ["fatal: unable to access 'https://host.example/a.git/': The requested URL returned error: 403", /recusou a credencial/, /^Renove a credencial/],
    ['not a cerne backend: no branch docs there', /A branch não existe nesse endereço/, /desligue a base e ligue de novo/],
    ['not a cerne backend: branch main holds no project.json', /Não há documentação do cerne/, /desligue a base e ligue de novo/],
    ['fatal: something git never said before', /something git never said before/, /^Confira o acesso ao endereço/],
  ])('says git\'s reason in the language of the viewer: %s', async (reason, said, fix) => {
    api.fetchBases.mockResolvedValue(view([{ ...ops, reason }]))
    render(<LinkedBases />)
    const item = await row('ops')
    expect(within(item).getAllByText(said)[0].className).toBe('form-error')
    expect(within(item).getByText(fix)).toBeTruthy()
  })

  // F-0768 crit. 6: a base that looks fine can be checked too.
  it('updates a base on request, and turns to the failure when it does not answer', async () => {
    const stale: LinkedBaseView = { ...plat, state: 'update_failed', reason: 'ls-remote: could not resolve host' }
    api.fetchBases.mockResolvedValueOnce(view([plat])).mockResolvedValue(view([stale]))
    api.refreshBase.mockRejectedValue(new BaseError('ls-remote: could not resolve host', 'access', 'backend'))
    render(<LinkedBases />)
    const item = await row('plat')
    fireEvent.click(within(item).getByRole('button', { name: 'Atualizar plat' }))
    const alert = await within(item).findByRole('alert')
    // The first time, nothing was tried before.
    expect(alert.textContent).toBe('Não foi possível atualizar plat.')
    await waitFor(() => expect(document.activeElement).toBe(within(item).getByRole('button', { name: 'Tentar de novo: plat' })))
  })

  // F-0768 crit. 8
  it('only shows under cerne serve, and says where to change', async () => {
    api.fetchBases.mockResolvedValue(view([plat, ops], { writable: false }))
    render(<LinkedBases />)
    await row('plat')
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.getByText(/Aqui só se vê/)).toBeTruthy()
  })

  // F-0768 crit. 9
  it('shows why a list in .cernerc is refused and offers no write over it', async () => {
    api.fetchBases.mockResolvedValue(view([], { invalid: 'knowledge.bases in /r/.cernerc: invalid setting value: record 1: name "Bad"' }))
    render(<LinkedBases />)
    expect(await screen.findByText(/foi recusada/)).toBeTruthy()
    expect(screen.getByText(/record 1: name "Bad"/)).toBeTruthy()
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('button')).toBeNull()
  })

  // F-0768 crit. 10
  it('speaks the language of the viewer', async () => {
    localStorage.setItem('cerne-lang', 'en')
    render(
      <I18nProvider>
        <LinkedBases />
      </I18nProvider>,
    )
    const item = await row('plat')
    expect(within(item).getByText('3 notes · 1 decision · 2 runbooks')).toBeTruthy()
  })
})

const field = (name: string) => screen.getByRole('textbox', { name }) as HTMLInputElement
const type = (name: string, value: string) => fireEvent.change(field(name), { target: { value } })
const fill = () => {
  type('Nome', 'plat')
  type('Endereço do backend', 'git@host.example:team/plat.git')
  type('Branch (opcional)', 'docs')
}

describe('Linked bases: the writes', () => {
  // F-0768 crit. 4
  it('links, showing that it is working while the first copy is made', async () => {
    api.fetchBases.mockResolvedValueOnce(view([])).mockResolvedValue(view([plat]))
    let done = () => {}
    api.linkBase.mockReturnValue(new Promise<void>((ok) => (done = ok)))
    render(<LinkedBases />)
    await screen.findByText(/Comece/)
    fill()
    fireEvent.click(screen.getByRole('button', { name: 'Ligar base' }))
    expect(screen.getByText(/mais de 10 segundos/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Ligar base' }).getAttribute('aria-disabled')).toBe('true')
    fireEvent.click(screen.getByRole('button', { name: 'Ligar base' }))
    expect(api.linkBase).toHaveBeenCalledTimes(1)
    expect(api.linkBase).toHaveBeenCalledWith('plat', 'git@host.example:team/plat.git', 'docs')
    done()
    await row('plat')
    expect(field('Nome').value).toBe('')
    expect(screen.getByText(/plat ligada/)).toBeTruthy()
  })

  // F-0768 crit. 4, 9
  it.each([
    ['access', 'backend', 'Endereço do backend', 'repository not found'],
    ['name_reserved', 'name', 'Nome', 'o cerne já usa esse nome'],
    ['branch_invalid', 'branch', 'Branch (opcional)', 'Não é um nome de branch do git'],
  ])('keeps what was typed and says what to correct (%s)', async (code, at, label, says) => {
    api.fetchBases.mockResolvedValue(view([]))
    api.linkBase.mockRejectedValue(new BaseError('base plat not linked, nothing was recorded: repository not found', code, at))
    render(<LinkedBases />)
    await screen.findByText(/Comece/)
    fill()
    fireEvent.click(screen.getByRole('button', { name: 'Ligar base' }))
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain('A base não foi ligada.')
    expect(alert.textContent).toContain(says)
    expect(within(alert).getByText('Detalhes')).toBeTruthy()
    expect(field('Endereço do backend').value).toBe('git@host.example:team/plat.git')
    expect(field('Nome').value).toBe('plat')
    await waitFor(() => expect(document.activeElement).toBe(field(label)))
    expect(field(label).getAttribute('aria-invalid')).toBe('true')
  })

  // F-0768 crit. 4
  it('can be closed while a link is under way', async () => {
    api.fetchBases.mockResolvedValue(view([]))
    let done = () => {}
    api.linkBase.mockReturnValue(new Promise<void>((ok) => (done = ok)))
    const error = vi.spyOn(console, 'error')
    const page = render(<LinkedBases />)
    await screen.findByText(/Comece/)
    fill()
    fireEvent.click(screen.getByRole('button', { name: 'Ligar base' }))
    page.unmount()
    done()
    await Promise.resolve()
    expect(error).not.toHaveBeenCalled()
  })

  // F-0768 crit. 3
  it('moves a base with a button, keeps the focus on it and announces the place', async () => {
    api.fetchBases.mockResolvedValueOnce(view()).mockResolvedValue(view([ops, plat]))
    api.orderBases.mockResolvedValue(undefined)
    render(<LinkedBases />)
    await row('plat')
    expect(screen.getByText(/decide qual regra vale em conflito/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Subir plat' }).getAttribute('aria-disabled')).toBe('true')
    const down = screen.getByRole('button', { name: 'Descer plat' })
    down.focus()
    fireEvent.click(down)
    await screen.findByText('plat está em 2º de 2.')
    expect(api.orderBases).toHaveBeenCalledWith(['ops', 'plat'])
    expect(screen.getByText('plat está em 2º de 2.').closest('[aria-live]')).toBeTruthy()
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Descer plat' }))
    expect(screen.getAllByRole('listitem').map((li) => li.getAttribute('aria-labelledby'))).toEqual(['base-ops', 'base-plat'])
  })

  // F-0768 crit. 3, 9
  it('says the list changed in another window and shows it', async () => {
    api.fetchBases.mockResolvedValueOnce(view()).mockResolvedValue(view([plat]))
    api.orderBases.mockRejectedValue(new BaseError('the linked bases changed since they were shown; load them again', 'changed'))
    render(<LinkedBases />)
    await row('plat')
    fireEvent.click(screen.getByRole('button', { name: 'Descer plat' }))
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain('A ordem não mudou.')
    expect(alert.textContent).toContain('em outra janela')
    await waitFor(() => expect(screen.queryByRole('listitem', { name: 'ops' })).toBeNull())
  })

  // F-0768 crit. 3
  it('chooses the components from the ones the base has, keeping a gone one', async () => {
    api.fetchBases.mockResolvedValue(view([{ ...plat, components: ['old'], available: [{ name: 'api', count: 2 }, { name: 'web', count: 1 }] }]))
    api.setBaseComponents.mockResolvedValue(undefined)
    render(<LinkedBases />)
    const item = await row('plat')
    expect(within(item).getByText(/old/)).toBeTruthy()
    fireEvent.click(within(item).getByRole('button', { name: 'Escolher componentes de plat' }))
    const old = within(item).getByRole('checkbox', { name: /old/ }) as HTMLInputElement
    expect(old.checked).toBe(true)
    expect(within(item).getByText(/a base não tem mais/)).toBeTruthy()
    fireEvent.click(within(item).getByRole('checkbox', { name: /api \(2 notas\)/ }))
    fireEvent.click(within(item).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(api.setBaseComponents).toHaveBeenCalledWith('plat', ['old', 'api']))
  })

  // F-0768 crit. 3
  it('has no component list for a base with no copy, and says why', async () => {
    render(<LinkedBases />)
    const item = await row('ops')
    expect(within(item).queryByRole('button', { name: 'Escolher componentes de ops' })).toBeNull()
    expect(within(item).getByText(/Sem cópia, não há de onde tirar a lista/)).toBeTruthy()
  })

  // F-0768 crit. 5
  it('counts the citations and asks before unlinking', async () => {
    api.fetchBaseCitations.mockResolvedValue(['content/a.md', 'content/b.md'])
    api.unlinkBase.mockResolvedValue(undefined)
    render(<LinkedBases />)
    const item = await row('plat')
    fireEvent.click(within(item).getByRole('button', { name: 'Desligar plat' }))
    expect(await within(item).findByText(/2 documentos deste projeto citam plat/)).toBeTruthy()
    expect(api.unlinkBase).not.toHaveBeenCalled()
    fireEvent.click(within(item).getByRole('button', { name: 'Cancelar' }))
    expect(within(item).queryByText(/citam plat/)).toBeNull()
    expect(document.activeElement).toBe(within(item).getByRole('button', { name: 'Desligar plat' }))
    fireEvent.click(within(item).getByRole('button', { name: 'Desligar plat' }))
    fireEvent.click(await within(item).findByRole('button', { name: 'Confirmar: desligar plat' }))
    await waitFor(() => expect(api.unlinkBase).toHaveBeenCalledWith('plat'))
  })

  // F-0768 crit. 5
  it('does not unlink when the citations cannot be counted', async () => {
    api.fetchBaseCitations.mockRejectedValue(new Error('HTTP 500'))
    render(<LinkedBases />)
    const item = await row('plat')
    fireEvent.click(within(item).getByRole('button', { name: 'Desligar plat' }))
    expect((await within(item).findByRole('alert')).textContent).toContain('HTTP 500')
    expect(within(item).queryByRole('button', { name: 'Confirmar: desligar plat' })).toBeNull()
  })
})

// F-0768 crit. 10: the codes of a refusal are a free record, so the types do
// not hold the two languages to the same ones.
describe('t.bases', () => {
  const messages = (lang: Lang) => {
    localStorage.setItem('cerne-lang', lang)
    return renderHook(() => useT(), { wrapper: I18nProvider }).result.current.t.bases
  }
  const keys = (o: object): string[] => Object.entries(o).flatMap(([k, v]) => (v && typeof v === 'object' ? keys(v).map((s) => `${k}.${s}`) : [k]))

  it('F-0768 crit. 10: same keys in every language', () => {
    expect(keys(messages('pt-BR')).sort()).toEqual(keys(messages('en')).sort())
  })
})

// The control pressed goes away in each of these: the focus must not fall to
// the document.
describe('Linked bases: where the focus goes', () => {
  const heading = (name: string) => screen.getByRole('heading', { level: 3, name })
  const focused = (el: () => Element) => waitFor(() => expect(document.activeElement).toBe(el()))
  const press = (scope: HTMLElement, name: string) => {
    const button = within(scope).getByRole('button', { name })
    button.focus()
    fireEvent.click(button)
  }

  // F-0768 crit. 3
  it.each([
    ['the first checkbox', [{ name: 'api', count: 2 }, { name: 'web', count: 1 }], (item: HTMLElement) => within(item).getByRole('checkbox', { name: /api/ })],
    ['Cancel, with no component to check', [], (item: HTMLElement) => within(item).getByRole('button', { name: 'Cancelar' })],
  ])('opening Choose goes to %s', async (_, available, target) => {
    api.fetchBases.mockResolvedValue(view([{ ...plat, available }]))
    render(<LinkedBases />)
    const item = await row('plat')
    press(item, 'Escolher componentes de plat')
    await focused(() => target(item))
  })

  // F-0768 crit. 3
  it('closing the choice goes back to Choose', async () => {
    render(<LinkedBases />)
    const item = await row('plat')
    press(item, 'Escolher componentes de plat')
    press(item, 'Cancelar')
    await focused(() => within(item).getByRole('button', { name: 'Escolher componentes de plat' }))
  })

  // F-0768 crit. 3
  it('saving the choice goes back to Choose and announces it', async () => {
    api.setBaseComponents.mockResolvedValue(undefined)
    render(<LinkedBases />)
    const item = await row('plat')
    press(item, 'Escolher componentes de plat')
    press(item, 'Salvar')
    await focused(() => within(item).getByRole('button', { name: 'Escolher componentes de plat' }))
    expect(screen.getByText('Componentes de plat salvos.').closest('[aria-live]')).toBeTruthy()
  })

  // F-0768 crit. 6
  it('a retry that works goes to the title of the base and announces it', async () => {
    api.fetchBases.mockResolvedValueOnce(view([ops])).mockResolvedValue(view([{ ...plat, name: 'ops' }]))
    api.refreshBase.mockResolvedValue(undefined)
    render(<LinkedBases />)
    press(await row('ops'), 'Tentar de novo: ops')
    await focused(() => heading('ops'))
    expect(screen.getByText('ops atualizada.').closest('[aria-live]')).toBeTruthy()
  })

  // F-0768 crit. 5
  it.each([
    ['the next row', ['plat', 'ops', 'web'], 'ops', () => heading('web')],
    ['the previous row, for the last one', ['plat', 'ops'], 'ops', () => heading('plat')],
    ['the form, with no base left', ['plat'], 'plat', () => field('Nome')],
  ])('a confirmed unlink goes to %s', async (_, names, gone, target) => {
    const bases = names.map((name) => ({ ...plat, name }))
    api.fetchBases.mockResolvedValueOnce(view(bases)).mockResolvedValue(view(bases.filter((x) => x.name !== gone)))
    api.fetchBaseCitations.mockResolvedValue([])
    api.unlinkBase.mockResolvedValue(undefined)
    render(<LinkedBases />)
    const item = await row(gone)
    press(item, `Desligar ${gone}`)
    fireEvent.click(await within(item).findByRole('button', { name: `Confirmar: desligar ${gone}` }))
    await focused(target)
  })

  // F-0768 crit. 4
  it('a link that lands goes to the title of the new base, in view', async () => {
    const scroll = vi.fn()
    Element.prototype.scrollIntoView = scroll
    api.fetchBases.mockResolvedValueOnce(view([ops])).mockResolvedValue(view([ops, plat]))
    api.linkBase.mockResolvedValue(undefined)
    render(<LinkedBases />)
    await row('ops')
    fill()
    fireEvent.click(screen.getByRole('button', { name: 'Ligar base' }))
    await focused(() => heading('plat'))
    expect(scroll.mock.contexts).toContain(heading('plat'))
    delete (Element.prototype as Partial<Element>).scrollIntoView
  })

  // F-0768 crit. 4: the search of Settings hides the page without losing what a
  // link under way has.
  it('keeps what was typed while the settings are searched', async () => {
    render(<Settings group="knowledge" />)
    await row('plat')
    type('Nome', 'plat2')
    const search = screen.getByRole('searchbox')
    fireEvent.change(search, { target: { value: 'bases' } })
    expect(screen.queryByRole('textbox', { name: 'Nome' })).toBeNull()
    fireEvent.change(search, { target: { value: '' } })
    expect(field('Nome').value).toBe('plat2')
  })
})
