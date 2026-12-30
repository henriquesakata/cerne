import { useEffect, useId, useState, type FormEvent } from 'react'
import {
  createIdea,
  dropIdea,
  editIdea,
  fetchIdeas,
  fetchMirror,
  getApiProject,
  HTTPError,
  ideaToNote,
  postMirrorSync,
  promoteIdea,
  restoreIdea,
  SimilarExists,
  StaleIdea,
  type DupMatch,
  type Idea,
  type MirrorOverview,
} from './api'
import { Chevron, ExpandAll, useExpanded } from './Expand'
import { When } from './Handoffs'
import { isImported, markSeen, readSeen } from './ideasSeen'
import { useT, type Messages } from './i18n'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import Markdown from './Markdown'
import MirrorBadge from './MirrorBadge'
import Tag from './Tag'

// A submission keeps the fields as typed (raw), so success clears only what
// was not edited while it was in flight (C4).
type Submission = { title: string; body: string; facets: string[]; components: string[]; token: string; raw: [string, string, string, string] }

// newToken identifies one capture submission (C2). Not crypto.randomUUID: a
// remote `cerne serve` over plain http is not a secure context.
const newToken = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`

// refusal says a known server refusal in the UI's language (the F-0315
// pattern); anything else keeps the server's text.
function refusal(err: unknown, t: Messages): string {
  const msg = err instanceof Error ? err.message : String(err)
  if (!(err instanceof HTTPError) || err.status !== 422) return msg
  const r = t.ideas.refusals
  if (msg.startsWith('the idea title cannot be empty')) return r.textRequired
  if (msg.startsWith('the idea title must be a single line')) return r.titleMultiline
  if (msg.startsWith('unknown facet')) return r.unknownFacet
  if (msg.startsWith('the idea is not active')) return r.notActive
  if (msg.startsWith('--module is required')) return r.moduleRequired
  if (msg.startsWith('a live feature with this title already exists')) return r.duplicateTitle
  return msg
}

const csv = (s: string) =>
  s
    .split(',')
    .map((x) => x.trim())
    .filter(Boolean)

// The idea's states as the #/ideas filter shows them (F-0416), in the order and
// with the chips of the pendings' (F-0419: the idea follows their pattern).
const IDEA_STATES = ['active', 'resolved', 'dropped', 'promoted', 'all'] as const
type StateFilter = (typeof IDEA_STATES)[number]
export const CHIP: Record<Exclude<Idea['state'], 'active'>, string> = {
  resolved: 'chip-done',
  dropped: 'chip-obsolete',
  promoted: 'chip-implemented',
}

// parseSearch reads #/ideas?…&search=… (F-0620), kept in the address like the state.
function parseSearch(hash: string): string {
  const i = hash.indexOf('?')
  return new URLSearchParams(i < 0 ? '' : hash.slice(i + 1)).get('search') ?? ''
}

// parseState reads #/ideas?state=…; no state is active, and an unknown one is
// read as active with `bad` set, so the screen rewrites the hash (as #/pendings, C9).
function parseState(hash: string): { state: StateFilter; bad: boolean } {
  const i = hash.indexOf('?')
  const raw = new URLSearchParams(i < 0 ? '' : hash.slice(i + 1)).get('state')
  const bad = raw !== null && !(IDEA_STATES as readonly string[]).includes(raw)
  return { state: raw === null || bad ? 'active' : (raw as StateFilter), bad }
}
const stateHash = (s: StateFilter, search = '') => `#/ideas?state=${s}${search ? `&search=${encodeURIComponent(search)}` : ''}`

// SEARCH_DELAY waits for the typing to pause before it asks the server (F-0620).
const SEARCH_DELAY = 250

// ideaSummary is the row's one-line text: the title (F-0419), 280 chars at
// most — a legacy idea's title is its whole first line — so a long one neither
// pushes the others off screen nor fills the DOM while collapsed (C10); the
// body only mounts with the row open.
const PREVIEW = 280
const ideaSummary = (i: Idea, open: boolean) => (open ? i.title : i.title.slice(0, PREVIEW))

// IdeasPanel (F-0312): captura e triagem de ideias, não elaboração. Mesmo
// contrato do `cerne idea new` — só o texto é exigido, tags opcionais. Ao vivo
// via useLiveLoad (F-0031); falha na captura mantém o texto e oferece tentar
// de novo (F-0300). Com `hash` é a tela #/ideas (F-0416): h1, todas as ideias
// e o filtro de estado no endereço; sem ele, o painel do Backlog (só ativas).
// `noFlow` (F-0809): sem fluxo de features, a ideia sai da fila sem ser promovida.
export default function IdeasPanel({ modules, onPromoted, hash, noFlow = false }: { modules: string[]; onPromoted: (ideaId: string) => void; hash?: string; noFlow?: boolean }) {
  const { t, lang } = useT()
  const page = hash !== undefined
  const { state, bad } = parseState(hash ?? '')
  useEffect(() => {
    if (page && bad) window.location.replace(stateHash('active', search)) // in place: Back skips the dead link
  }, [page, bad])
  // F-0620: the page keeps the search in the hash; the Backlog panel keeps it here.
  const [localSearch, setLocalSearch] = useState('')
  const search = page ? parseSearch(hash ?? '') : localSearch
  const [typed, setTyped] = useState(search)
  useEffect(() => setTyped(search), [search]) // Back, or a pill, moved the address
  useEffect(() => {
    if (typed.trim() === search) return
    const id = setTimeout(() => {
      const next = typed.trim()
      if (page) window.location.replace(stateHash(state, next)) // in place: typing adds no history entry
      else setLocalSearch(next)
    }, SEARCH_DELAY)
    return () => clearTimeout(id)
  }, [typed, search, page, state])
  const load = useLiveLoad(() => fetchIdeas(page ? 'all' : undefined, search), [search])
  const ofState = (s: StateFilter) => (load.data ?? []).filter((i) => s === 'all' || i.state === s)
  const shown = page ? ofState(state) : (load.data ?? [])
  const x = useExpanded()
  const detailPrefix = useId()
  const [text, setText] = useState('')
  const [body, setBody] = useState('')
  const [facets, setFacets] = useState('')
  const [components, setComponents] = useState('')
  const [sending, setSending] = useState(false)
  // The failed submission, kept whole (token included) for "Tentar de novo".
  const [failed, setFailed] = useState<{ error: string; sub: Submission } | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  // Com 2+ módulos o core exige --module: o Promover abre o select primeiro.
  const [choosing, setChoosing] = useState<string | null>(null)
  const [module, setModule] = useState('')
  // A promote refused by the duplicate guard (C9): its similars, and a force.
  const [similar, setSimilar] = useState<{ id: string; matches: DupMatch[] } | null>(null)
  // Drop is terminal (C11): a click opens the confirmation, with an optional reason.
  const [dropping, setDropping] = useState<string | null>(null)
  const [reason, setReason] = useState('')
  // Virar nota (F-0571): a click asks first; after the act the note's id stays as a link.
  const [noting, setNoting] = useState<string | null>(null)
  const [madeNote, setMadeNote] = useState<{ idea: string; note: string } | null>(null)
  // F-0620: the editor of one active idea; version is the updated_at it read.
  const [editing, setEditing] = useState<{ id: string; title: string; body: string; version: string } | null>(null)
  const [editError, setEditError] = useState<{ message: string; newer?: Idea } | null>(null)
  const needsModule = modules.length >= 2
  const date = (iso: string) => new Date(iso).toLocaleDateString(lang)

  // F-0487: the mirror's state for the Sync button and the last-sync line; a
  // failure to read it only hides them (the Mirror tab reports it).
  const mirror = useLiveLoad<MirrorOverview | null>(() => (page ? fetchMirror() : Promise.resolve(null)), [page])
  const [syncing, setSyncing] = useState(false)
  const [syncNote, setSyncNote] = useState<{ alert: boolean; text: string } | null>(null)
  const runSync = () => {
    if (syncing) return
    setSyncing(true)
    setSyncNote(null)
    postMirrorSync()
      .then((o) => {
        if (o.kind === 'busy') setSyncNote({ alert: false, text: t.ideas.sync.busy })
        if (o.kind === 'off') setSyncNote({ alert: false, text: t.ideas.sync.off })
        if (o.kind === 'error') setSyncNote({ alert: true, text: t.ideas.sync.failed(o.message) })
        return Promise.all([load.reload(), mirror.reload()])
      })
      .finally(() => setSyncing(false))
  }

  // F-0487 crit. 7: the imported ideas on screen count as seen; the ones not
  // seen before keep the "new" chip while the screen stays open.
  const [fresh, setFresh] = useState<ReadonlySet<string>>(new Set())
  useEffect(() => {
    if (!page || load.data === null) return
    const pid = getApiProject()
    const seen = readSeen(pid)
    if (!seen) return
    // Only added to: a search (F-0620) lists just the matches, so an id missing
    // here is not one to forget (B-0157).
    const unseen = shown.filter((i) => isImported(i) && !seen.has(i.id)).map((i) => i.id)
    if (unseen.length === 0) return
    setFresh((prev) => new Set([...prev, ...unseen]))
    markSeen(pid, [...seen, ...unseen])
  }, [page, load.data, state]) // shown derives from load.data and state

  const send = (sub: Submission) => {
    if (sending) return
    setSending(true)
    setFailed(null)
    createIdea(sub.title, sub.body, sub.facets, sub.components, sub.token)
      .then(() => {
        const [rt, rb, rf, rc] = sub.raw
        setText((cur) => (cur === rt ? '' : cur))
        setBody((cur) => (cur === rb ? '' : cur))
        setFacets((cur) => (cur === rf ? '' : cur))
        setComponents((cur) => (cur === rc ? '' : cur))
        setActionError(null) // C18: a later success clears an older failure
        return load.reload()
      })
      .catch((err: unknown) => setFailed({ error: refusal(err, t), sub }))
      .finally(() => setSending(false))
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const title = text.trim()
    if (title === '') return
    send({
      title,
      body: body.trim(),
      facets: csv(facets),
      components: csv(components),
      token: newToken(),
      raw: [text, body, facets, components],
    })
  }

  const act = (id: string, run: () => Promise<unknown>, after?: () => void) => {
    setBusy(id)
    setActionError(null)
    setSimilar(null)
    run()
      .then(() => {
        setChoosing(null)
        setDropping(null)
        after?.()
        return load.reload()
      })
      .catch((err: unknown) => {
        if (err instanceof SimilarExists) setSimilar({ id, matches: err.matches })
        else setActionError(refusal(err, t))
      })
      .finally(() => setBusy(null))
  }
  const promoteAs = (i: Idea, force: boolean) =>
    act(i.id, () => promoteIdea(i.id, needsModule ? module : '', force), () => onPromoted(i.id))
  const promote = (i: Idea) => {
    if (needsModule && choosing !== i.id) {
      setChoosing(i.id)
      setModule(modules[0])
      return
    }
    promoteAs(i, false)
  }

  const startEdit = (i: Idea) => {
    setEditing({ id: i.id, title: i.title, body: i.body ?? '', version: i.updated_at })
    setEditError(null)
  }
  const saveEdit = (i: Idea) => {
    if (!editing) return
    if (editing.title.trim() === i.title && editing.body.trim() === (i.body ?? '').trim()) {
      setEditing(null) // nothing to save
      return
    }
    setBusy(i.id)
    editIdea(i.id, { title: editing.title, body: editing.body }, editing.version)
      .then(() => {
        setEditing(null)
        return load.reload()
      })
      .catch((err: unknown) =>
        setEditError(err instanceof StaleIdea ? { message: t.ideas.newerVersion, newer: err.idea } : { message: refusal(err, t) }),
      )
      .finally(() => setBusy(null))
  }

  const makeNote = (i: Idea) =>
    act(i.id, async () => {
      setMadeNote(null)
      try {
        const r = await ideaToNote(i.id)
        setMadeNote({ idea: i.id, note: r.note.id })
        setNoting(null)
      } catch (err) {
        // A similar-title refusal is about a note here, not the feature's anyway-flow.
        throw err instanceof SimilarExists ? new Error(err.message) : err
      }
    })

  const Heading = page ? 'h1' : 'h2'
  return (
    <section className="ideas-panel">
      <Heading>{t.ideas.title}</Heading>
      <p className="muted">{noFlow ? t.ideas.introNoFlow : t.ideas.intro}</p>
      {mirror.data?.enabled && (
        <div className="ideas-sync">
          <button type="button" className="queue-btn" disabled={syncing} onClick={runSync}>
            {syncing ? t.ideas.sync.running : t.ideas.sync.button}
          </button>
          <span className="muted">{syncLine(mirror.data, t)}</span>
        </div>
      )}
      {mirror.data?.enabled &&
        mirror.data.lastSync?.trackers
          .filter((r) => r.errors.length > 0)
          .map((r) => (
            <p key={r.name} className="form-error" role="alert">
              {t.ideas.sync.trackerFailed(r.name, r.errors.join('; '))}
            </p>
          ))}
      {syncNote && (
        <p className={syncNote.alert ? 'form-error' : 'muted'} role={syncNote.alert ? 'alert' : 'status'}>
          {syncNote.text}
        </p>
      )}
      <form className="ideas-capture" onSubmit={submit}>
        <input
          type="text"
          aria-label={t.ideas.newIdea}
          placeholder={t.ideas.placeholder}
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
        <button type="submit" className="queue-btn-primary" disabled={sending || text.trim() === ''}>
          {sending ? t.ideas.saving : t.ideas.capture}
        </button>
        <details>
          <summary>{t.ideas.tags}</summary>
          <textarea aria-label={t.ideas.body} placeholder={t.ideas.body} rows={3} value={body} onChange={(e) => setBody(e.target.value)} />
          <span className="ideas-tags">
            <input type="text" aria-label={t.ideas.facets} placeholder={t.ideas.facets} value={facets} onChange={(e) => setFacets(e.target.value)} />
            <input
              type="text"
              aria-label={t.ideas.components}
              placeholder={t.ideas.components}
              value={components}
              onChange={(e) => setComponents(e.target.value)}
            />
          </span>
        </details>
      </form>
      <input
        type="search"
        className="ideas-search"
        aria-label={t.ideas.searchLabel}
        placeholder={t.ideas.searchPlaceholder}
        value={typed}
        onChange={(e) => setTyped(e.target.value)}
      />
      {/* C12: errors are announced (role="alert"), not only painted. */}
      {failed && (
        <div className="load-notice">
          <p className="form-error" role="alert">
            {t.ideas.captureError(failed.error)}
          </p>
          <button type="button" aria-disabled={sending || undefined} onClick={sending ? undefined : () => send(failed.sub)}>
            {sending ? t.common.retrying : t.common.retry}
          </button>
        </div>
      )}
      {actionError && (
        <p className="form-error" role="alert">
          {t.ideas.actionError(actionError)}
        </p>
      )}
      {madeNote && (
        <p className="muted" role="status">
          {t.ideas.noteCreated(madeNote.note)} <a href="#/notes">{madeNote.note}</a>
        </p>
      )}
      {page && (
        <div className="filters" role="group" aria-label={t.ideas.stateFilter}>
          {IDEA_STATES.filter((s) => s !== 'promoted' || !noFlow || state === s || ofState(s).length > 0).map((s) => (
            <button
              key={s}
              type="button"
              className={state === s ? 'filter active' : 'filter'}
              aria-pressed={state === s}
              onClick={() => {
                if (s !== state) window.location.hash = stateHash(s, search) // the filter in force adds no history entry (C19)
              }}
            >
              {t.ideas.states[s]}
              {load.data !== null && <> <span className="column-count">{ofState(s).length}</span></>}
            </button>
          ))}
        </div>
      )}
      {load.data === null ? (
        <LoadPending load={load} message={t.ideas.loadError} />
      ) : (
        <>
          <LoadNotice load={load} />
          {shown.length === 0 ? (
            <p className="muted">{page && state !== 'active' ? t.ideas.emptyIn(t.ideas.states[state]) : t.ideas.empty}</p>
          ) : (
            <div className="queue-tools">
              {page && <p className="counts">{t.ideas.count(shown.length)}</p>}
              <ExpandAll ids={shown.map((i) => i.id)} x={x} />
            </div>
          )}
          <ul className="queue-list ideas-list">
            {shown.map((i) => {
              const open = x.isOpen(i.id)
              const summary = ideaSummary(i, open)
              const detailId = `${detailPrefix}-${i.id}`
              return (
                <li key={i.id} className={i.mirror ? 'queue-item ideas-item-mirror' : 'queue-item'}>
                  <div className="queue-row">
                    <button type="button" className="queue-toggle" aria-expanded={open} aria-controls={detailId} onClick={() => x.toggle(i.id)}>
                      <Chevron />
                      <span className="card-id">{i.id}</span>
                      <span className="queue-title">{summary}</span>
                    </button>
                    <span className="queue-meta">
                      {i.mirror && <MirrorBadge mirror={i.mirror} link />}
                      {fresh.has(i.id) && <span className="chip chip-new">{t.ideas.newChip}</span>}
                      {i.state !== 'active' && <span className={`chip ${CHIP[i.state]}`}>{t.ideas.stateChip[i.state]}</span>}
                      {(i.components ?? []).map((c) => (
                        <Tag key={c} axis="component" value={c} />
                      ))}
                      {/* The date closes the row: the most uniform width, so it lines up as a column. */}
                      <span className="muted">{date(i.created_at)}</span>
                    </span>
                    {i.state === 'active' && (
                      <span className="ideas-actions">
                        {choosing === i.id && (
                          <select aria-label={t.ideas.moduleOf(i.id)} value={module} onChange={(e) => setModule(e.target.value)}>
                            {modules.map((m) => (
                              <option key={m} value={m}>
                                {m}
                              </option>
                            ))}
                          </select>
                        )}
                        {!noFlow && (
                          <button
                            type="button"
                            className="queue-btn"
                            disabled={busy !== null}
                            aria-label={choosing === i.id ? t.ideas.confirmPromoteOf(i.id) : t.ideas.promoteOf(i.id)}
                            onClick={() => promote(i)}
                          >
                            {choosing === i.id ? t.ideas.confirm : t.ideas.promote}
                          </button>
                        )}
                        <button
                          type="button"
                          className="queue-btn"
                          disabled={busy !== null}
                          aria-label={t.ideas.makeNoteOf(i.id)}
                          onClick={() => setNoting(i.id)}
                        >
                          {t.ideas.makeNote}
                        </button>
                        <button type="button" className="queue-btn" disabled={busy !== null} aria-label={t.ideas.editOf(i.id)} onClick={() => startEdit(i)}>
                          {t.ideas.edit}
                        </button>
                        <button
                          type="button"
                          className="queue-btn"
                          disabled={busy !== null}
                          aria-label={t.ideas.dropOf(i.id)}
                          onClick={() => {
                            setDropping(i.id)
                            setReason('')
                          }}
                        >
                          {t.ideas.drop}
                        </button>
                      </span>
                    )}
                    {i.state === 'dropped' && (
                      <span className="ideas-actions">
                        <button
                          type="button"
                          className="queue-btn"
                          disabled={busy !== null}
                          aria-label={t.ideas.restoreOf(i.id)}
                          onClick={() => act(i.id, () => restoreIdea(i.id))}
                        >
                          {t.ideas.restore}
                        </button>
                      </span>
                    )}
                  </div>
                  {editing?.id === i.id && (
                    <div className="ideas-edit">
                      <input
                        type="text"
                        aria-label={t.ideas.editTitleOf(i.id)}
                        value={editing.title}
                        onChange={(e) => setEditing({ ...editing, title: e.target.value })}
                      />
                      <textarea
                        aria-label={t.ideas.editBodyOf(i.id)}
                        rows={5}
                        value={editing.body}
                        onChange={(e) => setEditing({ ...editing, body: e.target.value })}
                      />
                      {editError && (
                        <p className="form-error" role="alert">
                          {editError.message}
                        </p>
                      )}
                      <span className="ideas-edit-actions">
                        {editError?.newer && (
                          <button
                            type="button"
                            className="queue-btn"
                            onClick={() => {
                              const n = editError.newer!
                              setEditing({ id: n.id, title: n.title, body: n.body ?? '', version: n.updated_at })
                              setEditError(null)
                            }}
                          >
                            {t.ideas.loadNewer}
                          </button>
                        )}
                        <button
                          type="button"
                          className="queue-btn-primary"
                          disabled={busy !== null || editing.title.trim() === ''}
                          aria-label={t.ideas.saveOf(i.id)}
                          onClick={() => saveEdit(i)}
                        >
                          {t.common.save}
                        </button>
                        <button type="button" className="queue-btn" onClick={() => setEditing(null)}>
                          {t.common.cancel}
                        </button>
                      </span>
                    </div>
                  )}
                  {open && (
                    <div className="queue-detail" id={detailId}>
                      {/* The title shows whole in the open row (CSS); the body is markdown, as the pending's. */}
                      {i.body && <Markdown>{i.body}</Markdown>}
                      {i.informed_by && i.informed_by.length > 0 && (
                        <p className="ideas-sources">
                          {t.ideas.sources.label}:{' '}
                          {i.informed_by.map((r, n) => (
                            <span key={r.id}>
                              {n > 0 && ', '}
                              {r.url ? (
                                <a href={r.url} target="_blank" rel="noreferrer">
                                  {r.title}
                                </a>
                              ) : (
                                r.title
                              )}
                              {r.state === 'obsolete' && <span> {t.ideas.sources.retired}</span>}
                            </span>
                          ))}
                        </p>
                      )}
                      {i.research && i.research.length > 0 && (
                        <div className="ideas-sources">
                          {t.ideas.research}:
                          <ul className="backlinks-list">
                            {i.research.map((q) => (
                              <li key={q.id}>
                                <a href={`#/q/${q.id}`}>
                                  <span className="card-id">{q.id}</span> <span className="backlinks-entity">{q.title}</span>
                                </a>{' '}
                                <span className="backlinks-type">{date(q.created_at)}</span>
                              </li>
                            ))}
                          </ul>
                        </div>
                      )}
                      {(i.facets ?? []).length + (i.components ?? []).length > 0 && (
                        <p className="ideas-tagset">
                          {(i.facets ?? []).map((f) => (
                            <Tag key={f} axis="facet" value={f} />
                          ))}
                          {(i.components ?? []).map((c) => (
                            <Tag key={c} axis="component" value={c} />
                          ))}
                        </p>
                      )}
                      <p className="muted">
                        <span>
                          {t.pendings.created} {date(i.created_at)}
                        </span>
                        {i.closed_at && (
                          <>
                            {' · '}
                            <span>
                              {t.pendings.closed} {date(i.closed_at)}
                            </span>
                          </>
                        )}
                      </p>
                      {i.reason && (
                        <p>
                          {t.common.reasonLabel} {i.reason}
                        </p>
                      )}
                      {i.promoted_to && (
                        <p>
                          {t.pendings.promotedTo} <a href={`#/f/${encodeURIComponent(i.promoted_to)}`}>{i.promoted_to}</a>
                        </p>
                      )}
                    </div>
                  )}
                  {noting === i.id && (
                    <div className="ideas-drop" data-testid="idea-note-confirm">
                      <p>{t.ideas.noteConfirmIntro(i.title, [...(i.facets ?? []), ...(i.components ?? [])])}</p>
                      <button
                        type="button"
                        className="queue-btn"
                        disabled={busy !== null}
                        aria-label={t.ideas.noteConfirmOf(i.id)}
                        onClick={() => makeNote(i)}
                      >
                        {t.ideas.confirm}
                      </button>
                      <button type="button" className="queue-btn" onClick={() => setNoting(null)}>
                        {t.common.cancel}
                      </button>
                    </div>
                  )}
                  {dropping === i.id && (
                    <div className="ideas-drop">
                      <input
                        type="text"
                        aria-label={t.ideas.dropReasonOf(i.id)}
                        placeholder={t.ideas.dropReason}
                        value={reason}
                        onChange={(e) => setReason(e.target.value)}
                      />
                      <button
                        type="button"
                        className="queue-btn queue-btn-danger"
                        disabled={busy !== null}
                        aria-label={t.ideas.dropConfirmOf(i.id)}
                        onClick={() => act(i.id, () => dropIdea(i.id, reason.trim()))}
                      >
                        {t.ideas.dropConfirm}
                      </button>
                      <button type="button" className="queue-btn" onClick={() => setDropping(null)}>
                        {t.common.cancel}
                      </button>
                    </div>
                  )}
                  {similar?.id === i.id && (
                    <div className="ideas-similar">
                      <p>{t.ideas.similarIntro}</p>
                      <ul>
                        {similar.matches.map((m) => (
                          <li key={m.id}>
                            <a href={`#/f/${encodeURIComponent(m.id)}`}>{m.id}</a> [{m.state}] {m.title}
                          </li>
                        ))}
                      </ul>
                      <button
                        type="button"
                        className="queue-btn"
                        disabled={busy !== null}
                        aria-label={t.ideas.promoteAnywayOf(i.id)}
                        onClick={() => promoteAs(i, true)}
                      >
                        {t.ideas.promoteAnyway}
                      </button>
                      <button type="button" className="queue-btn" onClick={() => setSimilar(null)}>
                        {t.common.cancel}
                      </button>
                    </div>
                  )}
                </li>
              )
            })}
          </ul>
        </>
      )}
    </section>
  )
}

// syncLine is the last sync on this computer, with the strings of the Mirror tab.
function syncLine(m: MirrorOverview, t: Messages) {
  const last = m.lastSync
  if (!last) return t.ideas.sync.never
  const sum = (f: 'synced' | 'imported') => last.trackers.reduce((n, r) => n + r[f], 0)
  return t.mirror.lastSync(<When iso={last.at} />, t.mirror.syncedCards(sum('synced')), t.mirror.importedIdeas(sum('imported')))
}
