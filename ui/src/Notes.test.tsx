import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { I18nProvider } from './i18n'
import Notes, { NoteDetail } from './Notes'
import { DreamQueueProvider } from './dreamQueue'
import type { DreamProposal, Note, NoteDetail as NoteDetailData, StateResponse } from './api'
import { fetchDreamProposals, fetchHarvest, fetchNote, fetchState, harvestLeave, harvestTake, mergeNotes, saveNoteForbid } from './api'
import { queueOf } from './testDreamQueue'

const note: Note = {
  id: 'N-0001',
  title: 'Nota viva',
  state: 'active',
  created_at: '2026-07-25T00:00:00Z',
  updated_at: '2026-07-25T00:00:00Z',
}

const state: StateResponse = {
  project: { name: 'Projeto Demo', modules: [] },
  features: [],
  decisions: [],
  references: [],
  runbooks: [],
  notes: [note],
}

const detail: NoteDetailData = { note, doc: 'Corpo da nota.', errata: '' }

const harvested = vi.hoisted(() => ({ done: false }))

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchState: vi.fn(async () => state),
  fetchDreamProposals: vi.fn(async () => ({ proposals: [], accepted: 0, rejected: 0 })),
  fetchNote: vi.fn(async () => detail),
  fetchGraph: vi.fn(async () => ({ nodes: [], edges: [] })),
  saveNoteForbid: vi.fn(async () => ({ ok: true })),
  fetchHarvest: vi.fn(async () => ({
    dir: '/mem',
    items: [
      // after a take the server lists the item as harvested, with the note id
      { file: 'gitea.md', type: 'project', title: 'Token do Gitea', body: 'Escopo repository.', verdict: 'propose', ...(harvested.done ? { state: 'harvested', note: 'N-0002' } : {}), closest: [{ ID: 'N-0009', State: 'active', Title: 'Escopo do token', Gist: 'use repository.' }] },
      { file: 'me.md', type: 'user', title: 'Quem sou', body: 'Gosto de respostas curtas.', verdict: 'local', reason: 'type user is personal' },
      { file: 'home.md', type: 'project', title: 'Caminho', body: 'veja /Users/zed/x', verdict: 'machine', machine_line: 'veja /Users/zed/x' },
      { file: 'dup.md', type: 'project', title: 'Ordem de deploy', body: 'migre antes', verdict: 'similar', reason: 'shares the subject of N-0001: compare; --leave; --take --force (plus --title)', similar: [{ ID: 'N-0001', State: 'active', Title: 'Run schema migrations', Gist: 'migrate before restart.' }] },
      { file: 'key.md', type: 'project', title: 'Chave', body: 'password: ****', verdict: 'secret', reason: 'may contain a secret', secret_line: 'password: ****' },
    ],
  })),
  harvestTake: vi.fn(async () => {
    harvested.done = true
    return { ok: true, id: 'N-0002' }
  }),
  harvestLeave: vi.fn(async () => ({ ok: true })),
  mergeNotes: vi.fn(),
}))

// Versão ao vivo controlável (F-0300): a tela re-busca quando ela muda.
const live = vi.hoisted(() => ({ version: 0 }))
const dream = vi.hoisted(() => ({ on: true }))
vi.mock('./live', () => ({ useLiveVersion: () => live.version, useProjects: () => ({ activePid: 'a', projects: [{ pid: 'a', dream: dream.on }] }) }))

beforeEach(() => {
  cleanup()
  live.version = 0
  harvested.done = false
})

// F-0300: uma atualização que falha não apaga a tela — vira aviso com
// "Tentar de novo"; sem conteúdo ainda, a página de erro oferece o mesmo botão.
describe('Notes — falha de carga (F-0300)', () => {
  it('mantém a lista e mostra o aviso quando a re-busca ao vivo falha', async () => {
    const { rerender } = render(<Notes />)
    expect(await screen.findByText('Nota viva')).toBeInTheDocument()

    vi.mocked(fetchState).mockRejectedValueOnce(new Error('HTTP 502'))
    live.version = 1
    rerender(<Notes />)
    const notice = await screen.findByRole('status')
    expect(notice).toHaveTextContent('Não foi possível atualizar: HTTP 502')
    expect(screen.getByText('Nota viva')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull())
    expect(screen.getByText('Nota viva')).toBeInTheDocument()
  })

  it('oferece "Tentar de novo" na página de erro da primeira carga da lista', async () => {
    vi.mocked(fetchState).mockRejectedValueOnce(new Error('offline'))
    render(<Notes />)
    expect(await screen.findByText('Erro ao carregar notas: offline')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    expect(await screen.findByText('Nota viva')).toBeInTheDocument()
  })
})

describe('NoteDetail — falha de carga (F-0300)', () => {
  it('mantém a nota e mostra o aviso quando a re-busca ao vivo falha', async () => {
    const { rerender } = render(<NoteDetail id="N-0001" />)
    expect(await screen.findByText('Corpo da nota.')).toBeInTheDocument()

    vi.mocked(fetchNote).mockRejectedValueOnce(new Error('HTTP 502'))
    live.version = 1
    rerender(<NoteDetail id="N-0001" />)
    const notice = await screen.findByRole('status')
    expect(notice).toHaveTextContent('Não foi possível atualizar: HTTP 502')
    expect(screen.getByText('Corpo da nota.')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull())
    expect(screen.getByText('Corpo da nota.')).toBeInTheDocument()
  })

  it('oferece "Tentar de novo" na página de erro da primeira carga da nota', async () => {
    vi.mocked(fetchNote).mockRejectedValueOnce(new Error('offline'))
    render(<NoteDetail id="N-0001" />)
    expect(await screen.findByText('Erro ao carregar a nota: offline')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    expect(await screen.findByText('Corpo da nota.')).toBeInTheDocument()
  })
})

// F-0550 crit. 14: a glossary note shows its forbidden words and edits them
// through PUT /notes/{id}/forbid; the server's refusal stays on screen.
describe('NoteDetail — palavras proibidas do glossário (F-0550)', () => {
  const glossary: Note = { ...note, title: 'Cobrança', components: ['glossary'], forbid: ['boleto', 'fatura'] }

  it('F-0550 crit. 14: mostra as palavras e salva a lista editada', async () => {
    vi.mocked(fetchNote).mockResolvedValue({ ...detail, note: glossary })
    render(<NoteDetail id="N-0001" />)
    expect(await screen.findByText('boleto')).toBeInTheDocument()
    expect(screen.getByText('fatura')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Remover boleto' }))
    expect(screen.queryByText('boleto')).toBeNull()
    fireEvent.change(screen.getByRole('textbox', { name: 'Nova palavra proibida' }), { target: { value: 'duplicata' } })
    fireEvent.click(screen.getByRole('button', { name: 'Incluir' }))
    expect(screen.getByText('duplicata')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Salvar palavras' }))
    await waitFor(() => expect(saveNoteForbid).toHaveBeenCalledWith('N-0001', ['fatura', 'duplicata']))
  })

  it('F-0550 crit. 14: o erro do servidor aparece na tela', async () => {
    vi.mocked(fetchNote).mockResolvedValue({ ...detail, note: glossary })
    vi.mocked(saveNoteForbid).mockResolvedValueOnce({ ok: false, error: 'forbidden word too short: "pix"' })
    render(<NoteDetail id="N-0001" />)
    await screen.findByText('boleto')
    fireEvent.click(screen.getByRole('button', { name: 'Remover boleto' }))
    fireEvent.click(screen.getByRole('button', { name: 'Salvar palavras' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('forbidden word too short: "pix"')
  })

  it('F-0550 crit. 14: Incluir fica desabilitado sem texto ou com palavra repetida; Salvar, sem mudança', async () => {
    vi.mocked(fetchNote).mockResolvedValue({ ...detail, note: glossary })
    render(<NoteDetail id="N-0001" />)
    await screen.findByText('boleto')
    const add = screen.getByRole('button', { name: 'Incluir' })
    const save = screen.getByRole('button', { name: 'Salvar palavras' })
    const input = screen.getByRole('textbox', { name: 'Nova palavra proibida' })
    expect(add).toBeDisabled()
    expect(save).toBeDisabled()
    fireEvent.change(input, { target: { value: 'BOLETO' } })
    expect(add).toBeDisabled()
    fireEvent.change(input, { target: { value: 'duplicata' } })
    expect(add).toBeEnabled()
    expect(save).toBeEnabled()
  })

  it('F-0550 crit. 14: Salvar inclui a palavra digitada e ainda não incluída', async () => {
    vi.mocked(fetchNote).mockResolvedValue({ ...detail, note: glossary })
    render(<NoteDetail id="N-0001" />)
    await screen.findByText('boleto')
    fireEvent.change(screen.getByRole('textbox', { name: 'Nova palavra proibida' }), { target: { value: ' duplicata ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar palavras' }))
    await waitFor(() => expect(saveNoteForbid).toHaveBeenCalledWith('N-0001', ['boleto', 'fatura', 'duplicata']))
  })

  it('F-0550 crit. 14: nota glossary substituída mostra as palavras só para leitura', async () => {
    vi.mocked(fetchNote).mockResolvedValue({ ...detail, note: { ...glossary, state: 'superseded' } })
    render(<NoteDetail id="N-0001" />)
    expect(await screen.findByText('boleto')).toBeInTheDocument()
    expect(screen.getByText('Palavras proibidas')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Remover boleto' })).toBeNull()
    expect(screen.queryByRole('textbox', { name: 'Nova palavra proibida' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Salvar palavras' })).toBeNull()
  })

  // F-0734 crit. 5
  it('uma nota que virou runbook leva ao runbook', async () => {
    vi.mocked(fetchNote).mockResolvedValue({ ...detail, note: { ...detail.note, state: 'superseded', superseded_by: 'RB-0007' } })
    render(<NoteDetail id="N-0001" />)
    expect(await screen.findByRole('link', { name: /RB-0007/ })).toHaveAttribute('href', '#/rb/RB-0007')
  })

  it('F-0550 crit. 14: nota sem glossary não mostra o bloco', async () => {
    vi.mocked(fetchNote).mockResolvedValue(detail)
    render(<NoteDetail id="N-0001" />)
    expect(await screen.findByText('Corpo da nota.')).toBeInTheDocument()
    expect(screen.queryByText('Palavras proibidas')).toBeNull()
  })
})

// F-0572 crit. 5 (E-0009 crit. 2): the tab shows each note's deliveries and last delivery, and
// sorts by them.
describe('Notes — entregas (F-0572)', () => {
  it('mostra entregas e última entrega e ordena por elas', async () => {
    const mk = (id: string, title: string): Note => ({ ...note, id, title })
    vi.mocked(fetchState).mockResolvedValue({
      ...state,
      notes: [mk('N-0001', 'Quieta'), mk('N-0002', 'Frequente'), mk('N-0003', 'Recente')],
      note_deliveries: {
        'N-0002': { deliveries: 5, last_delivery: '2026-12-01T10:00:00Z' },
        'N-0003': { deliveries: 1, last_delivery: '2026-12-05T10:00:00Z' },
      },
    })
    render(<Notes />)
    expect(await screen.findByText('Frequente')).toBeInTheDocument()
    expect(screen.getByText('5 entregas')).toBeInTheDocument()
    expect(screen.getByText('1 entrega')).toBeInTheDocument()
    expect(screen.getByText('0 entregas')).toBeInTheDocument()
    const titles = () => screen.getAllByRole('link').map((a) => a.textContent ?? '')
    expect(titles()[0]).toContain('Quieta') // default: as listed
    fireEvent.change(screen.getByLabelText('Ordenar'), { target: { value: 'deliveries' } })
    expect(titles()[0]).toContain('Frequente')
    fireEvent.change(screen.getByLabelText('Ordenar'), { target: { value: 'last' } })
    expect(titles()[0]).toContain('Recente')
  })

  // F-0573 crit. 4: the filter lists the notes the lint warning names.
  it('F-0573 crit. 4: filtra as notas sem entrega na janela', async () => {
    const mk = (id: string, title: string): Note => ({ ...note, id, title })
    vi.mocked(fetchState).mockResolvedValue({
      ...state,
      notes: [mk('N-0001', 'Esquecida'), mk('N-0002', 'Entregue')],
      undelivered_notes: ['N-0001'],
    })
    render(<Notes />)
    expect(await screen.findByText('Entregue')).toBeInTheDocument()
    fireEvent.click(screen.getByLabelText('Sem entrega na janela'))
    expect(screen.queryByText('Entregue')).toBeNull()
    expect(screen.getByText('Esquecida')).toBeInTheDocument()
  })
})

// F-0622 crit. 5: the Notes tab marks the notes an agent wrote that no person
// kept and offers the filter for them.
describe('Notes — não conferidas (F-0622)', () => {
  it('F-0622 crit. 5: marca na lista e filtra só as não conferidas', async () => {
    const mk = (id: string, title: string): Note => ({ ...note, id, title })
    vi.mocked(fetchState).mockResolvedValue({
      ...state,
      notes: [mk('N-0001', 'De agente'), mk('N-0002', 'De pessoa')],
      unreviewed_notes: ['N-0001'],
    })
    render(<Notes />)
    expect(await screen.findByText('De pessoa')).toBeInTheDocument()
    expect(screen.getAllByText('Não conferida')).toHaveLength(1)
    fireEvent.click(screen.getByLabelText('Só as não conferidas'))
    expect(screen.queryByText('De pessoa')).toBeNull()
    expect(screen.getByText('De agente')).toBeInTheDocument()
  })

  it('F-0622 crit. 5: o detalhe marca a nota não conferida', async () => {
    vi.mocked(fetchNote).mockResolvedValueOnce({ ...detail, unreviewed: true })
    render(<NoteDetail id="N-0001" />)
    expect(await screen.findByText('Não conferida')).toBeInTheDocument()
  })
})

// F-0590 crit. 7: the usage screen links to #/notes?undelivered, which opens
// the tab with that filter on.
describe('Notes opened from the usage screen (F-0590)', () => {
  it('F-0590 crit. 7: opens with the undelivered filter on', async () => {
    const mk = (id: string, title: string): Note => ({ ...note, id, title })
    vi.mocked(fetchState).mockResolvedValue({
      ...state,
      notes: [mk('N-0001', 'Esquecida'), mk('N-0002', 'Entregue')],
      undelivered_notes: ['N-0001'],
    })
    render(<Notes undelivered />)
    expect(await screen.findByText('Esquecida')).toBeInTheDocument()
    expect(screen.queryByText('Entregue')).toBeNull()
    expect(screen.getByLabelText('Sem entrega na janela')).toBeChecked()
  })
})

// F-0576 crit. 8: a aba Notas colhe da memória local, item a item.
describe('Notes — colher da memória local (F-0576)', () => {
  it('lista os itens com o corpo; só o proposto tem botões', async () => {
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Colher da memória local' }))
    expect(await screen.findByText('Escopo repository.')).toBeInTheDocument()
    expect(screen.getByText('Gosto de respostas curtas.')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: 'Registrar como nota' })).toHaveLength(1)
    expect(screen.getAllByRole('button', { name: 'Deixar local' })).toHaveLength(2) // the proposed item and the similar one
    expect(screen.getByText('veja /Users/zed/x', { selector: '.harvest-excerpt' })).toBeInTheDocument()
    expect(screen.getByText('Pasta lida: /mem')).toBeInTheDocument()
    expect(screen.getByText('Parecido com uma nota ativa')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'N-0001' })).toHaveAttribute('href', '#/n/N-0001')
    expect(screen.getByText('Run schema migrations - migrate before restart.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Registrar mesmo assim' })).toBeInTheDocument()
    expect(screen.queryByText(/--/)).toBeNull() // no command-line flags on the screen
    expect(screen.queryByText(/\.\./)).toBeNull() // no double period after a gist ending in "."
    expect(screen.getAllByText(/complemente a nota com uma errata/)).toHaveLength(1) // the guidance once
    expect(screen.getByText('Pode conter segredo')).toBeInTheDocument()
    expect(screen.getByText('password: ****', { selector: '.harvest-excerpt' })).toBeInTheDocument()
  })

  it('F-0576 crit. 8: a razão de cada veredito sai na língua da tela, sem o texto em inglês do servidor', async () => {
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Colher da memória local' }))
    await screen.findByText('Escopo repository.')
    expect(screen.getByText(/tipo pessoal ou sem tipo conhecido/)).toBeInTheDocument()
    expect(screen.getByText(/Cita um caminho desta máquina/)).toBeInTheDocument()
    expect(screen.getByText(/Pode conter um segredo/)).toBeInTheDocument()
    expect(screen.queryByText(/is personal/)).toBeNull()
    expect(screen.queryByText('may contain a secret')).toBeNull()
  })

  it('registra com o título editado e as tags', async () => {
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Colher da memória local' }))
    const title = (await screen.findAllByLabelText('Título da nota'))[0] // the proposed item comes first
    expect(screen.getAllByText('Título da nota')[0]).toBeVisible() // a visible label, not only an aria-label
    fireEvent.change(title, { target: { value: 'Escopo do token' } })
    fireEvent.change(screen.getAllByLabelText('Faceta')[0], { target: { value: 'infra' } })
    fireEvent.change(screen.getAllByLabelText('Componentes')[0], { target: { value: 'gitea, kpack' } })
    fireEvent.click(screen.getByRole('button', { name: 'Registrar como nota' }))
    await waitFor(() =>
      expect(harvestTake).toHaveBeenCalledWith({
        file: 'gitea.md',
        title: 'Escopo do token',
        facets: ['infra'],
        components: ['gitea', 'kpack'],
      }),
    )
    // the reload after the take lists the item as harvested: its row has no buttons
    expect(await screen.findByText('Colhido (N-0002)')).toBeInTheDocument()
    const row = screen.getByText('gitea.md').closest('li') as HTMLElement
    expect(within(row).queryAllByRole('button')).toHaveLength(0)
    expect(screen.queryByRole('button', { name: 'Registrar como nota' })).toBeNull()
  })

  it('mostra a nota criada com o aviso quando a colheita não foi lembrada', async () => {
    vi.mocked(harvestTake).mockResolvedValueOnce({ ok: true, id: 'N-0007', warning: 'N-0007 created but not remembered' })
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Colher da memória local' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Registrar como nota' }))
    expect(await screen.findByText('Registrada como N-0007')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('N-0007 created but not remembered')
  })

  it('F-0576 crit. 8: faceta é uma lista do conjunto fechado; selo Proposto; notas mais próximas', async () => {
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Colher da memória local' }))
    const facet = (await screen.findAllByLabelText('Faceta'))[0]
    expect(Array.from((facet as HTMLSelectElement).options).map((o) => o.value)).toEqual(['', 'code', 'data', 'infra', 'process', 'auth'])
    expect(screen.getByText('Proposto')).toBeInTheDocument()
    expect(screen.getByText(/Notas mais próximas/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'N-0009' })).toHaveAttribute('href', '#/n/N-0009')
  })

  it('F-0576 crit. 8: registrar mesmo assim envia force', async () => {
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Colher da memória local' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Registrar mesmo assim' }))
    await waitFor(() => expect(harvestTake).toHaveBeenCalledWith(expect.objectContaining({ file: 'dup.md', force: true })))
  })

  it('mostra a recusa no item, sem sumir com ele', async () => {
    vi.mocked(harvestTake).mockResolvedValueOnce({ ok: false, error: 'uma nota parecida já existe' })
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Colher da memória local' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Registrar como nota' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('uma nota parecida já existe')
    expect(screen.getByRole('button', { name: 'Registrar como nota' })).toBeInTheDocument()
  })

  it('deixar local grava a escolha', async () => {
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Colher da memória local' }))
    fireEvent.click((await screen.findAllByRole('button', { name: 'Deixar local' }))[0])
    await waitFor(() => expect(harvestLeave).toHaveBeenCalledWith('gitea.md'))
  })

  it('mostra o erro de uma pasta de memória ausente', async () => {
    vi.mocked(fetchHarvest).mockRejectedValueOnce(new Error('no agent memory folder found'))
    render(<Notes />)
    fireEvent.click(await screen.findByRole('button', { name: 'Colher da memória local' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('no agent memory folder found')
  })
})

// F-0574 crit. 6: marcar duas notas ativas, Fundir, editor com os corpos e as
// tags herdadas; confirmar cria a nota e mostra o id; a recusa fica no editor.
describe('Notes — Fundir (F-0574)', () => {
  const other: Note = { ...note, id: 'N-0002', title: 'Outra nota viva', facets: ['process'], components: ['gates'] }
  beforeEach(() => {
    vi.mocked(fetchState).mockResolvedValue({ ...state, notes: [note, other] })
    vi.mocked(fetchNote).mockImplementation(async (id: string) => ({
      ...detail,
      note: id === 'N-0001' ? note : other,
      doc: `---\ncerne_id: ${id}\n---\n\nCorpo de ${id}.`,
    }))
  })

  it('F-0574 crit. 6: abre o editor com os corpos e as tags, e mostra a recusa sem fechar', async () => {
    vi.mocked(mergeNotes).mockResolvedValueOnce({ ok: false, error: 'a similar note exists' })
    vi.mocked(mergeNotes).mockRejectedValueOnce(new Error('Failed to fetch'))
    vi.mocked(mergeNotes).mockResolvedValueOnce({ ok: true, note: { ...note, id: 'N-0003' } })
    render(<Notes />)
    await screen.findByText('Nota viva')
    expect(screen.queryByRole('button', { name: /^Fundir/ })).toBeNull()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Marcar N-0001 para fundir' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Marcar N-0002 para fundir' }))
    fireEvent.click(screen.getByRole('button', { name: 'Fundir (2)' }))
    const body = await screen.findByRole('textbox', { name: 'Corpo da nota nova' })
    await waitFor(() => expect((body as HTMLTextAreaElement).value).toContain('Corpo de N-0002.'))
    expect((body as HTMLTextAreaElement).value).toContain('Corpo de N-0001.')
    expect((body as HTMLTextAreaElement).value).not.toContain('cerne_id') // the stored frontmatter is not body
    expect(screen.getByText(/Tags que a nota nova herda: process, gates/)).toBeInTheDocument()
    // the selection is frozen while the editor is open, so the body typed is never refetched over
    expect(screen.getByRole('checkbox', { name: 'Marcar N-0001 para fundir' })).toBeDisabled()

    fireEvent.change(screen.getByRole('textbox', { name: 'Título da nota nova' }), { target: { value: 'Fundida' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Motivo da fusão' }), { target: { value: 'mesmo assunto' } })
    fireEvent.click(screen.getByRole('button', { name: 'Fundir notas' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('a similar note exists')
    expect(mergeNotes).toHaveBeenCalledWith(['N-0001', 'N-0002'], 'Fundida', expect.stringContaining('Corpo de N-0001.'), 'mesmo assunto')

    // a network failure shows in the editor and leaves the button usable
    fireEvent.click(screen.getByRole('button', { name: 'Fundir notas' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Failed to fetch')
    await waitFor(() => expect(screen.getByRole('button', { name: 'Fundir notas' })).toBeEnabled())

    fireEvent.click(screen.getByRole('button', { name: 'Fundir notas' }))
    expect(await screen.findByText('Nota N-0003 criada.')).toBeInTheDocument()
  })
})

// F-0578 crit. 3: the page shows the review line and the review action.
describe('NoteDetail — conferência (F-0578)', () => {
  it('mostra "Nunca conferida" com a ação, e a data e quem depois da conferência', async () => {
    const { rerender } = render(<NoteDetail id="N-0001" />)
    expect(await screen.findByText('Nunca conferida')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Marcar como conferida' })).toBeInTheDocument()

    const cur = await vi.mocked(fetchNote).getMockImplementation()!('N-0001')
    const key = Object.keys(cur)[0] as keyof typeof cur
    vi.mocked(fetchNote).mockResolvedValue({
      ...cur,
      [key]: { ...(cur[key] as object), review: { at: '2026-12-05T10:00:00Z', by: 'agent:m-1', agent: true, content_hash: 'x' } },
    } as never)
    live.version = 1
    rerender(<NoteDetail id="N-0001" />)
    expect(await screen.findByText('Conferida em 2026-12-05 por agente (agent:m-1)')).toBeInTheDocument()
  })
})

describe('the Dreaming button (F-0723)', () => {
  const ui = <I18nProvider><DreamQueueProvider><Notes /></DreamQueueProvider></I18nProvider>

  // F-0723 crit. 11
  it('carries the sign and the count while proposals wait, and no proposal shows on the page', async () => {
    const p = { n: 1, kind: 'new', scope: 'project', text: 'Run go test.', reason: '', count: 3, sessions: [], excerpts: [], current: '' } as DreamProposal
    vi.mocked(fetchDreamProposals).mockResolvedValueOnce(queueOf([p, { ...p, n: 2 }]))
    render(ui)
    const link = await screen.findByRole('link', { name: /^Dreaming.*2 dreaming proposals to decide$/ })
    expect(link).toHaveAttribute('href', '#/notes/dreaming')
    expect(link.querySelector('.pending-sign')).not.toBeNull()
    expect(screen.queryByText('Run go test.')).not.toBeInTheDocument()
  })

  // F-0723 crit. 8, F-0723 crit. 11
  it('is only its name with nothing open, or when the route is not there', async () => {
    vi.mocked(fetchDreamProposals).mockRejectedValueOnce(new Error('HTTP 404'))
    render(ui)
    const link = await screen.findByRole('link', { name: 'Dreaming' })
    expect(link.querySelector('.pending-sign')).toBeNull()
    expect(screen.queryByText(/404/)).not.toBeInTheDocument()
  })

  // F-0723 crit. 19
  it('is not there with the dream off', async () => {
    dream.on = false
    render(ui)
    expect(await screen.findByRole('heading', { level: 1 })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Dreaming/ })).not.toBeInTheDocument()
    dream.on = true
  })
})
