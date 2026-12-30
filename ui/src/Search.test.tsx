import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Search from './Search'
import { I18nProvider } from './i18n'
import { search } from './api'
import type { SearchHit } from './api'

const hits: SearchHit[] = [
  {
    entity_id: 'F-0195',
    kind: 'feature',
    state: 'in_development',
    doc: 'spec',
    title: 'Badge de esclarecimento',
    snippet: 'trecho',
  },
]

const routeHits: SearchHit[] = [
  { entity_id: 'N-0001', kind: 'note', state: 'active', doc: '', title: 'Uma nota', snippet: '' },
  { entity_id: 'RB-0001', kind: 'runbook', state: 'current', doc: '', title: 'Um runbook', snippet: '' },
  { entity_id: 'Q-0001', kind: 'research', state: '', doc: '', title: 'Uma pesquisa', snippet: '' },
  { entity_id: 'W-0001', kind: 'work', state: '', doc: '', title: 'Sem rota', snippet: '' },
]

const current: SearchHit[] = [
  { entity_id: 'N-0007', kind: 'note', state: 'active', doc: 'doc', title: 'Nota vigente', snippet: 'vale' },
]

const inForce = (id: string): SearchHit => ({ ...current[0], entity_id: id, title: `Nota ${id}` })
const fullGroup = ['N-0001', 'N-0002', 'N-0003', 'N-0004', 'N-0005'].map(inForce)

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  search: vi.fn(async (q: string) =>
    q === 'vale'
      ? { current, results: [...hits, ...current] }
      : q === 'outbox'
        ? { current: [], results: [], ideas: { ids: ['I-0004', 'I-0001'], total: 7, command: 'cerne show I-0004' } }
      : q === 'cheio'
        ? { current: fullGroup, results: [inForce('N-0002'), ...hits, inForce('N-0005')] }
        : q === 'so-grupo'
        ? { current, results: current }
        : q === 'fraco'
        ? { current: [...current, ...hits], results: hits, weak_in_force: true }
        : q === 'sem-vigor'
        ? { current: [], results: hits, nothing_in_force: true }
        : q === 'timezone'
      ? { results: routeHits.slice(0, 1), swaps: [{ from: 'timezone', to: 'Fuso horário', note: 'N-0009' }] }
      : { results: q === 'rotas' ? routeHits : hits },
  ),
}))

beforeEach(() => vi.mocked(search).mockClear())
afterEach(cleanup)

describe('Search — termo vindo da rota (F-0196 C9)', () => {
  it('busca na montagem quando recebe initialQuery, sem submit', async () => {
    render(<Search initialQuery="badge" />)

    await waitFor(() => expect(search).toHaveBeenCalledWith('badge'))
    expect(await screen.findByText('F-0195')).toBeInTheDocument()
    expect(screen.getByRole('textbox')).toHaveValue('badge')
  })

  // Regressão: a página continua inerte até o submit quando aberta direto.
  it('não dispara busca alguma na montagem sem a prop', async () => {
    render(<Search />)
    await waitFor(() => expect(screen.getByRole('textbox')).toBeInTheDocument())
    expect(search).not.toHaveBeenCalled()
  })
})

// F-0549 crit. 6
describe('Search — uma tabela de rotas', () => {
  it('leva nota, runbook e pesquisa a página certa; id sem página vira texto', async () => {
    render(<Search initialQuery="rotas" />)
    expect((await screen.findByText('N-0001')).closest('a')).toHaveAttribute('href', '#/n/N-0001')
    expect(screen.getByText('RB-0001').closest('a')).toHaveAttribute('href', '#/rb/RB-0001')
    expect(screen.getByText('Q-0001').closest('a')).toHaveAttribute('href', '#/q/Q-0001')
    expect(screen.getByText('pesquisa')).toBeInTheDocument()
    expect(screen.getByText('W-0001').closest('a')).toBeNull()
  })
})

// F-0603 crit. 2, 7: a tela diz qual troca do glossário a busca fez e por qual
// nota, nos dois dicionários.
describe('Search — troca do glossário', () => {
  it('mostra a troca com a nota como link', async () => {
    render(<Search initialQuery="timezone" />)
    const line = await screen.findByText(/no lugar de "timezone"/)
    expect(line).toHaveTextContent('Buscou também por "Fuso horário" no lugar de "timezone"')
    expect(screen.getByRole('link', { name: 'N-0009' })).toHaveAttribute('href', '#/n/N-0009')
  })

  it('sem troca, nenhuma linha', async () => {
    render(<Search initialQuery="badge" />)
    await screen.findByText('F-0195')
    expect(screen.queryByText(/no lugar de/)).toBeNull()
  })
})

// F-0720 crit. 9: o grupo do que vale hoje vem antes da lista, com título nos
// dois idiomas, e a lista não repete a entidade dele.
describe('Search — o grupo do que vale hoje', () => {
  afterEach(() => localStorage.clear())

  it.each([
    ['pt-BR', 'Vale hoje', 'Outros resultados'],
    ['en', 'In force now', 'Other results'],
  ])('%s: grupo com título antes da lista, sem repetir', async (lang, group, others) => {
    localStorage.setItem('cerne-lang', lang)
    render(
      <I18nProvider>
        <Search initialQuery="vale" />
      </I18nProvider>,
    )
    await screen.findByText('F-0195')
    expect(screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)).toEqual([group, others])
    expect(screen.getAllByText('N-0007')).toHaveLength(1)
    const rows = screen.getAllByRole('link').map((a) => a.textContent)
    // O selo diz o tipo no idioma da tela, sem o "doc" interno.
    expect(rows[0]).toBe(`N-0007${lang === 'en' ? 'note' : 'nota'}Nota vigente`)
    expect(screen.getByText('vale')).toBeInTheDocument()
    expect(screen.getByText('trecho')).toBeInTheDocument()
  })

  it('só o grupo: sem título de lista e sem "nada encontrado"', async () => {
    render(<Search initialQuery="so-grupo" />)
    await screen.findByText('N-0007')
    expect(screen.getAllByRole('heading', { level: 2 })).toHaveLength(1)
    expect(screen.queryByText('Nada encontrado.')).toBeNull()
  })

  // Um servidor antigo não manda o campo: a tela continua como antes.
  it('sem o campo current, nenhum título', async () => {
    render(<Search initialQuery="badge" />)
    await screen.findByText('F-0195')
    expect(screen.queryByRole('heading', { level: 2 })).toBeNull()
  })
})

// F-0742 crit. 4, 12: sem nada em vigor, a tela diz isso no lugar do grupo e
// intitula o resto, nos dois idiomas.
describe('Search — nada em vigor', () => {
  afterEach(() => localStorage.clear())

  it.each([
    ['pt-BR', 'Nada em vigor cobre esta busca.', 'Outros resultados'],
    ['en', 'Nothing in force covers this search.', 'Other results'],
  ])('%s', async (lang, line, others) => {
    localStorage.setItem('cerne-lang', lang)
    render(
      <I18nProvider>
        <Search initialQuery="sem-vigor" />
      </I18nProvider>,
    )
    await screen.findByText('F-0195')
    expect(screen.getByText(line)).toBeInTheDocument()
    expect(screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)).toEqual([others])
  })

  it('com resposta em vigor, nenhuma frase', async () => {
    render(<Search initialQuery="vale" />)
    await screen.findByText('N-0007')
    expect(screen.queryByText('Nada em vigor cobre esta busca.')).toBeNull()
  })
})

// F-0756 crit. 1, 2, 3, 5: três itens em vigor, a lista e o resto do grupo.
describe('Search — grupo em vigor com mais de três itens', () => {
  afterEach(() => localStorage.clear())

  it.each([
    ['pt-BR', ['Vale hoje', 'Outros resultados', 'Também vale hoje']],
    ['en', ['In force now', 'Other results', 'Also in force']],
  ])('%s: divide o grupo em volta da lista, sem repetir nem sumir', async (lang, titles) => {
    localStorage.setItem('cerne-lang', lang)
    render(
      <I18nProvider>
        <Search initialQuery="cheio" />
      </I18nProvider>,
    )
    await screen.findByText('F-0195')
    const parts = screen.getAllByRole('heading', { level: 2 })
    expect(parts.map((h) => h.textContent)).toEqual(titles)
    expect(
      parts.map((h) => Array.from(h.parentElement!.querySelectorAll('.card-id'), (e) => e.textContent)),
    ).toEqual([['N-0001', 'N-0002', 'N-0003'], ['F-0195', 'N-0005'], ['N-0004']])
  })
})

// F-0750 crit. 4, 9: o grupo que mal toca a busca vem depois dos outros
// resultados, com o aviso, e nenhum item aparece duas vezes nem some.
describe('Search — grupo em vigor fraco', () => {
  it('põe os outros resultados antes, e o aviso no topo', async () => {
    render(<Search initialQuery="fraco" />)
    const warning = await screen.findByText(/Nada em vigor cobre a maior parte desta busca/)
    const [others, loose] = screen.getAllByRole('heading', { level: 2 })
    expect(others).toHaveTextContent('Outros resultados')
    expect(loose).toHaveTextContent('Vale hoje, com relação fraca')
    expect(warning.compareDocumentPosition(others) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(others.parentElement).toHaveTextContent('F-0195')
    expect(loose.parentElement).toHaveTextContent('N-0007')
    expect(screen.getAllByText('F-0195')).toHaveLength(1)
  })

  it('sem o aviso, o grupo segue abrindo a resposta', async () => {
    render(<Search initialQuery="vale" />)
    await screen.findByText('N-0007')
    expect(screen.getAllByRole('heading', { level: 2 })[0]).toHaveTextContent('Vale hoje')
    expect(screen.queryByText(/maior parte desta busca/)).toBeNull()
  })
})

// F-0809 crit. 8: the ideas on the subject are announced, not listed as results.
describe('Search — ideias sobre o assunto (F-0809)', () => {
  it.each([
    ['pt-BR', 'Ideias sobre este assunto, ainda não avaliadas:', 'e mais 5'],
    ['en', 'Ideas on this subject, not checked yet:', 'and 5 more'],
  ])('%s: avisa com os ids, cada um abrindo a tela Ideias', async (lang, text, more) => {
    localStorage.setItem('cerne-lang', lang)
    render(
      <I18nProvider>
        <Search initialQuery="outbox" />
      </I18nProvider>,
    )
    const notice = (await screen.findByText(text, { exact: false })).closest('p')!
    expect(notice).toContainElement(screen.getByRole('link', { name: more }))
    expect(screen.getByRole('link', { name: more })).toHaveAttribute('href', '#/ideas')
    expect(screen.getByRole('link', { name: 'I-0004' })).toHaveAttribute('href', '#/ideas?search=I-0004')
    expect(screen.getByRole('link', { name: 'I-0001' })).toHaveAttribute('href', '#/ideas?search=I-0001')
    expect(screen.queryByRole('list')).toBeNull()
    localStorage.clear()
  })

  it('sem ideia parecida, nenhum aviso', async () => {
    render(<Search initialQuery="badge" />)
    await screen.findByText('Badge de esclarecimento')
    expect(screen.queryByText(/ainda não avaliadas/)).toBeNull()
  })
})
