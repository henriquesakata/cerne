import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import Usage from './Usage'
import { I18nProvider } from './i18n'
import type { QueryRecord, SkillStats, UsageReport } from './api'

let mockQueries = 0
vi.mock('./live', () => ({
  useProjects: () => ({ projects: [{ pid: 'p1', name: 'P1' }], activePid: 'p1', queries: mockQueries }),
  useLiveVersion: () => 0,
}))

const now = Date.now()
const iso = (msAgo: number) => new Date(now - msAgo).toISOString()
const day = 24 * 60 * 60 * 1000

function report(over: Partial<UsageReport['queries']> = {}, rest: Partial<UsageReport> = {}): UsageReport {
  return {
    days: 7,
    since: iso(7 * day),
    knowledge: {
      created: {
        note: { agent: 3, human: 1 },
        reference: { agent: 0, human: 2 },
        runbook: { agent: 0, human: 0 },
        decision: { agent: 0, human: 1 },
        research: { agent: 1, human: 0 },
      },
      superseded: 2,
      kept: 1,
      total: 40,
    },
    queries: {
      total: 9,
      no_result: 3,
      by_command: { search: 6, ask: 3 },
      by_channel: { cli: 2, mcp: 6, ui: 1 },
      by_actor: { agent: 8, human: 1 },
      top: [{ query: 'deploy no gitea', count: 4, last: iso(day) }],
      top_no_result: [
        { query: 'deploy no gitea', count: 2, last: iso(day) },
        { query: 'kpack cache', count: 1, last: iso(day) },
      ],
      log_since: iso(20 * day),
      agent_last: iso(day),
      unread: 0,
      unread_outside: 0,
      top_unread: [],
      synonym_pairs: [],
      guide_no_section: [],
      ...over,
    },
    notes: { top_delivered: [{ id: 'N-0007', title: 'Commit the dist', count: 5 }], undelivered: 0 },
    calls: {
      total: 10,
      by_command: { feature: { agent: 3, human: 1 }, brief: { agent: 2, human: 0 } },
      by_actor: { agent: 8, human: 2 },
      agent_errors: 6,
      agent_error_rate: 0.75,
      agent_findings: 0,
      top_agent_errors: [
        { cmd: 'feature', class: 'unknown-command', word: 'show', suggestion: 'cerne show', count: 3, last: iso(day) },
        { cmd: 'search', class: 'unknown-flag', word: '--bogus', count: 1, last: iso(day) },
      ],
      human_gate_hits: 2,
      human_gate: [{ cmd: 'feature approve', class: 'human-gate', count: 2, last: iso(day) }],
      log_since: iso(20 * day),
      sessions: {
        no_session: 4,
        repeated: [{ cmd: 'feature', class: 'unknown-command', word: 'show', count: 3, last: iso(day) }],
        after_refusal: [
          { cmd: 'feature approve', class: 'human-gate', next: 'feature spec', count: 2, last: iso(day) },
          { cmd: 'feature approve', class: 'human-gate', next: '', count: 1, last: iso(2 * day) },
        ],
        sessions: 3,
        started_right: 1,
        other_starts: [{ cmd: 'status', count: 2 }],
      },
      guide_unhelpful: [],
    },
    hooks: { sessions: 0, median: 0, max: 0, total: 0, no_session: 0, hooks: [], parts: [], log_since: null },
    skills: { sessions: 0, skills: [], unused: 0, unused_bytes: 0, log_since: null, demote: false },
    tools: { agents: [], log_since: null },
    ...rest,
  }
}

const rec = (query: string, results: number, msAgo: number, over: Partial<QueryRecord> = {}): QueryRecord => ({
  ts: iso(msAgo),
  cmd: 'search',
  channel: 'mcp',
  actor: 'agent',
  query,
  results,
  ...over,
})

let reports: Record<number, UsageReport>
let recent: QueryRecord[]
const calls: string[] = []

// F-0702: the blocks sit in closed details; the tests of their content read
// them open, as after a click. The F-0702 tests that check the closed state
// disconnect it. The removed skills group (F-0681) stays closed.
const opener = new MutationObserver(() =>
  document.querySelectorAll('details:not([open]):not(.usage-removed)').forEach((d) => d.setAttribute('open', '')),
)

beforeEach(() => {
  opener.observe(document.body, { childList: true, subtree: true })
  mockQueries = 0
  calls.length = 0
  reports = { 7: report(), 30: report({ total: 42 }, { days: 30 }) }
  recent = [rec('newest one', 0, 1000), rec('older one', 2, 60_000, { actor: 'human', channel: 'ui', cmd: 'ask' })]
  vi.stubGlobal('fetch', (url: string) => {
    const u = String(url)
    calls.push(u)
    const m = /\/usage\?days=(\d+)$/.exec(u)
    const body = m ? reports[Number(m[1])] : u.endsWith('/usage/recent') ? recent : null
    return body === null
      ? new Promise(() => {})
      : Promise.resolve({ ok: true, json: () => Promise.resolve(structuredClone(body)) })
  })
})

afterEach(() => {
  opener.disconnect()
  cleanup()
  vi.unstubAllGlobals()
  localStorage.removeItem('cerne-lang')
})

describe('Usage screen (F-0590)', () => {
  // F-0590 crit. 5
  it('F-0590 crit. 5: shows every block, the period choice and since when queries count', async () => {
    render(<Usage />)
    // B-0134 (N-0252): a role query checks the visibility of every match in
    // jsdom, and a findByRole repeats it on each DOM change while it waits; this
    // test took 470 ms idle and hit the 5 s timeout under load. Wait for the
    // report by text, then ask each role once.
    expect(await screen.findByText('9 consultas no período, 3 sem resultado.')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Conhecimento registrado' })).toBeInTheDocument()
    for (const h of ['Consultas', 'Dúvidas mais pesquisadas', 'Perguntas sem resposta', 'Notas mais entregues a agentes', 'Últimas consultas'])
      expect(screen.getByRole('heading', { name: h })).toBeInTheDocument()
    expect(screen.getByText(/Consultas contadas nesta máquina desde/)).toBeInTheDocument()
    expect(screen.getByText('2 correções e 1 conferências no período.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /N-0007/ })).toHaveAttribute('href', '#/n/N-0007')
    // The row's cells by the DOM: a row's name is the text of all its cells,
    // computed for every row of every table.
    const notes = screen.getByText('Notas', { selector: 'td' }).closest('tr')!
    expect(Array.from(notes.cells, (c) => c.textContent)).toEqual(['Notas', '3', '1'])
    expect(screen.getByRole('button', { name: '7 dias' })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(screen.getByRole('button', { name: '30 dias' }))
    expect(await screen.findByText('42 consultas no período, 3 sem resultado.')).toBeInTheDocument()
    expect(calls.some((u) => u.endsWith('/usage?days=30'))).toBe(true)
  })

  // F-0692 crit. 4
  it('F-0692 crit. 4: each note shows its uses, the period shows the totals and the date the measure starts', async () => {
    reports[7] = report(
      {},
      {
        notes: {
          top_delivered: [{ id: 'N-0007', title: 'Commit the dist', count: 5, used: 2 }],
          undelivered: 0,
          use_since: iso(3 * day),
          measured_deliveries: 8,
          measured_used: 2,
        },
      },
    )
    render(<Usage />)
    const row = (await screen.findByRole('link', { name: /N-0007/ })).closest('tr')!
    expect(Array.from(row.cells, (c) => c.textContent)).toEqual(['N-0007 Commit the dist', '5', '2'])
    expect(screen.getByRole('columnheader', { name: 'Usadas' })).toBeInTheDocument()
    expect(screen.getByText(/^Uso das notas contado nesta máquina desde /)).toHaveTextContent(
      'Antes dessa data, uma entrega não conta como ignorada.',
    )
    expect(screen.getByText('8 entregas no período medido, 2 usadas depois (25%).')).toBeInTheDocument()
  })

  // F-0692 crit. 4
  it('F-0692 crit. 4: with no use line yet, says the use is not measured and shows no used column', async () => {
    render(<Usage />)
    expect(await screen.findByText(/^O uso das notas passa a contar na primeira leitura/)).toBeInTheDocument()
    expect(screen.queryByRole('columnheader', { name: 'Usadas' })).toBeNull()
  })

  // F-0590 crit. 6
  it('F-0590 crit. 6: a query with no result twice or more is a gap with the note command to copy', async () => {
    render(<Usage />)
    expect(await screen.findByText('cerne note new "deploy no gitea"')).toBeInTheDocument()
    expect(screen.queryByText(/cerne note new "kpack cache"/)).toBeNull()
  })

  it('F-0590 crit. 6: the command quotes what the shell would expand', async () => {
    reports[7] = report({ top_no_result: [{ query: 'why "$HOME" `x`', count: 3, last: iso(day) }] })
    render(<Usage />)
    expect(await screen.findByText('cerne note new "why \\"\\$HOME\\" \\`x\\`"')).toBeInTheDocument()
  })

  // F-0590 crit. 7
  it('F-0590 crit. 7: notes that never reached an agent, with the Notes filter', async () => {
    reports[7] = report({}, { notes: { top_delivered: [], undelivered: 3 } })
    render(<Usage />)
    expect(await screen.findByText('3 notas ativas nunca chegaram a um agente.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Ver na aba Notas' })).toHaveAttribute('href', '#/notes?undelivered')
  })

  // F-0590 crit. 8
  it('F-0590 crit. 8: no agent query in 7 days and a base with knowledge points at hook install and mcp', async () => {
    reports[7] = report({ agent_last: iso(8 * day) })
    render(<Usage />)
    expect(await screen.findByText(/Nenhuma consulta de agente registrada nos últimos 7 dias/)).toBeInTheDocument()
    expect(screen.getByText('cerne hook install')).toBeInTheDocument()
    expect(screen.getByText('cerne mcp')).toBeInTheDocument()
  })

  it.each([
    ['an agent query this week', report()],
    ['an empty base', report({ agent_last: null }, { knowledge: { ...report().knowledge, total: 0 } })],
  ])('F-0590 crit. 8: no hint with %s', async (_, r) => {
    reports[7] = r
    render(<Usage />)
    await screen.findByRole('heading', { name: 'Conhecimento registrado' })
    expect(screen.queryByText('cerne hook install')).toBeNull()
  })

  // F-0590 crit. 9
  it('F-0590 crit. 9: without a query log it says queries count from now and shows the rest', async () => {
    reports[7] = report({ log_since: null, agent_last: null, total: 0, no_result: 0, top: [], top_no_result: [] })
    recent = []
    render(<Usage />)
    expect(await screen.findByText(/As consultas passam a contar a partir de agora/)).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Conhecimento registrado' })).toBeInTheDocument()
    expect(screen.queryByText(/Consultas contadas nesta máquina desde/)).toBeNull()
  })

  // F-0590 crit. 11
  it('F-0590 crit. 11: the screen speaks English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    reports[7] = report({ agent_last: null }, { notes: { top_delivered: [], undelivered: 1 } })
    render(<Usage />, { wrapper: I18nProvider })
    expect(await screen.findByRole('heading', { name: 'Agents usage' })).toBeInTheDocument()
    // B-0128: the title renders before the report arrives, so every section
    // waits for the data; with getBy a loaded CI runner found only "Loading…".
    for (const h of ['Knowledge recorded', 'Queries', 'Most searched questions', 'Questions with no answer', 'Latest queries'])
      expect(await screen.findByRole('heading', { name: h })).toBeInTheDocument()
    expect(await screen.findByText('1 active note never reached an agent.')).toBeInTheDocument()
    expect(await screen.findByText(/No agent query recorded in the last 7 days/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '30 days' })).toBeInTheDocument()
  })

  // F-0590 crit. 13
  it('F-0590 crit. 13: the latest queries, newest first, zero highlighted, a new one on the queries event', async () => {
    const { rerender } = render(<Usage />)
    const list = await screen.findByRole('table', { name: 'Últimas consultas' })
    await within(list).findByText('newest one')
    const rows = within(list).getAllByRole('row').slice(1)
    expect(rows.map((r) => within(r).getByRole('link').textContent)).toEqual(['newest one', 'older one'])
    expect(within(rows[0]).getAllByRole('cell').map((c) => c.textContent).slice(1)).toEqual(['agente', 'MCP', 'search', 'newest one', '0'])
    expect(within(rows[0]).getByText('0')).toHaveClass('usage-zero')
    expect(within(rows[1]).getByText('2')).not.toHaveClass('usage-zero')
    recent = [rec('brand new', 1, 0), ...recent]
    mockQueries = 1
    rerender(<Usage />)
    expect(await within(list).findByText('brand new')).toBeInTheDocument()
  })

  // F-0590 crit. 14
  it('F-0590 crit. 14: a query opens the Search screen with it applied', async () => {
    recent = [rec('deploy no gitea/2', 0, 1000)]
    render(<Usage />)
    expect(await screen.findByRole('link', { name: 'deploy no gitea/2' })).toHaveAttribute(
      'href',
      '#/search/deploy%20no%20gitea%2F2',
    )
  })
})

describe('Where the agents go wrong (F-0591)', () => {
  const block = async () => (await screen.findByRole('heading', { name: 'Onde os agentes erram' })).closest('section')!

  // F-0591 crit. 7
  it('F-0591 crit. 7: the block with the agents error rate and the most repeated errors', async () => {
    render(<Usage />)
    const b = await block()
    expect(within(b).getByText('75% das chamadas de agente falharam: 6 de 8.')).toBeInTheDocument()
    expect(within(b).getByText(/Chamadas contadas nesta máquina desde/)).toBeInTheDocument()
    const rows = within(within(b).getByRole('table')).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(2)
    expect(within(rows[0]).getByText('cerne feature show')).toBeInTheDocument()
    expect(within(rows[0]).getByText('comando inexistente')).toBeInTheDocument()
    expect(within(rows[0]).getByText('cerne show')).toBeInTheDocument()
    expect(within(rows[1]).getByText('cerne search --bogus')).toBeInTheDocument()
    expect(within(rows[1]).getByText('flag inexistente')).toBeInTheDocument()
  })

  it('F-0591 crit. 7: no agent call and no log yet', async () => {
    reports[7] = report({}, { calls: { ...report().calls, total: 0, by_actor: { agent: 0, human: 0 }, agent_errors: 0, agent_error_rate: 0, top_agent_errors: [], human_gate_hits: 0, human_gate: [], log_since: null } })
    render(<Usage />)
    const b = await block()
    expect(within(b).getByText('Nenhuma chamada de agente ao cerne no período.')).toBeInTheDocument()
    expect(within(b).getByText('As chamadas passam a contar a partir de agora, nesta máquina.')).toBeInTheDocument()
    expect(within(b).queryByRole('table')).toBeNull()
  })

  // F-0591 crit. 8
  it('F-0591 crit. 8: an error three times or more is guidance to review, with the guide command to copy', async () => {
    render(<Usage />)
    const b = await block()
    const rows = within(within(b).getByRole('table')).getAllByRole('row').slice(1)
    expect(within(rows[0]).getByText(/Orientação a revisar/)).toBeInTheDocument()
    expect(within(rows[0]).getByText('cerne guide "feature show"')).toBeInTheDocument()
    expect(within(rows[0]).getByRole('button', { name: 'Copiar o comando do guia para "feature show"' })).toBeInTheDocument()
    expect(within(rows[1]).queryByText(/Orientação a revisar/)).toBeNull()
    expect(within(rows[1]).queryByText(/cerne guide/)).toBeNull()
  })

  it('F-0591 crit. 8: the guide command quotes what the shell would expand', async () => {
    const odd = { cmd: '', class: 'unknown-command' as const, word: 'x"$y`', count: 4, last: iso(day) }
    reports[7] = report({}, { calls: { ...report().calls, top_agent_errors: [odd] } })
    render(<Usage />)
    const b = await block()
    expect(within(b).getByText('cerne guide "x\\"\\$y\\`"')).toBeInTheDocument()
  })

  // F-0591 crit. 9
  it('F-0591 crit. 9: an agent hitting a human gate shows apart from the syntax errors', async () => {
    render(<Usage />)
    const b = await block()
    const gate = within(b).getByRole('heading', { name: 'Gates humanos' }).parentElement!
    expect(within(gate).getByText(/tentou cruzar um gate humano 2 vezes/)).toBeInTheDocument()
    expect(within(gate).getByText('cerne feature approve').closest('li')).toHaveTextContent('2')
    expect(within(within(b).getByRole('table')).queryByText('cerne feature approve')).toBeNull()
  })

  it('F-0591 crit. 9: no human gate section without a hit', async () => {
    reports[7] = report({}, { calls: { ...report().calls, human_gate_hits: 0, human_gate: [] } })
    render(<Usage />)
    const b = await block()
    expect(within(b).queryByRole('heading', { name: 'Gates humanos' })).toBeNull()
  })

  // F-0591 crit. 11
  it('F-0591 crit. 11: the block speaks English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    render(<Usage />, { wrapper: I18nProvider })
    const b = (await screen.findByRole('heading', { name: 'Where the agents go wrong' })).closest('section')!
    expect(within(b).getByText('75% of the agent calls failed: 6 of 8.')).toBeInTheDocument()
    expect(within(b).getByText('unknown command')).toBeInTheDocument()
    expect(within(b).getByText(/Guidance to review/)).toBeInTheDocument()
    expect(within(b).getByRole('heading', { name: 'Human gates' })).toBeInTheDocument()
    expect(within(b).getByText(/tried to cross a human gate 2 times/)).toBeInTheDocument()
  })
})

describe('Where the agents go wrong: sessions (F-0664)', () => {
  const block = async () => (await screen.findByRole('heading', { name: 'Onde os agentes erram' })).closest('section')!
  const none = { no_session: 0, repeated: [], after_refusal: [], sessions: 0, started_right: 0, other_starts: [] }
  // whole matches the element whose own text, across its <code> parts, is s.
  const whole = (s: string) => (_: string, el: Element | null) =>
    el?.textContent === s && ![...el.children].some((c) => c.textContent === s)

  // F-0664 crit. 2
  it('F-0664 crit. 2: a command that failed repeatedly in the same session, with the 3 failures and the guide command to copy', async () => {
    render(<Usage />)
    const b = await block()
    const sec = within(b).getByRole('heading', { name: 'Erro repetido' }).parentElement!
    const item = within(sec).getByText(whole('cerne feature show: comando inexistente, falhou 3 vezes na mesma sessão')).closest('li')!
    expect(within(item).getByText('cerne guide "feature show"')).toBeInTheDocument()
    expect(within(item).getByRole('button', { name: 'Copiar o comando do guia para "feature show"' })).toBeInTheDocument()
  })

  // F-0664 crit. 2
  it('F-0664 crit. 2: a gate-document repeat keeps the guide command', async () => {
    reports[7] = report({}, {
      calls: { ...report().calls, sessions: { ...none, repeated: [{ cmd: 'feature start', class: 'gate-document', count: 2, last: iso(day) }] } },
    })
    render(<Usage />)
    const b = await block()
    const sec = within(b).getByRole('heading', { name: 'Erro repetido' }).parentElement!
    const doc = within(sec).getByText(/cerne feature start/).closest('li')!
    expect(within(doc).getByText('cerne guide "feature start"')).toBeInTheDocument()
  })

  // F-0664 crit. 2, 3, 4
  it('F-0664 crit. 2, 3, 4: null lists in the sessions object still render the screen', async () => {
    reports[7] = report({}, {
      calls: {
        ...report().calls,
        sessions: { no_session: 2, repeated: null, after_refusal: null, sessions: 1, started_right: 0, other_starts: null } as never,
      },
    })
    render(<Usage />)
    const b = await block()
    expect(within(b).getByText('2 chamadas de agente sem sessão ficam fora destes itens.')).toBeInTheDocument()
    expect(within(b).queryByRole('heading', { name: 'Erro repetido' })).toBeNull()
  })

  // F-0664 crit. 2, 3, 4
  it('F-0664 crit. 2: the no-wrap on commands is scoped to the session lists, not to every usage list', async () => {
    const css = readFileSync(resolve(__dirname, 'app.css'), 'utf8')
    expect(css).not.toMatch(/\.usage-block li code\s*\{[^}]*nowrap/)
    expect(css).toMatch(/\.usage-sessions li code\s*\{[^}]*nowrap/)
    render(<Usage />)
    const b = await block()
    const sec = within(b).getByRole('heading', { name: 'Depois de uma recusa de gate' }).parentElement!
    expect(sec.querySelector('ul')).toHaveClass('usage-sessions')
  })

  // F-0664 crit. 3
  it('F-0664 crit. 3: the next command after each gate refusal, counted, with the time of the latest and the gate in the title', async () => {
    render(<Usage />)
    const b = await block()
    const sec = within(b).getByRole('heading', { name: 'Depois de uma recusa de gate' }).parentElement!
    // the same formatting as the "Última vez" column of the errors table
    const rows = within(within(b).getByRole('table')).getAllByRole('row')
    const lastCol = (r: HTMLElement) => within(r).getAllByRole('cell').at(-1)!.textContent!
    const day1 = lastCol(rows[1])
    const first = within(sec).getByText(whole('cerne feature approve → cerne feature spec')).closest('li')!
    expect(first).toHaveTextContent('2')
    expect(first).toHaveTextContent(day1)
    const second = within(sec).getByText(whole('cerne feature approve → nenhuma chamada depois')).closest('li')!
    expect(second).toHaveTextContent('1')
    expect(second.textContent).not.toContain(day1)
    expect(first.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  // F-0664 crit. 4
  it('F-0664 crit. 4: the share of sessions that started with next or context, and the first calls of the others', async () => {
    render(<Usage />)
    const b = await block()
    const sec = within(b).getByRole('heading', { name: 'Começo das sessões' }).parentElement!
    expect(within(sec).getByText(whole('1 de 3 sessões de agente (33%) começaram por cerne next ou cerne context.'))).toBeInTheDocument()
    expect(within(sec).getByText('cerne status').closest('li')).toHaveTextContent('2')
  })

  // F-0664 crit. 5
  it('F-0664 crit. 5: calls with no session are counted apart; a log with no session shows none of the three items', async () => {
    render(<Usage />)
    const b = await block()
    expect(within(b).getByText('4 chamadas de agente sem sessão ficam fora destes itens.')).toBeInTheDocument()
    cleanup()
    reports[7] = report({}, { calls: { ...report().calls, sessions: { ...none, no_session: 1 } } })
    render(<Usage />)
    const b2 = await block()
    expect(within(b2).getByText('1 chamada de agente sem sessão fica fora destes itens.')).toBeInTheDocument()
    for (const name of ['Erro repetido', 'Depois de uma recusa de gate', 'Começo das sessões']) {
      expect(within(b2).queryByRole('heading', { name })).toBeNull()
    }
  })

  // F-0664 crit. 2, 3, 4
  it('F-0664 crit. 2, 3, 4: the session items speak English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    render(<Usage />, { wrapper: I18nProvider })
    const b = (await screen.findByRole('heading', { name: 'Where the agents go wrong' })).closest('section')!
    expect(within(b).getByText('4 agent calls with no session stay out of these items.')).toBeInTheDocument()
    expect(within(b).getByText(whole('cerne feature show: unknown command, failed 3 times in the same session'))).toBeInTheDocument()
    expect(within(b).getByRole('heading', { name: 'After a gate refusal' })).toBeInTheDocument()
    expect(within(b).getByText(whole('cerne feature approve → no call after'))).toBeInTheDocument()
    expect(within(b).getByText(whole('1 of 3 agent sessions (33%) started with cerne next or cerne context.'))).toBeInTheDocument()
  })
})

describe('Found, but did not help (F-0602)', () => {
  const unreadRows = [
    { query: 'deploy rollback', count: 3, last: iso(day), top: ['N-0042', 'R-0003'] },
    { query: 'kpack cache', count: 2, last: iso(day), top: ['W-0001'] },
    { query: 'release', count: 1, last: iso(day), top: ['F-0010'] },
  ]
  const withUnread = () => report({ unread: 6, unread_outside: 2, top_unread: unreadRows })
  const section = async (name: string) => (await screen.findByRole('heading', { name })).closest('section')!

  // F-0602 crit. 6
  it('F-0602 crit. 6: the list sits by the questions with no answer, with the returned ids as links', async () => {
    reports[7] = withUnread()
    render(<Usage />)
    const b = await section('Achou, mas não serviu')
    const noAnswer = screen.getByRole('heading', { name: 'Perguntas sem resposta' }).closest('section')!
    // F-0702: each list is its own closed detail, one right after the other.
    expect(noAnswer.nextElementSibling).toBe(b)
    expect(
      within(b).getByText('6 buscas acharam algo e o agente não abriu nenhum resultado em 10 minutos. 2 buscas sem sessão ficaram fora da conta.'),
    ).toBeInTheDocument()
    const rows = within(within(b).getByRole('table')).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(3)
    expect(within(rows[0]).getByRole('link', { name: 'deploy rollback' })).toHaveAttribute('href', '#/search/deploy%20rollback')
    expect(within(rows[0]).getByRole('link', { name: 'N-0042' })).toHaveAttribute('href', '#/n/N-0042')
    expect(within(rows[0]).getByRole('link', { name: 'R-0003' })).toHaveAttribute('href', '#/r/R-0003')
    // The ids sit under their query, so the columns match the list beside it.
    expect(within(rows[0]).getAllByRole('cell')[0]).toHaveTextContent('deploy rollbackDevolveuN-0042R-0003')
    expect(within(rows[0]).getAllByRole('cell')[1]).toHaveTextContent('3')
    expect(within(b).getAllByRole('columnheader').map((h) => h.textContent)).toEqual(
      within(noAnswer).getAllByRole('columnheader').map((h) => h.textContent),
    )
    expect(within(rows[1]).getByText('W-0001')).toBeInTheDocument()
    expect(within(rows[1]).queryByRole('link', { name: 'W-0001' })).toBeNull()
    // Every search is in the list: no line about the ones left out.
    expect(within(b).queryByText(/A lista mostra/)).toBeNull()
  })

  // F-0602 crit. 6
  it('F-0602 crit. 6: when the list is cut, a line says how many searches it leaves out', async () => {
    const ten = Array.from({ length: 10 }, (_, i) => ({ query: `q${i}`, count: i < 3 ? 3 : 1, last: iso(day), top: ['N-0001'] }))
    reports[7] = report({ unread: 18, top_unread: ten })
    render(<Usage />)
    const b = await section('Achou, mas não serviu')
    expect(within(within(b).getByRole('table')).getAllByRole('row').slice(1)).toHaveLength(10)
    expect(within(b).getByText('18 buscas acharam algo e o agente não abriu nenhum resultado em 10 minutos.')).toBeInTheDocument()
    expect(within(b).getByText('A lista mostra as 10 consultas mais repetidas; outras 2 buscas não aparecem nela.')).toBeInTheDocument()
    cleanup()
    localStorage.setItem('cerne-lang', 'en')
    reports[7] = report({ unread: 17, top_unread: ten })
    render(<Usage />, { wrapper: I18nProvider })
    const en = await section('Found, but did not help')
    expect(within(en).getByText('The list shows the 10 most repeated queries; 1 more search is not listed.')).toBeInTheDocument()
  })

  it('F-0602 crit. 6: nothing in the period', async () => {
    render(<Usage />)
    const b = await section('Achou, mas não serviu')
    expect(within(b).getByText('Nada no período.')).toBeInTheDocument()
    expect(within(b).queryByRole('table')).toBeNull()
  })

  // F-0602 crit. 7
  it('F-0602 crit. 7: unread twice or more suggests the gist of the first note, or only the id when it is not a note', async () => {
    reports[7] = withUnread()
    render(<Usage />)
    const next = await section('O que fazer agora')
    expect(within(next).getByText('cerne note gist N-0042 "<…>"')).toBeInTheDocument()
    expect(within(next).getByRole('button', { name: 'Copiar o comando do gist de N-0042' })).toBeInTheDocument()
    expect(within(next).getByText('3 vezes sem leitura')).toBeInTheDocument()
    expect(within(next).getByText('W-0001')).toBeInTheDocument()
    expect(within(next).queryByText(/cerne note gist W-0001/)).toBeNull()
    expect(within(next).queryByText(/release/)).toBeNull()
    expect(within(next).queryByText(/Nada a fazer agora/)).toBeNull()
  })

  // F-0602 crit. 8
  it('F-0602 crit. 8: the list and the suggestion speak English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    reports[7] = withUnread()
    render(<Usage />, { wrapper: I18nProvider })
    const b = await section('Found, but did not help')
    expect(
      within(b).getByText('6 searches found something and the agent opened no result within 10 minutes. 2 searches with no session were left out of the count.'),
    ).toBeInTheDocument()
    expect(within(b).getAllByText('Returned')).toHaveLength(3)
    const next = await section('What to do now')
    expect(within(next).getByText(/Review the gist of the first note returned/)).toBeInTheDocument()
    expect(within(next).getByText('3 times with no read')).toBeInTheDocument()
    expect(within(next).getByRole('button', { name: 'Copy the gist command for N-0042' })).toBeInTheDocument()
  })
})

// F-0603 crit. 5 a 7: o par de sinônimo repetido entra em "O que fazer agora"
// com o comando; o de uma vez não; a palavra curta vem sem comando e com o
// porquê.
describe('Usage — synonym pairs (F-0603)', () => {
  const pair = (missed: string, found: string, count: number, command: string, queries: string[] = []) => ({
    missed,
    found,
    count,
    last: iso(day),
    read: 'N-0001',
    command,
    queries,
  })

  // F-0603 crit. 5; F-0590 crit. 6: a search with no result that a shown pair
  // came from leaves the gap advice (the answer exists under another word);
  // other gaps, and those of a pair seen once, stay.
  it('F-0603 crit. 5: the gap a shown pair explains gives the synonym advice only', async () => {
    reports[7] = report({
      top_no_result: [
        { query: 'timezone relatório', count: 3, last: iso(day) },
        { query: 'delimiter', count: 2, last: iso(day) },
        { query: 'kpack cache', count: 2, last: iso(day) },
      ],
      synonym_pairs: [
        pair('timezone', 'fuso horário', 2, 'cerne note forbid N-0001 timezone', ['timezone relatório']),
        pair('delimiter', 'delimitador', 1, 'cerne note forbid N-0002 delimiter', ['delimiter']),
      ],
    })
    render(<Usage />)
    expect(await screen.findByText('cerne note forbid N-0001 timezone')).toBeInTheDocument()
    expect(screen.queryByText('cerne note new "timezone relatório"')).toBeNull()
    expect(screen.getByText('cerne note new "delimiter"')).toBeInTheDocument()
    expect(screen.getByText('cerne note new "kpack cache"')).toBeInTheDocument()
  })

  it('F-0603 crit. 5: a pair seen twice or more shows with its command; once is left out', async () => {
    reports[7] = report({
      synonym_pairs: [
        pair('timezone', 'fuso horário', 2, 'cerne note forbid N-0001 timezone'),
        pair('delimiter', 'delimitador', 1, 'cerne note new "delimitador" --component glossary --gist "<…>" --forbid "delimiter"'),
      ],
    })
    render(<Usage />)
    expect(await screen.findByText('cerne note forbid N-0001 timezone')).toBeInTheDocument()
    expect(screen.getByText(/"timezone" → "fuso horário"/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Copiar o comando do sinônimo "timezone"' })).toBeInTheDocument()
    expect(screen.queryByText(/delimiter/)).toBeNull()
  })

  it('F-0603 crit. 6: a short word shows the pair without a command and says why', async () => {
    reports[7] = report({ top_no_result: [], synonym_pairs: [pair('tz', 'fuso horário', 3, '')] })
    render(<Usage />)
    expect(await screen.findByText(/"tz" → "fuso horário"/)).toBeInTheDocument()
    expect(screen.getByText('Sem comando: o glossário só proíbe palavras de 4 letras ou mais.')).toBeInTheDocument()
    expect(screen.queryByText(/Nada a fazer agora/)).toBeNull()
  })

  it('F-0603 crit. 7: the pair speaks English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    reports[7] = report({ synonym_pairs: [pair('tz', 'fuso horário', 2, ''), pair('timezone', 'fuso horário', 2, 'cerne note forbid N-0001 timezone')] })
    render(<Usage />, { wrapper: I18nProvider })
    expect(await screen.findByText('No command: the glossary only forbids words of 4 letters or more.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Copy the synonym command for "timezone"' })).toBeInTheDocument()
  })
})

// F-0676 crit. 5
describe('Questions to cerne guide (F-0666)', () => {
  const noSection = [
    { query: 'zzqx helm', count: 3, last: iso(day) },
    { query: 'plugh', count: 1, last: iso(2 * day) },
  ]
  const miss = [
    { query: 'como mudo o estado de um card', first: 'faq:How do I move a card…', cmd: 'feature', word: 'move', class: 'unknown-command' as const, count: 2, last: iso(day) },
    { query: 'zzqx', first: '', cmd: 'show', class: 'not-found' as const, count: 1, last: iso(2 * day) },
  ]
  const withMiss = (guide_unhelpful: typeof miss) => {
    reports[7] = report({ guide_no_section: noSection }, { calls: { ...report().calls, guide_unhelpful } })
  }
  const guideBlock = async () => (await screen.findByRole('heading', { name: 'Perguntas ao cerne guide sem seção' })).closest('section')!
  const next = async () => (await screen.findByRole('heading', { name: 'O que fazer agora' })).closest('section')!

  // F-0666 crit. 2
  it('F-0666 crit. 2: guide counts by command and its questions are among the most repeated', async () => {
    reports[7] = report({ by_command: { search: 6, ask: 3, guide: 5 }, top: [{ query: 'como abrir um pr', count: 5, last: iso(day) }] })
    render(<Usage />)
    const split = (await screen.findByRole('heading', { name: 'Por comando' })).parentElement!
    expect(within(split).getByText('guide').nextElementSibling).toHaveTextContent('5')
    const top = screen.getByRole('heading', { name: 'Dúvidas mais pesquisadas' }).closest('section')!
    expect(within(top).getByText('como abrir um pr')).toBeInTheDocument()
  })

  // F-0666 crit. 2
  it('F-0666 crit. 2: a guide question with no section twice or more goes to What to do now with the FAQ advice and the guide command', async () => {
    reports[7] = report({ top_no_result: [], guide_no_section: noSection })
    render(<Usage />)
    const n = await next()
    expect(within(n).getByText(/internal\/guide\/faq\.md/)).toBeInTheDocument()
    expect(within(n).getByText('cerne guide "zzqx helm"')).toBeInTheDocument()
    expect(within(n).getByRole('button', { name: 'Copiar o comando do guia para "zzqx helm"' })).toBeInTheDocument()
    expect(within(n).queryByText(/cerne note new/)).toBeNull()
    expect(within(n).queryByText('cerne guide "plugh"')).toBeNull()
    expect(within(n).queryByText(/Nada a fazer agora/)).toBeNull()
    const g = await guideBlock()
    expect(within(g).getByRole('heading', { name: 'Sem nenhuma seção' })).toBeInTheDocument()
    expect(within(g).getByText('zzqx helm')).toBeInTheDocument()
    expect(within(g).getByText('plugh')).toBeInTheDocument()
  })

  // F-0666 crit. 3
  it('F-0666 crit. 3: Guide that did not help shows the question, the first section, the failed command and the guide command to copy', async () => {
    withMiss(miss)
    render(<Usage />)
    const g = await next()
    const first = within(g).getByText(/"como mudo o estado de um card" devolveu primeiro/)
    expect(first).toHaveTextContent('devolveu primeiro a entrada da FAQ How do I move a card…; depois')
    expect(within(first).getByText('How do I move a card…').tagName).toBe('Q')
    expect(within(first).getByText('cerne feature move').tagName).toBe('CODE')
    expect(first).toHaveTextContent('comando inexistente')
    expect(first).toHaveTextContent('depois, na mesma sessão, cerne feature move falhou (comando inexistente): 2 vezes.')
    expect(within(g).getByText('cerne guide "como mudo o estado de um card"')).toBeInTheDocument()
    expect(within(g).getByText(/"zzqx" devolveu primeiro/)).toHaveTextContent('nenhuma seção')
    expect(within(g).queryByRole('table')).toBeNull()
  })

  // F-0666 crit. 3
  it('F-0666 crit. 3: a long FAQ title is cut at 90 characters and whole on hover; the help of a command is code', async () => {
    const long = 'How do I record the class of a cerne call that failed because the agent passed a feature id that does not exist'
    withMiss([
      { ...miss[0], first: `faq:${long}` },
      { ...miss[1], query: 'abrir pelo id', first: 'help:cerne search' },
    ])
    render(<Usage />)
    const g = await next()
    const q = within(g).getByTitle(long)
    expect(q.tagName).toBe('Q')
    expect(q.textContent!.length).toBeLessThanOrEqual(90)
    expect(q.textContent!.endsWith('…')).toBe(true)
    expect(within(within(g).getByText(/"abrir pelo id" devolveu primeiro/)).getByText('cerne search').tagName).toBe('CODE')
  })

  // F-0666 crit. 3
  it('F-0666 crit. 3: with no pair the item does not show', async () => {
    reports[7] = report({ guide_no_section: noSection })
    render(<Usage />)
    const g = await next()
    expect(within(g).queryByText(/devolveu primeiro/)).toBeNull()
  })

  // F-0666 crit. 2, 3
  it('F-0666 crit. 2, 3: the guide items speak English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    withMiss(miss)
    render(<Usage />, { wrapper: I18nProvider })
    const g = (await screen.findByRole('heading', { name: 'Questions to cerne guide with no section' })).closest('section')!
    expect(within(g).getByRole('heading', { name: 'No section found' })).toBeInTheDocument()
    expect(screen.getByText(/"zzqx" returned/)).toHaveTextContent('no section')
    expect(screen.getByRole('button', { name: 'Copy the guide command for "zzqx helm"' })).toBeInTheDocument()
  })
})

describe('What to do now starts with the guide answers that did not help (F-0676)', () => {
  const noSection = [{ query: 'zzqx helm', count: 3, last: iso(day) }]
  const miss = [
    { query: 'como mudo o estado de um card', first: 'faq:How do I move a card…', cmd: 'feature', word: 'move', class: 'unknown-command' as const, count: 1, last: iso(day) },
    { query: 'abrir pelo id', first: 'help:cerne search', cmd: 'show', class: 'not-found' as const, count: 1, last: iso(2 * day) },
  ]
  const setup = (guide_unhelpful: typeof miss, guide_no_section = noSection) => {
    reports[7] = report({ top_no_result: [], guide_no_section }, { calls: { ...report().calls, guide_unhelpful } })
  }
  const next = async () => (await screen.findByRole('heading', { name: 'O que fazer agora' })).closest('section')!

  // F-0676 crit. 1
  it('F-0676 crit. 1: an answer that did not help once goes first in What to do now, with section, failed command, class and the guide command', async () => {
    setup(miss)
    render(<Usage />)
    const n = await next()
    const item = within(n).getByText(/"como mudo o estado de um card" devolveu primeiro/)
    expect(item).toHaveTextContent('devolveu primeiro a entrada da FAQ How do I move a card…; depois')
    expect(within(item).getByText('cerne feature move').tagName).toBe('CODE')
    expect(item).toHaveTextContent('comando inexistente')
    expect(within(n).getByText('cerne guide "como mudo o estado de um card"')).toBeInTheDocument()
    expect(within(n).getByRole('button', { name: 'Copiar o comando do guia para "como mudo o estado de um card"' })).toBeInTheDocument()
    expect(within(n).getByText(/corrija a seção que voltou primeiro/i)).toBeInTheDocument()
    const order = (a: Node, b: Node) => a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING
    expect(order(item, within(n).getByText('cerne guide "zzqx helm"'))).toBeTruthy()
    // the report's order is kept
    expect(order(item, within(n).getByText(/"abrir pelo id" devolveu primeiro/))).toBeTruthy()
  })

  // F-0676 crit. 3
  it('F-0676 crit. 3: Nothing to do now only shows with no item of either kind', async () => {
    setup(miss, [])
    const { unmount } = render(<Usage />)
    const n = await next()
    expect(within(n).queryByText(/Nada a fazer agora/)).toBeNull()
    unmount()
    setup([], [])
    render(<Usage />)
    expect(within(await next()).getByText(/Nada a fazer agora/)).toBeInTheDocument()
  })

  // F-0676 crit. 4
  it('F-0676 crit. 4: the new items speak English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    setup(miss)
    render(<Usage />, { wrapper: I18nProvider })
    const n = (await screen.findByRole('heading', { name: 'What to do now' })).closest('section')!
    expect(within(n).getByText(/"como mudo o estado de um card" returned/)).toHaveTextContent('returned the FAQ entry How do I move a card…')
    expect(within(n).getByText(/fix the section that came first/i)).toBeInTheDocument()
    expect(within(n).getByRole('button', { name: 'Copy the guide command for "como mudo o estado de um card"' })).toBeInTheDocument()
  })

  // F-0676 crit. 2, 4
  it('F-0676 crit. 2, 4: a question with no section says what it is and gives both paths, in both languages', async () => {
    setup([])
    const { unmount } = render(<Usage />)
    const n = await next()
    expect(within(n).getByText(/Nenhuma palavra delas aparece na documentação do cerne \(FAQ, skill e ajuda\)/)).toBeInTheDocument()
    expect(within(n).getByText(/cerne search/)).toBeInTheDocument()
    expect(within(n).getByText(/internal\/guide\/faq\.md/)).toBeInTheDocument()
    expect(within(n).getByText('cerne guide "zzqx helm"')).toBeInTheDocument()
    unmount()
    localStorage.setItem('cerne-lang', 'en')
    render(<Usage />, { wrapper: I18nProvider })
    const e = (await screen.findByRole('heading', { name: 'What to do now' })).closest('section')!
    expect(within(e).getByText(/No word of them appears in the cerne documentation \(FAQ, skill and help\)/)).toBeInTheDocument()
    expect(within(e).getByText(/cerne search/)).toBeInTheDocument()
  })
})

describe('What cerne puts in the prompt (F-0668)', () => {
  const stat = (name: string, sessions: number, median: number, max: number, total: number, no_session = 0) => ({ name, sessions, median, max, total, no_session })
  const hooks = (over: Partial<UsageReport['hooks']> = {}): UsageReport['hooks'] => ({
    sessions: 3,
    median: 19_100,
    max: 21_400,
    total: 56_600, // the hooks below: 55_300 + 1_260 + 40
    no_session: 0,
    hooks: [stat('session-start', 3, 18_400, 20_100, 55_300), stat('tool-notes', 3, 420, 900, 1_260), stat('mystery-hook', 1, 40, 40, 40)],
    parts: [stat('rules', 3, 15_000, 16_000, 45_000), stat('work', 3, 2_100, 3_000, 6_300), stat('handoffs', 1, 800, 800, 800), stat('other', 3, 1_000, 1_400, 3_200)], // 45_000 + 6_300 + 800 + 3_200 = 55_300, the start total
    log_since: iso(5 * day),
    ...over,
  })
  const block = async () => {
    const h = await screen.findByRole('heading', { name: /O que o cerne põe no prompt|What cerne puts in the prompt/ })
    return within(h.closest('section') as HTMLElement)
  }
  const rowOf = (s: ReturnType<typeof within>, text: string) => s.getAllByRole('row').find((r: HTMLElement) => r.textContent?.includes(text)) as HTMLElement

  // F-0769 crit. 8: the log key stays `channel`; the screen calls it Avisos.
  it('F-0769 crit. 8: the channel part of the session start reads as card notices', async () => {
    reports[7] = report({}, { hooks: hooks({ parts: [stat('channel', 3, 1_000, 1_400, 3_200)] }) })
    render(<Usage />)
    const s = await block()
    expect(rowOf(s, 'Avisos')).toHaveTextContent(/3,2 kB/)
    expect(s.queryByText(/Canal/)).toBeNull()
  })

  // F-0668 crit. 2
  it('F-0668 crit. 2: each hook shows its sessions, median, max and total, in the order of the report', async () => {
    reports[7] = report({}, { hooks: hooks() })
    render(<Usage />)
    const s = await block()
    expect(rowOf(s, 'Início de sessão')).toHaveTextContent(/3.*18,4 kB.*20,1 kB.*55,3 kB/)
    expect(rowOf(s, 'Notas antes da ferramenta')).toHaveTextContent(/3.*420 B.*900 B.*1,3 kB/)
    expect(s.getByText(/Em 3 sessões: mediana de 19,1 kB por sessão, máximo de 21,4 kB, total de 56,6 kB no período\./)).toBeInTheDocument()
    const names = s.getAllByRole('row').map((r) => r.textContent ?? '')
    expect(names.findIndex((n) => n.startsWith('Início de sessão'))).toBeLessThan(names.findIndex((n) => n.startsWith('Notas antes')))
    // A name the dictionary lacks shows raw.
    expect(rowOf(s, 'mystery-hook')).toBeTruthy()
  })

  // F-0668 crit. 2
  it('F-0668 crit. 2: in English the numbers use a dot', async () => {
    localStorage.setItem('cerne-lang', 'en')
    reports[7] = report({}, { hooks: hooks() })
    render(<Usage />, { wrapper: I18nProvider })
    const s = await block()
    expect(rowOf(s, 'Session start')).toHaveTextContent(/3.*18\.4 kB.*20\.1 kB.*55\.3 kB/)
    expect(s.getByText(/In 3 sessions: median of 19\.1 kB per session, max 21\.4 kB, 56\.6 kB in total over the period\./)).toBeInTheDocument()
  })

  // F-0668 crit. 3
  it('F-0668 crit. 3: the start block parts sit right under Session start, by their names', async () => {
    reports[7] = report({}, { hooks: hooks() })
    render(<Usage />)
    const s = await block()
    const rows = s.getAllByRole('row').map((r) => r.textContent ?? '')
    const i = rows.findIndex((n) => n.startsWith('Início de sessão'))
    expect(rows[i + 1]).toMatch(/^Regras do projeto.*15,0 kB/)
    expect(rows[i + 2]).toMatch(/^Trabalho em andamento/)
    expect(rows[i + 3]).toMatch(/^Handoffs pendentes/)
    expect(rows[i + 4]).toMatch(/^Outros avisos.*3,2 kB/)
    expect(rows[i + 5]).toMatch(/^Notas antes/)
  })

  // F-0668 crit. 2
  it('F-0668 crit. 2: no log yet says it counts from now; lines with no session are counted apart', async () => {
    reports[7] = report({}, { hooks: hooks({ log_since: null, sessions: 0, hooks: [], parts: [] }) })
    render(<Usage />)
    expect(await (await block()).findByText('O texto dos hooks passa a contar a partir de agora, nesta máquina.')).toBeInTheDocument()
    cleanup()
    reports[7] = report({}, { hooks: hooks({ no_session: 4 }) })
    render(<Usage />)
    expect(await (await block()).findByText('4 entregas de hook sem sessão entram no total do período, mas em nenhuma sessão.')).toBeInTheDocument()
  })
})

describe('Where the agents go wrong: findings and reasons (F-0665)', () => {
  const block = async () => (await screen.findByRole('heading', { name: 'Onde os agentes erram' })).closest('section')!
  const withCalls = (agent_findings: number) => {
    const c = report().calls
    reports[7] = report({}, {
      calls: {
        ...c,
        agent_findings,
        top_agent_errors: [
          { cmd: 'feature new', class: 'duplicate', count: 2, last: iso(day) },
          { cmd: 'push', class: 'conflict', count: 2, last: iso(day) },
          { cmd: 'show', class: 'not-found', count: 3, last: iso(day) },
          { cmd: 'feature approve', class: 'stale-approval', count: 1, last: iso(day) },
          { cmd: 'feature', class: 'unknown-command', word: 'show', suggestion: 'cerne show', count: 1, last: iso(day) },
        ],
      },
    })
  }

  // F-0665 crit. 1
  it('F-0665 crit. 1: the calls that found problems show apart, and only when there are some', async () => {
    withCalls(9)
    render(<Usage />)
    const b = await block()
    const line = within(b).getByText(/9 chamadas acharam pendências/)
    expect(line).toBeInTheDocument()
    // the commands are machine text: mono, like every command on the screen
    expect(within(line).getByText('cerne lint').tagName).toBe('CODE')
    expect(within(b).getByText('75% das chamadas de agente falharam: 6 de 8.')).toBeInTheDocument()
    cleanup()
    withCalls(0)
    render(<Usage />)
    expect(within(await block()).queryByText(/acharam pendências/)).toBeNull()
  })

  // F-0665 crit. 3
  it('F-0665 crit. 3: each new class has its label, and its action when cerne suggested nothing', async () => {
    withCalls(0)
    render(<Usage />)
    const rows = within(within(await block()).getByRole('table')).getAllByRole('row').slice(1)
    const cells = (i: number) => within(rows[i]).getAllByRole('cell').map((c) => c.textContent)
    expect(cells(0).slice(1, 3)).toEqual(['título duplicado', 'junte-se ao card que já existe'])
    expect(cells(1).slice(1, 3)).toEqual(['conflito de documento', 'junte as duas versões (a outra cópia está em .docs/.conflicts/), apague essa cópia e rode cerne push'])
    expect(cells(2).slice(1, 3)).toEqual(['id inexistente', 'confira o id com cerne search'])
    expect(cells(3).slice(1, 3)).toEqual(['aprovação vencida', 'peça a uma pessoa que aprove de novo'])
    expect(cells(4).slice(1, 3)).toEqual(['comando inexistente', 'cerne show']) // cobra's own suggestion wins
  })

  // F-0665 crit. 3
  it('F-0665 crit. 3: the findings line, the labels and the actions speak English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    withCalls(9)
    render(<Usage />, { wrapper: I18nProvider })
    const b = (await screen.findByRole('heading', { name: 'Where the agents go wrong' })).closest('section')!
    expect(within(b).getByText(/9 calls reported findings/)).toBeInTheDocument()
    const rows = within(within(b).getByRole('table')).getAllByRole('row').slice(1)
    expect(within(rows[0]).getByText('duplicate title')).toBeInTheDocument()
    expect(within(rows[0]).getByText('join the card that already exists')).toBeInTheDocument()
    expect(within(rows[2]).getByText('id not found')).toBeInTheDocument()
  })
})

describe('Usage — Skills block (F-0667)', () => {
  const skillStats = (over: Partial<SkillStats> = {}): SkillStats => ({
    sessions: 4,
    skills: [
      { name: 'learned-deploy', scope: 'project', id: 'N-0022', sessions: 4, calls: 0, bytes: 600 },
      { name: 'cerne-authoring', scope: 'project', id: '', sessions: 4, calls: 0, bytes: 400 },
      { name: 'cerne-brainstorming', scope: 'user', id: '', sessions: 4, calls: 7, bytes: 300 },
      { name: 'plugin-skill', scope: '', id: '', sessions: 0, calls: 2, bytes: 0 },
    ],
    unused: 2,
    unused_bytes: 1000,
    log_since: iso(3 * day),
    demote: false,
    ...over,
  })

  const skillsBlock = async () => within((await screen.findByRole('heading', { name: 'Skills' })).closest('section')!)

  it('F-0667 crit. 3: the block lists each skill with sessions listed, calls and bytes, the never-called first and highlighted with their bytes summed', async () => {
    reports[7] = report({}, { skills: skillStats() })
    render(<Usage />)
    expect(await screen.findByRole('heading', { name: 'Skills' })).toBeInTheDocument()
    expect(screen.getByText('2 listadas e nunca chamadas em 7 dias: 1.000 bytes na listagem de cada sessão.')).toBeInTheDocument()
    const rows = screen.getByRole('table', { name: 'Skills' }).querySelectorAll('tbody tr')
    const cells = Array.from(rows, (r) => Array.from((r as HTMLTableRowElement).cells, (c) => c.textContent))
    expect(cells[0]).toEqual(['learned-deploy nunca chamada', 'projeto', '4', '0', '600'])
    expect(cells[1][0]).toBe('cerne-authoring nunca chamada')
    expect(cells[2]).toEqual(['cerne-brainstorming', 'usuário', '4', '7', '300'])
    expect(cells[3]).toEqual(['plugin-skill', '—', '0', '2', '—'])
    expect(rows[0]).toHaveClass('usage-never')
    expect(rows[2]).not.toHaveClass('usage-never')
  })

  it('F-0667 crit. 3: no log yet, and nothing in the period', async () => {
    reports[7] = report({}, { skills: skillStats({ skills: [], unused: 0, unused_bytes: 0, sessions: 0, log_since: null }) })
    reports[30] = report({}, { days: 30, skills: skillStats({ skills: [], unused: 0, unused_bytes: 0, sessions: 0 }) })
    render(<Usage />)
    expect(await screen.findByText(/Nenhuma skill registrada ainda/)).toBeInTheDocument()
    expect(screen.getByText('cerne update', { selector: 'code' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '30 dias' }))
    expect(await screen.findByText('Nenhuma skill listada ou chamada em 30 dias.')).toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'Skills' })).toBeNull()
  })

  it('F-0667 crit. 3: the plugin and built-in limit is stated', async () => {
    reports[7] = report({}, { skills: skillStats() })
    render(<Usage />)
    expect(await screen.findByText(/skills de plugin e as embutidas do Claude Code não entram na listagem/)).toBeInTheDocument()
  })

  it('F-0667 crit. 3, 6: only Skill tool calls count, and the column header reads plainly', async () => {
    reports[7] = report({}, { skills: skillStats() })
    render(<Usage />)
    expect(await screen.findByText(/Só as chamadas da ferramenta Skill contam/)).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'Listada em (sessões)' })).toBeInTheDocument()
  })

  it('F-0667 crit. 3: a null skills list renders the empty note, no table', async () => {
    reports[7] = report({}, { skills: skillStats({ skills: null as unknown as SkillStats['skills'], unused: 0, unused_bytes: 0 }) })
    render(<Usage />)
    expect(await screen.findByText('Nenhuma skill listada ou chamada em 7 dias.')).toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'Skills' })).toBeNull()
  })

  it('F-0667 crit. 4: a never-called learned skill shows cerne skill demote <id> when the command exists', async () => {
    reports[7] = report({}, { skills: skillStats({ demote: true }) })
    render(<Usage />)
    const b = await skillsBlock()
    expect(b.getByText('cerne skill demote N-0022')).toBeInTheDocument()
    expect(b.getByRole('button', { name: 'Copiar o comando para tirar a promoção de learned-deploy' })).toBeInTheDocument()
    // a skill that is not learned, or was called, gets none
    expect(b.getAllByText(/cerne skill demote/)).toHaveLength(1)
  })

  it('F-0667 crit. 4: the demote command follows the listing id, not the name prefix', async () => {
    reports[7] = report({}, { skills: skillStats({ demote: true, skills: [
      { name: 'deploy-helper', scope: 'project', id: 'N-0030', sessions: 2, calls: 0, bytes: 90 },
      { name: 'learned-lookalike', scope: 'project', id: '', sessions: 2, calls: 0, bytes: 80 },
    ] }) })
    render(<Usage />)
    const b = await skillsBlock()
    expect(b.getByText('cerne skill demote N-0030')).toBeInTheDocument()
    expect(b.getAllByText(/cerne skill demote/)).toHaveLength(1)
  })

  it('F-0667 crit. 4: without the command, only the counts', async () => {
    reports[7] = report({}, { skills: skillStats({ demote: false }) })
    render(<Usage />)
    expect(await screen.findByText('2 listadas e nunca chamadas em 7 dias: 1.000 bytes na listagem de cada sessão.')).toBeInTheDocument()
    expect(screen.queryByText(/cerne skill demote/)).toBeNull()
  })

  it('F-0667 crit. 3: the block speaks English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    reports[7] = report({}, { skills: skillStats({ demote: true }) })
    render(<Usage />, { wrapper: I18nProvider })
    expect(await screen.findByText('2 listed and never called in 7 days: 1,000 bytes in every session listing.')).toBeInTheDocument()
    const b = within(screen.getByRole('heading', { name: 'Skills' }).closest('section')!)
    expect(b.getByRole('button', { name: 'Copy the command to demote learned-deploy' })).toBeInTheDocument()
    expect(screen.getByText(/plugin and built-in Claude Code skills are not in the listing/)).toBeInTheDocument()
    expect(screen.getByText(/Only Skill tool calls count/)).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'Listed in (sessions)' })).toBeInTheDocument()
  })
})

describe('Usage — Skills block, removed skills and sorting (F-0681)', () => {
  const stats = (over: Partial<SkillStats> = {}): SkillStats => ({
    sessions: 3,
    skills: [
      { name: 'kept', scope: 'project', id: '', sessions: 3, calls: 0, bytes: 30 },
      { name: 'learned-old', scope: 'project', id: 'N-0009', sessions: 1, calls: 0, bytes: 900, removed: true },
      { name: 'alpha', scope: 'user', id: '', sessions: 2, calls: 9, bytes: 50 },
      { name: 'gone-used', scope: 'project', id: '', sessions: 1, calls: 4, bytes: 40, removed: true },
      { name: 'plugin-skill', scope: '', id: '', sessions: 0, calls: 2, bytes: 0 },
    ],
    unused: 1,
    unused_bytes: 30,
    log_since: iso(3 * day),
    demote: true,
    ...over,
  })
  const names = (table: HTMLElement) =>
    Array.from(table.querySelectorAll('tbody tr'), (r) => (r as HTMLTableRowElement).cells[0].querySelector('code')!.textContent)
  const main = () => screen.getByRole('table', { name: 'Skills' })
  const removed = () => screen.getByRole('table', { name: 'Skills removidas', hidden: true })
  const header = (table: HTMLElement, name: string) => within(table).getByRole('columnheader', { name, hidden: true })

  // F-0681 crit. 3
  it('F-0681 crit. 3: the removed skills leave the main table for a closed group that names how many and keeps the columns', async () => {
    reports[7] = report({}, { skills: stats() })
    render(<Usage />)
    await screen.findByRole('heading', { name: 'Skills' })
    expect(names(main())).toEqual(['kept', 'alpha', 'plugin-skill'])
    const group = screen.getByText('2 skills removidas').closest('details')!
    expect(group).not.toHaveAttribute('open')
    expect(names(removed())).toEqual(['learned-old', 'gone-used'])
    expect(within(removed()).getAllByRole('columnheader', { hidden: true }).map((h) => h.textContent)).toEqual(
      within(main()).getAllByRole('columnheader').map((h) => h.textContent),
    )
    // a removed skill is history: no never-called tint, no demote command
    expect(removed().querySelector('.usage-never')).toBeNull()
    expect(screen.queryByText('cerne skill demote N-0009')).toBeNull()
  })

  // B-0168
  it('B-0168: the count beside Skills is the rows of its table, without the removed skills', async () => {
    reports[7] = report({}, { skills: stats() })
    render(<Usage />)
    const summary = (await screen.findByRole('heading', { name: 'Skills' })).closest('summary')!
    expect(summary.querySelector('.column-count')).toHaveTextContent(/^3$/)
  })

  // F-0681 crit. 4
  it('F-0681 crit. 4: with no removed skill there is no group', async () => {
    reports[7] = report({}, { skills: stats({ skills: stats().skills.filter((s) => !s.removed) }) })
    render(<Usage />)
    await screen.findByRole('heading', { name: 'Skills' })
    expect(screen.queryByText(/removida/)).toBeNull()
    expect(document.querySelector('.usage-removed')).toBeNull()
  })

  // F-0681 crit. 5
  // F-0681 crit. 6
  it('F-0681 crit. 5, 6: a column header sorts both tables, numbers high to low and text A to Z first, the next click reverses', async () => {
    reports[7] = report({}, { skills: stats() })
    render(<Usage />)
    await screen.findByRole('heading', { name: 'Skills' })
    fireEvent.click(within(main()).getByRole('button', { name: 'Chamadas' }))
    expect(names(main())).toEqual(['alpha', 'plugin-skill', 'kept'])
    expect(names(removed())).toEqual(['gone-used', 'learned-old'])
    expect(header(main(), 'Chamadas')).toHaveAttribute('aria-sort', 'descending')
    expect(header(removed(), 'Chamadas')).toHaveAttribute('aria-sort', 'descending')
    fireEvent.click(within(main()).getByRole('button', { name: 'Chamadas' }))
    expect(names(main())).toEqual(['kept', 'plugin-skill', 'alpha'])
    expect(header(main(), 'Chamadas')).toHaveAttribute('aria-sort', 'ascending')
    fireEvent.click(within(main()).getByRole('button', { name: 'Skill' }))
    expect(names(main())).toEqual(['alpha', 'kept', 'plugin-skill'])
    expect(header(main(), 'Skill')).toHaveAttribute('aria-sort', 'ascending')
    expect(header(main(), 'Chamadas')).toHaveAttribute('aria-sort', 'none')
    // a header inside the removed group sorts both tables; a missing value
    // (bytes of a never-listed skill, an unknown scope) goes last either way
    fireEvent.click(within(removed()).getByRole('button', { name: 'Bytes', hidden: true }))
    expect(names(removed())).toEqual(['learned-old', 'gone-used'])
    expect(names(main())).toEqual(['alpha', 'kept', 'plugin-skill'])
    fireEvent.click(within(main()).getByRole('button', { name: 'Bytes' }))
    expect(names(main())).toEqual(['kept', 'alpha', 'plugin-skill'])
    fireEvent.click(within(main()).getByRole('button', { name: 'Onde' }))
    expect(names(main())).toEqual(['kept', 'alpha', 'plugin-skill'])
    fireEvent.click(within(main()).getByRole('button', { name: 'Listada em (sessões)' }))
    expect(names(main())).toEqual(['kept', 'alpha', 'plugin-skill'])
    expect(names(removed())).toEqual(['gone-used', 'learned-old'])
  })

  // F-0681 crit. 7
  it('F-0681 crit. 7: with no click the rows keep the server order and no header is sorted', async () => {
    reports[7] = report({}, { skills: stats() })
    render(<Usage />)
    await screen.findByRole('heading', { name: 'Skills' })
    expect(names(main())).toEqual(['kept', 'alpha', 'plugin-skill'])
    for (const h of within(main()).getAllByRole('columnheader')) expect(h).toHaveAttribute('aria-sort', 'none')
  })

  it('F-0681 crit. 3: the group speaks English too', async () => {
    localStorage.setItem('cerne-lang', 'en')
    reports[7] = report({}, { skills: stats() })
    render(<Usage />, { wrapper: I18nProvider })
    expect(await screen.findByText('2 removed skills')).toBeInTheDocument()
    expect(screen.getByRole('table', { name: 'Removed skills', hidden: true })).toBeInTheDocument()
    expect(screen.getByText(/not in the latest listing/)).toBeInTheDocument()
  })
})

describe('Usage visual: numbers and charts on top, tables folded (F-0702)', () => {
  // The charts' days follow the viewer's date format (F-0493): pin it.
  beforeEach(() => void vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['pt-BR']))

  const dayCalls = (d: number, calls: number, errors: number, measured = true) => ({ day: `2026-12-${d}`, calls, errors, measured })
  const cmd = (c: string, count: number) => ({ cmd: c, count, last: iso(day) })
  const full = (rest: Partial<UsageReport> = {}, calls: Partial<UsageReport['calls']> = {}, queries: Partial<UsageReport['queries']> = {}) =>
    report(
      { searches: { total: 6, read: 2, unread: 1, no_result: 2, no_session: 1, pending: 0 }, ...queries },
      {
        calls: {
          ...report().calls,
          by_actor: { agent: 100, human: 2 },
          agent_errors: 20,
          agent_error_rate: 0.2,
          daily: [dayCalls(15, 0, 0, false), dayCalls(16, 40, 10), dayCalls(17, 60, 10)],
          errors_by_command: [cmd('lint', 7), cmd('show', 5), cmd('push', 3), cmd('next', 2), cmd('note new', 1), cmd('pull', 1), cmd('ask', 1)],
          ...calls,
        },
        notes: {
          top_delivered: [{ id: 'N-0007', title: 'Commit the dist', count: 5, used: 2 }],
          undelivered: 0,
          use_since: iso(3 * day),
          measured_deliveries: 8,
          measured_used: 2,
        },
        hooks: {
          sessions: 1, median: 100, max: 100, total: 50_000, no_session: 0, log_since: iso(20 * day),
          hooks: [
            { name: 'tool-notes', sessions: 1, median: 1, max: 1, total: 5_000, no_session: 0 },
            { name: 'session-start', sessions: 1, median: 1, max: 1, total: 45_000, no_session: 0 },
          ],
          parts: [{ name: 'rules', sessions: 1, median: 1, max: 1, total: 30_000, no_session: 0 }],
        },
        tools: {
          log_since: iso(2 * day),
          agents: [{ agent: 'main', calls: 30, failed: 3, sessions: 1, tools: [], other_tools: 0, other_calls: 0, other_failed: 0 }],
        },
        ...rest,
      },
    )
  const loaded = () => screen.findByRole('list', { name: 'Indicadores' })
  const bars = (name: string) =>
    within(screen.getByRole('list', { name }))
      .getAllByRole('listitem')
      .map((li) => li.textContent)
  const follows = (a: Element, b: Element) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING)
  const summaries = (root: ParentNode) => Array.from(root.querySelectorAll('summary'), (s) => s.textContent)

  // F-0702 crit. 1, 11
  it('F-0702 crit. 1, 11: period, indicators, what to do, charts and details in that order, every detail closed', async () => {
    opener.disconnect()
    reports[7] = full()
    render(<Usage />)
    const kpis = await loaded()
    const period = screen.getByRole('group', { name: 'Período' })
    const next = screen.getByRole('heading', { name: 'O que fazer agora' })
    const chart = screen.getByRole('heading', { name: 'Chamadas ao cerne por dia' })
    const details = screen.getByRole('heading', { name: 'Detalhes' })
    expect([follows(period, kpis), follows(kpis, next), follows(next, chart), follows(chart, details)]).toEqual([true, true, true, true])
    expect(document.querySelectorAll('details[open]')).toHaveLength(0)
    await screen.findByText('newest one')
    for (const name of ['Últimas consultas', 'Onde os agentes erram', 'Consultas', 'Dúvidas mais pesquisadas', 'Perguntas sem resposta', 'Achou, mas não serviu', 'Perguntas ao cerne guide sem seção', 'Notas mais entregues a agentes', 'Conhecimento registrado', 'O que o cerne põe no prompt', 'Skills', 'Ferramentas']) {
      const h = screen.getByRole('heading', { name })
      expect(h.closest('summary'), name).not.toBeNull()
      expect(follows(details, h), name).toBe(true)
    }
  })

  // F-0702 crit. 11
  it('F-0702 crit. 11: each closed detail says how many items it holds', async () => {
    reports[7] = full()
    render(<Usage />)
    await loaded()
    await screen.findByText('newest one')
    const count = (name: string) => screen.getByRole('heading', { name }).closest('summary')!.querySelector('.column-count')!.textContent
    expect(count('Últimas consultas')).toBe('2')
    expect(count('Onde os agentes erram')).toBe('2')
    expect(count('Dúvidas mais pesquisadas')).toBe('1')
    expect(count('Perguntas sem resposta')).toBe('2')
    expect(count('Notas mais entregues a agentes')).toBe('1')
    expect(count('O que o cerne põe no prompt')).toBe('2')
    expect(count('Ferramentas')).toBe('1')
    expect(count('Conhecimento registrado')).toBe('8')
  })

  // F-0702 crit. 2
  it('F-0702 crit. 2: the four indicators, each with its count', async () => {
    reports[7] = full()
    render(<Usage />)
    const items = within(await loaded()).getAllByRole('listitem').map((li) => Array.from(li.children, (c) => c.textContent))
    expect(items.map((i) => i.slice(0, 2))).toEqual([
      ['Chamadas ao cerne por agentes', '100'],
      ['Chamadas com erro', '20%'],
      ['Buscas que levaram a leitura', '33%'],
      ['Notas entregues que foram usadas', '25%'],
    ])
    expect(items[1][2]).toContain('20 erros')
    expect(items[2][2]).toContain('2 de 6 buscas')
    expect(items[3][2]).toContain('2 de 8 entregas')
  })

  // F-0702 crit. 4, 5
  it('F-0702 crit. 4, 5: calls and error rate per day are two charts, the day before the log not measured', async () => {
    reports[7] = full()
    render(<Usage />)
    await loaded()
    expect(screen.getByRole('img', { name: 'Chamadas ao cerne por dia: de 16/12 (40) a 17/12 (60); pico de 60 em 17/12.' })).toBeInTheDocument()
    const rate = screen.getByRole('img', { name: 'Taxa de erro por dia: de 16/12 (25%) a 17/12 (16,7%); pico de 25% em 16/12.' })
    expect(rate.textContent).toContain('não medido')
    expect(screen.getByText('Primeiro dia medido (16/12): 25%. Último (17/12): 16,7%.')).toBeInTheDocument()
  })

  // F-0702 crit. 4
  it('F-0702 crit. 4: with one measured day no trend is said', async () => {
    reports[7] = full({}, { daily: [dayCalls(16, 0, 0, false), dayCalls(17, 60, 10)] })
    render(<Usage />)
    await loaded()
    expect(screen.getAllByText(/^Só um dia medido/)).toHaveLength(2)
    expect(screen.queryByText(/^Primeiro dia medido/)).toBeNull()
  })

  // F-0702 crit. 4
  it('F-0702 crit. 4: measured days with calls on only one of them are not called one measured day', async () => {
    reports[7] = full({}, { daily: [dayCalls(16, 0, 0), dayCalls(17, 60, 10)] })
    render(<Usage />)
    await loaded()
    expect(screen.queryByText(/^Só um dia medido/)).toBeNull()
    expect(screen.getByText(/^Só um dia com chamadas/)).toBeInTheDocument()
  })

  // F-0702 crit. 7
  it('F-0702 crit. 7: a small share of reads is not rounded to none, and one search is singular', async () => {
    reports[7] = full({}, {}, { searches: { total: 100, read: 4, unread: 96, no_result: 0, no_session: 0, pending: 0 } })
    const { unmount } = render(<Usage />)
    await loaded()
    expect(screen.getByText(/^100 buscas; menos de 1 em cada 10 levou a uma leitura\./)).toBeInTheDocument()
    unmount()
    reports[7] = full({}, {}, { searches: { total: 1, read: 0, unread: 1, no_result: 0, no_session: 0, pending: 0 } })
    render(<Usage />)
    await loaded()
    expect(screen.getByText(/^1 busca no período\./)).toBeInTheDocument()
    expect(screen.getByText(/0 de 1 busca\b/)).toBeInTheDocument()
  })

  // F-0702 crit. 6
  it('F-0702 crit. 6: errors by command are the 5 largest and the others, adding up to the errors', async () => {
    reports[7] = full()
    render(<Usage />)
    await loaded()
    expect(bars('Comandos que mais falham')).toEqual([
      'cerne lint7 · 35%',
      'cerne show5 · 25%',
      'cerne push3 · 15%',
      'cerne next2 · 10%',
      'cerne note new1 · 5%',
      'outros 2 comandos2 · 10%',
    ])
  })

  // F-0702 crit. 7
  it('F-0702 crit. 7: every search of the period in four bars', async () => {
    reports[7] = full({}, {}, { searches: { total: 10, read: 4, unread: 2, no_result: 1, no_session: 2, pending: 1 } })
    render(<Usage />)
    await loaded()
    expect(bars('O que aconteceu com cada busca')).toEqual([
      'Levou a uma leitura4 · 40%',
      'Achou e ninguém leu2 · 20%',
      'Não achou nada1 · 10%',
      'Sem medida3 · 30%',
    ])
  })

  // F-0702 crit. 8
  it('F-0702 crit. 8: notes, prompt text, tools and knowledge in bars, each with label and value', async () => {
    reports[7] = full()
    render(<Usage />)
    await loaded()
    expect(bars('Notas mais entregues e quantas foram usadas')).toEqual(['N-0007 Commit the dist5 entregas · 2 usadas'])
    expect(bars('O que ocupa o prompt')).toEqual(['Início de sessão45,0 kB', 'Notas antes da ferramenta5,0 kB'])
    expect(bars('Chamadas de ferramenta por agente')).toEqual(['main30 · 3 falhas'])
    expect(bars('Conhecimento que entrou, por tipo')).toEqual([
      'Notas4',
      'Referências2',
      'Runbooks0',
      'Decisões1',
      'Pesquisas1',
    ])
    expect(screen.getByText('Registros novos no período: 4 de agentes, 4 de pessoas.')).toBeInTheDocument()
    expect(screen.getByText(/^O uso conta desde .*: entrega anterior sem uso não quer dizer nota ignorada\.$/)).toBeInTheDocument()
    expect(screen.getByText('Início de sessão é 90% do texto; nele, o maior é Regras do projeto (30,0 kB).')).toBeInTheDocument()
  })

  // F-0702 crit. 9
  it('F-0702 crit. 9: a measure that began inside the period says since when', async () => {
    reports[7] = full({}, { log_since: iso(2 * day) })
    render(<Usage />)
    const items = within(await loaded()).getAllByRole('listitem')
    const since = /desde \d\d\/\d\d/
    expect(items.map((i) => since.test(i.textContent!))).toEqual([true, true, false, true])
    const chart = (name: string) => screen.getByRole('heading', { name }).closest('.usage-chart')!.textContent!
    for (const name of ['Chamadas ao cerne por dia', 'Taxa de erro por dia', 'Comandos que mais falham', 'Notas mais entregues e quantas foram usadas', 'Chamadas de ferramenta por agente'])
      expect(chart(name), name).toMatch(since)
    for (const name of ['O que aconteceu com cada busca', 'O que ocupa o prompt']) expect(chart(name), name).not.toMatch(since)
  })

  // F-0702 crit. 10
  it('F-0702 crit. 10: one closed line per kind of signal with its count, and none of them said twice', async () => {
    opener.disconnect()
    const miss = { query: 'como abrir', first: '', cmd: 'show', class: 'not-found' as const, count: 1, last: iso(day) }
    reports[7] = full(
      {
        skills: {
          sessions: 2,
          skills: [
            { name: 'learned-deploy', scope: 'project', id: 'N-0022', sessions: 2, calls: 0, bytes: 600 },
            { name: 'used', scope: 'project', id: '', sessions: 2, calls: 3, bytes: 100 },
          ],
          unused: 1,
          unused_bytes: 600,
          log_since: iso(3 * day),
          demote: true,
        },
      },
      { guide_unhelpful: [miss] },
    )
    render(<Usage />)
    await loaded()
    const next = screen.getByRole('heading', { name: 'O que fazer agora' }).closest('section')!
    expect(summaries(next)).toEqual([
      '1 resposta do guia não serviu',
      '1 busca repetida não achou nada',
      '1 skill ocupa o prompt e nunca foi chamada',
    ])
    expect(next.querySelectorAll('details[open]')).toHaveLength(0)
    const skill = Array.from(next.querySelectorAll('details')).at(-1)!
    expect(skill.textContent).toContain('learned-deploy')
    expect(skill.textContent).toContain('cerne skill demote N-0022')
    expect(skill.textContent).not.toContain('used')
    expect(screen.getAllByText(/1 listada e nunca chamada em/)).toHaveLength(1)
    expect(screen.getAllByText(/"como abrir" devolveu primeiro/)).toHaveLength(1)
  })

  // F-0702 crit. 14
  it('F-0702 crit. 14: a chart with no data says so instead of drawing', async () => {
    reports[7] = full(
      {
        notes: { top_delivered: [], undelivered: 0 },
        hooks: report().hooks,
        tools: report().tools,
        knowledge: { ...report().knowledge, created: { note: { agent: 0, human: 0 }, reference: { agent: 0, human: 0 }, runbook: { agent: 0, human: 0 }, decision: { agent: 0, human: 0 }, research: { agent: 0, human: 0 } } },
      },
      { by_actor: { agent: 0, human: 0 }, agent_errors: 0, daily: [dayCalls(17, 0, 0)], errors_by_command: [] },
      { searches: { total: 0, read: 0, unread: 0, no_result: 0, no_session: 0, pending: 0 } },
    )
    render(<Usage />)
    await loaded()
    for (const name of ['Chamadas ao cerne por dia', 'Taxa de erro por dia', 'Comandos que mais falham', 'O que aconteceu com cada busca', 'Notas mais entregues e quantas foram usadas', 'O que ocupa o prompt', 'Chamadas de ferramenta por agente', 'Conhecimento que entrou, por tipo']) {
      const chart = screen.getByRole('heading', { name }).closest('.usage-chart')!
      expect(chart.querySelector('svg, ul'), name).toBeNull()
      expect(chart.querySelector('p')!.textContent, name).toMatch(/\.$/)
    }
    const items = within(screen.getByRole('list', { name: 'Indicadores' })).getAllByRole('listitem')
    expect(items.slice(1).map((i) => i.children[1].textContent)).toEqual(['—', '—', '—'])
  })

  // F-0702 crit. 13
  it('F-0702 crit. 13: the two columns become one and never force a width, and English names the charts', async () => {
    const css = readFileSync(resolve(__dirname, 'app.css'), 'utf8')
    expect(css).toMatch(/\.usage-charts \{[^}]*repeat\(2, minmax\(0, 1fr\)\)/)
    expect(css).toMatch(/max-width: 60rem\) \{\s*\.usage-charts \{ grid-template-columns: minmax\(0, 1fr\)/)
    localStorage.setItem('cerne-lang', 'en')
    reports[7] = full()
    render(<Usage />, { wrapper: I18nProvider })
    await screen.findByRole('list', { name: 'Indicators' })
    expect(screen.getByRole('list', { name: 'What happened to each search' })).toBeInTheDocument()
    expect(screen.getByRole('img', { name: /^Error rate per day: from/ })).toBeInTheDocument()
  })

  it('F-0702: a report from an older cerne draws no chart it has no data for and keeps the page', async () => {
    render(<Usage />)
    await loaded()
    for (const name of ['Chamadas ao cerne por dia', 'Taxa de erro por dia', 'Comandos que mais falham', 'O que aconteceu com cada busca'])
      expect(screen.queryByRole('heading', { name })).toBeNull()
    expect(screen.getByRole('heading', { name: 'Onde os agentes erram' })).toBeInTheDocument()
  })
})

// F-0805: the panel of where the agents wait on cerne.
describe('Usage — where the agents wait (F-0805)', () => {
  const speed: NonNullable<UsageReport['call_times']> = {
    version: '0.25.0',
    commands: [
      { name: 'pull', calls: 21, median_ms: 1400, p90_ms: 2100, sum_ms: 3_600_000, measured: 21, own_median_ms: 1400, git_ms: 0, net_ms: 350, lock_ms: 12, index_ms: 61_000, target: 'off', judged: 20, judged_own_ms: 1400, over: 18, compare: 'few' },
      { name: 'push', calls: 50, median_ms: 600, p90_ms: 800, sum_ms: 30_000, measured: 50, own_median_ms: 600, git_ms: 0, net_ms: 0, lock_ms: 0, index_ms: 0, target: 'ok', judged: 49, judged_own_ms: 600, over: 0, compare: 'worse' },
      { name: '', calls: 2, median_ms: 1, p90_ms: 1, sum_ms: 2, measured: 0, target: 'few', compare: 'few' },
    ],
    hooks: [{ name: 'subagent', calls: 30, median_ms: 2500, p90_ms: 2500, sum_ms: 75_000, measured: 21, own_median_ms: 2400, git_ms: 900, net_ms: 0, lock_ms: 0, index_ms: 0, target: 'off', judged: 20, judged_own_ms: 2400, over: 20 }],
    unmeasured: 11,
    worse: [{ cmd: 'push', before_version: '0.24.1', own_before_ms: 400, own_after_ms: 600, cpu_before_ms: 50, cpu_after_ms: 90, part: 'index', part_before_ms: 20, part_after_ms: 90 }],
    no_effect: [{ cmd: 'pull', count: 21 }],
    reads_in_a_row: 5,
    weeks: [
      { week: '2026-12-21', wait_ms: 3000, cards: 2, per_card_ms: 1500 },
      { week: '2026-12-28', wait_ms: 500, cards: 0, open: true },
    ],
    log_since: iso(20 * day),
  }
  const show = async (call_times?: UsageReport['call_times']) => {
    reports[7] = report({}, { call_times })
    render(<Usage />)
    await screen.findByRole('heading', { level: 2, name: /Onde os agentes erram/ })
  }
  const block = () => screen.getByRole('heading', { level: 2, name: /Onde os agentes esperam/ }).closest('section') as HTMLElement
  const cells = (name: string) =>
    within(within(block()).getByRole('table', { name }))
      .getAllByRole('row')
      .map((r) => Array.from(r.children, (c) => c.textContent))

  // F-0806 crit. 14
  it('says what the write queue did, also with no agent call', async () => {
    await show({ ...speed, commands: [], hooks: [], worse: [], queue: { written: 12, median_wait_ms: 1200, p90_wait_ms: 4000, retried: 2, set_aside: 1 } })
    expect(block()).toHaveTextContent('Fila de escrita: 12 pedidos gravados, espera mediana 1,2s, p90 4,0s; 2 com mais de uma tentativa; 1 recusado.')
  })

  // F-0805 crit. 4, 5
  it('leads with what got worse, is off target and was not needed, then the tables', async () => {
    await show(speed)
    const b = block()
    expect(b).toHaveTextContent('push: tempo próprio 400ms → 600ms, CPU 50ms → 90ms desde a 0.24.1. Cresceu mais: índice, 20ms → 90ms.')
    expect(b).toHaveTextContent('pull: mediana do tempo próprio 1,4s; 18 de 20 chamadas acima de 1,0s.')
    expect(b).toHaveTextContent('21 chamadas que não mudaram nada: pull 21')
    expect(b).toHaveTextContent('5 leituras que um comando só teria feito')
    expect(cells('Espera por comando').slice(1)).toEqual([
      ['pull', '21', '1,4s', '2,1s', '1h0m0s', '1,4s', '0ms', '350ms', '12ms', '1m1s', 'fora da meta', 'sem base'],
      ['push', '50', '600ms', '800ms', '30s', '600ms', '0ms', '0ms', '0ms', '0ms', 'na meta', 'piorou'],
      ['comando desconhecido', '2', '1ms', '1ms', '2ms', '—', '—', '—', '—', '—', 'poucas chamadas', 'sem base'],
    ])
    expect(cells('Espera por hook').slice(1)).toEqual([['Início de subagente', '30', '2,5s', '2,5s', '1m15s', '2,4s', '900ms', '0ms', '0ms', '0ms', 'fora da meta']])
    expect(b).toHaveTextContent('Hook Início de subagente: mediana do tempo próprio 2,4s; 20 de 20 chamadas acima de 1,0s.')
    expect(b).toHaveTextContent('11 chamadas gravadas por um cerne mais antigo têm só a duração')
    expect(cells('Espera por card entregue').slice(1)).toEqual([
      ['21/12', '3,0s', '2', '1,5s'],
      ['28/12 (semana em curso)', '500ms', '0', '—'],
    ])
    for (const t of within(b).getAllByRole('table')) {
      expect(t.querySelectorAll('thead th').length).toBeGreaterThan(0)
      expect(t.parentElement).toHaveClass('usage-scroll')
    }
  })

  // F-0805 crit. 4
  it('shows the ten commands waited on longest, and all of them on demand', async () => {
    const commands = Array.from({ length: 12 }, (_, i) => ({ ...speed.commands[1], name: `c${i}` }))
    await show({ ...speed, commands })
    expect(cells('Espera por comando')).toHaveLength(11)
    const more = within(block()).getByText('Mostrar os 12 comandos')
    expect(more).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(more)
    expect(cells('Espera por comando')).toHaveLength(13)
    expect(more).toHaveAttribute('aria-expanded', 'true')
  })

  // F-0805 crit. 5
  it('says it cannot compare yet when no command has 50 calls on both sides', async () => {
    await show({ ...speed, worse: [], commands: [speed.commands[0]] })
    expect(block()).toHaveTextContent('Ainda não dá para comparar')
  })

  // F-0805 crit. 5: the whole log is read for this, so an empty period hides nothing.
  it('shows what got worse in a period with no call', async () => {
    await show({ ...speed, commands: [], hooks: [], no_effect: [], reads_in_a_row: 0, weeks: [], unmeasured: 0 })
    expect(block()).toHaveTextContent('push: tempo próprio 400ms → 600ms')
    expect(block()).toHaveTextContent('Nenhuma chamada')
    expect(within(block()).queryByRole('table')).toBeNull()
  })

  it('has no block for an older cerne, which sends none', async () => {
    await show(undefined)
    expect(screen.queryByRole('heading', { name: /Onde os agentes esperam/ })).toBeNull()
  })
})

// F-0828: what the models of cerne ask spent, by model.
// F-0828 crit. 5
describe('Usage — models of ask (F-0828)', () => {
  const long = 'claude-haiku-4-5-20260101-very-long-suffix-for-narrow-screens'
  const row = (model: string, measured: number, unmeasured: number, input_tokens: number, output_tokens: number) => ({ model, measured, unmeasured, input_tokens, output_tokens })
  const show = async (answers: UsageReport['answers']) => {
    localStorage.setItem('cerne-lang', 'en')
    reports[7] = report({}, { answers })
    render(
      <I18nProvider>
        <Usage />
      </I18nProvider>,
    )
    await screen.findByRole('heading', { level: 1 })
    await screen.findByRole('heading', { level: 3, name: /Input tokens|Answers of cerne ask/ })
  }

  it('F-0828 crit. 5: two measured models: one bar each, value and count written, two named charts', async () => {
    await show([row(long, 3, 1, 12000, 300), row('gpt-5', 1, 0, 500, 40)])
    const input = screen.getByRole('list', { name: 'Input tokens of cerne ask, by model (with cache)' })
    const output = screen.getByRole('list', { name: 'Output tokens of cerne ask, by model' })
    expect(within(input).getAllByRole('listitem').map((li) => li.textContent)).toEqual([`${long}12,000 tokens · 3 questions`, 'gpt-5500 tokens · 1 question'])
    expect(within(output).getAllByRole('listitem').map((li) => li.textContent)).toEqual([`${long}300 tokens · 3 questions`, 'gpt-540 tokens · 1 question'])
    expect(screen.getByText(`Answers not measured, because the AI did not report the tokens: ${long} (1 question).`)).toBeInTheDocument()
    // The long id wraps whole: the block opts out of the clipped label.
    expect(input.closest('.usage-models')).not.toBeNull()
  })

  it('F-0828 crit. 5: the two charts share the last row, and the unmeasured answers come right after them', async () => {
    await show([row('gpt-5', 1, 1, 500, 40)])
    const items = [...document.querySelector('.usage-charts')!.children].map((e) => (e.querySelector('h3') ?? e).textContent)
    expect(items.slice(-3)).toEqual([
      'Input tokens of cerne ask, by model (with cache)',
      'Output tokens of cerne ask, by model',
      'Answers not measured, because the AI did not report the tokens: gpt-5 (1 question).',
    ])
    // Two columns: an odd number of charts before the pair would split it.
    expect((items.length - 3) % 2).toBe(0)
  })

  it('F-0828 crit. 5: only unmeasured answers: a sentence in place of the charts, no empty bar', async () => {
    await show([row('', 0, 2, 0, 0)])
    expect(screen.getByText('No measured answer in the period.')).toBeInTheDocument()
    expect(screen.getByText('Answers not measured, because the AI did not report the tokens: unknown model (2 questions).')).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: /tokens of cerne ask/ })).toBeNull()
  })

  it('F-0828 crit. 5: no answer at all: one sentence', async () => {
    await show([])
    expect(screen.getByText('No measured answer in the period.')).toBeInTheDocument()
    expect(screen.queryByText(/Answers not measured/)).toBeNull()
  })
})

// F-0828 crit. 5: one measured answer agrees in number.
describe('Usage — one answer of ask (F-0828)', () => {
  it('says "1 pergunta medida"', async () => {
    reports[7] = report({}, { answers: [{ model: 'm', measured: 1, unmeasured: 0, input_tokens: 10, output_tokens: 2 }] })
    render(<Usage />)
    expect(await screen.findByText('10 tokens em 1 pergunta medida.')).toBeInTheDocument()
  })
})
