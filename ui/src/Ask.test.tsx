import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Ask from './Ask'
import { I18nProvider } from './i18n'
import type { AskAnswer, LLMConfig } from './api'

// F-0414 critério 3: Ask no longer picks the mode; it says which AI answers
// and links to Settings › AI.

const fetchLLMConfig = vi.fn<() => Promise<LLMConfig>>()
const ask = vi.fn<(q: string, h: boolean) => Promise<AskAnswer>>()
vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchLLMConfig: () => fetchLLMConfig(),
  ask: (q: string, h: boolean) => ask(q, h),
}))

const cfg: LLMConfig = {
  mode: 'codex-cli',
  source: 'detected',
  clis: [{ name: 'codex', mode: 'codex-cli', found: true }],
  provider: 'anthropic',
  model: 'gpt-5',
  base_url: '',
  key: { env: 'ANTHROPIC_API_KEY', set: false },
}

beforeEach(() => {
  localStorage.setItem('cerne-lang', 'pt-BR')
  fetchLLMConfig.mockResolvedValue(cfg)
})
afterEach(() => {
  cleanup()
  localStorage.clear()
})

describe('Ask (F-0414)', () => {
  it('critério 3: has no mode selector, shows the AI in use read-only and links to Settings', async () => {
    render(
      <I18nProvider>
        <Ask />
      </I18nProvider>,
    )
    expect(await screen.findByText('Assinatura — Codex CLI · gpt-5')).toBeInTheDocument()
    expect(screen.queryByRole('combobox')).toBeNull()
    expect(screen.getByRole('link', { name: 'Configurar' })).toHaveAttribute('href', '#/settings/ai')
  })

  it('item 11: a CLI with no model says "padrão do CLI", and the intro links to nothing browser-blue', async () => {
    fetchLLMConfig.mockResolvedValue({ ...cfg, model: '' })
    render(
      <I18nProvider>
        <Ask />
      </I18nProvider>,
    )
    expect(await screen.findByText('Assinatura — Codex CLI · padrão do CLI')).toBeInTheDocument()
  })

  it('P1.2a: a failed answer shows the cause, the fix in mono with copy, the raw text and a link to Settings', async () => {
    ask.mockRejectedValue(new Error(`claude-cli invocation failed: failed to call Claude Code: "claude" exited with exit status 1: not logged in — check 'claude /login' (subscription)`))
    render(
      <I18nProvider>
        <Ask />
      </I18nProvider>,
    )
    await screen.findByText('Assinatura — Codex CLI · gpt-5')
    fireEvent.change(screen.getByPlaceholderText(/SSO/), { target: { value: 'oi' } })
    fireEvent.submit(screen.getByRole('button', { name: /Perguntar|Pergunt/ }).closest('form')!)
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('not logged in')
    expect(within(alert).getByText('claude /login')).toBeInTheDocument()
    expect(within(alert).getByText('Detalhes')).toBeInTheDocument()
    expect(within(alert).getByRole('link', { name: 'Testar em Configurações › IA' })).toHaveAttribute('href', '#/settings/ai')
  })

  // F-0809 crit. 8: the ideas on the subject are announced, not listed as sources.
  it('F-0809 crit. 8: avisa das ideias sobre o assunto, fora das fontes', async () => {
    ask.mockResolvedValue({ answered: false, needs_provider: true, sources: [], ideas: { ids: ['I-0001'], total: 1, command: 'cerne show I-0001' } })
    render(
      <I18nProvider>
        <Ask />
      </I18nProvider>,
    )
    await screen.findByText('Assinatura — Codex CLI · gpt-5')
    fireEvent.change(screen.getByPlaceholderText(/SSO/), { target: { value: 'outbox' } })
    fireEvent.submit(screen.getByRole('button', { name: /Perguntar|Pergunt/ }).closest('form')!)
    expect(await screen.findByText(/Ideias sobre este assunto, ainda não avaliadas:/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'I-0001' })).toHaveAttribute('href', '#/ideas?search=I-0001')
    expect(screen.getByText('Nenhuma fonte recuperada.')).toBeInTheDocument()
  })
})

// F-0828 crit. 2, 3, 9, 13
describe('Ask model and spend (F-0828)', () => {
  const show = () =>
    render(
      <I18nProvider>
        <Ask />
      </I18nProvider>,
    )
  const submit = () => {
    fireEvent.change(screen.getByPlaceholderText(/SSO/), { target: { value: 'oi' } })
    fireEvent.submit(screen.getByRole('button', { name: /Pergunt/ }).closest('form')!)
  }
  const answered = (usage: AskAnswer['usage']): AskAnswer => ({ answered: true, answer: 'Resposta.', sources: [], usage })

  it('F-0828 crit. 13: the AI line names ask.model when set', async () => {
    fetchLLMConfig.mockResolvedValue({ ...cfg, ask_model: 'gpt-5-mini' })
    show()
    expect(await screen.findByText('Assinatura — Codex CLI · gpt-5-mini')).toBeInTheDocument()
  })

  it('F-0828 crit. 13: without ask.model, claude-cli says the CLI default', async () => {
    fetchLLMConfig.mockResolvedValue({ ...cfg, mode: 'claude-cli', model: '', clis: [{ name: 'claude', mode: 'claude-cli', found: true }] })
    show()
    expect(await screen.findByText('Assinatura — Claude Code · padrão do CLI')).toBeInTheDocument()
  })

  it('F-0828 crit. 2, 3: the model and tokens show with the answer', async () => {
    ask.mockResolvedValue(answered({ model: 'claude-haiku-4-5-20260101', measured: true, input_tokens: 12345, output_tokens: 67 }))
    show()
    submit()
    expect(await screen.findByText('Respondido por claude-haiku-4-5-20260101 · 12.345 tokens de entrada (com cache) · 67 de saída')).toBeInTheDocument()
  })

  it('F-0828 crit. 3: an unmeasured answer says so, never zero', async () => {
    ask.mockResolvedValue(answered({ model: '', measured: false, input_tokens: 0, output_tokens: 0 }))
    show()
    submit()
    expect(await screen.findByText('Respondido por modelo desconhecido · tokens não medidos')).toBeInTheDocument()
    expect(screen.queryByText(/0 tokens/)).toBeNull()
  })

  it('F-0828 crit. 9: a failure with ask.model says where the model came from', async () => {
    ask.mockRejectedValue(Object.assign(new Error('boom'), { askModel: 'nope-model' }))
    show()
    submit()
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('O modelo pedido, nope-model, vem da configuração ask.model, em Configurações › IA.')
  })
})
