import { readFileSync } from 'node:fs'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import WarRoom, { WarRoomDetail } from './WarRoom'
import { I18nProvider } from './i18n'
import { LiveProvider, useProjects } from './live'
import { DraftChangedError, fetchProjects, HTTPError, type FacilitationItem, type Minutes, type ProjectInfo, type Room, type RoomMessage, type RoomSession } from './api'
import { yieldingClock } from './yieldingClock'

// B-0134: every test here runs on a clock that makes React's Scheduler yield.
yieldingClock()

const fetchRooms = vi.fn<() => Promise<Room[]>>()
const joinRoom = vi.fn<(id: string, nick: string, bio: string) => Promise<{ room: Room; session: RoomSession }>>()
const sayRoom = vi.fn<(id: string, sessionID: string, body: string) => Promise<RoomMessage>>()
const resumeRoomSession = vi.fn<(id: string, sessionID: string) => Promise<RoomSession>>()
const leaveRoom = vi.fn<(id: string, sessionID: string) => Promise<Room>>()
const readRoomMessages = vi.fn<
  (id: string, since: number, follow: boolean, signal?: AbortSignal, sessionID?: string) => Promise<RoomMessage[]>
>()
const postRoomOpen = vi.fn<(topic: string) => Promise<{ room: Room; facilitator_id: string }>>()
const postRoomClose = vi.fn<(id: string, facilitatorId: string, minutes: Minutes | string, allow?: boolean) => Promise<Room>>()
const postRoomFacilitatorHandoff = vi.fn<(id: string, facilitatorId: string) => Promise<string>>()
const fetchRoomPending = vi.fn<(id: string, facilitatorId: string) => Promise<FacilitationItem[]>>()
const postRoomResolveItem =
  vi.fn<(id: string, facilitatorId: string, itemId: string, result: string) => Promise<FacilitationItem>>()

vi.mock('./api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./api')>()),
  fetchRooms: () => fetchRooms(),
  joinRoom: (id: string, nick: string, bio: string) => joinRoom(id, nick, bio),
  sayRoom: (id: string, sessionID: string, body: string) => sayRoom(id, sessionID, body),
  resumeRoomSession: (id: string, sessionID: string) => resumeRoomSession(id, sessionID),
  leaveRoom: (id: string, sessionID: string) => leaveRoom(id, sessionID),
  readRoomMessages: (id: string, since: number, follow: boolean, signal?: AbortSignal, sessionID?: string) =>
    readRoomMessages(id, since, follow, signal, sessionID),
  postRoomOpen: (topic: string) => postRoomOpen(topic),
  postRoomClose: (id: string, facilitatorId: string, minutes: Minutes | string, allow?: boolean) =>
    postRoomClose(id, facilitatorId, minutes, allow),
  postRoomFacilitatorHandoff: (id: string, facilitatorId: string) => postRoomFacilitatorHandoff(id, facilitatorId),
  fetchRoomPending: (id: string, facilitatorId: string) => fetchRoomPending(id, facilitatorId),
  postRoomResolveItem: (id: string, facilitatorId: string, itemId: string, result: string) =>
    postRoomResolveItem(id, facilitatorId, itemId, result),
  fetchProjects: vi.fn(),
  setApiProject: vi.fn(),
  subscribeLive: vi.fn(() => () => {}),
}))

const room = (over: Partial<Room> = {}): Room => ({
  id: 'R1',
  topic: 'Como resolver a fila de deliberação',
  opened_at: '2026-08-06T00:00:00Z',
  participants: [],
  ...over,
})

const session = (over: Partial<RoomSession> = {}): RoomSession => ({
  session_id: 'cafebabecafebabecafebabecafebabe',
  room_id: 'R1',
  nick: 'ana',
  joined_at: '2026-08-06T00:00:01Z',
  last_seq: 2,
  ...over,
})

// chave usada pelo componente (pid vazio nos testes)
const SESSION_KEY = 'warroom-session--R1'

beforeEach(() => {
  cleanup()
  fetchRooms.mockReset()
  joinRoom.mockReset()
  sayRoom.mockReset()
  resumeRoomSession.mockReset()
  leaveRoom.mockReset()
  readRoomMessages.mockReset()
  postRoomOpen.mockReset()
  postRoomClose.mockReset()
  postRoomFacilitatorHandoff.mockReset()
  fetchRoomPending.mockReset()
  postRoomResolveItem.mockReset()
  localStorage.clear()
  window.location.hash = ''
  // toda chamada com follow=true trava por padrão até o teste decidir
  // (evita um loop infinito síncrono comendo o event loop do teste)
  readRoomMessages.mockImplementation((_id, _since, follow) =>
    follow ? new Promise(() => {}) : Promise.resolve([]),
  )
  fetchRoomPending.mockResolvedValue([])
  // WarRoomDetail busca fetchRooms() ao fechar (F-0238, vínculo minutes_note)
  // — default vazio para não quebrar testes que não se importam com o link.
  fetchRooms.mockResolvedValue([])
  vi.mocked(fetchProjects).mockReset()
})

describe('WarRoom (T-0003)', () => {
  // F-0511 crit. 5: the card counts the active participants, not the history.
  it('lista salas abertas e fechadas', async () => {
    fetchRooms.mockResolvedValue([
      room({
        id: 'R1',
        topic: 'Fila serial',
        participants: [
          { nick: 'ana', joined_at: '2026-08-06T00:00:00Z' },
          { nick: 'bia', joined_at: '2026-08-06T00:00:01Z' },
        ],
        active_participants: [{ nick: 'ana', joined_at: '2026-08-06T00:00:00Z' }],
      }),
      room({ id: 'R2', topic: 'Já resolvido', closed_at: '2026-08-06T01:00:00Z' }),
    ])
    render(<WarRoom />)

    await waitFor(() => expect(screen.getByText('Fila serial')).toBeInTheDocument())
    expect(screen.getByText('Já resolvido')).toBeInTheDocument()
    expect(screen.getAllByRole('link')).toHaveLength(2)
    // B-0050: the header counts the rooms; each card counts its participants.
    expect(screen.getByText('2 sala(s)')).toBeInTheDocument()
    expect(screen.getByText('1 participante(s)')).toBeInTheDocument()
  })

  it('fixa o canal permanente no topo, com selo, fora da contagem e do vazio (F-0325 critério 21)', async () => {
    fetchRooms.mockResolvedValue([
      room({ id: 'channel', topic: '', permanent: true, participants: [{ nick: 'W-0290', joined_at: '' }] }),
    ])
    render(<WarRoom />)
    await waitFor(() => expect(screen.getByText(/canal do projeto/i)).toBeInTheDocument())
    const links = screen.getAllByRole('link')
    expect(links).toHaveLength(1)
    expect(links[0]).toHaveAttribute('href', '#/rooms/channel')
    expect(links[0]).toHaveTextContent(/permanente/i)
    expect(screen.getByText(/nenhuma sala aberta/i)).toBeInTheDocument()
    // B-0050: the header counts rooms, so it says rooms, not participants.
    expect(screen.getByText('0 sala(s)')).toBeInTheDocument()
  })

  it('canal ilegível aparece com o erro e as salas formais continuam (crítico C8)', async () => {
    fetchRooms.mockResolvedValue([
      room({ id: 'channel', topic: '', permanent: true, error: 'permission denied' }),
      room({ id: 'R1', topic: 'Fila serial' }),
    ])
    render(<WarRoom />)
    await waitFor(() => expect(screen.getByText('Fila serial')).toBeInTheDocument())
    expect(screen.getByText(/canal indisponível: permission denied/i)).toBeInTheDocument()
  })

  it('o canal vem antes das salas formais', async () => {
    fetchRooms.mockResolvedValue([
      room({ id: 'channel', topic: '', permanent: true }),
      room({ id: 'R1', topic: 'Fila serial' }),
    ])
    render(<WarRoom />)
    await waitFor(() => expect(screen.getByText('Fila serial')).toBeInTheDocument())
    const links = screen.getAllByRole('link')
    expect(links.map((l) => l.getAttribute('href'))).toEqual(['#/rooms/channel', '#/rooms/R1'])
  })

  it('mostra estado vazio quando não há salas', async () => {
    fetchRooms.mockResolvedValue([])
    render(<WarRoom />)
    await waitFor(() => expect(screen.getByText(/nenhuma sala aberta/i)).toBeInTheDocument())
  })

  it('mostra erro de carregamento', async () => {
    fetchRooms.mockRejectedValue(new Error('offline'))
    render(<WarRoom />)
    await waitFor(() => expect(screen.getByText(/erro ao carregar as salas/i)).toBeInTheDocument())
  })

  it('abre sala e navega para ela (critério 1)', async () => {
    fetchRooms.mockResolvedValue([])
    postRoomOpen.mockResolvedValue({
      room: room({ id: 'R9', topic: 'Novo tópico' }),
      facilitator_id: 'facfacfacfacfacfacfacfacfacfacfa',
    })
    render(<WarRoom />)
    await waitFor(() => expect(screen.getByText(/nenhuma sala aberta/i)).toBeInTheDocument())

    fireEvent.change(screen.getByPlaceholderText(/tópico da sala/i), {
      target: { value: 'Novo tópico' },
    })
    fireEvent.click(screen.getByRole('button', { name: /abrir sala/i }))

    await waitFor(() => expect(postRoomOpen).toHaveBeenCalledWith('Novo tópico'))
    await waitFor(() => expect(window.location.hash).toBe('#/rooms/R9'))
    expect(localStorage.getItem('warroom-facilitator--R9')).toBe('facfacfacfacfacfacfacfacfacfacfa')
  })
})

describe('WarRoomDetail (T-0003)', () => {
  it('carrega roster e histórico do transcript', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([
        { seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' },
        { seq: 2, type: 'join', nick: 'ana', bio: 'pessimista', time: '2026-08-06T00:00:01Z' },
        { seq: 3, type: 'message', nick: 'ana', body: 'oi pessoal', time: '2026-08-06T00:00:02Z' },
      ]),
    )
    // F-0511 crit. 5: the panel lists the active participants the server reports.
    const ana = { nick: 'ana', bio: 'pessimista', joined_at: '2026-08-06T00:00:01Z' }
    fetchRooms.mockResolvedValue([room({ participants: [ana], active_participants: [ana] })])
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText(/Fila serial/)).toBeInTheDocument())
    const roster = screen.getByRole('region', { name: /participantes/i })
    await waitFor(() => expect(within(roster).getByText('ana')).toBeInTheDocument())
    expect(within(roster).getByText('pessimista', { exact: false })).toBeInTheDocument()
    expect(within(screen.getByRole('log')).getByText('ana')).toBeInTheDocument()
    expect(screen.getByText(/oi pessoal/)).toBeInTheDocument()
  })

  it('exige entrar na sala antes de liberar o envio e guarda a sessão (F-0226)', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([{ seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }]),
    )
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByPlaceholderText(/apelido/i)).toBeInTheDocument())
    expect(screen.queryByPlaceholderText(/escreva uma mensagem/i)).not.toBeInTheDocument()

    joinRoom.mockResolvedValue({
      room: room({ id: 'R1', participants: [{ nick: 'ana', joined_at: 'x' }] }),
      session: session(),
    })
    fireEvent.change(screen.getByPlaceholderText(/apelido/i), { target: { value: 'ana' } })
    fireEvent.click(screen.getByRole('button', { name: /entrar/i }))
    await waitFor(() => expect(joinRoom).toHaveBeenCalledWith('R1', 'ana', ''))
    await waitFor(() => expect(screen.getByPlaceholderText(/escreva uma mensagem/i)).toBeInTheDocument())
    expect(JSON.parse(localStorage.getItem(SESSION_KEY) ?? '{}').session_id).toBe(
      'cafebabecafebabecafebabecafebabe',
    )
  })

  it('reload retoma a sessão guardada via resume, sem novo join (F-0226 critério 9)', async () => {
    localStorage.setItem(SESSION_KEY, JSON.stringify(session()))
    resumeRoomSession.mockResolvedValue(session())
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([
        { seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' },
        { seq: 2, type: 'join', nick: 'ana', time: '2026-08-06T00:00:01Z' },
      ]),
    )
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByPlaceholderText(/escreva uma mensagem/i)).toBeInTheDocument())
    expect(resumeRoomSession).toHaveBeenCalledWith('R1', 'cafebabecafebabecafebabecafebabe')
    expect(joinRoom).not.toHaveBeenCalled()
  })

  it('token inválido volta ao formulário de join sem impersonar (F-0226 critério 9)', async () => {
    localStorage.setItem(SESSION_KEY, JSON.stringify(session()))
    resumeRoomSession.mockRejectedValue(new Error('invalid room session'))
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([{ seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }]),
    )
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(resumeRoomSession).toHaveBeenCalled())
    await waitFor(() => expect(screen.getByPlaceholderText(/apelido/i)).toBeInTheDocument())
    expect(screen.queryByPlaceholderText(/escreva uma mensagem/i)).not.toBeInTheDocument()
    await waitFor(() => expect(localStorage.getItem(SESSION_KEY)).toBeNull())
  })

  it('envio usa a capability da sessão, nunca o nick (F-0226 critério 9)', async () => {
    localStorage.setItem(SESSION_KEY, JSON.stringify(session()))
    resumeRoomSession.mockResolvedValue(session())
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([{ seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }]),
    )
    sayRoom.mockResolvedValue({ seq: 2, type: 'message', nick: 'ana', body: 'oi', time: 'x' })
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByPlaceholderText(/escreva uma mensagem/i)).toBeInTheDocument())
    fireEvent.change(screen.getByPlaceholderText(/escreva uma mensagem/i), { target: { value: 'oi' } })
    fireEvent.click(screen.getByRole('button', { name: /enviar/i }))
    await waitFor(() =>
      expect(sayRoom).toHaveBeenCalledWith('R1', 'cafebabecafebabecafebabecafebabe', 'oi'),
    )
  })

  it('sala fechada esconde os formulários e mostra aviso', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([
        { seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' },
        { seq: 2, type: 'close', time: '2026-08-06T00:05:00Z' },
      ]),
    )
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText(/sala fechada/i)).toBeInTheDocument())
    expect(screen.queryByPlaceholderText(/apelido/i)).not.toBeInTheDocument()
    expect(screen.queryByPlaceholderText(/escreva uma mensagem/i)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /encerrar sala/i })).not.toBeInTheDocument()
  })

  it('mostra comando de entrada em sala aberta (critério 1)', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([{ seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }]),
    )
    render(<WarRoomDetail id="R1" />)
    await waitFor(() =>
      expect(screen.getByText(/cerne room join R1 --nick/)).toBeInTheDocument(),
    )
  })

  // --- F-0228: facilitação e ata estruturada ---

  it('sem capability de facilitador, guarda e permite assumir via handoff', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([{ seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }]),
    )
    postRoomFacilitatorHandoff.mockResolvedValue('novacapabilitynovacapabilitynova')
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText(/assumir facilitação/i)).toBeInTheDocument())
    // sem capability, nem fila nem formulário de fechamento aparecem.
    expect(screen.queryByText(/precisa de decisão humana/i)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /encerrar sala/i })).not.toBeInTheDocument()

    fireEvent.change(screen.getByPlaceholderText(/cole a capability/i), {
      target: { value: 'capabilityemitidaparaoutro00000' },
    })
    fireEvent.click(screen.getByRole('button', { name: /^assumir$/i }))

    await waitFor(() =>
      expect(postRoomFacilitatorHandoff).toHaveBeenCalledWith('R1', 'capabilityemitidaparaoutro00000'),
    )
    await waitFor(() => expect(localStorage.getItem('warroom-facilitator--R1')).toBe('novacapabilitynovacapabilitynova'))
    await waitFor(() => expect(screen.getByText(/você é o.a. facilitador/i)).toBeInTheDocument())
  })

  // B-0083
  it('transferir facilitação pede confirmação antes de invalidar a capability do navegador', async () => {
    localStorage.setItem('warroom-facilitator--R1', 'facfacfacfacfacfacfacfacfacfacfa')
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([{ seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }]),
    )
    postRoomFacilitatorHandoff.mockResolvedValue('novacapabilitynovacapabilitynova')
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    render(<WarRoomDetail id="R1" />)

    const transfer = await screen.findByRole('button', { name: /transferir facilitação/i })
    fireEvent.click(transfer)
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(postRoomFacilitatorHandoff).not.toHaveBeenCalled()
    expect(localStorage.getItem('warroom-facilitator--R1')).toBe('facfacfacfacfacfacfacfacfacfacfa')

    fireEvent.click(transfer)
    await waitFor(() =>
      expect(postRoomFacilitatorHandoff).toHaveBeenCalledWith('R1', 'facfacfacfacfacfacfacfacfacfacfa'),
    )
    await waitFor(() => expect(screen.getByText(/novacapabilitynovacapabilitynova/)).toBeInTheDocument())
    confirm.mockRestore()
  })

  it('destaca a fila de itens que precisam de decisão humana e permite resolver (F-0228 critério 9)', async () => {
    localStorage.setItem('warroom-facilitator--R1', 'facfacfacfacfacfacfacfacfacfacfa')
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([{ seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }]),
    )
    fetchRoomPending.mockResolvedValue([
      { id: 'I2', kind: 'proposal', author: 'ana', title: 'usar postgres', body: 'menos manutenção', source_seq: 2, status: 'open' },
    ])
    postRoomResolveItem.mockResolvedValue({
      id: 'I2',
      kind: 'proposal',
      author: 'ana',
      title: 'usar postgres',
      body: 'menos manutenção',
      source_seq: 2,
      status: 'resolved',
      result: 'aceito',
    })
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText('usar postgres')).toBeInTheDocument())
    fireEvent.change(screen.getByPlaceholderText(/resultado da decisão/i), { target: { value: 'aceito' } })
    fireEvent.click(screen.getByRole('button', { name: /^resolver$/i }))

    await waitFor(() =>
      expect(postRoomResolveItem).toHaveBeenCalledWith('R1', 'facfacfacfacfacfacfacfacfacfacfa', 'I2', 'aceito'),
    )
    await waitFor(() => expect(screen.queryByText('usar postgres')).not.toBeInTheDocument())
  })

  it('facilitador encerra sala com ata estruturada, substituindo o confirm() simples (F-0228)', async () => {
    localStorage.setItem('warroom-facilitator--R1', 'facfacfacfacfacfacfacfacfacfacfa')
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([{ seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }]),
    )
    const minutes: Minutes = {
      conclusion: 'reverter o deploy',
      rationale: 'mais rápido que corrigir ao vivo',
      discarded_options: [],
      owners: [],
      next_steps: [],
    }
    postRoomClose.mockResolvedValue(room({ id: 'R1', closed_at: '2026-08-06T01:00:00Z', minutes }))
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByRole('button', { name: /encerrar sala/i })).toBeInTheDocument())
    fireEvent.change(screen.getByLabelText(/^conclusão$/i), { target: { value: minutes.conclusion } })
    fireEvent.change(screen.getByLabelText(/^justificativa$/i), { target: { value: minutes.rationale } })
    fireEvent.click(screen.getByRole('button', { name: /encerrar sala/i }))

    await waitFor(() => expect(postRoomClose).toHaveBeenCalledWith('R1', 'facfacfacfacfacfacfacfacfacfacfa', minutes, false))
    await waitFor(() => expect(screen.getByText(/sala fechada/i)).toBeInTheDocument())
  })

  it('sala fechada mostra a ata antes do transcript (F-0228 critério 9)', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([
        { seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' },
        {
          seq: 2,
          type: 'close',
          time: '2026-08-06T00:05:00Z',
          minutes: {
            conclusion: 'reverter o deploy',
            rationale: 'mais rápido',
            discarded_options: [],
            owners: [],
            next_steps: [],
          },
        },
      ]),
    )
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText('reverter o deploy')).toBeInTheDocument())
    const minutesHeading = screen.getByText(/ata da sala/i)
    const history = document.querySelector('.backlog-chat-history')
    expect(history).not.toBeNull()
    // eslint-disable-next-line testing-library/no-node-access
    expect(minutesHeading.compareDocumentPosition(history!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  // F-0238: a sala fechada mostra o vínculo com a ata registrada.
  const closeEventWithMinutes = {
    seq: 2,
    type: 'close' as const,
    time: '2026-08-06T00:05:00Z',
    minutes: { conclusion: 'reverter o deploy', rationale: 'mais rápido', discarded_options: [], owners: [], next_steps: [] },
  }

  it('sala fechada com ata registrada mostra o link para a nota (F-0238 critério 4)', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([{ seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }, closeEventWithMinutes]),
    )
    fetchRooms.mockResolvedValue([room({ id: 'R1', closed_at: '2026-08-06T00:05:00Z', minutes_note: 'N-0007' })])
    render(<WarRoomDetail id="R1" />)

    const link = await screen.findByRole('link', { name: 'N-0007' })
    expect(link).toHaveAttribute('href', '#/n/N-0007')
  })

  it('sala fechada sem ata registrada não mostra o link', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([{ seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }, closeEventWithMinutes]),
    )
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText('reverter o deploy')).toBeInTheDocument())
    expect(screen.queryByText(/ata registrada/i)).not.toBeInTheDocument()
  })

  // F-0242: trocar de projeto deve re-buscar (critério 2) — antes, nenhum
  // efeito de WarRoom.tsx dependia da versão ao vivo (useLiveVersion, mesmo
  // mecanismo de Kanban.tsx), então a tela congelava mostrando dado velho.
  describe('re-busca ao trocar de projeto (F-0242 critério 2)', () => {
    const projects: ProjectInfo[] = [
      { pid: 'p1', name: 'P1' },
      { pid: 'p2', name: 'P2' },
    ]

    function Switcher() {
      const { setActivePid } = useProjects()
      return (
        <button type="button" onClick={() => setActivePid('p2')}>
          trocar projeto
        </button>
      )
    }

    it('bump de version dispara nova busca de salas', async () => {
      vi.mocked(fetchProjects).mockResolvedValue({ projects, default: 'p1' })
      fetchRooms.mockResolvedValue([])

      render(
        <LiveProvider>
          <Switcher />
          <WarRoom />
        </LiveProvider>,
      )

      await waitFor(() => expect(fetchRooms).toHaveBeenCalledTimes(1))
      fireEvent.click(screen.getByRole('button', { name: /trocar projeto/i }))
      await waitFor(() => expect(fetchRooms).toHaveBeenCalledTimes(2))
    })
  })
})

// F-0292: a transcrição abre no fim e acompanha as mensagens novas enquanto o
// leitor estiver lá — o mesmo glue-scroll do chat do Backlog (F-0239), ligado
// aqui pela isAtBottom que já era exportada.
describe('glue-scroll da transcrição (F-0292)', () => {
  const CLIENT_HEIGHT = 400
  const SCROLL_HEIGHT = 1000
  // Fim exato: scrollHeight - scrollTop - clientHeight === 0.
  const AT_BOTTOM = SCROLL_HEIGHT - CLIENT_HEIGHT

  let restoreMetrics: (() => void) | null = null

  // jsdom não faz layout: scrollHeight/clientHeight são sempre 0 e scrollTop é
  // um acessor inerte, então sem stub o glue-scroll não é observável. Os stubs
  // vão no protótipo, não no nó, porque o ajuste de montagem (critério 1) roda
  // antes de o teste conseguir a referência do elemento.
  beforeEach(() => {
    const original = {
      scrollHeight: Object.getOwnPropertyDescriptor(Element.prototype, 'scrollHeight'),
      clientHeight: Object.getOwnPropertyDescriptor(Element.prototype, 'clientHeight'),
      scrollTop: Object.getOwnPropertyDescriptor(Element.prototype, 'scrollTop'),
    }
    Object.defineProperty(Element.prototype, 'scrollHeight', {
      configurable: true,
      get: () => SCROLL_HEIGHT,
    })
    Object.defineProperty(Element.prototype, 'clientHeight', {
      configurable: true,
      get: () => CLIENT_HEIGHT,
    })
    // Data property: escrever em um nó cria a própria cópia, então scrollTop
    // volta a ser legível — o acessor do jsdom descarta a escrita.
    Object.defineProperty(Element.prototype, 'scrollTop', {
      configurable: true,
      writable: true,
      value: 0,
    })
    restoreMetrics = () => {
      for (const [key, desc] of Object.entries(original)) {
        if (desc) Object.defineProperty(Element.prototype, key, desc)
      }
    }
  })

  afterEach(() => {
    restoreMetrics?.()
    restoreMetrics = null
  })

  const openEvent: RoomMessage = {
    seq: 1,
    type: 'open',
    topic: 'Fila serial',
    time: '2026-08-06T00:00:00Z',
  }

  const msg = (seq: number, body: string): RoomMessage => ({
    seq,
    type: 'message',
    nick: 'ana',
    body,
    time: '2026-08-06T00:00:00Z',
  })

  const history = () => {
    const el = document.querySelector('.backlog-chat-history')
    if (!el) throw new Error('transcrição não montou')
    return el as HTMLDivElement
  }

  // Transcrição estática: a leitura inicial devolve os eventos, o long-poll
  // trava (nenhuma mensagem nova durante o teste).
  const staticTranscript = (initial: RoomMessage[]) =>
    readRoomMessages.mockImplementation((_id, _since, follow) =>
      follow ? new Promise<RoomMessage[]>(() => {}) : Promise.resolve(initial),
    )

  // Transcrição controlada: cada espera com follow=true fica na mão do teste,
  // que decide quando (e com o quê) a mensagem seguinte chega.
  function controllableTranscript(initial: RoomMessage[]) {
    const box: { deliver: ((events: RoomMessage[]) => void) | null } = { deliver: null }
    readRoomMessages.mockImplementation((_id, _since, follow) => {
      if (!follow) return Promise.resolve(initial)
      return new Promise<RoomMessage[]>((resolve) => {
        box.deliver = resolve
      })
    })
    return async (events: RoomMessage[]) => {
      await waitFor(() => expect(box.deliver).not.toBeNull())
      const deliver = box.deliver!
      box.deliver = null
      await act(async () => deliver(events))
    }
  }

  it('abre a transcrição no fim (critério 1)', async () => {
    staticTranscript([openEvent, msg(2, 'primeira'), msg(3, 'última')])
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText(/última/)).toBeInTheDocument())
    expect(history().scrollTop).toBe(SCROLL_HEIGHT)
  })

  it('cola no fim quando chega mensagem nova e o leitor está no fim (critério 2)', async () => {
    const deliver = controllableTranscript([openEvent, msg(2, 'primeira')])
    render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(screen.getByText(/primeira/)).toBeInTheDocument())

    history().scrollTop = 0
    await deliver([msg(3, 'segunda')])

    await waitFor(() => expect(screen.getByText(/segunda/)).toBeInTheDocument())
    expect(history().scrollTop).toBe(SCROLL_HEIGHT)
  })

  it('preserva a posição quando o leitor rolou para cima (critério 3)', async () => {
    const deliver = controllableTranscript([openEvent, msg(2, 'primeira')])
    render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(screen.getByText(/primeira/)).toBeInTheDocument())

    // 100px acima do fim: bem além da tolerância de 24px do isAtBottom.
    history().scrollTop = AT_BOTTOM - 100
    fireEvent.scroll(history())
    await deliver([msg(3, 'segunda')])

    await waitFor(() => expect(screen.getByText(/segunda/)).toBeInTheDocument())
    expect(history().scrollTop).toBe(AT_BOTTOM - 100)
  })

  it('volta a colar quando o leitor retorna ao fim (critério 4)', async () => {
    const deliver = controllableTranscript([openEvent, msg(2, 'primeira')])
    render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(screen.getByText(/primeira/)).toBeInTheDocument())

    history().scrollTop = AT_BOTTOM - 100
    fireEvent.scroll(history())
    await deliver([msg(3, 'segunda')])
    await waitFor(() => expect(screen.getByText(/segunda/)).toBeInTheDocument())
    expect(history().scrollTop).toBe(AT_BOTTOM - 100)

    history().scrollTop = AT_BOTTOM
    fireEvent.scroll(history())
    await deliver([msg(4, 'terceira')])

    await waitFor(() => expect(screen.getByText(/terceira/)).toBeInTheDocument())
    expect(history().scrollTop).toBe(SCROLL_HEIGHT)
  })

  it('trocar de sala reposiciona no fim sem herdar o descolamento (critério 5)', async () => {
    staticTranscript([openEvent, msg(2, 'primeira')])
    const { rerender } = render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(screen.getByText(/primeira/)).toBeInTheDocument())

    history().scrollTop = 0
    fireEvent.scroll(history())
    expect(history().scrollTop).toBe(0)

    staticTranscript([openEvent, msg(2, 'outra sala')])
    rerender(<WarRoomDetail id="R2" />)

    await waitFor(() => expect(screen.getByText(/outra sala/)).toBeInTheDocument())
    expect(history().scrollTop).toBe(SCROLL_HEIGHT)
  })

  it('reusa a isAtBottom do Backlog, sem duplicar a tolerância (critério 6)', () => {
    // vitest roda com cwd na raiz do pacote da UI.
    const src = readFileSync('src/WarRoom.tsx', 'utf8')
    expect(src).toMatch(/import \{ isAtBottom \} from '\.\/BacklogChat'/)
    expect(src).not.toMatch(/TOLERANCE/)
  })
})

// F-0291: o painel da ata mostrava 2 dos 6 campos da projeção canônica. A
// referência é RenderMinutesMarkdown (internal/room/minutes.go) — a UI não
// pode ficar mais pobre que a CLI sobre a mesma ata.
describe('painel da ata (F-0291)', () => {
  const fullMinutes: Minutes = {
    conclusion: 'Reverter o deploy e investigar amanhã.',
    rationale: 'O rollback é mais rápido que um fix ao vivo sob pressão.',
    discarded_options: ['hotfix ao vivo', 'esperar até segunda'],
    owners: ['alice'],
    next_steps: ['abrir post-mortem', 'revisar alertas de canary'],
    open_items: ['I3', 'I5'],
  }

  // A saída de RenderMinutesMarkdown para exatamente esta ata: o golden de
  // internal/room/minutes_test.go (TestRenderMinutesMarkdownGolden) somado à
  // seção de exceção de TestRenderMinutesMarkdownShowsOpenItemsException.
  const CANONICAL_MARKDOWN =
    '# Ata — R1 (deploy quebrado)\n\n' +
    '## Conclusão\n\nReverter o deploy e investigar amanhã.\n\n' +
    '## Justificativa\n\nO rollback é mais rápido que um fix ao vivo sob pressão.\n\n' +
    '## Opções descartadas\n\n- hotfix ao vivo\n- esperar até segunda\n\n' +
    '## Responsáveis\n\n- alice\n\n' +
    '## Próximos passos\n\n- abrir post-mortem\n- revisar alertas de canary\n\n' +
    '## Itens deixados em aberto (exceção registrada)\n\n- I3\n- I5\n\n'

  const closedTranscript = (minutes: Minutes) =>
    readRoomMessages.mockImplementation((_id, _since, follow) =>
      follow
        ? new Promise<RoomMessage[]>(() => {})
        : Promise.resolve([
            { seq: 1, type: 'open', topic: 'deploy quebrado', time: '2026-08-06T00:00:00Z' },
            { seq: 2, type: 'close', time: '2026-08-06T00:05:00Z', minutes },
          ]),
    )

  const renderClosed = async (minutes: Minutes) => {
    closedTranscript(minutes)
    render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(screen.getByText(minutes.conclusion)).toBeInTheDocument())
  }

  const panelText = () => {
    const panel = document.querySelector('.room-minutes')
    if (!panel) throw new Error('painel da ata não montou')
    return panel.textContent ?? ''
  }

  it('mostra as opções descartadas (critério 1)', async () => {
    await renderClosed(fullMinutes)
    expect(screen.getByText('Opções descartadas')).toBeInTheDocument()
    expect(screen.getByText('hotfix ao vivo')).toBeInTheDocument()
    expect(screen.getByText('esperar até segunda')).toBeInTheDocument()
  })

  it('mostra os responsáveis (critério 2)', async () => {
    await renderClosed(fullMinutes)
    expect(screen.getByText('Responsáveis')).toBeInTheDocument()
    expect(screen.getByText('alice')).toBeInTheDocument()
  })

  it('mostra os próximos passos (critério 3)', async () => {
    await renderClosed(fullMinutes)
    expect(screen.getByText('Próximos passos')).toBeInTheDocument()
    expect(screen.getByText('abrir post-mortem')).toBeInTheDocument()
    expect(screen.getByText('revisar alertas de canary')).toBeInTheDocument()
  })

  it('destaca os itens em aberto como exceção registrada (critério 4)', async () => {
    await renderClosed(fullMinutes)
    expect(screen.getByText('Itens deixados em aberto (exceção registrada)')).toBeInTheDocument()
    expect(screen.getByText('I3')).toBeInTheDocument()
    expect(screen.getByText('I5')).toBeInTheDocument()
    // Distinta das demais: só ela carrega a marca de exceção.
    expect(document.querySelector('.room-minutes-open-items')).not.toBeNull()
    expect(document.querySelectorAll('.room-minutes-open-items')).toHaveLength(1)
  })

  it('omite a seção inteira quando a lista está vazia, sem placeholder (critério 5)', async () => {
    await renderClosed({
      conclusion: 'Seguir com o deploy.',
      rationale: 'Sem regressão medida.',
      discarded_options: [],
      owners: [],
      next_steps: [],
    })
    expect(screen.queryByText('Opções descartadas')).toBeNull()
    expect(screen.queryByText('Responsáveis')).toBeNull()
    expect(screen.queryByText('Próximos passos')).toBeNull()
    expect(screen.queryByText(/Itens deixados em aberto/)).toBeNull()
    expect(panelText()).not.toMatch(/Nenhum/)
  })

  it('renderiza campo a campo o mesmo que a projeção canônica (critério 6)', async () => {
    await renderClosed(fullMinutes)
    const text = panelText()

    const sections = [...CANONICAL_MARKDOWN.matchAll(/^## (.+)$/gm)].map((m) => m[1])
    const items = [...CANONICAL_MARKDOWN.matchAll(/^- (.+)$/gm)].map((m) => m[1])
    expect(sections).toHaveLength(6)
    expect(items).toHaveLength(7)

    for (const section of sections) expect(text).toContain(section)
    for (const item of items) expect(text).toContain(item)
    expect(text).toContain(fullMinutes.conclusion)
    expect(text).toContain(fullMinutes.rationale)
  })

  it('tem os rótulos novos também em inglês (critério 7)', async () => {
    localStorage.setItem('cerne-lang', 'en')
    closedTranscript(fullMinutes)
    render(
      <I18nProvider>
        <WarRoomDetail id="R1" />
      </I18nProvider>,
    )

    await waitFor(() => expect(screen.getByText('Discarded options')).toBeInTheDocument())
    expect(screen.getByText('Owners')).toBeInTheDocument()
    expect(screen.getByText('Next steps')).toBeInTheDocument()
    expect(screen.getByText('Items left open (recorded exception)')).toBeInTheDocument()
  })

  it('o painel tem moldura própria e preserva a contenção de altura (critério 8)', () => {
    const css = readFileSync('src/app.css', 'utf8')
    const block = /\.room-minutes \{[^}]*\}/.exec(css)?.[0] ?? ''
    expect(block).toMatch(/border:/)
    expect(block).toMatch(/background:/)
    // A contenção do F-0243/F-0241 continua de pé.
    expect(block).toMatch(/max-height: 35%/)
    expect(block).toMatch(/min-height: 0/)
    expect(block).toMatch(/overflow-y: auto/)
    expect(css).toMatch(/\.room-minutes-open-items \{/)
  })
})

// B-0046: the room borrowed .backlog-layout and broke when F-0431 pinned that
// grid's cells to the Backlog's own children — the room's chat fell into the
// first free cell, on top of the side column. The room now owns its grid, and
// the chat follows the conventions of the chats its users already know.
describe('layout e conversa da sala (B-0046)', () => {
  const open: RoomMessage = { seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }
  const say = (seq: number, nick: string, body: string, time: string): RoomMessage => ({
    seq,
    type: 'message',
    nick,
    body,
    time,
  })

  const joinedAs = (nick: string) => {
    localStorage.setItem(SESSION_KEY, JSON.stringify(session({ nick })))
    resumeRoomSession.mockResolvedValue(session({ nick }))
  }

  it('a sala tem grid próprio, independente do grid do Backlog (critério de regressão)', async () => {
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    const { container } = render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(screen.getByText(/Fila serial/)).toBeInTheDocument())

    // eslint-disable-next-line testing-library/no-container, testing-library/no-node-access
    const main = container.querySelector('main')
    expect(main).toHaveClass('room-layout')
    expect(main).not.toHaveClass('backlog-layout')
    // eslint-disable-next-line testing-library/no-container, testing-library/no-node-access
    expect(container.querySelector('.room-chat')).not.toBeNull()
    // eslint-disable-next-line testing-library/no-container, testing-library/no-node-access
    expect(container.querySelector('.room-side')).not.toBeNull()

    // Cada região tem célula declarada: nenhuma depende do auto-placement.
    const css = readFileSync('src/app.css', 'utf8')
    const rule = (sel: string) => new RegExp(`\\n${sel.replace('.', '\\.')} \\{[^}]*\\}`).exec(css)?.[0] ?? ''
    expect(rule('.room-chat')).toMatch(/grid-column: 1;[\s\S]*grid-row: 2;/)
    expect(rule('.room-side')).toMatch(/grid-column: 2;[\s\S]*grid-row: 2;/)
    expect(rule('.room-head')).toMatch(/grid-column: 1 \/ -1/)
  })

  it('Enter envia e Shift+Enter não (padrão Claude Code / Cursor / Gemini)', async () => {
    joinedAs('ana')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    sayRoom.mockResolvedValue(say(2, 'ana', 'oi', '2026-08-06T00:00:02Z'))
    render(<WarRoomDetail id="R1" />)

    const box = await screen.findByPlaceholderText(/escreva uma mensagem/i)
    fireEvent.change(box, { target: { value: 'linha 1' } })
    fireEvent.keyDown(box, { key: 'Enter', shiftKey: true })
    expect(sayRoom).not.toHaveBeenCalled()

    fireEvent.keyDown(box, { key: 'Enter' })
    await waitFor(() => expect(sayRoom).toHaveBeenCalledWith('R1', 'cafebabecafebabecafebabecafebabe', 'linha 1'))
    await waitFor(() => expect(box).toHaveValue(''))
  })

  it('Enter durante composição de IME não envia', async () => {
    joinedAs('ana')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    render(<WarRoomDetail id="R1" />)

    const box = await screen.findByPlaceholderText(/escreva uma mensagem/i)
    fireEvent.change(box, { target: { value: 'にほ' } })
    fireEvent.keyDown(box, { key: 'Enter', isComposing: true })
    expect(sayRoom).not.toHaveBeenCalled()
  })

  // F-0493 crit. 1, 2
  it('F-0493 crit. 1: a hora da mensagem segue o locale do navegador, e o title diz o fuso', async () => {
    localStorage.setItem('cerne-time-zone', 'UTC')
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['en-US'])
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('en-US')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, say(2, 'bia', 'primeira', '2026-08-06T00:00:02Z')]))
    const { container } = render(
      <I18nProvider>
        <WarRoomDetail id="R1" />
      </I18nProvider>,
    )
    await waitFor(() => expect(screen.getByText('primeira')).toBeInTheDocument())
    // eslint-disable-next-line testing-library/no-container, testing-library/no-node-access
    const stamp = container.querySelector('time[datetime="2026-08-06T00:00:02Z"]')
    expect(stamp).toHaveTextContent('12:00 AM')
    expect(stamp).toHaveAttribute('title', '8/6/2026, 12:00:02 AM UTC')
  })

  it('mensagens seguidas do mesmo autor mostram o autor uma vez só', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([
        open,
        say(2, 'bia', 'primeira', '2026-08-06T00:00:02Z'),
        say(3, 'bia', 'segunda', '2026-08-06T00:01:00Z'),
        say(4, 'caio', 'outra pessoa', '2026-08-06T00:01:30Z'),
        say(5, 'bia', 'de volta', '2026-08-06T00:02:00Z'),
        say(6, 'bia', 'bem depois', '2026-08-06T00:30:00Z'),
      ]),
    )
    render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(screen.getByText('bem depois')).toBeInTheDocument())

    const log = screen.getByRole('log')
    // primeira, de volta (outro autor no meio), bem depois (janela passou)
    expect(within(log).getAllByText('bia')).toHaveLength(3)
    expect(within(log).getAllByText('caio')).toHaveLength(1)
  })

  it('a própria mensagem fica à direita sem repetir o apelido; a dos outros traz o autor', async () => {
    joinedAs('ana')
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([
        open,
        say(2, 'ana', 'minha', '2026-08-06T00:00:02Z'),
        say(3, 'bia', 'dela', '2026-08-06T00:00:03Z'),
      ]),
    )
    render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(screen.getByText('dela')).toBeInTheDocument())

    // eslint-disable-next-line testing-library/no-node-access
    const mine = screen.getByText('minha').closest('.room-msg')
    // eslint-disable-next-line testing-library/no-node-access
    const theirs = screen.getByText('dela').closest('.room-msg')
    expect(mine).toHaveClass('room-msg-own')
    expect(theirs).not.toHaveClass('room-msg-own')
    expect(within(screen.getByRole('log')).queryByText('ana')).not.toBeInTheDocument()
    expect(within(theirs as HTMLElement).getByText('bia')).toBeInTheDocument()
    expect(screen.getByText(/falando como ana/i)).toBeInTheDocument()
  })

  // --- F-0511: observar, participar e sair ---

  // F-0511 crit. 1
  it('sem sessão, identifica o observador, mostra a transcrição e diz que entrar só é preciso para publicar', async () => {
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, say(2, 'bia', 'oi pessoal', '2026-08-06T00:00:02Z')]))
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText('oi pessoal')).toBeInTheDocument())
    expect(screen.getByText('Observando')).toBeInTheDocument()
    expect(screen.getByText(/entrar só é preciso para publicar/i)).toBeInTheDocument()
    expect(screen.getByText('Entrar para participar')).toBeInTheDocument()
    expect(screen.queryByPlaceholderText(/escreva uma mensagem/i)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^sair$/i })).not.toBeInTheDocument()
  })

  // F-0511 crit. 6
  it('sair revoga no servidor antes de apagar a sessão local e volta a observar, sem tocar a facilitação', async () => {
    joinedAs('ana')
    localStorage.setItem('warroom-facilitator--R1', 'facfacfacfacfacfacfacfacfacfacfa')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    let finish: (r: Room) => void = () => {}
    leaveRoom.mockImplementation(() => new Promise<Room>((resolve) => (finish = resolve)))
    render(<WarRoomDetail id="R1" />)

    await screen.findByPlaceholderText(/escreva uma mensagem/i)
    expect(screen.getByText('Participando')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /^sair$/i }))
    await waitFor(() => expect(leaveRoom).toHaveBeenCalledWith('R1', 'cafebabecafebabecafebabecafebabe'))
    // still waiting for the server: the local session stays.
    expect(localStorage.getItem(SESSION_KEY)).not.toBeNull()
    expect(screen.getByPlaceholderText(/escreva uma mensagem/i)).toBeInTheDocument()

    await act(async () => finish(room({ active_participants: [] })))
    await waitFor(() => expect(screen.getByPlaceholderText(/apelido/i)).toBeInTheDocument())
    expect(localStorage.getItem(SESSION_KEY)).toBeNull()
    expect(screen.getByText('Observando')).toBeInTheDocument()
    expect(screen.queryByPlaceholderText(/escreva uma mensagem/i)).not.toBeInTheDocument()
    expect(localStorage.getItem('warroom-facilitator--R1')).toBe('facfacfacfacfacfacfacfacfacfacfa')
  })

  // F-0511 crit. 6: a failure that can be retried — network, 5xx, 409.
  it.each([
    ['rede', new Error('conexão recusada')],
    ['5xx', new HTTPError('conexão recusada', 500)],
    ['409', new HTTPError('conexão recusada', 409)],
  ])('erro ao sair (%s) mantém a sessão local, mostra a falha e deixa tentar de novo', async (_kind, failure) => {
    joinedAs('ana')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    leaveRoom.mockRejectedValueOnce(failure).mockResolvedValueOnce(room({ active_participants: [] }))
    render(<WarRoomDetail id="R1" />)

    await screen.findByPlaceholderText(/escreva uma mensagem/i)
    fireEvent.click(screen.getByRole('button', { name: /^sair$/i }))
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent(/conexão recusada/))
    expect(localStorage.getItem(SESSION_KEY)).not.toBeNull()
    expect(screen.getByPlaceholderText(/escreva uma mensagem/i)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /^sair$/i }))
    await waitFor(() => expect(leaveRoom).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(localStorage.getItem(SESSION_KEY)).toBeNull())
  })

  // F-0511 crit. 6: a 401 means the server had already revoked the capability
  // (another tab, the terminal): nothing to retry, so the browser forgets it.
  it('sessão já revogada (401) ao sair: esquece a sessão local, volta a observar e avisa', async () => {
    joinedAs('ana')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    leaveRoom.mockRejectedValueOnce(new HTTPError('invalid room session', 401))
    render(<WarRoomDetail id="R1" />)

    await screen.findByPlaceholderText(/escreva uma mensagem/i)
    fireEvent.click(screen.getByRole('button', { name: /^sair$/i }))
    await waitFor(() => expect(screen.getByPlaceholderText(/apelido/i)).toBeInTheDocument())
    expect(localStorage.getItem(SESSION_KEY)).toBeNull()
    expect(screen.getByText('Observando')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent(/já não era válida/i)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.queryByPlaceholderText(/escreva uma mensagem/i)).not.toBeInTheDocument()
    expect(leaveRoom).toHaveBeenCalledTimes(1)
  })

  // F-0511 crit. 5
  it('o painel conta os participantes ativos, não o histórico', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([
        open,
        { seq: 2, type: 'join', nick: 'ana', time: '2026-08-06T00:00:01Z' },
        { seq: 3, type: 'join', nick: 'bia', bio: 'cética', time: '2026-08-06T00:00:02Z' },
        { seq: 4, type: 'leave', nick: 'ana', time: '2026-08-06T00:00:03Z' },
      ]),
    )
    fetchRooms.mockResolvedValue([
      room({
        participants: [
          { nick: 'ana', joined_at: '2026-08-06T00:00:01Z' },
          { nick: 'bia', bio: 'cética', joined_at: '2026-08-06T00:00:02Z' },
        ],
        active_participants: [{ nick: 'bia', bio: 'cética', joined_at: '2026-08-06T00:00:02Z' }],
      }),
    ])
    render(<WarRoomDetail id="R1" />)

    const roster = screen.getByRole('region', { name: /participantes/i })
    await waitFor(() => expect(within(roster).getByText('bia')).toBeInTheDocument())
    expect(within(roster).queryByText('ana')).not.toBeInTheDocument()
    expect(within(roster).getByText('1')).toBeInTheDocument()
  })

  // F-0511 crit. 2, 4
  it('entrada e saída aparecem na transcrição', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([
        open,
        { seq: 2, type: 'join', nick: 'ana', time: '2026-08-06T00:00:01Z' },
        { seq: 3, type: 'leave', nick: 'ana', time: '2026-08-06T00:00:02Z' },
        { seq: 4, type: 'join', nick: 'ana', time: '2026-08-06T00:00:03Z' },
      ]),
    )
    render(<WarRoomDetail id="R1" />)

    const log = screen.getByRole('log')
    await waitFor(() => expect(within(log).getByText('ana saiu')).toBeInTheDocument())
    expect(within(log).getAllByText('ana entrou')).toHaveLength(2)
  })

  // F-0511 crit. 1, 6
  it('tem os rótulos de observar, participar e sair também em inglês', async () => {
    localStorage.setItem('cerne-lang', 'en')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, { seq: 2, type: 'leave', nick: 'ana', time: '2026-08-06T00:00:02Z' }]))
    render(
      <I18nProvider>
        <WarRoomDetail id="R1" />
      </I18nProvider>,
    )

    await waitFor(() => expect(screen.getByText('Observing')).toBeInTheDocument())
    expect(screen.getByText('Join to take part')).toBeInTheDocument()
    expect(screen.getByText(/joining is only needed to post/i)).toBeInTheDocument()
    // B-0134: the labels render before the transcript arrives; the leave line waits for it.
    expect(await screen.findByText('ana left')).toBeInTheDocument()
  })

  it('o encerramento com ata fica recolhido até ser pedido', async () => {
    localStorage.setItem('warroom-facilitator--R1', 'facfacfacfacfacfacfacfacfacfacfa')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    render(<WarRoomDetail id="R1" />)

    const summary = await screen.findByText(/encerrar sala com ata/i)
    // eslint-disable-next-line testing-library/no-node-access
    const details = summary.closest('details')
    expect(details).not.toBeNull()
    expect(details).not.toHaveAttribute('open')
  })
})

describe('presença ao vivo no painel (T-0021)', () => {
  const open: RoomMessage = { seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }
  const fiveMinAgo = () => new Date(Date.now() - 5 * 60_000).toISOString()
  const presence = (lastSeen: string) =>
    room({
      active_participants: [
        { nick: 'ana', joined_at: '2026-08-06T00:00:01Z', listening: true, last_seen_at: lastSeen },
        { nick: 'bia', joined_at: '2026-08-06T00:00:02Z', last_seen_at: lastSeen },
      ],
    })
  const entryOf = (nick: string) =>
    // eslint-disable-next-line testing-library/no-node-access
    within(screen.getByRole('region', { name: /participantes|participants/i })).getByText(nick).closest('li')!

  afterEach(() => {
    vi.useRealTimers()
  })

  // T-0021 crit. 3
  // E-0006 crit. 9
  it('distingue quem está em escuta de quem está fora, com a última atividade', async () => {
    const lastSeen = fiveMinAgo()
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    fetchRooms.mockResolvedValue([presence(lastSeen)])
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(within(entryOf('ana')).getByText('em escuta')).toBeInTheDocument())
    expect(within(entryOf('ana')).queryByText(/última atividade/)).not.toBeInTheDocument()
    const bia = entryOf('bia')
    expect(within(bia).getByText(/fora de escuta/)).toBeInTheDocument()
    expect(within(bia).getByText(/última atividade há 5 minutos/)).toBeInTheDocument()
    // eslint-disable-next-line testing-library/no-node-access
    expect(bia.querySelector(`time[datetime="${lastSeen}"]`)).toHaveAttribute('title')
  })

  // T-0021 crit. 3
  // E-0006 crit. 9
  it('sala fechada não marca presença', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([open, { seq: 2, type: 'close', time: '2026-08-06T00:05:00Z' }]),
    )
    // T-0022: a closed room's panel lists its historical roster; keep the
    // presence fields on it, so the panel is what drops them.
    const live = presence(fiveMinAgo())
    fetchRooms.mockResolvedValue([{ ...live, participants: live.active_participants ?? [], closed_at: '2026-08-06T00:05:00Z' }])
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(entryOf('bia')).toBeInTheDocument())
    expect(screen.queryByText('em escuta')).not.toBeInTheDocument()
    expect(screen.queryByText(/fora de escuta/)).not.toBeInTheDocument()
  })

  // T-0021 crit. 3
  // E-0006 crit. 9
  it('refaz a presença a cada lote de eventos, sem segundo long-poll', async () => {
    let deliver: (events: RoomMessage[]) => void = () => {}
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    readRoomMessages.mockImplementationOnce(() => new Promise((resolve) => (deliver = resolve)))
    render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(readRoomMessages).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(fetchRooms).toHaveBeenCalled())
    const before = fetchRooms.mock.calls.length

    await act(async () => deliver([{ seq: 2, type: 'message', nick: 'ana', body: 'oi', time: '2026-08-06T00:00:03Z' }]))
    await waitFor(() => expect(fetchRooms.mock.calls.length).toBeGreaterThan(before))
    expect(readRoomMessages.mock.calls.filter(([, , follow]) => follow).length).toBe(2)
  })

  // T-0021 crit. 3
  // E-0006 crit. 9
  it('em sala aberta, relê a presença a cada 10 s; em sala fechada, não', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    fetchRooms.mockResolvedValue([room({ active_participants: [{ nick: 'ana', joined_at: '2026-08-06T00:00:01Z' }] })])
    const { unmount } = render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(within(entryOf('ana')).getByText(/fora de escuta/)).toBeInTheDocument())

    fetchRooms.mockResolvedValue([presence(fiveMinAgo())])
    await act(async () => vi.advanceTimersByTime(10_000))
    await waitFor(() => expect(within(entryOf('ana')).getByText('em escuta')).toBeInTheDocument())
    expect(readRoomMessages.mock.calls.filter(([, , follow]) => follow).length).toBe(1)
    unmount()

    const minutes = { conclusion: 'reverter', rationale: 'mais rápido', discarded_options: [], owners: [], next_steps: [] }
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([open, { seq: 2, type: 'close', time: '2026-08-06T00:05:00Z', minutes }]),
    )
    fetchRooms.mockResolvedValue([room({ closed_at: '2026-08-06T00:05:00Z', minutes_note: 'N-0007' })])
    render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(screen.getByText(/sala fechada/i)).toBeInTheDocument())
    // B-0134: the closed state stops the timer and re-reads the room in an
    // effect, after "sala fechada" shows. The minutes link comes from that
    // read, so once it shows, the timer is gone and no read is in flight.
    await screen.findByRole('link', { name: 'N-0007' })
    const settled = fetchRooms.mock.calls.length
    await act(async () => vi.advanceTimersByTime(30_000))
    expect(fetchRooms.mock.calls.length).toBe(settled)
  })

  // T-0021 crit. 4
  // E-0006 crit. 13
  it('tem os rótulos de presença também em inglês', async () => {
    localStorage.setItem('cerne-lang', 'en')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    fetchRooms.mockResolvedValue([presence(fiveMinAgo())])
    render(
      <I18nProvider>
        <WarRoomDetail id="R1" />
      </I18nProvider>,
    )

    await waitFor(() => expect(within(entryOf('ana')).getByText('listening')).toBeInTheDocument())
    expect(within(entryOf('bia')).getByText(/^idle/)).toBeInTheDocument()
    expect(within(entryOf('bia')).getByText(/last active 5 minutes ago/)).toBeInTheDocument()
  })
})

describe('o long-poll da aba lê como a sessão (T-0021)', () => {
  const open: RoomMessage = { seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }
  const said: RoomMessage = { seq: 2, type: 'message', nick: 'bia', body: 'oi', time: '2026-08-06T00:00:02Z' }
  const sid = session().session_id

  // follow polls wait until their signal aborts, like a real fetch; inFlight
  // tracks how many are open at once (N-0140: one per tab).
  let inFlight = 0
  let maxInFlight = 0
  const hang = (signal?: AbortSignal) => {
    inFlight++
    maxInFlight = Math.max(maxInFlight, inFlight)
    return new Promise<RoomMessage[]>((_, reject) =>
      signal?.addEventListener('abort', () => {
        inFlight--
        reject(new DOMException('aborted', 'AbortError'))
      }),
    )
  }
  const follows = () => readRoomMessages.mock.calls.filter(([, , follow]) => follow)

  beforeEach(() => {
    inFlight = 0
    maxInFlight = 0
    localStorage.setItem(SESSION_KEY, JSON.stringify(session()))
    resumeRoomSession.mockResolvedValue(session())
    readRoomMessages.mockImplementation((_id, _since, follow, signal) =>
      follow ? hang(signal) : Promise.resolve([open, said]),
    )
  })

  // T-0021 crit. 1, 3
  // E-0006 crit. 7, 9
  it('com sessão guardada, a única leitura longa manda a sessão', async () => {
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(follows().at(-1)?.[4]).toBe(sid))
    expect(follows().at(-1)?.[1]).toBe(2)
    expect(maxInFlight).toBe(1)
  })

  // T-0021 crit. 1, 3
  // E-0006 crit. 7, 9
  it('401 na leitura longa: esquece a sessão, avisa e segue lendo sem sessão do mesmo ponto', async () => {
    readRoomMessages.mockImplementation((_id, _since, follow, signal, sessionID) => {
      if (!follow) return Promise.resolve([open, said])
      if (sessionID) return Promise.reject(new HTTPError('invalid session', 401))
      return hang(signal)
    })
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText(/já não era válida/)).toBeInTheDocument())
    expect(screen.getByText('Observando')).toBeInTheDocument()
    expect(localStorage.getItem(SESSION_KEY)).toBeNull()
    await waitFor(() => expect(follows().at(-1)?.[4]).toBeUndefined())
    expect(follows().at(-1)?.[1]).toBe(2)
    expect(follows().filter(([, , , , s]) => s).length).toBe(1)
    expect(maxInFlight).toBe(1)
  })

  // T-0021 crit. 1, 3
  // E-0006 crit. 7, 9
  it('depois de sair, a próxima leitura longa vai sem sessão, sem passar por 401', async () => {
    let deliver: (events: RoomMessage[]) => void = () => {}
    readRoomMessages.mockImplementation((_id, _since, follow, signal, sessionID) => {
      if (!follow) return Promise.resolve([open, said])
      if (sessionID === sid) {
        // the server answers the authenticated poll with the leave event
        return new Promise<RoomMessage[]>((resolve, reject) => {
          deliver = resolve
          signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
        })
      }
      if (sessionID) return Promise.reject(new HTTPError('invalid session', 401))
      return hang(signal)
    })
    leaveRoom.mockImplementation(() => {
      deliver([{ seq: 3, type: 'leave', nick: 'ana', time: '2026-08-06T00:00:03Z' }])
      return Promise.resolve(room({ active_participants: [] }))
    })
    render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(follows().at(-1)?.[4]).toBe(sid))
    const authenticated = follows().filter(([, , , , s]) => s).length

    fireEvent.click(screen.getByRole('button', { name: /^sair$/i }))
    await waitFor(() => expect(screen.getByText('Observando')).toBeInTheDocument())
    await waitFor(() => expect(follows().at(-1)?.[1]).toBe(3))
    expect(follows().at(-1)?.[4]).toBeUndefined()
    expect(follows().filter(([, , , , s]) => s).length).toBe(authenticated)
    expect(screen.queryByText(/já não era válida/)).not.toBeInTheDocument()
  })

  // T-0021 crit. 1, 3
  // E-0006 crit. 7, 9
  it('saída que falha (500) mantém a sessão, e a leitura longa volta a mandá-la', async () => {
    let deliver: (events: RoomMessage[]) => void = () => {}
    readRoomMessages.mockImplementation((_id, _since, follow, signal, sessionID) => {
      if (!follow) return Promise.resolve([open, said])
      if (sessionID) {
        return new Promise<RoomMessage[]>((resolve, reject) => {
          deliver = resolve
          signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
        })
      }
      return hang(signal)
    })
    // an event ends the authenticated poll while Leave is on its way
    leaveRoom.mockImplementation(() => {
      deliver([{ seq: 3, type: 'message', nick: 'bia', body: 'ainda aqui', time: '2026-08-06T00:00:03Z' }])
      return Promise.reject(new HTTPError('erro interno', 500))
    })
    render(<WarRoomDetail id="R1" />)
    await waitFor(() => expect(follows().at(-1)?.[4]).toBe(sid))

    fireEvent.click(screen.getByRole('button', { name: /^sair$/i }))
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent(/erro interno/))
    await waitFor(() => expect(follows().at(-1)?.[1]).toBe(3))
    await waitFor(() => expect(follows().at(-1)?.[4]).toBe(sid))
    expect(localStorage.getItem(SESSION_KEY)).not.toBeNull()
  })

  // T-0021 crit. 1, 3
  // E-0006 crit. 7, 9
  it('401 de uma sessão velha não apaga a sessão mais nova que outra aba guardou', async () => {
    const newer = JSON.stringify(session({ session_id: 'feedfacefeedfacefeedfacefeedface' }))
    readRoomMessages.mockImplementation((_id, _since, follow, signal, sessionID) => {
      if (!follow) return Promise.resolve([open, said])
      if (sessionID) {
        localStorage.setItem(SESSION_KEY, newer) // another tab re-joined meanwhile
        return Promise.reject(new HTTPError('invalid session', 401))
      }
      return hang(signal)
    })
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText(/já não era válida/)).toBeInTheDocument())
    expect(screen.getByText('Observando')).toBeInTheDocument()
    expect(localStorage.getItem(SESSION_KEY)).toBe(newer)
  })
})

describe('facilitação e rascunho de ata visíveis na sala (T-0022)', () => {
  const FAC = 'facfacfacfacfacfacfacfacfacfacfa'
  const open: RoomMessage = { seq: 1, type: 'open', topic: 'Fila serial', time: '2026-08-06T00:00:00Z' }
  const proposal: RoomMessage = {
    seq: 2,
    type: 'proposal',
    nick: 'ana',
    title: 'usar postgres',
    body: 'menos manutenção',
    time: '2026-08-06T00:00:02Z',
  }
  const decision: RoomMessage = {
    seq: 3,
    type: 'decision_request',
    nick: 'bia',
    title: 'adiar o deploy',
    body: 'sem janela hoje',
    time: '2026-08-06T00:00:03Z',
  }
  const resolution: RoomMessage = { seq: 4, type: 'resolution', item_id: 'I2', body: 'aceito', time: '2026-08-06T00:00:04Z' }
  const draftMinutes: Minutes = {
    conclusion: 'reverter o deploy',
    rationale: 'mais rápido',
    discarded_options: ['hotfix ao vivo'],
    owners: ['ana'],
    next_steps: ['post-mortem'],
  }
  const draft: RoomMessage = { seq: 5, type: 'minutes_draft', nick: 'grok', minutes: draftMinutes, time: '2026-08-06T00:00:05Z' }

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('a transcrição mostra proposta, pedido de decisão, resolução e rascunho de ata', async () => {
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, proposal, decision, resolution, draft]))
    render(<WarRoomDetail id="R1" />)

    const log = screen.getByRole('log')
    await waitFor(() => expect(within(log).getByText('ana propôs: usar postgres')).toBeInTheDocument())
    expect(within(log).getByText('bia pede uma decisão: adiar o deploy')).toBeInTheDocument()
    expect(within(log).getByText('Resolvido — usar postgres: aceito')).toBeInTheDocument()
    expect(within(log).getByText('grok salvou um rascunho de ata')).toBeInTheDocument()
  })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('sem facilitatorId, os itens abertos do transcript aparecem só para leitura', async () => {
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, proposal, decision, resolution]))
    render(<WarRoomDetail id="R1" />)

    const items = await screen.findByRole('region', { name: /precisa de decisão humana/i })
    await waitFor(() => expect(within(items).getByText('adiar o deploy')).toBeInTheDocument())
    expect(within(items).getByText('sem janela hoje')).toBeInTheDocument()
    expect(within(items).queryByText('usar postgres')).not.toBeInTheDocument() // resolved
    expect(within(items).queryByRole('button')).not.toBeInTheDocument()
    expect(within(items).queryByRole('textbox')).not.toBeInTheDocument()
    expect(fetchRoomPending).not.toHaveBeenCalled()
  })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('qualquer leitor vê o rascunho de ata com autor e horário, sem as ações do facilitador', async () => {
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, draft]))
    render(<WarRoomDetail id="R1" />)

    const card = await screen.findByRole('region', { name: /rascunho de ata/i })
    expect(within(card).getByText('reverter o deploy')).toBeInTheDocument()
    expect(within(card).getByText('mais rápido')).toBeInTheDocument()
    expect(within(card).getByText('post-mortem')).toBeInTheDocument()
    expect(within(card).getByText(/por grok/)).toBeInTheDocument()
    // eslint-disable-next-line testing-library/no-node-access
    expect(card.querySelector('time')).toHaveAttribute('dateTime', draft.time)
    expect(within(card).queryByRole('button')).not.toBeInTheDocument()
  })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('o facilitador encerra a sala com o rascunho em um clique', async () => {
    localStorage.setItem('warroom-facilitator--R1', FAC)
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, draft]))
    postRoomClose.mockResolvedValue(room({ closed_at: '2026-08-06T01:00:00Z', minutes: draftMinutes }))
    render(<WarRoomDetail id="R1" />)

    fireEvent.click(await screen.findByRole('button', { name: /encerrar com este rascunho/i }))
    await waitFor(() => expect(postRoomClose).toHaveBeenCalledWith('R1', FAC, draft.time, false))
    await waitFor(() => expect(screen.getByText(/sala fechada/i)).toBeInTheDocument())
    expect(screen.queryByRole('region', { name: /rascunho de ata/i })).not.toBeInTheDocument()
  })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('o fechamento em um clique nunca força itens abertos, mesmo com a caixa do formulário marcada', async () => {
    localStorage.setItem('warroom-facilitator--R1', FAC)
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, draft]))
    postRoomClose.mockResolvedValue(room({ closed_at: '2026-08-06T01:00:00Z', minutes: draftMinutes }))
    render(<WarRoomDetail id="R1" />)

    fireEvent.click(await screen.findByLabelText(/permitir fechar com itens pendentes/i))
    fireEvent.click(screen.getByRole('button', { name: /encerrar com este rascunho/i }))
    await waitFor(() => expect(postRoomClose).toHaveBeenCalledWith('R1', FAC, draft.time, false))
  })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('um rascunho trocado depois da leitura não fecha a sala: avisa e relê a transcrição', async () => {
    localStorage.setItem('warroom-facilitator--R1', FAC)
    const newer: RoomMessage = {
      ...draft,
      seq: 6,
      nick: 'ana',
      minutes: { ...draftMinutes, conclusion: 'manter o deploy' },
      time: '2026-08-06T00:00:06Z',
    }
    let follows = 0
    readRoomMessages.mockImplementation((_id, _since, follow, signal) => {
      if (!follow) return Promise.resolve([open, draft])
      follows++
      if (follows === 1) {
        // the tab's long-poll, waiting until the refusal re-issues it
        return new Promise((_, reject) => signal?.addEventListener('abort', () => reject(new Error('aborted'))))
      }
      return follows === 2 ? Promise.resolve([newer]) : new Promise(() => {})
    })
    postRoomClose.mockRejectedValue(new DraftChangedError('the minutes draft changed after it was reviewed'))
    render(<WarRoomDetail id="R1" />)

    fireEvent.click(await screen.findByRole('button', { name: /encerrar com este rascunho/i }))
    await waitFor(() => expect(postRoomClose).toHaveBeenCalledWith('R1', FAC, draft.time, false))
    await waitFor(() => expect(screen.getByText(/o rascunho mudou/i)).toBeInTheDocument())
    const card = screen.getByRole('region', { name: /rascunho de ata/i })
    await waitFor(() => expect(within(card).getByText('manter o deploy')).toBeInTheDocument())
    expect(screen.queryByText(/sala fechada/i)).not.toBeInTheDocument()
  })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('o facilitador carrega o rascunho no formulário de encerramento para editar antes', async () => {
    localStorage.setItem('warroom-facilitator--R1', FAC)
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, draft]))
    render(<WarRoomDetail id="R1" />)

    fireEvent.click(await screen.findByRole('button', { name: /editar no formulário/i }))
    // eslint-disable-next-line testing-library/no-node-access
    expect(screen.getByText(/encerrar sala com ata/i).closest('details')).toHaveAttribute('open')
    expect(screen.getByLabelText(/^conclusão$/i)).toHaveValue('reverter o deploy')
    expect(screen.getByLabelText(/^justificativa$/i)).toHaveValue('mais rápido')
    expect(screen.getByLabelText(/opções descartadas \(uma por linha\)/i)).toHaveValue('hotfix ao vivo')
    expect(screen.getByLabelText(/responsáveis \(um por linha\)/i)).toHaveValue('ana')
    expect(screen.getByLabelText(/próximos passos \(um por linha\)/i)).toHaveValue('post-mortem')
    expect(postRoomClose).not.toHaveBeenCalled()
  })

  const closeEvent: RoomMessage = { seq: 9, type: 'close', time: '2026-08-06T01:00:00Z', minutes: draftMinutes }
  const ana = { nick: 'ana', joined_at: '2026-08-06T00:00:01Z' }
  const bia = { nick: 'bia', joined_at: '2026-08-06T00:00:02Z' }

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('sala fechada conta e lista quem participou, inclusive quem saiu', async () => {
    const closedRoom = room({ closed_at: '2026-08-06T01:00:00Z', participants: [ana, bia], active_participants: [ana] })
    fetchRooms.mockResolvedValue([closedRoom])
    render(<WarRoom />)
    await waitFor(() => expect(screen.getByText('2 participante(s)')).toBeInTheDocument())
    cleanup()

    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, closeEvent]))
    render(<WarRoomDetail id="R1" />)
    const roster = screen.getByRole('region', { name: /participantes/i })
    await waitFor(() => expect(within(roster).getByText('bia')).toBeInTheDocument())
    expect(within(roster).getByText('ana')).toBeInTheDocument()
  })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('sala fechada antiga, sem lista de ativos, mostra o roster histórico', async () => {
    const legacy = room({ closed_at: '2026-08-06T01:00:00Z', participants: [ana], active_participants: null })
    fetchRooms.mockResolvedValue([legacy])
    render(<WarRoom />)
    await waitFor(() => expect(screen.getByText('1 participante(s)')).toBeInTheDocument())
    cleanup()

    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, closeEvent]))
    render(<WarRoomDetail id="R1" />)
    const roster = screen.getByRole('region', { name: /participantes/i })
    await waitFor(() => expect(within(roster).getByText('ana')).toBeInTheDocument())
    expect(within(roster).queryByText(/ninguém entrou/i)).not.toBeInTheDocument()
  })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it.each([
    ['sucesso', () => Promise.resolve(room({ active_participants: [] }))],
    ['401', () => Promise.reject(new HTTPError('invalid room session', 401))],
  ])('sair (%s) não apaga a sessão mais nova que outra aba guardou', async (_case, answer) => {
    localStorage.setItem(SESSION_KEY, JSON.stringify(session()))
    resumeRoomSession.mockResolvedValue(session())
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open]))
    const newer = JSON.stringify(session({ session_id: 'feedfacefeedfacefeedfacefeedface' }))
    leaveRoom.mockImplementation(() => {
      localStorage.setItem(SESSION_KEY, newer) // another tab re-joined meanwhile
      return answer()
    })
    render(<WarRoomDetail id="R1" />)

    fireEvent.click(await screen.findByRole('button', { name: /^sair$/i }))
    await waitFor(() => expect(screen.getByText('Observando')).toBeInTheDocument())
    expect(localStorage.getItem(SESSION_KEY)).toBe(newer)
  })

  // A minutes JSON without its lists, as a server before the T-0022 fix served it.
  const bare = {
    conclusion: 'conclusão sem listas',
    rationale: 'justificativa sem listas',
    discarded_options: null,
    owners: null,
    next_steps: null,
  } as unknown as Minutes

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('um rascunho com listas null aparece e carrega no formulário', async () => {
    localStorage.setItem('warroom-facilitator--R1', FAC)
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, { ...draft, minutes: bare }]))
    render(<WarRoomDetail id="R1" />)

    const card = await screen.findByRole('region', { name: /rascunho de ata/i })
    expect(within(card).getByText('conclusão sem listas')).toBeInTheDocument()
    fireEvent.click(within(card).getByRole('button', { name: /editar no formulário/i }))
    expect(screen.getByLabelText(/^conclusão$/i)).toHaveValue('conclusão sem listas')
    expect(screen.getByLabelText(/responsáveis \(um por linha\)/i)).toHaveValue('')
  })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('a ata de uma sala fechada com listas null aparece', async () => {
    readRoomMessages.mockImplementationOnce(() =>
      Promise.resolve([open, { seq: 2, type: 'close', time: '2026-08-06T00:05:00Z', minutes: bare }]),
    )
    render(<WarRoomDetail id="R1" />)

    await waitFor(() => expect(screen.getByText('conclusão sem listas')).toBeInTheDocument())
    expect(screen.getByText(/ata da sala/i)).toBeInTheDocument()
  })

  // T-0022 crit. 3, 4
  // E-0006 crit. 12, 13
  it('o rascunho salvo pela facilitação mostra o papel traduzido, não o token', async () => {
    const byFacilitator = { ...draft, nick: 'facilitator' }
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, byFacilitator]))
    render(<WarRoomDetail id="R1" />)

    const card = await screen.findByRole('region', { name: /rascunho de ata/i })
    expect(within(card).getByText(/pela facilitação/)).toBeInTheDocument()
    expect(within(screen.getByRole('log')).getByText('A facilitação salvou um rascunho de ata')).toBeInTheDocument()
    expect(screen.queryByText(/facilitator/)).not.toBeInTheDocument()
    cleanup()

    localStorage.setItem('cerne-lang', 'en')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, byFacilitator]))
    render(
      <I18nProvider>
        <WarRoomDetail id="R1" />
      </I18nProvider>,
    )
    const enCard = await screen.findByRole('region', { name: /minutes draft/i })
    expect(within(enCard).getByText(/by the facilitator/)).toBeInTheDocument()
    expect(within(screen.getByRole('log')).getByText('The facilitator saved a minutes draft')).toBeInTheDocument()
  })

  // T-0022 crit. 4
  // E-0006 crit. 13
  it('tem os textos novos também em inglês', async () => {
    localStorage.setItem('cerne-lang', 'en')
    localStorage.setItem('warroom-facilitator--R1', FAC)
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, proposal, decision, resolution, draft]))
    render(
      <I18nProvider>
        <WarRoomDetail id="R1" />
      </I18nProvider>,
    )

    const log = screen.getByRole('log')
    await waitFor(() => expect(within(log).getByText('ana proposed: usar postgres')).toBeInTheDocument())
    expect(within(log).getByText('bia asks for a decision: adiar o deploy')).toBeInTheDocument()
    expect(within(log).getByText('Resolved — usar postgres: aceito')).toBeInTheDocument()
    expect(within(log).getByText('grok saved a minutes draft')).toBeInTheDocument()
    const card = screen.getByRole('region', { name: /minutes draft/i })
    expect(within(card).getByText(/by grok/)).toBeInTheDocument()
    expect(within(card).getByRole('button', { name: 'Close with this draft' })).toBeInTheDocument()
    expect(within(card).getByRole('button', { name: 'Edit in the close form' })).toBeInTheDocument()
  })

  // T-0022 crit. 4
  // E-0006 crit. 13
  it('o texto de leitura dos itens existe nos dois idiomas', async () => {
    localStorage.setItem('cerne-lang', 'en')
    readRoomMessages.mockImplementationOnce(() => Promise.resolve([open, decision]))
    render(
      <I18nProvider>
        <WarRoomDetail id="R1" />
      </I18nProvider>,
    )
    const items = await screen.findByRole('region', { name: /needs a human decision/i })
    await waitFor(() => expect(within(items).getByText(/only the facilitator resolves/i)).toBeInTheDocument())
  })
})
