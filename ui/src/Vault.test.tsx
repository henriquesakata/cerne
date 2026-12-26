import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Vault, { vaultHref } from './Vault'
import type { StateResponse } from './api'
import type { VaultDoc } from './vault-doc'

const T = '2026-01-01T00:00:00Z'
const ent = (id: string, title: string, state: string) => ({ id, title, state, created_at: T, updated_at: T })
const state = {
  project: { name: 'p', modules: [] },
  features: [
    { ...ent('F-0001', 'Primeira', 'in_development'), module: 'm' },
    { ...ent('F-0002', 'Velha', 'done'), module: 'm' },
    { ...ent('B-0001', 'Quebra', 'approved'), module: 'm' },
  ],
  decisions: [ent('D-0001', 'Decisão viva', 'active'), ent('D-0002', 'Decisão antiga', 'superseded')],
  notes: [ent('N-0001', 'Nota', 'active')],
  runbooks: [],
  references: [],
} as unknown as StateResponse

let docs: Record<string, VaultDoc> = {}
const loadVaultDoc = vi.fn(async (id: string, doc?: string) => {
  const d = docs[id]
  if (!d) throw new Error(`no doc ${id}`)
  return doc ? { ...d, doc: doc as VaultDoc['doc'] } : d
})

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchState: vi.fn(async () => state),
  fetchWikiIndex: vi.fn(async () => ({
    pages: [
      { name: 'Overview', rel: 'overview.md' },
      { name: 'project', rel: 'project.md' },
    ],
  })),
}))
vi.mock('./vault-doc', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./vault-doc')>()),
  loadVaultDoc: (id: string, doc?: string) => loadVaultDoc(id, doc),
}))
const live = vi.hoisted(() => ({ version: 0 }))
vi.mock('./live', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./live')>()),
  useLiveVersion: () => live.version,
}))
// Draws the first document's diagram; the next one is still being drawn.
const renderMermaid = vi.hoisted(() => vi.fn())
vi.mock('./mermaidRender', () => ({ renderMermaid }))
vi.mock('./Backlinks', () => ({
  default: ({ id, href }: { id: string; href?: (k: string, i: string) => string }) => (
    <p>
      backlinks de {id} <a href={href?.('note', 'N-0001')}>origem</a>
    </p>
  ),
}))

const mk = (id: string, over: Partial<VaultDoc> = {}): VaultDoc => ({
  id,
  kind: 'decision',
  state: 'active',
  historical: false,
  real: true,
  title: 'T',
  content: 'corpo',
  hash: 'h-' + id,
  ...over,
})

// B-0133: a clock that jumps 10 ms per read makes React's Scheduler yield
// after each commit, as on a loaded runner, so passive effects run in a later
// task. A read that waits for neither the data nor the effect fails every run.
beforeEach(() => {
  window.location.hash = ''
  let now = performance.now()
  vi.spyOn(performance, 'now').mockImplementation(() => (now += 10))
  loadVaultDoc.mockClear()
  Element.prototype.scrollIntoView = vi.fn()
  docs = {
    'D-0001': mk('D-0001', { title: 'Decisão viva', content: 'cita [[N-0001]] e [[N-0099]], [[HO-0001]] e [[W-0001]]' }),
    'D-0002': mk('D-0002', { title: 'Decisão antiga', state: 'superseded', historical: true }),
    'F-0003': mk('F-0003', { kind: 'feature', doc: 'spec', state: 'approved', title: 'Vazia', real: false, content: '# scaffold' }),
    'F-0001': mk('F-0001', { kind: 'feature', doc: 'plan', state: 'in_development', title: 'Primeira', content: '# Primeira\n\no plano' }),
    'N-0001': mk('N-0001', { kind: 'note', title: 'Nota', content: '## A\n\ntexto\n\n### B\n\nmais\n\n```\n## no\n```' }),
    'wiki:overview.md': mk('wiki:overview.md', { kind: 'wiki', state: '', title: 'overview.md' }),
  }
})
afterEach(() => {
  vi.restoreAllMocks()
  cleanup()
  // @ts-expect-error restore: jsdom has no matchMedia, a test may have stubbed it
  delete window.matchMedia
})

const tree = () => screen.getByRole('navigation', { name: 'Documentos do projeto' })
const open = async (hash: string) => {
  const r = render(<Vault hash={hash} />)
  await screen.findByRole('navigation', { name: 'Documentos do projeto' })
  return r
}

describe('Vault (F-0463)', () => {
  it('vaultHref monta #/vault/<id>[/<doc>]', () => {
    expect(vaultHref('D-0001')).toBe('#/vault/D-0001')
    expect(vaultHref('F-0001', 'spec')).toBe('#/vault/F-0001/spec')
    expect(vaultHref('wiki:modules/x.md')).toBe('#/vault/wiki:modules/x.md')
  })

  const group = (re: RegExp) => fireEvent.click(within(tree()).getByText(re))

  it('B6: a árvore abre recolhida, só Em andamento aberto, com defeito/tarefa rotulados', async () => {
    await open('#/vault')
    expect(within(tree()).getByText('Em andamento')).toBeInTheDocument()
    expect(within(tree()).getByRole('link', { name: /F-0001/ })).toBeInTheDocument()
    expect(within(tree()).getByText('defeito')).toBeInTheDocument()
    // os seis grupos ficam fechados: nada de D-0001 até abrir
    expect(within(tree()).queryByRole('link', { name: /D-0001/ })).toBeNull()
    expect(within(tree()).getByText('Decisões').nextElementSibling).toHaveTextContent(/^1$/)
    group(/^Decisões$/)
    expect(within(tree()).getByRole('link', { name: /D-0001/ })).toBeInTheDocument()
  })

  // B-0060
  it('B-0060: grupo é rótulo de seção com contagem à parte, vazio tem h1, chevron desenhado', async () => {
    await open('#/vault')
    expect(screen.getByRole('heading', { level: 1, name: 'Cofre' })).toBeInTheDocument()
    const label = within(tree()).getByText('Decisões')
    expect(label.closest('summary')).toHaveClass('vault-group')
    expect(label.nextElementSibling).toHaveClass('vault-count')
    expect(tree().textContent).not.toMatch(/[▸▾]/)
    expect(within(tree()).getByRole('button', { name: 'Expandir F-0001' }).querySelector('svg')).not.toBeNull()
    // a linha corta com reticências: o título inteiro fica no title
    expect(within(tree()).getByRole('link', { name: /F-0001/ })).toHaveAttribute('title', 'F-0001 Primeira')
  })

  it('hash: clicar num nó escreve o hash da seleção', async () => {
    await open('#/vault')
    group(/^Decisões$/)
    fireEvent.click(within(tree()).getByRole('link', { name: /D-0001/ }))
    await waitFor(() => expect(window.location.hash).toBe('#/vault/D-0001'))
    // a feature expande para spec/plan/result
    fireEvent.click(within(tree()).getByRole('button', { name: 'Expandir F-0001' }))
    fireEvent.click(within(tree()).getByRole('link', { name: 'Especificação' }))
    await waitFor(() => expect(window.location.hash).toBe('#/vault/F-0001/spec'))
  })

  it('hash: abrir direto renderiza o doc e expande a árvore até ele', async () => {
    await open('#/vault/F-0001/plan')
    expect(await screen.findByText('o plano')).toBeInTheDocument()
    expect(loadVaultDoc).toHaveBeenCalledWith('F-0001', 'plan')
    // B-0133: the tree opens to the selection in an effect, after the doc shows.
    const link = await within(tree()).findByRole('link', { name: 'Plano' })
    expect(link).toHaveAttribute('aria-current', 'page')
    // B3: o nó selecionado é trazido à vista, sem rolagem suave
    await waitFor(() => expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({ block: 'nearest' }))
  })

  it('stage: feature sem <doc> carrega pelo estágio (doc indefinido)', async () => {
    await open('#/vault/F-0001')
    expect(await screen.findByText('o plano')).toBeInTheDocument()
    expect(loadVaultDoc).toHaveBeenCalledWith('F-0001', undefined)
    // B-0133: the tree opens to the selection in an effect, after the doc shows.
    expect(await within(tree()).findByRole('link', { name: 'Plano' })).toHaveAttribute('aria-current', 'page')
  })

  it('doc fora da família feature é ignorado: #/vault/D-0001/spec marca a linha da decisão', async () => {
    await open('#/vault/D-0001/spec')
    await screen.findByRole('heading', { name: /D-0001/ })
    expect(loadVaultDoc).toHaveBeenCalledWith('D-0001', undefined)
    // B-0133: the tree opens to the selection in an effect, after the doc shows.
    expect(await within(tree()).findByRole('link', { name: /D-0001/ })).toHaveAttribute('aria-current', 'page')
  })

  it('A4: #/vault/d-0001 abre D-0001', async () => {
    await open('#/vault/d-0001')
    await screen.findByRole('heading', { name: /D-0001/ })
    expect(loadVaultDoc).toHaveBeenCalledWith('D-0001', undefined)
  })

  it('histórico: oculto por padrão, o controle mostra', async () => {
    await open('#/vault')
    group(/^Decisões$/)
    expect(within(tree()).queryByRole('link', { name: /D-0002/ })).toBeNull()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Mostrar histórico' }))
    expect(within(tree()).getByRole('link', { name: /D-0002/ })).toBeInTheDocument()
  })

  it('B4: com o histórico ligado, só o item histórico leva selo, em português', async () => {
    await open('#/vault')
    fireEvent.click(screen.getByRole('checkbox', { name: 'Mostrar histórico' }))
    group(/^Decisões$/)
    const row = (id: string) => within(tree()).getByRole('link', { name: new RegExp(id) }).closest('li')!
    expect(row('D-0002')).toHaveTextContent('Substituída')
    expect(row('D-0002')).not.toHaveTextContent('superseded')
    expect(row('D-0001').querySelector('.chip')).toBeNull()
    group(/^Páginas da wiki$/)
    expect(within(tree()).getByRole('link', { name: 'Projeto' })).toBeInTheDocument()
  })

  it('filtro: id ou título sem acento', async () => {
    await open('#/vault')
    fireEvent.change(screen.getByRole('searchbox', { name: 'Filtrar a árvore' }), { target: { value: 'decisao' } })
    expect(within(tree()).getByRole('link', { name: /D-0001/ })).toBeInTheDocument()
    expect(within(tree()).queryByRole('link', { name: /N-0001/ })).toBeNull()
  })

  it('filtro sem resultado oferece a busca de texto', async () => {
    await open('#/vault')
    fireEvent.change(screen.getByRole('searchbox', { name: 'Filtrar a árvore' }), { target: { value: 'zzz qq' } })
    expect(within(tree()).getByRole('link', { name: /Buscar no texto/ })).toHaveAttribute('href', '#/search/zzz%20qq')
  })

  it('wiki-link no corpo abre a entidade no cofre; desconhecido sai marcado; HO e W- como fora do cofre (A3)', async () => {
    const { container } = await open('#/vault/D-0001')
    const body = () => container.querySelector('.vault-doc-body')!
    await waitFor(() => expect(body().querySelector('a.wikilink')).not.toBeNull())
    const hrefs = [...body().querySelectorAll('a.wikilink')].map((a) => a.getAttribute('href'))
    expect(hrefs).toEqual(['#/vault/N-0001', '#/handoffs/HO-0001'])
    expect([...body().querySelectorAll('.wikilink-broken')].map((e) => e.textContent)).toEqual(['N-0099'])
    expect(body().textContent).toContain('[[W-0001]]')
  })

  it('historical: selo, sem ação de edição; visitante fixo no topo e o controle intacto (B3)', async () => {
    const { container, rerender } = await open('#/vault/D-0002')
    expect(await screen.findByRole('heading', { name: /D-0002/ })).toBeInTheDocument()
    expect(document.querySelector('.vault-doc-header .chip')).toHaveTextContent('Substituída')
    expect(container.querySelector('.vault-doc-actions')).toBeEmptyDOMElement()
    expect(screen.getByRole('checkbox', { name: 'Mostrar histórico' })).not.toBeChecked()
    expect(within(tree()).getByText('Visitando').nextElementSibling).toHaveTextContent(/^1$/)
    expect(within(tree()).getByRole('link', { name: /D-0002/ })).toHaveAttribute('aria-current', 'page')
    // ao ir para um doc vivo o visitante some, e o controle segue desligado
    rerender(<Vault hash="#/vault/D-0001" />)
    await screen.findByRole('heading', { name: /D-0001/ })
    expect(within(tree()).queryByText(/^Visitando/)).toBeNull()
    expect(screen.getByRole('checkbox', { name: 'Mostrar histórico' })).not.toBeChecked()
  })

  it('B3: cabeçalho com estado traduzido, abas Especificação/Plano/Resultado e um só título', async () => {
    const { container } = await open('#/vault/F-0001')
    await screen.findByText('o plano')
    expect(document.querySelector('.vault-doc-header .chip')).toHaveTextContent('Em desenvolvimento')
    const tabs = within(screen.getByRole('navigation', { name: 'Documentos da feature' }))
    expect(tabs.getByRole('link', { name: 'Plano' })).toHaveAttribute('aria-current', 'page')
    expect(tabs.getByRole('link', { name: 'Resultado' })).toHaveAttribute('href', '#/vault/F-0001/result')
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1)
    expect(container.querySelector('.vault-doc-body')).toHaveClass('doc')
  })

  it('B2: doc só com scaffold mostra "Ainda não escrito" em vez do conteúdo', async () => {
    const { container } = await open('#/vault/F-0003')
    expect(await screen.findByText('Ainda não escrito')).toBeInTheDocument()
    expect(container.querySelector('.vault-doc-body')).toBeNull()
  })

  it('outline: lista ##/### fora de bloco de código e rola até a seção', async () => {
    await open('#/vault/N-0001')
    const outline = await screen.findByRole('navigation', { name: 'Neste documento' })
    const items = within(outline).getAllByRole('button')
    expect(items.map((b) => b.textContent)).toEqual(['A', 'B'])
    fireEvent.click(items[1])
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({ block: 'start' })
  })

  it('backlinks: painel da entidade aberta, links dentro do cofre (B5), nenhum para wiki', async () => {
    await open('#/vault/D-0001')
    expect(await screen.findByText('backlinks de D-0001')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'origem' })).toHaveAttribute('href', '#/vault/N-0001')
    cleanup()
    await open('#/vault/wiki:overview.md')
    await screen.findByText('corpo')
    expect(screen.queryByText(/backlinks de/)).toBeNull()
  })

  it('B8: em tela estreita, tocar num doc da árvore leva o leitor à vista', async () => {
    window.matchMedia = ((q: string) => ({ matches: q.includes('720px') })) as unknown as typeof window.matchMedia
    await open('#/vault')
    ;(Element.prototype.scrollIntoView as ReturnType<typeof vi.fn>).mockClear()
    fireEvent.click(within(tree()).getByRole('link', { name: /F-0001/ }))
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({ block: 'start' })
  })
})

describe('Vault edit action (F-0464 critério 1)', () => {
  it.each([
    ['F-0101', 'feature', 'candidate', true],
    ['F-0102', 'feature', 'approved', true],
    ['F-0103', 'feature', 'in_development', true],
    ['F-0104', 'feature', 'implemented', false],
    ['F-0105', 'feature', 'done', false],
    ['F-0106', 'feature', 'rejected', false],
    ['F-0107', 'feature', 'superseded', false],
    ['D-0101', 'decision', 'active', true],
    ['D-0102', 'decision', 'superseded', false],
    ['D-0103', 'decision', 'retired', false],
    ['N-0101', 'note', 'active', true],
    ['N-0102', 'note', 'superseded', false],
    ['RB-0101', 'runbook', 'active', true],
    ['RB-0102', 'runbook', 'superseded', false],
    ['R-0101', 'reference', 'current', false],
    ['wiki:x.md', 'wiki', '', false],
  ] as const)('edit action: %s (%s %s) → %s', async (id, kind, st, shown) => {
    docs[id] = mk(id, { kind, state: st, doc: kind === 'feature' ? 'spec' : undefined, title: `Doc ${id}` })
    const { container } = await open(`#/vault/${id}`)
    await screen.findByRole('heading', { name: new RegExp(`Doc ${id}`) })
    const actions = container.querySelector('.vault-doc-actions') as HTMLElement
    expect(within(actions).queryByRole('button', { name: 'Editar' }) !== null).toBe(shown)
  })
})

describe('Vault editor entries (F-0464 critic C-6)', () => {
  it('historical: the [[ list puts a superseded decision after the live one, with its translated state', async () => {
    await open('#/vault/D-0001')
    fireEvent.click(await screen.findByRole('button', { name: 'Editar' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Texto do documento' }), { target: { value: 'ver [[decisao' } })
    const opts = screen.getAllByRole('option')
    expect(opts.map((o) => o.querySelector('.card-id')?.textContent)).toEqual(['D-0001', 'D-0002'])
    expect(opts[1].querySelector('.chip')).toHaveTextContent('Substituída')
  })
})

describe('Vault diagrams (F-0761)', () => {
  // F-0761 crit. 6
  it('does not keep the diagram of the plan when the stage moves the view to the result', async () => {
    renderMermaid.mockReset()
    renderMermaid.mockResolvedValueOnce({ id: 'm1', svg: '<svg data-testid="diagram"></svg>' })
    renderMermaid.mockReturnValue(new Promise(() => {}))
    const block = (name: string) => '```mermaid\ngraph TD\n  ' + name + '\n```'
    docs['F-0001'] = mk('F-0001', { kind: 'feature', doc: 'plan', state: 'in_development', content: block('plan') })
    window.location.hash = '#/vault/F-0001'
    const { rerender } = render(<Vault hash="#/vault/F-0001" />)
    await screen.findByTestId('diagram')

    docs['F-0001'] = mk('F-0001', { kind: 'feature', doc: 'result', state: 'done', content: block('result') })
    live.version = 1
    rerender(<Vault hash="#/vault/F-0001" />)
    await waitFor(() => expect(document.querySelector('.vault-doc-body pre')).toHaveTextContent('result'))
    expect(screen.queryByTestId('diagram')).not.toBeInTheDocument()
  })
})
