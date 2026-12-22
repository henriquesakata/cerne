import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import ToolsBlock from './UsageTools'
import { I18nProvider } from './i18n'
import type { AgentTools, ToolStats, UsageReport } from './api'

const now = Date.now()
const iso = (msAgo: number) => new Date(now - msAgo).toISOString()
const day = 24 * 60 * 60 * 1000

const agent = (over: Partial<AgentTools>): AgentTools => ({
  agent: 'main', calls: 0, failed: 0, sessions: 1, tools: [], other_tools: 0, other_calls: 0, other_failed: 0, ...over,
})

function view(tools: ToolStats, lang?: 'en') {
  if (lang) localStorage.setItem('cerne-lang', lang)
  const rep = { days: 7, tools } as UsageReport
  render(<ToolsBlock rep={rep} />, lang ? { wrapper: I18nProvider } : undefined)
  // F-0702: the block is a closed detail; its content is read open.
  document.querySelectorAll('details').forEach((d) => (d.open = true))
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  localStorage.removeItem('cerne-lang')
})

const stats: ToolStats = {
  log_since: iso(3 * day),
  agents: [
    agent({
      agent: 'Explore', calls: 12, failed: 3, sessions: 2,
      tools: [{ name: 'Grep', calls: 9, failed: 3 }, { name: 'mcp__cerne__search', calls: 2, failed: 0 }],
      other_tools: 3, other_calls: 1, other_failed: 0,
    }),
    agent({ agent: 'main', calls: 4, failed: 0, sessions: 1, tools: [{ name: 'Bash', calls: 4, failed: 0 }] }),
  ],
}

describe('Usage — Tools block (F-0684)', () => {
  it('F-0684 crit. 4: each agent shows calls, failures, sessions and its tools with calls and failures', async () => {
    view(stats)
    const b = (await screen.findByRole('heading', { name: 'Ferramentas' })).closest('section')!
    const ex = within(b).getByRole('heading', { name: 'Explore' }).closest('div')!
    expect(within(ex).getByText('12 chamadas, 3 falhas, em 2 sessões')).toBeInTheDocument()
    const rows = within(ex).getByRole('table').querySelectorAll('tbody tr')
    expect(Array.from((rows[0] as HTMLTableRowElement).cells, (c) => c.textContent)).toEqual(['Grep', '9', '3'])
    expect(within(b).getByText('4 chamadas, 0 falhas, em 1 sessão')).toBeInTheDocument()
  })

  it('F-0684 crit. 4: past ten tools, the rest is summed in one other line', async () => {
    view(stats)
    const b = (await screen.findByRole('heading', { name: 'Ferramentas' })).closest('section')!
    const ex = within(b).getByRole('heading', { name: 'Explore' }).closest('div')!
    const rows = within(ex).getByRole('table').querySelectorAll('tbody tr')
    expect(Array.from((rows[2] as HTMLTableRowElement).cells, (c) => c.textContent)).toEqual(['outras (3 ferramentas)', '1', '0'])
    const mainRows = within(within(b).getByRole('heading', { name: 'main' }).closest('div')!).getByRole('table').querySelectorAll('tbody tr')
    expect(mainRows).toHaveLength(1)
  })

  it('F-0684 crit. 4: an MCP tool shows its full name', async () => {
    view(stats)
    expect(await screen.findByText('mcp__cerne__search')).toBeInTheDocument()
  })

  it('F-0684 crit. 5: says since when the log counts, and when there is no log yet', async () => {
    view(stats)
    expect(await screen.findByText(/Chamadas contadas nesta máquina desde/)).toBeInTheDocument()
    cleanup()
    view({ agents: [], log_since: null })
    expect(await screen.findByText(/Nenhuma chamada registrada ainda/)).toBeInTheDocument()
    cleanup()
    view({ agents: [], log_since: iso(day) })
    expect(await screen.findByText('Nenhuma chamada de ferramenta em 7 dias.')).toBeInTheDocument()
    expect(screen.queryByRole('table')).toBeNull()
  })

  it('F-0684 crit. 5: a report with no tools block reads as no log yet, without breaking the screen', async () => {
    render(<ToolsBlock rep={{ days: 7 } as UsageReport} />)
    expect(await screen.findByText(/Nenhuma chamada registrada ainda/)).toBeInTheDocument()
  })

  it('F-0684 crit. 4: the block speaks English too', async () => {
    view(stats, 'en')
    const b = (await screen.findByRole('heading', { name: 'Tools' })).closest('section')!
    expect(within(b).getByText('12 calls, 3 failed, in 2 sessions')).toBeInTheDocument()
    expect(within(b).getByText('other (3 tools)')).toBeInTheDocument()
    expect(within(b).getByText(/Claude Code only/)).toBeInTheDocument()
  })
})
