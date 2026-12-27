import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Harness from './Harness'
import { I18nProvider } from './i18n'
import type { HarnessInventory, HarnessItem, HarnessProviderCoverage } from './api'

const api = vi.hoisted(() => ({
  fetchHarness: vi.fn<() => Promise<HarnessInventory>>(),
}))
vi.mock('./api', () => ({ fetchHarness: api.fetchHarness }))
// Versão ao vivo controlável (F-0300): a tela re-busca quando ela muda.
const live = vi.hoisted(() => ({ version: 0 }))
vi.mock('./live', () => ({ useLiveVersion: () => live.version }))

const item = (over: Partial<HarnessItem>): HarnessItem => ({
  class: 'hooks',
  name: 'x.sh',
  path: '.claude/hooks/x.sh',
  origin: 'project',
  state: 'ok',
  outsideRepo: false,
  consumers: ['claude'],
  ...over,
})

const cov = (provider: string, over: Partial<HarnessProviderCoverage> = {}): HarnessProviderCoverage => ({
  provider,
  detected: true,
  total: 1,
  gaps: null,
  state: 'configured',
  detectedBy: [`.${provider}/`],
  counts: { installable: 0, unsupported: 0, otherSurfaces: 0 },
  assets: null,
  steps: null,
  ...over,
})

const inventory = (): HarnessInventory => ({
  version: '0.9',
  classes: [
    {
      name: 'hooks',
      items: [
        item({ name: 'cerne-work-gate.sh', state: 'ok' }),
        item({
          name: 'cerne-work-bind.sh',
          state: 'divergent',
          detail: 'script differs from the canonical asset of this cerne build',
          fix: 'cerne hook install',
        }),
        item({ name: 'rtk', origin: 'user', state: 'broken', outsideRepo: true }),
      ],
    },
    { name: 'skills', items: [item({ class: 'skills', name: 'graphify', origin: 'user', state: 'configured', outsideRepo: true })] },
    {
      name: 'context',
      items: [
        item({
          class: 'context',
          name: 'AGENTS.md',
          path: 'AGENTS.md',
          state: 'unmanaged',
          consumers: ['codex', 'cursor'],
        }),
      ],
    },
    { name: 'providers', items: null },
  ],
  layers: [
    { path: '/p/.claude/settings.json', readable: true },
    { path: '/p/.claude/settings.local.json', readable: false, error: 'invalid JSON' },
  ],
  coverage: [
    cov('claude', {
      total: 4,
      gaps: [{ name: 'AGENTS.md', class: 'context', kind: 'degraded', detail: 'bound to a surface claude does not read' }],
      counts: { installable: 0, unsupported: 0, otherSurfaces: 1 },
    }),
    cov('cursor'),
    cov('codex', { detected: false, state: 'not_detected' }),
    cov('gemini', {
      detected: false,
      state: 'not_detected',
      total: 0,
      gaps: [{ name: 'gemini: hooks file', class: 'providers', kind: 'missing', fix: 'cerne hook install --provider gemini' }],
      counts: { installable: 1, unsupported: 0, otherSurfaces: 0 },
    }),
  ],
})

beforeEach(() => {
  cleanup()
  api.fetchHarness.mockReset()
  live.version = 0
})

describe('Harness', () => {
  // C1/C2/C3: inventário por classe, com estado (rótulo pt-BR) e origem.
  it('lista o inventário com estado e origem por linha', async () => {
    api.fetchHarness.mockResolvedValue(inventory())
    render(<Harness />)
    await waitFor(() => expect(screen.getByText('cerne-work-gate.sh')).toBeInTheDocument())
    expect(screen.getByText('divergente')).toBeInTheDocument()
    expect(screen.getByText('quebrado')).toBeInTheDocument()
    expect(screen.getAllByText('usuário').length).toBeGreaterThan(0)
    // C11: a versão ancora o significado de "divergente".
    expect(screen.getByText(/cerne 0\.9/)).toBeInTheDocument()
  })

  // C9: comando de correção em bloco copiável só para o gerenciado divergente.
  it('mostra o comando de correção copiável', async () => {
    api.fetchHarness.mockResolvedValue(inventory())
    render(<Harness />)
    await waitFor(() => expect(screen.getByText('cerne hook install')).toBeInTheDocument())
    expect(screen.getAllByRole('button', { name: /Copiar bloco/ }).length).toBe(1)
  })

  // C8: item fora do repositório é sinalizado.
  it('marca itens fora do repositório', async () => {
    api.fetchHarness.mockResolvedValue(inventory())
    render(<Harness />)
    await waitFor(() => expect(screen.getAllByText('fora do repo').length).toBe(2))
  })

  // Filtro "só problemas" esconde ok/configurado.
  it('filtra só problemas', async () => {
    api.fetchHarness.mockResolvedValue(inventory())
    render(<Harness />)
    await waitFor(() => expect(screen.getByText('cerne-work-gate.sh')).toBeInTheDocument())
    fireEvent.click(screen.getByLabelText(/Só problemas/))
    expect(screen.queryByText('cerne-work-gate.sh')).not.toBeInTheDocument()
    expect(screen.getByText('cerne-work-bind.sh')).toBeInTheDocument()
    expect(screen.getByText('rtk')).toBeInTheDocument()
  })

  // C15: camada ilegível aparece com a razão, sem quebrar a tela.
  it('reporta camadas com problema', async () => {
    api.fetchHarness.mockResolvedValue(inventory())
    render(<Harness />)
    await waitFor(() => expect(screen.getByText(/Camadas com problema/)).toBeInTheDocument())
    expect(screen.getByText('invalid JSON')).toBeInTheDocument()
  })

  // Uma linha do inventário (não confundir com o mesmo nome numa lacuna da
  // cobertura, que também vive no DOM dentro do <details>).
  const rows = (name: string) =>
    screen
      .queryAllByText(name)
      .filter((el) => el.classList.contains('entity-title') && el.closest('.harness-row'))

  // F-0259 C3: chip de fornecedor restringe as linhas ao que ele consome.
  it('filtra por fornecedor', async () => {
    api.fetchHarness.mockResolvedValue(inventory())
    render(<Harness />)
    await waitFor(() => expect(rows('cerne-work-gate.sh').length).toBe(1))
    fireEvent.click(screen.getByRole('button', { name: 'cursor' }))
    expect(rows('cerne-work-gate.sh').length).toBe(0)
    expect(rows('AGENTS.md').length).toBe(1)
    // Clicar de novo desliga o filtro.
    fireEvent.click(screen.getByRole('button', { name: 'cursor' }))
    expect(rows('cerne-work-gate.sh').length).toBe(1)
  })

  // F-0259 C3: o filtro de fornecedor compõe com "só problemas".
  it('combina fornecedor com só problemas', async () => {
    api.fetchHarness.mockResolvedValue(inventory())
    render(<Harness />)
    await waitFor(() => expect(rows('cerne-work-gate.sh').length).toBe(1))
    fireEvent.click(screen.getByRole('button', { name: 'claude' }))
    fireEvent.click(screen.getByLabelText(/Só problemas/))
    expect(rows('cerne-work-gate.sh').length).toBe(0)
    expect(rows('AGENTS.md').length).toBe(0)
    expect(rows('cerne-work-bind.sh').length).toBe(1)
  })

  // F-0259 C5/C6: cobertura por fornecedor com totais, estado e lacunas.
  it('mostra a cobertura por fornecedor com lacunas', async () => {
    const inv = inventory()
    inv.coverage![3].steps = [{ kind: 'run', text: 'run in the project', command: 'cerne hook install --provider gemini' }]
    api.fetchHarness.mockResolvedValue(inv)
    render(<Harness />)
    await waitFor(() => expect(screen.getByText('Cobertura por fornecedor')).toBeInTheDocument())
    expect(screen.getByText('pode ler 4 itens do inventário')).toBeInTheDocument()
    expect(screen.getAllByText('não detectado no projeto').length).toBe(2)
    expect(screen.getByText('cerne hook install --provider gemini')).toBeInTheDocument()
    expect(screen.getByText('1 de outras superfícies')).toBeInTheDocument()
  })
})

// The capture of 2026-12-18 as the server answers it now: Codex absent.
const trust = '[projects."/p"]\ntrust_level = "trusted"\n'
const capture = (): HarnessInventory => {
  const inv = inventory()
  const asset = (name: string, path: string): HarnessItem =>
    item({ class: 'providers', name, path, state: 'missing', consumers: ['codex'] })
  inv.coverage = [
    cov('codex', {
      detected: false,
      state: 'not_detected',
      total: 16,
      counts: { installable: 5, unsupported: 1, otherSurfaces: 73 },
      gaps: [
        ...['codex: hooks file', 'codex: shell environment', 'codex: skill', 'codex: AGENTS.md pointer', 'codex: sandbox profile'].map(
          (name) => ({ name, class: 'providers', kind: 'missing', fix: 'cerne hook install --provider codex' }),
        ),
        { name: 'Wake an idle session', class: 'providers', kind: 'degraded', detail: 'no turn can be opened' },
        ...Array.from({ length: 73 }, (_, i) => ({ name: `u${i}`, class: 'skills', kind: 'degraded', detail: 'bound to a surface codex does not read' })),
      ],
      assets: [
        asset('codex: hooks file', '.codex/hooks.json'),
        asset('codex: skill', '.agents/skills/cerne-authoring/SKILL.md'),
      ],
      steps: [
        { kind: 'run', text: 'run in the project', command: 'cerne hook install --provider codex' },
        { kind: 'run', text: 'run in the project', command: 'cerne skill install --provider codex' },
        { kind: 'manual', text: 'codex: shell environment: the file has no CERNE_PROVIDER', command: 'set = { CERNE_ACTOR = "agent" }' },
        { kind: 'trust', text: 'trust the project', command: trust },
        { kind: 'review_hooks', text: 'review the hooks', command: '/hooks' },
        { kind: 'restart', text: 'restart Codex' },
      ],
    }),
  ]
  return inv
}

const card = async () => {
  await waitFor(() => expect(document.querySelector('.harness-coverage-card')).not.toBeNull())
  return document.querySelector('.harness-coverage-card') as HTMLElement
}
const group = (el: HTMLElement, summary: string | RegExp) =>
  within(el).getByText(summary, { selector: 'summary' }).closest('details') as HTMLDetailsElement

describe('Harness — cobertura por fornecedor (F-0662)', () => {
  const show = async (inv = capture()) => {
    api.fetchHarness.mockResolvedValue(inv)
    render(<Harness />)
    return card()
  }

  // F-0662 crit. 1
  it('diz o estado e o que procurou', async () => {
    const el = await show()
    expect(within(el).getByText('não detectado no projeto')).toBeInTheDocument()
    expect(el).toHaveTextContent('procurei .codex/')
  })

  // F-0662 crit. 2
  it('separa instaláveis, sem suporte e de outras superfícies', async () => {
    const el = await show()
    expect(group(el, 'arquivos do agente: 5 instaláveis')).not.toHaveTextContent('Wake an idle session')
    const unsupported = group(el, '1 sem suporte')
    expect(unsupported).toHaveTextContent('Wake an idle session')
    expect(unsupported).toHaveTextContent('no turn can be opened')
    expect(unsupported).not.toHaveTextContent('u0')
    expect(group(el, '73 de outras superfícies').querySelectorAll('li').length).toBe(73)
    expect(within(el).queryByRole('button', { name: /Wake/ })).toBeNull()
  })

  // F-0662 crit. 3
  it('lista os arquivos do agente com caminho, escopo e estado', async () => {
    const el = await show()
    const files = group(el, 'arquivos do agente: 5 instaláveis')
    expect(files).toHaveTextContent('.codex/hooks.json')
    expect(files).toHaveTextContent('.agents/skills/cerne-authoring/SKILL.md')
    expect(within(files).getAllByText('projeto').length).toBe(2)
    expect(files.querySelectorAll('.harness-state-missing').length).toBe(2)
  })

  // F-0662 crit. 3: o motivo de uma linha aparece nela, só quando há um.
  it('mostra o detalhe do arquivo na linha dele', async () => {
    const inv = capture()
    inv.coverage![0].assets![0].detail = 'not valid JSON: repair the file'
    const rows = group(await show(inv), 'arquivos do agente: 5 instaláveis').querySelectorAll('li')
    expect(rows[0].querySelector('.lint-detail')).toHaveTextContent('not valid JSON: repair the file')
    expect(rows[1].querySelector('.lint-detail')).toBeNull()
  })

  // F-0662 crit. 4
  it('mostra os passos em ordem, com copiar, abertos só no incompleto', async () => {
    const el = await show()
    const steps = group(el, '6 passos para configurar')
    expect(steps.open).toBe(false)
    const lis = steps.querySelectorAll('ol > li')
    expect(lis.length).toBe(6)
    expect(lis[0]).toHaveTextContent('Rode no projeto')
    expect(lis[2]).toHaveTextContent('codex: shell environment: the file has no CERNE_PROVIDER')
    expect(lis[3]).toHaveTextContent('Confie no projeto')
    expect(lis[3]).toHaveTextContent('trust_level = "trusted"')
    expect(lis[5]).toHaveTextContent('Reinicie o Codex')
    expect(within(steps).getByRole('button', { name: 'Copiar bloco de código: cerne skill install --provider codex', hidden: true })).toBeInTheDocument()

    cleanup()
    const inv = capture()
    inv.coverage![0] = { ...inv.coverage![0], detected: true, state: 'incomplete' }
    expect(group(await show(inv), '6 passos para configurar').open).toBe(true)

    cleanup()
    inv.coverage![0] = { ...inv.coverage![0], state: 'configured', steps: inv.coverage![0].steps!.slice(3, 5) }
    const done = await show(inv)
    expect(within(done).getByText('configurado')).toBeInTheDocument()
    expect(group(done, '2 itens que o cerne não verifica').open).toBe(false)
    // Nada a instalar: o grupo dos arquivos não se intitula "0 instaláveis".
    expect(within(done).queryByText(/0 instaláveis/)).toBeNull()

    cleanup()
    const whole = capture()
    whole.coverage![0] = { ...whole.coverage![0], counts: { installable: 0, unsupported: 1, otherSurfaces: 73 } }
    expect(group(await show(whole), 'arquivos do agente')).toHaveTextContent('.codex/hooks.json')
  })

  // F-0662 crit. 4
  it('põe o incompleto na frente, na linha inteira', async () => {
    const inv = capture()
    inv.coverage = [
      cov('claude', { state: 'configured' }),
      { ...inv.coverage![0], detected: true, state: 'incomplete' },
      cov('gemini', { detected: false, state: 'not_detected' }),
    ]
    await show(inv)
    const cards = [...document.querySelectorAll('.harness-coverage-card')]
    expect(cards.map((c) => c.querySelector('h3')?.textContent)).toEqual(['codex', 'claude', 'gemini'])
    expect(cards.map((c) => c.classList.contains('harness-coverage-wide'))).toEqual([true, false, false])
  })

  // F-0662 crit. 5
  it('nunca soma as contagens, nas duas línguas', async () => {
    const el = await show()
    expect(el).toHaveTextContent('pode ler 16 itens do inventário')
    expect(el.textContent).not.toMatch(/\b(97|79|78|74)\b|lacuna/)

    cleanup()
    localStorage.setItem('cerne-lang', 'en')
    api.fetchHarness.mockResolvedValue(capture())
    render(
      <I18nProvider>
        <Harness />
      </I18nProvider>,
    )
    const en = await card()
    expect(within(en).getByText('not detected in project')).toBeInTheDocument()
    expect(en).toHaveTextContent('looked for .codex/')
    expect(group(en, 'agent files: 5 installable')).toBeInTheDocument()
    expect(group(en, '1 unsupported')).toBeInTheDocument()
    expect(group(en, '73 from other surfaces')).toBeInTheDocument()
    expect(group(en, '6 steps to set up')).toHaveTextContent('Run in the project')
    expect(en.textContent).not.toMatch(/\b(97|79|78|74)\b|gaps/)
    localStorage.removeItem('cerne-lang')
  })

  // F-0662 crit. 1: a linha de paridade diz "suportado", não "configurado".
  it('rotula a linha de paridade como suportada', async () => {
    const inv = inventory()
    inv.classes = [
      { name: 'providers', items: [item({ class: 'providers', name: 'codex: Work gate', state: 'supported', consumers: ['codex'] })] },
    ]
    api.fetchHarness.mockResolvedValue(inv)
    render(<Harness />)
    expect(await screen.findByText('suportado')).toBeInTheDocument()
  })
})

// F-0300: uma atualização que falha não apaga o inventário — vira aviso com
// "Tentar de novo"; sem inventário ainda, a página de erro oferece o mesmo botão.
describe('Harness — falha de carga (F-0300)', () => {
  it('mantém o inventário e mostra o aviso quando a re-busca ao vivo falha', async () => {
    api.fetchHarness.mockResolvedValue(inventory())
    const { rerender } = render(<Harness />)
    await waitFor(() => expect(screen.getByText('cerne-work-gate.sh')).toBeInTheDocument())

    api.fetchHarness.mockRejectedValueOnce(new Error('HTTP 502'))
    live.version = 1
    rerender(<Harness />)
    const notice = await screen.findByRole('status')
    expect(notice).toHaveTextContent('Não foi possível atualizar: HTTP 502')
    expect(screen.getByText('cerne-work-gate.sh')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull())
    expect(screen.getByText('cerne-work-gate.sh')).toBeInTheDocument()
  })

  it('oferece "Tentar de novo" na página de erro da primeira carga', async () => {
    api.fetchHarness.mockResolvedValue(inventory())
    api.fetchHarness.mockRejectedValueOnce(new Error('offline'))
    render(<Harness />)
    expect(await screen.findByText('Erro ao carregar o harness: offline')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(screen.getByText('cerne-work-gate.sh')).toBeInTheDocument())
  })
})

// F-0569 crit. 9: o filtro vem dos fornecedores do inventário — a lista fixa
// deixava o Copilot de fora e deixaria o Droid.
describe('Harness — fornecedores do inventário (F-0569)', () => {
  it('lista no filtro o Copilot e o Droid que o inventário traz', async () => {
    const inv = inventory()
    inv.coverage = [
      ...(inv.coverage ?? []),
      cov('copilot', { detected: false, state: 'not_detected', total: 0 }),
      cov('droid'),
    ]
    inv.classes = inv.classes.map((c) =>
      c.name === 'providers'
        ? { ...c, items: [item({ class: 'providers', name: 'droid: hooks', path: '.factory/settings.json', consumers: ['droid'] })] }
        : c,
    )
    api.fetchHarness.mockResolvedValue(inv)
    render(<Harness />)
    await waitFor(() => expect(screen.getByText('cerne-work-gate.sh')).toBeInTheDocument())
    expect(screen.getByRole('button', { name: 'copilot' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'droid' }))
    expect(screen.getByText('droid: hooks')).toBeInTheDocument()
    expect(screen.queryByText('cerne-work-gate.sh')).not.toBeInTheDocument()
  })

  // F-0624 crit. 13: a classe agents fica entre Skills e Plugins, com o rótulo nas duas línguas.
  it('mostra a classe agents entre Skills e Plugins, nas duas línguas', async () => {
    const inv = inventory()
    inv.classes = [
      { name: 'plugins', items: [item({ class: 'plugins', name: 'p@m', origin: 'plugin', state: 'configured' })] },
      { name: 'agents', items: [item({ class: 'agents', name: 'dev', path: '.claude/agents/dev.md', state: 'configured', consumers: ['claude', 'copilot'] })] },
      ...inv.classes.filter((c) => c.name === 'skills'),
    ]
    api.fetchHarness.mockResolvedValue(inv)

    const headings = () =>
      screen
        .getAllByRole('heading', { level: 2 })
        .map((h) => (h.textContent ?? '').replace(/\d+$/, '').trim())
        .filter((h) => ['Skills', 'Agentes', 'Agents', 'Plugins'].includes(h))
    const { unmount } = render(<Harness />)
    await waitFor(() => expect(screen.getByText('dev')).toBeInTheDocument())
    expect(headings()).toEqual(['Skills', 'Agentes', 'Plugins'])
    unmount()

    localStorage.setItem('cerne-lang', 'en')
    render(
      <I18nProvider>
        <Harness />
      </I18nProvider>,
    )
    await waitFor(() => expect(screen.getByText('dev')).toBeInTheDocument())
    expect(headings()).toEqual(['Skills', 'Agents', 'Plugins'])
    localStorage.removeItem('cerne-lang')
  })

  // F-0758 crit. 7: a pasta antiga que ficou é uma sobra, nos dois idiomas, com
  // o comando para copiar, e não conta como problema.
  it.each([
    ['pt-BR', 'sobra', /Copiar/, /Só problemas/],
    ['en', 'leftover', /Copy/, /problems/i],
  ])('mostra a sobra em %s', async (lang, label, copy, problems) => {
    localStorage.setItem('cerne-lang', lang)
    const inv = inventory()
    inv.classes = [
      {
        name: 'skills',
        items: [
          item({
            class: 'skills',
            name: 'cerne-self-learning',
            path: '.claude/skills/cerne-self-learning',
            state: 'leftover',
            detail: 'merged into cerne-authoring; kept: it is tracked by git',
            fix: 'git rm -r .claude/skills/cerne-self-learning',
          }),
        ],
      },
    ]
    api.fetchHarness.mockResolvedValue(inv)
    render(
      <I18nProvider>
        <Harness />
      </I18nProvider>,
    )
    const badge = await screen.findByText(label)
    expect(badge).toHaveClass('harness-state-leftover')
    expect(screen.getByText('git rm -r .claude/skills/cerne-self-learning')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: copy })).toBeInTheDocument()
    fireEvent.click(screen.getByLabelText(problems))
    expect(screen.queryByText(label)).not.toBeInTheDocument()
    localStorage.clear()
  })
})
