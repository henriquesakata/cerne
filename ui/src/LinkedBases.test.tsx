import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { BaseError, type BasesView, type LinkedBaseView, type SettingsView } from './api'
import { I18nProvider } from './i18n'
import LinkedBases from './LinkedBases'
import Settings from './Settings'

const api = vi.hoisted(() => ({
  fetchSettings: vi.fn(),
  fetchBases: vi.fn(),
  refreshBase: vi.fn(),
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
    expect(within(await row('ops')).getByText('Sem cópia nesta máquina')).toBeTruthy()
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
    const stale: LinkedBaseView = { ...plat, state: 'update_failed', reason: 'ls-remote: could not resolve host' }
    api.fetchBases.mockResolvedValueOnce(view([stale])).mockResolvedValue(view([plat]))
    api.refreshBase.mockResolvedValue(undefined)
    render(<LinkedBases />)
    const item = await row('plat')
    expect(within(item).getByText(/não pôde ser atualizada/)).toBeTruthy()
    expect(within(item).getAllByText(/could not resolve host/).length).toBeGreaterThan(0)
    expect(within(item).getByText(/^Cópia de .*28/)).toBeTruthy()
    fireEvent.click(within(item).getByRole('button', { name: 'Tentar de novo: plat' }))
    await waitFor(() => expect(within(item).queryByText(/não pôde ser atualizada/)).toBeNull())
    expect(api.refreshBase).toHaveBeenCalledWith('plat')
  })

  // F-0768 crit. 6
  it('keeps the failure of a retry on the row, with what to do', async () => {
    api.refreshBase.mockRejectedValue(new BaseError('ls-remote: repository not found', 'access', 'backend'))
    render(<LinkedBases />)
    const item = await row('ops')
    fireEvent.click(within(item).getByRole('button', { name: 'Tentar de novo: ops' }))
    const alert = await within(item).findByRole('alert')
    expect(alert.textContent).toContain('Não foi possível atualizar ops.')
    expect(alert.textContent).toContain('repository not found')
    expect(alert.textContent).toContain('Confira o endereço')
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
