import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  ChatRunsError,
  decideDream,
  DraftChangedError,
  fetchEvents,
  fetchPendings,
  fetchSettings,
  fetchState,
  HTTPError,
  postRoomClose,
  postMirrorSync,
  putSetting,
  recompileWiki,
  registerChatCandidate,
  renameProject,
  saveEntityContent,
  saveFeatureDoc,
  setApiProject,
  streamChat,
  unsetSetting,
} from './api'

function streamResponse(chunks: string[]): Response {
  const encoder = new TextEncoder()
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const c of chunks) controller.enqueue(encoder.encode(c))
      controller.close()
    },
  })
  return new Response(body, { status: 200 })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('streamChat (F-0244 critério 4b): consome tanto deltas quanto o evento único do fallback', () => {
  it('stream de deltas: cada linha vira onDelta, a última linha é o terminal', async () => {
    setApiProject('proj-x')
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(streamResponse([`{"delta":"ol"}\n{"delta":"á"}\n`, `{"answered":true,"reply":"olá"}\n`])),
    )
    const deltas: string[] = []
    const res = await streamChat([{ role: 'user', content: 'oi' }], undefined, (d) => deltas.push(d))
    expect(deltas).toEqual(['ol', 'á'])
    expect(res).toEqual({ answered: true, reply: 'olá' })
  })

  it('fallback sem streamer: corpo de um evento único compacto (F-0244) é o próprio terminal, sem deltas', async () => {
    setApiProject('proj-x')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(streamResponse([`{"answered":true,"reply":"tudo de uma vez"}\n`])))
    const deltas: string[] = []
    const res = await streamChat([{ role: 'user', content: 'oi' }], undefined, (d) => deltas.push(d))
    expect(deltas).toEqual([])
    expect(res).toEqual({ answered: true, reply: 'tudo de uma vez' })
  })
})

describe('streamChat (F-0323): confirmação presa ao turno', () => {
  it('o corpo leva conversation_id e confirm_turn, e as mensagens só com role/content', async () => {
    setApiProject('proj-x')
    const fetch = vi.fn().mockResolvedValue(streamResponse([`{"answered":true,"reply":"ok"}\n`]))
    vi.stubGlobal('fetch', fetch)
    await streamChat(
      [
        { role: 'assistant', content: 'card', noExec: true },
        { role: 'user', content: 'Confirmado' },
      ],
      { confirm: true, conversationId: 'c1', confirmTurn: 0 },
      () => {},
    )
    const body = JSON.parse(fetch.mock.calls[0][1].body)
    expect(body.conversation_id).toBe('c1')
    expect(body.confirm_turn).toBe(0)
    expect(body.confirm).toBe(true)
    expect(body.messages).toEqual([
      { role: 'assistant', content: 'card' },
      { role: 'user', content: 'Confirmado' },
    ])
  })
})

describe('streamChat (F-0323 C20): o resultado das tools volta ao transcript', () => {
  it('a mensagem com execuções leva um resumo compacto (verbo, ok e ids, ou o código do erro)', async () => {
    setApiProject('proj-x')
    const fetch = vi.fn().mockResolvedValue(streamResponse([`{"answered":true,"reply":"ok"}\n`]))
    vi.stubGlobal('fetch', fetch)
    await streamChat(
      [
        { role: 'user', content: 'registra' },
        {
          role: 'assistant',
          content: 'Feito.',
          runs: [
            { tool: 'cerne', verb: 'reference new', args: ['T'], result: { ok: true, id: 'R-0001', ids: ['R-0001', 'F-0001'], output: '' } },
            { tool: 'cerne', verb: 'feature approve', args: ['F-0001'], result: { ok: false, output: '', error: { code: 'lifecycle_denied', message: 'x' } } },
          ],
        },
        { role: 'assistant', content: 'Nada.', noRuns: true },
        { role: 'user', content: 'e agora?' },
      ],
      { conversationId: 'c1' },
      () => {},
    )
    const sent = JSON.parse(fetch.mock.calls[0][1].body).messages as { role: string; content: string }[]
    expect(sent[0]).toEqual({ role: 'user', content: 'registra' })
    expect(sent[1].content).toBe(
      'Feito.\n\n[execuções deste turno]\n- reference new: ok R-0001, F-0001\n- feature approve: erro lifecycle_denied',
    )
    expect(sent[2].content).toBe('Nada.\n\n[execuções deste turno]\n- nenhuma')
  })
})

describe('streamChat (F-0323 C6): escritas antes de uma falha chegam ao humano', () => {
  it('um 500 com runs vira ChatRunsError carregando as execuções e a mensagem', async () => {
    setApiProject('proj-x')
    const runs = [{ tool: 'cerne', verb: 'reference new', args: ['T'], result: { ok: true, id: 'R-0004', output: '' } }]
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: 'tool-use loop exceeded its round limit', runs }), { status: 500 })),
    )
    const err = await streamChat([{ role: 'user', content: 'oi' }], undefined, () => {}).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ChatRunsError)
    expect((err as ChatRunsError).message).toBe('tool-use loop exceeded its round limit')
    expect((err as ChatRunsError).runs).toEqual(runs)
  })
})

describe('recompileWiki (F-0316)', () => {
  it('409 é "compilação em andamento", não falha nem sucesso', async () => {
    setApiProject('proj-x')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"compiled":false,"busy":true}', { status: 409 })))
    expect(await recompileWiki()).toEqual({ compiled: false, busy: true })
  })
})

describe('settings API (F-0315 critérios 5 e 8): escopo do projeto ativo da aba, valor JSON tipado', () => {
  const ok = () => new Response(JSON.stringify({ settings: [], files: {} }), { status: 200 })

  it('fetchSettings lê as settings do projeto ativo da aba (F-0288)', async () => {
    setApiProject('p2')
    const fetch = vi.fn().mockResolvedValue(ok())
    vi.stubGlobal('fetch', fetch)
    expect(await fetchSettings()).toEqual({ settings: [], files: {} })
    expect(fetch.mock.calls[0][0]).toBe('/api/projects/p2/settings')
  })

  it('putSetting grava no escopo pedido com booleano JSON, nunca a string "false"', async () => {
    setApiProject('p2')
    const fetch = vi.fn().mockResolvedValue(ok())
    vi.stubGlobal('fetch', fetch)
    // A resposta da escrita já é a view nova (F-0314): devolvida, não descartada (crítica C5).
    expect(await putSetting('mindmap.enabled', 'host', false)).toEqual({ settings: [], files: {} })
    const [url, init] = fetch.mock.calls[0]
    expect(url).toBe('/api/projects/p2/settings/mindmap.enabled')
    expect(init.method).toBe('PUT')
    expect(init.body).toBe('{"scope":"host","value":false}')
  })

  it('unsetSetting remove a chave do escopo via DELETE ?scope=', async () => {
    setApiProject('p2')
    const fetch = vi.fn().mockResolvedValue(ok())
    vi.stubGlobal('fetch', fetch)
    expect(await unsetSetting('graph.enabled', 'project')).toEqual({ settings: [], files: {} })
    const [url, init] = fetch.mock.calls[0]
    expect(url).toBe('/api/projects/p2/settings/graph.enabled?scope=project')
    expect(init.method).toBe('DELETE')
  })

  it('resposta não-ok rejeita com a mensagem do servidor', async () => {
    setApiProject('p2')
    const fail = () => new Response(JSON.stringify({ error: 'config file is locked by another writer' }), { status: 409 })
    vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => fail()))
    await expect(putSetting('wiki.enabled', 'project', true)).rejects.toThrow('config file is locked by another writer')
    await expect(unsetSetting('wiki.enabled', 'project')).rejects.toThrow('config file is locked by another writer')
    await expect(fetchSettings()).rejects.toThrow('config file is locked by another writer')
  })

  it('a recusa de uma escrita carrega o status, para a tela decidir se nova tentativa ajuda (crítica C8)', async () => {
    setApiProject('p2')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: 'bad' }), { status: 422 })))
    const err = await putSetting('graph.enabled', 'project', false).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(HTTPError)
    expect((err as HTTPError).status).toBe(422)
    const del = await unsetSetting('graph.enabled', 'project').catch((e: unknown) => e)
    expect((del as HTTPError).status).toBe(422)
  })

  it('renameProject faz PUT JSON no projeto ativo e devolve o nome gravado (F-0331)', async () => {
    setApiProject('p2')
    const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ name: 'Núcleo' }), { status: 200 }))
    vi.stubGlobal('fetch', fetch)
    expect(await renameProject('Núcleo')).toBe('Núcleo')
    const [url, init] = fetch.mock.calls[0]
    expect(url).toBe('/api/projects/p2/project/name')
    expect(init.method).toBe('PUT')
    expect(init.headers).toEqual({ 'Content-Type': 'application/json' })
    expect(init.body).toBe('{"name":"Núcleo"}')

    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: 'busy' }), { status: 409 })))
    const err = await renameProject('Núcleo').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(HTTPError)
    expect((err as HTTPError).status).toBe(409)
  })
})

describe('fetchPendings (F-0334)', () => {
  it('manda só os filtros não vazios ao projeto ativo e devolve .pendings', async () => {
    setApiProject('p2')
    const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ pendings: [] }), { status: 200 }))
    vi.stubGlobal('fetch', fetch)
    expect(await fetchPendings({ state: 'resolved', from: 'F-0331', component: '' })).toEqual([])
    expect(fetch).toHaveBeenCalledWith('/api/projects/p2/pendings?state=resolved&from=F-0331')
  })

  it('um 400 rejeita com a mensagem do servidor', async () => {
    setApiProject('p2')
    const msg = 'invalid pending state "x": want one of open, resolved, dropped, promoted, all'
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: msg }), { status: 400 })))
    await expect(fetchPendings({ state: 'x' })).rejects.toThrow(msg)
  })
})

describe('registerChatCandidate (F-0375 crit. 6)', () => {
  it('envia o modelo da conversa: a spec fica gravada como escrita por ele', async () => {
    setApiProject('proj-x')
    const fetchMock = vi.fn().mockResolvedValue(new Response('{"feature":{"id":"F-0001"}}', { status: 201 }))
    vi.stubGlobal('fetch', fetchMock)
    await registerChatCandidate('T', '# T\n\n## Problema\nx', [], [], '', '', '', '', 'claude-opus-5-5')
    const body = JSON.parse(fetchMock.mock.calls[0][1].body as string)
    expect(body.model).toBe('claude-opus-5-5')
  })
})

describe('streamChat (F-0436 critério 4): o contexto do turno', () => {
  const context = [{ id: 'D-0001', title: 'Fonte da verdade', kind: 'decision', state: 'active' }]

  it('o context da linha terminal chega na resposta (stream e linha única)', async () => {
    setApiProject('proj-x')
    const terminal = `{"answered":true,"reply":"ok","context":${JSON.stringify(context)}}\n`
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(streamResponse([`{"delta":"o"}\n`, terminal])))
    expect((await streamChat([{ role: 'user', content: 'oi' }], undefined, () => {})).context).toEqual(context)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(streamResponse([terminal])))
    expect((await streamChat([{ role: 'user', content: 'oi' }], undefined, () => {})).context).toEqual(context)
  })

  it('o context nunca volta ao servidor: o corpo da requisição só leva role/content', async () => {
    setApiProject('proj-x')
    const fetch = vi.fn().mockResolvedValue(streamResponse([`{"answered":true,"reply":"ok"}\n`]))
    vi.stubGlobal('fetch', fetch)
    await streamChat(
      [
        { role: 'user', content: 'oi' },
        { role: 'assistant', content: 'olá', context: context as never },
        { role: 'user', content: 'e agora?' },
      ],
      undefined,
      () => {},
    )
    expect(fetch.mock.calls[0][1].body).not.toContain('context')
  })
})

describe('content saves (F-0464 critério 6)', () => {
  const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status })

  it('saveFeatureDoc without a hash sends the same request as before', async () => {
    setApiProject('proj-x')
    const fetch = vi.fn().mockResolvedValue(json(200, { saved: true }))
    vi.stubGlobal('fetch', fetch)
    expect(await saveFeatureDoc('F-1', 'spec', '# S')).toEqual({ ok: true })
    expect(fetch).toHaveBeenCalledWith('/api/projects/proj-x/features/F-1/docs/spec', {
      method: 'PUT',
      headers: { 'Content-Type': 'text/markdown' },
      body: '# S',
    })
  })

  it('If-Match goes only when there is a base hash', async () => {
    setApiProject('proj-x')
    const fetch = vi.fn().mockImplementation(async () => json(200, { saved: true }))
    vi.stubGlobal('fetch', fetch)
    await saveFeatureDoc('F-1', 'plan', '# P', 'abc')
    await saveEntityContent('note', 'N-1', '# N', 'def')
    await saveEntityContent('note', 'N-1', '# N')
    expect(fetch.mock.calls[0][1].headers).toEqual({ 'Content-Type': 'text/markdown', 'If-Match': 'abc' })
    expect(fetch.mock.calls[1][1].headers).toEqual({ 'Content-Type': 'text/markdown', 'If-Match': 'def' })
    expect(fetch.mock.calls[2][1].headers).toEqual({ 'Content-Type': 'text/markdown' })
  })

  it.each([
    ['decision', 'D-1', '/api/projects/proj-x/decisions/D-1/content'],
    ['note', 'N-1', '/api/projects/proj-x/notes/N-1/content'],
    ['runbook', 'RB-1', '/api/projects/proj-x/runbooks/RB-1/content'],
  ] as const)('saveEntityContent(%s) PUTs raw markdown to its content route', async (kind, id, url) => {
    setApiProject('proj-x')
    const fetch = vi.fn().mockResolvedValue(json(200, { saved: true }))
    vi.stubGlobal('fetch', fetch)
    expect(await saveEntityContent(kind, id, 'body', 'h')).toEqual({ ok: true })
    expect(fetch).toHaveBeenCalledWith(url, {
      method: 'PUT',
      headers: { 'Content-Type': 'text/markdown', 'If-Match': 'h' },
      body: 'body',
    })
  })

  it('a 409 becomes a typed conflict with the backend content and hash', async () => {
    setApiProject('proj-x')
    const body = { error: 'the document changed in the backend since it was loaded', content: 'theirs', content_hash: 'h2' }
    vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => json(409, body)))
    const want = { ok: false, error: body.error, conflict: { content: 'theirs', hash: 'h2' } }
    expect(await saveEntityContent('note', 'N-1', 'mine', 'h1')).toEqual(want)
    expect(await saveFeatureDoc('F-1', 'spec', 'mine', 'h1')).toEqual(want)
  })

  it.each([422, 500])('a %i is a plain error, no conflict', async (status) => {
    setApiProject('proj-x')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(json(status, { error: 'entity is not live — append an erratum instead' })))
    expect(await saveEntityContent('decision', 'D-1', 'x', 'h')).toEqual({
      ok: false,
      error: 'entity is not live — append an erratum instead',
    })
  })
})

describe('postRoomClose com o rascunho revisado (T-0022)', () => {
  const json = (status: number, body: unknown) =>
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('manda use_draft com o updated_at do rascunho que o facilitador viu', async () => {
    setApiProject('proj-x')
    const fetch = vi.fn().mockResolvedValue(json(200, { id: 'R1' }))
    vi.stubGlobal('fetch', fetch)

    await postRoomClose('R1', 'fac', '2026-11-25T14:02:03.456789Z', false)

    expect(fetch.mock.calls[0][0]).toBe('/api/projects/proj-x/rooms/R1/close')
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({
      facilitator_id: 'fac',
      use_draft: true,
      draft_updated_at: '2026-11-25T14:02:03.456789Z',
      allow_open_items: false,
    })
  })

  // T-0022 crit. 3
  // E-0006 crit. 12
  it('um 409 com draft_changed vira DraftChangedError; os outros 409, não', async () => {
    setApiProject('proj-x')
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(json(409, { error: 'the minutes draft changed after it was reviewed', draft_changed: true })),
    )
    await expect(postRoomClose('R1', 'fac', '2026-11-25T14:02:03Z')).rejects.toBeInstanceOf(DraftChangedError)

    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(json(409, { error: 'room has open facilitation items' })))
    const other = await postRoomClose('R1', 'fac', '2026-11-25T14:02:03Z').catch((e: unknown) => e)
    expect(other).toBeInstanceOf(Error)
    expect(other).not.toBeInstanceOf(DraftChangedError)
    expect((other as Error).message).toBe('room has open facilitation items')
  })
})

describe('one opening, one request (F-0708)', () => {
  // F-0708 crit. 19
  it.each([
    ['/state', () => fetchState(), { features: [] }],
    ['/events', () => fetchEvents(), { events: [] }],
  ])('shares %s between callers of the same instant, and asks again later', async (path, load, body) => {
    const urls: string[] = []
    vi.stubGlobal('fetch', async (url: string) => {
      urls.push(url)
      return new Response(JSON.stringify(body), { status: 200 })
    })
    await Promise.all([load(), load()])
    expect(urls.filter((u) => u.endsWith(path))).toHaveLength(1)
    await new Promise((r) => setTimeout(r, 0))
    await load()
    expect(urls.filter((u) => u.endsWith(path))).toHaveLength(2)
    vi.unstubAllGlobals()
  })
})

describe('postMirrorSync (F-0487)', () => {
  // F-0487 crit. 3
  it('separa o 409 de sync em andamento do 409 de espelho desligado pelo reason, não pelo texto', async () => {
    const reply = (reason: string) => new Response(JSON.stringify({ error: 'qualquer texto', reason }), { status: 409 })
    vi.stubGlobal('fetch', vi.fn().mockResolvedValueOnce(reply('running')).mockResolvedValueOnce(reply('off')))
    expect(await postMirrorSync()).toEqual({ kind: 'busy' })
    expect(await postMirrorSync()).toEqual({ kind: 'off' })
  })
})

describe('decideDream (F-0740)', () => {
  // F-0740 crit. 5, 7: what the screen shows after the accept comes from here
  it('brings the second note and the commands of the accept', async () => {
    const got = { id: 'N-0003', diff: '', memory_dir: '', also: 'N-0004', record: ['cerne decision new "T" --file <file>'] }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ ...got, proposal: {}, edit: 'text' }), { status: 200 })))
    expect(await decideDream('1', 'accept', '', 'both')).toEqual({ ok: true, ...got })
  })
})
