import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Settings from './Settings'
import { I18nProvider } from './i18n'
import type { LLMConfig, ResolvedSetting, SettingsView } from './api'

// F-0414: the ai group page is the panel; a search still lists llm.* keys as
// ordinary registry rows.

const llmKey = (id: string): ResolvedSetting => ({
  id,
  title: id === 'llm.mode' ? 'AI agent' : id,
  type: 'string',
  default: '',
  scopes: ['project', 'host'],
  description: '',
  value: '',
  origin: 'default',
  group: 'ai',
})
const other: ResolvedSetting = { ...llmKey('graph.enabled'), type: 'bool', default: true, value: true, group: 'interface' }
const dream: ResolvedSetting = { ...llmKey('dream.enabled'), title: 'Dream (unit)', type: 'bool', default: false, value: false, human_only: true }
const view: SettingsView = {
  files: { project: '/r/.cernerc', host: '/h/settings.toml' },
  settings: [...['llm.mode', 'llm.provider', 'llm.model', 'llm.base_url'].map(llmKey), dream, other],
}
const config: LLMConfig = {
  mode: 'delegation',
  source: 'default',
  clis: [],
  provider: 'anthropic',
  model: '',
  base_url: '',
  key: { env: 'ANTHROPIC_API_KEY', set: false },
}

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchSettings: () => Promise.resolve(view),
  fetchLLMConfig: () => Promise.resolve(config),
}))
vi.mock('./live', () => ({
  useProjects: () => ({ projects: [{ pid: 'p1', name: 'A' }], activePid: 'p1' }),
  useLiveVersion: () => 0,
}))

beforeEach(() => localStorage.setItem('cerne-lang', 'pt-BR'))
afterEach(() => {
  cleanup()
  localStorage.clear()
})

describe('Settings, ai group (F-0414)', () => {
  it('the ai page shows the panel and the Project | Host selector', async () => {
    render(
      <I18nProvider>
        <Settings group="ai" />
      </I18nProvider>,
    )
    expect(await screen.findByText(/Em uso:/)).toBeInTheDocument()
    expect(screen.getByRole('radiogroup')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { pressed: true }).length + screen.getAllByRole('button', { pressed: false }).length).toBe(2)
    // item 9: the ai page opens on Host (a subscription is personal).
    expect(screen.getByText(/assinatura é pessoal/i)).toBeInTheDocument()
  })

  it('a search still lists the llm.* keys as registry rows', async () => {
    render(
      <I18nProvider>
        <Settings group="ai" />
      </I18nProvider>,
    )
    await screen.findByText(/Em uso:/)
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'llm.mode' } })
    await waitFor(() => expect(screen.queryByRole('radiogroup')).toBeNull())
    expect(screen.getByText('llm.mode')).toBeInTheDocument()
  })

  // B-0155
  it('the ai page lists, below the panel, the keys of the group the panel does not edit', async () => {
    render(
      <I18nProvider>
        <Settings group="ai" />
      </I18nProvider>,
    )
    await screen.findByText(/Em uso:/)
    const list = screen.getByRole('list', { name: 'Recursos que usam IA' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(1)
    expect(within(list).getByText('dream.enabled')).toBeInTheDocument()
    expect(screen.queryByText('llm.provider')).toBeNull()
    expect(screen.queryByText('graph.enabled')).toBeNull()
  })

  // B-0155
  it('turning on a human-only key says where it writes and what that reaches, not the mirror text', async () => {
    render(
      <I18nProvider>
        <Settings group="ai" />
      </I18nProvider>,
    )
    await screen.findByText(/Em uso:/)
    const ask = () => {
      const r = screen.getByRole('listitem', { name: 'Dream (unit)' })
      fireEvent.click(within(r).getByRole('checkbox'))
      return within(r).getByRole('group')
    }
    const host = ask()
    expect(host).toHaveTextContent('Ligar Dream (unit)? Isto grava em settings.toml e vale para todos os projetos deste host.')
    expect(host).not.toHaveTextContent(/tracker/)
    fireEvent.click(within(host).getByRole('button', { name: 'Cancelar' }))
    fireEvent.click(screen.getByRole('button', { name: 'Projeto' }))
    expect(ask()).toHaveTextContent('Ligar Dream (unit)? Isto grava em .cernerc, versionado — lembre de commitar.')
  })

  it('M5: the Host default holds only on the ai page; leaving it restores the previous scope', async () => {
    const { rerender } = render(
      <I18nProvider>
        <Settings group="interface" />
      </I18nProvider>,
    )
    const pressed = () => screen.getAllByRole('button', { pressed: true }).map((b) => b.textContent)
    await screen.findAllByText('graph.enabled')
    expect(pressed()[0]).toMatch(/Projeto/)
    rerender(
      <I18nProvider>
        <Settings group="ai" />
      </I18nProvider>,
    )
    await screen.findByText(/Em uso:/)
    expect(pressed()[0]).toMatch(/Host/)
    rerender(
      <I18nProvider>
        <Settings group="interface" />
      </I18nProvider>,
    )
    await screen.findAllByText('graph.enabled')
    await waitFor(() => expect(pressed()[0]).toMatch(/Projeto/))
  })
})

// F-0728 crit. 8: the panel edits the llm.* keys, so it carries their notice.
it('the ai page says where an llm.* key has another value', async () => {
  const mode = view.settings[0]
  mode.elsewhere = [{ value: 'byo-key', dir: '/w/on', branch: 'on' }]
  try {
    render(
      <I18nProvider>
        <Settings group="ai" />
      </I18nProvider>,
    )
    await screen.findByText(/Em uso:/)
    const panel = screen.getByRole('region')
    expect(panel.textContent).toContain('llm.mode')
    expect(panel.textContent).toContain('sem valer aqui')
    expect(panel.textContent).toContain('byo-key em /w/on (branch on)')
    expect(panel.textContent).not.toContain('llm.provider —')
  } finally {
    delete mode.elsewhere
  }
})
