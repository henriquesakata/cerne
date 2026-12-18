import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Settings from './Settings'
import type { ResolvedSetting, SettingScope, SettingsView } from './api'

// F-0551: pin_branch is a dotless registry key; the screen lists and writes it
// like any other, from the payload alone.

const fetchSettings = vi.fn<() => Promise<SettingsView>>()
const putSetting = vi.fn<(id: string, scope: SettingScope, value: unknown) => Promise<SettingsView>>()

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchSettings: () => fetchSettings(),
  putSetting: (id: string, scope: SettingScope, value: unknown) => putSetting(id, scope, value),
  unsetSetting: vi.fn(),
  renameProject: vi.fn(),
}))
vi.mock('./live', () => ({
  useProjects: () => ({ projects: [{ pid: 'p1', name: 'Projeto A' }], activePid: 'p1' }),
  useLiveVersion: () => 0,
}))

const pin: ResolvedSetting = {
  id: 'pin_branch',
  title: 'Pin branch',
  type: 'string',
  default: '',
  scopes: ['project'],
  description:
    'The branch that holds docs.lock; feature branches never write it, so parallel branches and worktrees stop leaving M docs.lock. Setting it also turns autocommit_lock on (the lock is committed on that branch); unsetting it leaves autocommit_lock as it is. Empty = every branch writes docs.lock.',
  value: '',
  origin: 'default',
  group: 'process',
}
const view = (): SettingsView => ({ files: { project: '/repo/.cernerc', host: '/h/settings.toml' }, settings: [pin] })

beforeEach(() => {
  cleanup()
  localStorage.clear()
  window.location.hash = '#/settings/process'
  fetchSettings.mockReset()
  putSetting.mockReset()
  fetchSettings.mockResolvedValue(view())
  putSetting.mockResolvedValue(view())
})

// B-0126: the save leaves React work queued on the scheduler's setImmediate; it
// must run before the jsdom environment goes away, or vitest reports
// "window is not defined" as an unhandled error (seen on CI, in the next file).
afterEach(async () => {
  cleanup()
  await new Promise((resolve) => setImmediate(resolve))
})

describe('Settings — pin_branch (F-0551)', () => {
  // F-0551 crit. 5
  it('c5: lists the dotless key in project scope with its pt-BR text and writes it to the project', async () => {
    render(<Settings group="process" />)
    const row = await screen.findByRole('listitem', { name: 'Branch do pin' })
    expect(within(row).getByText(/A branch que guarda o docs\.lock/)).toBeInTheDocument()
    expect(within(row).getByText('pin_branch')).toBeInTheDocument()
    fireEvent.change(within(row).getByRole('textbox', { name: 'Branch do pin' }), { target: { value: 'main' } })
    fireEvent.click(within(row).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(putSetting).toHaveBeenCalledWith('pin_branch', 'project', 'main'))
  })
})
