import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Research, { ResearchDetail } from './Research'
import { I18nProvider, useT } from './i18n'
import { fetchResearch, fetchResearchList, type ResearchItem } from './api'
import { renderHook } from '@testing-library/react'

const items: ResearchItem[] = [
  {
    id: 'Q-0002',
    title: 'Contraprova do cache',
    created_at: '2026-12-02T10:00:00Z',
    components: ['gitea'],
    follows: [{ id: 'Q-0001', relation: 'contradicts' }],
    sources: 0,
    followed_by: [],
  },
  {
    id: 'Q-0001',
    title: 'Como funciona o cache?',
    created_at: '2026-12-01T10:00:00Z',
    components: ['kpack'],
    sources: 2,
    followed_by: [{ id: 'Q-0002', relation: 'contradicts' }],
  },
]

const detail = {
  research: {
    id: 'Q-0001',
    title: 'Como funciona o cache?',
    created_at: '2026-12-01T10:00:00Z',
    created_by: 'agent:m-1',
    informs: ['F-0042'],
    components: ['kpack'],
  },
  doc: '## Método\n\nBusquei **tudo**.\n\n## Achados\n\nUm achado.\n\n## Lacunas\n\nNenhuma.',
  sources: [
    { id: 'R-0001', title: 'Artigo vivo', state: 'current', created_at: '', updated_at: '' },
    { id: 'R-0002', title: 'Artigo velho', state: 'obsolete', created_at: '', updated_at: '' },
  ],
  followed_by: [{ id: 'Q-0002', relation: 'contradicts' as const }],
}

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchResearchList: vi.fn(async () => items),
  fetchResearch: vi.fn(async () => detail),
  fetchGraph: vi.fn(async () => ({ nodes: [], edges: [] })),
}))

const live = vi.hoisted(() => ({ version: 0 }))
vi.mock('./live', () => ({ useLiveVersion: () => live.version }))

beforeEach(() => {
  cleanup()
  live.version = 0
  localStorage.clear()
  vi.mocked(fetchResearchList).mockClear()
})

describe('Research — lista', () => {
  // F-0549 crit. 2
  it('lista da mais nova para a mais antiga, com fontes e encadeamento linkado', async () => {
    render(<Research />)
    await screen.findByText('Contraprova do cache')
    const rows = screen.getAllByRole('listitem')
    expect(rows).toHaveLength(2)
    expect(rows[0]).toHaveTextContent('Q-0002')
    expect(rows[1]).toHaveTextContent('Q-0001')
    expect(rows[1]).toHaveTextContent('2 fonte(s)')
    // Q-0002 follows Q-0001 (contradicts); Q-0001 is followed by Q-0002.
    const seg = within(rows[0]).getByText('Segue')
    expect(seg).toBeInTheDocument()
    expect(within(rows[0]).getByText('contradiz')).toBeInTheDocument()
    expect(within(rows[0]).getByRole('link', { name: 'Q-0001' })).toHaveAttribute('href', '#/q/Q-0001')
    expect(within(rows[1]).getByText('Seguida por')).toBeInTheDocument()
    expect(within(rows[1]).getByRole('link', { name: 'Q-0002' })).toHaveAttribute('href', '#/q/Q-0002')
    // Id e pergunta abrem a página.
    expect(within(rows[1]).getByRole('link', { name: /Q-0001.*Como funciona/ })).toHaveAttribute('href', '#/q/Q-0001')
  })

  // F-0549 crit. 3
  it('filtra por componente e por texto da pergunta', async () => {
    render(<Research />)
    await screen.findByText('Contraprova do cache')
    fireEvent.click(screen.getByRole('button', { name: /^kpack/ }))
    expect(screen.queryByText('Contraprova do cache')).toBeNull()
    expect(screen.getByText('Como funciona o cache?')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /^Limpar/ }))
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'CONTRAPROVA' } })
    expect(screen.queryByText('Como funciona o cache?')).toBeNull()
    expect(screen.getByText('Contraprova do cache')).toBeInTheDocument()
  })

  // F-0549 crit. 7
  it('sem pesquisa mostra o estado vazio com os comandos', async () => {
    vi.mocked(fetchResearchList).mockResolvedValueOnce([])
    render(<Research />)
    expect(await screen.findByText('Nenhuma pesquisa registrada.')).toBeInTheDocument()
    expect(screen.getByText('cerne research new')).toBeInTheDocument()
    expect(screen.getByText('cerne guide "research"')).toBeInTheDocument()
  })

  // F-0549 crit. 9
  it('é só leitura: nenhum botão de criar, editar ou apagar', async () => {
    render(<Research />)
    await screen.findByText('Contraprova do cache')
    for (const b of screen.queryAllByRole('button')) {
      expect(b.textContent).not.toMatch(/nova|novo|criar|editar|apagar|excluir|new|create|edit|delete/i)
    }
    expect(document.querySelector('form')).toBeNull()
  })

  // F-0549 crit. 10 (live)
  it('relê a lista quando a versão ao vivo sobe', async () => {
    const { rerender } = render(<Research />)
    await screen.findByText('Contraprova do cache')
    const before = vi.mocked(fetchResearchList).mock.calls.length
    live.version = 1
    rerender(<Research />)
    await screen.findByText('Contraprova do cache')
    expect(vi.mocked(fetchResearchList).mock.calls.length).toBeGreaterThan(before)
  })
})

describe('ResearchDetail', () => {
  // F-0549 crit. 4
  it('mostra pergunta, data, ator, corpo, fontes, informa e o encadeamento antes do corpo', async () => {
    render(<ResearchDetail id="Q-0001" />)
    expect(await screen.findByRole('heading', { name: /Como funciona o cache\?/ })).toBeInTheDocument()
    expect(screen.getByText('agent:m-1')).toBeInTheDocument()
    expect(document.querySelector('time, .research-date')).not.toBeNull()
    expect(screen.getByText('tudo').tagName).toBe('STRONG') // rendered by Markdown
    expect(screen.getByRole('link', { name: /R-0001/ })).toHaveAttribute('href', '#/r/R-0001')
    expect(screen.getByRole('link', { name: /R-0002/ })).toHaveAttribute('href', '#/r/R-0002')
    expect(screen.getByText('retirada')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'F-0042' })).toHaveAttribute('href', '#/f/F-0042')
    const by = screen.getByText('Seguida por')
    expect(within(by.closest('section, p, div') as HTMLElement).getByText('contradiz')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Q-0002' })).toHaveAttribute('href', '#/q/Q-0002')
    const body = screen.getByText('Um achado.')
    // "Seguida por" sits above the body in the DOM, so a long body never hides it.
    expect(by.compareDocumentPosition(body) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('mostra "Segue" quando a pesquisa segue outra', async () => {
    vi.mocked(fetchResearch).mockResolvedValueOnce({
      ...detail,
      research: { ...detail.research, id: 'Q-0002', follows: [{ id: 'Q-0001', relation: 'contradicts' }] },
      followed_by: [],
    })
    render(<ResearchDetail id="Q-0002" />)
    const seg = await screen.findByText('Segue')
    expect(within(seg.closest('section, p, div') as HTMLElement).getByRole('link', { name: 'Q-0001' })).toHaveAttribute(
      'href',
      '#/q/Q-0001',
    )
  })

  // F-0549 crit. 4
  it('uma pesquisa posterior que contradiz leva a borda de alerta e a pergunta dela; seguir uma não alerta', async () => {
    render(<ResearchDetail id="Q-0001" />)
    expect(await screen.findByText('Contraprova do cache')).toBeInTheDocument()
    expect(screen.getByText('Seguida por').closest('section')).toHaveClass('research-chain-alert')
    cleanup()
    vi.mocked(fetchResearch).mockResolvedValueOnce({
      ...detail,
      research: { ...detail.research, id: 'Q-0002', follows: [{ id: 'Q-0001', relation: 'contradicts' }] },
      followed_by: [],
    })
    render(<ResearchDetail id="Q-0002" />)
    expect(await screen.findByText('Como funciona o cache?', { selector: '.research-relation-title' })).toBeInTheDocument()
    expect(screen.getByText('Segue').closest('section')).not.toHaveClass('research-chain-alert')
  })

  // F-0549 crit. 5
  it('id inexistente mostra não encontrada, sem quebrar', async () => {
    vi.mocked(fetchResearch).mockRejectedValueOnce(new Error('research not found'))
    render(<ResearchDetail id="Q-9999" />)
    expect(await screen.findByText(/Pesquisa não encontrada.*research not found/)).toBeInTheDocument()
  })

  // F-0549 crit. 9
  it('é só leitura: nenhum botão ou formulário', async () => {
    render(<ResearchDetail id="Q-0001" />)
    await screen.findByText('Um achado.')
    for (const b of screen.queryAllByRole('button')) {
      expect(b.textContent).not.toMatch(/nova|novo|criar|editar|apagar|excluir|new|create|edit|delete/i)
    }
    expect(document.querySelector('form, textarea')).toBeNull()
  })
})

// F-0549 crit. 10 (dois idiomas)
describe('ResearchDetail — errata', () => {
  // F-0751 crit. 6
  it('mostra a errata logo depois do texto, e nada quando não há', async () => {
    vi.mocked(fetchResearch).mockResolvedValue({ ...detail, errata: '## 2026-12-26\n\nA leitura foi **parcial**.' })
    render(<ResearchDetail id="Q-0001" />)
    const title = await screen.findByRole('heading', { name: 'Errata' })
    expect(title.closest('section')).toHaveTextContent('A leitura foi parcial.')
    expect(document.querySelector('article.doc')!.nextElementSibling).toBe(title.closest('section'))
    // the errata sits below a long text: the top says it is there and leads to it
    const scroll = vi.fn()
    title.closest('section')!.parentElement!.scrollIntoView = scroll
    title.closest('section')!.scrollIntoView = scroll
    fireEvent.click(within(document.querySelector('header')!).getByRole('button', { name: 'Tem errata: ver a correção' }))
    expect(scroll).toHaveBeenCalled()
    cleanup()
    vi.mocked(fetchResearch).mockResolvedValue({ ...detail, errata: '' })
    render(<ResearchDetail id="Q-0001" />)
    await screen.findByRole('heading', { name: /Como funciona o cache/ })
    expect(screen.queryByRole('heading', { name: 'Errata' })).toBeNull()
    expect(screen.queryByRole('button', { name: /Tem errata/ })).toBeNull()
  })
})

describe('Research — textos nos dois idiomas', () => {
  it('as mesmas chaves em pt-BR e en, com textos diferentes', () => {
    const get = (lang: string) => {
      localStorage.setItem('cerne-lang', lang)
      return renderHook(() => useT(), { wrapper: I18nProvider }).result.current.t.research
    }
    const pt = get('pt-BR')
    const en = get('en')
    expect(Object.keys(en).sort()).toEqual(Object.keys(pt).sort())
    expect(pt.title).toBe('Pesquisas')
    expect(en.title).toBe('Research')
    expect(en.relations.contradicts).toBe('contradicts')
    expect(pt.relations.contradicts).toBe('contradiz')
  })

  it('a lista em inglês usa os rótulos em inglês', async () => {
    localStorage.setItem('cerne-lang', 'en')
    render(<Research />, { wrapper: I18nProvider })
    await screen.findByText('Contraprova do cache')
    expect(screen.getByText('Follows')).toBeInTheDocument()
    expect(screen.getByText('Followed by')).toBeInTheDocument()
  })
})

// F-0670 crit. 6
describe('ResearchDetail — autoria', () => {
  const stamp = { provider: 'anthropic', model: 'claude-opus-5-5', source: 'transcript' as const, at: '2026-12-02T10:00:00Z' }

  it('mostra quem fez, com o esforço, em pt-BR e em inglês', async () => {
    vi.mocked(fetchResearch).mockResolvedValue({ ...detail, writes: [{ ...stamp, effort: 'high' }] })
    render(<ResearchDetail id="Q-0001" />)
    expect(await screen.findByText('Escrito por anthropic/claude-opus-5-5 (esforço high) em 02/12/2026')).toBeInTheDocument()
    cleanup()
    localStorage.setItem('cerne-lang', 'en')
    render(<ResearchDetail id="Q-0001" />, { wrapper: I18nProvider })
    expect(await screen.findByText(/^Written by anthropic\/claude-opus-5-5 \(effort high\) on /)).toBeInTheDocument()
  })

  it('sem esforço não há parêntese, e sem escrita não há linha', async () => {
    vi.mocked(fetchResearch).mockResolvedValue({ ...detail, writes: [stamp] })
    render(<ResearchDetail id="Q-0001" />)
    expect(await screen.findByText(/^Escrito por anthropic\/claude-opus-5-5 em /)).toBeInTheDocument()
    cleanup()
    vi.mocked(fetchResearch).mockResolvedValue({ ...detail, writes: [] })
    render(<ResearchDetail id="Q-0001" />)
    await screen.findByRole('heading', { name: /Como funciona o cache\?/ })
    expect(screen.queryByText(/Escrito por|Written by/)).toBeNull()
    expect(document.querySelector('.doc-authors')).toBeNull()
  })
})
