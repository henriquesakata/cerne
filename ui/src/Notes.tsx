import {
  useEffect,
  useMemo,
  useState,
  type Dispatch,
  type SetStateAction,
} from 'react'
import AnswerableDoc from './AnswerableDoc'
import Markdown, { stripFrontmatter } from './Markdown'
import ErrataSection from './ErrataSection'
import Backlinks from './Backlinks'
import Tag, { tagCounts } from './Tag'
import {
  fetchNote,
  fetchState,
  mergeNotes,
  saveNoteForbid,
  type Note,
} from './api'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { useT } from './i18n'

const ORDER = ['active', 'superseded']

// toggleIn returns a handler that adds/removes a value from a Set state,
// always producing a fresh Set so React sees the change.
function toggleIn(setter: Dispatch<SetStateAction<Set<string>>>) {
  return (v: string) =>
    setter((prev) => {
      const next = new Set(prev)
      if (next.has(v)) next.delete(v)
      else next.add(v)
      return next
    })
}

export default function Notes() {
  const load = useLiveLoad(fetchState)
  const notes = load.data?.notes ?? null
  const [sort, setSort] = useState<'listed' | 'deliveries' | 'last'>('listed')
  const [selFacets, setSelFacets] = useState<Set<string>>(() => new Set())
  const [selComponents, setSelComponents] = useState<Set<string>>(() => new Set())
  const [picked, setPicked] = useState<Set<string>>(() => new Set())
  const [merging, setMerging] = useState(false)
  const [mergedId, setMergedId] = useState('')
  const [onlyUndelivered, setOnlyUndelivered] = useState(false)
  const { t } = useT()

  // Filter options are derived from every loaded note (not the filtered set), so
  // the available chips stay stable as the user narrows down (crit. 6).
  const allFacets = useMemo(
    () => tagCounts((notes ?? []).flatMap((n) => n.facets ?? [])),
    [notes],
  )
  const allComponents = useMemo(
    () => tagCounts((notes ?? []).flatMap((n) => n.components ?? [])),
    [notes],
  )

  if (!notes) return <LoadPending load={load} message={t.notes.loadError} />

  const toggleFacet = toggleIn(setSelFacets)
  const toggleComponent = toggleIn(setSelComponents)
  const clearFilters = () => {
    setSelFacets(new Set())
    setSelComponents(new Set())
    setOnlyUndelivered(false)
  }
  const hasFilter = selFacets.size > 0 || selComponents.size > 0 || onlyUndelivered
  const undelivered = new Set(load.data?.undelivered_notes ?? [])
  const hasOptions = allFacets.length > 0 || allComponents.length > 0

  // AND between axes, OR within an axis (crit. 5): mirrors the CLI's
  // --facet/--component AND while letting a multi-select widen each axis.
  const matches = (n: Note): boolean => {
    const fOk = selFacets.size === 0 || (n.facets ?? []).some((f) => selFacets.has(f))
    const cOk = selComponents.size === 0 || (n.components ?? []).some((c) => selComponents.has(c))
    return fOk && cOk && (!onlyUndelivered || undelivered.has(n.id))
  }
  const delivered = load.data?.note_deliveries ?? {}
  const countOf = (n: Note) => delivered[n.id]?.deliveries ?? 0
  const lastOf = (n: Note) => delivered[n.id]?.last_delivery ?? ''
  const shown = notes.filter(matches)
  if (sort === 'deliveries') shown.sort((a, b) => countOf(b) - countOf(a))
  else if (sort === 'last') shown.sort((a, b) => lastOf(b).localeCompare(lastOf(a)))

  const byState = new Map<string, Note[]>()
  for (const n of shown) {
    const list = byState.get(n.state) ?? []
    list.push(n)
    byState.set(n.state, list)
  }

  return (
    <main className="page">
      <LoadNotice load={load} />
      <h1>{t.notes.title}</h1>
      <p className="counts">
        {t.notes.counts(shown.length)}{hasFilter && t.common.ofTotal(notes.length)}
      </p>
      <label className="note-sort">
        {t.notes.sortLabel}{' '}
        <select value={sort} onChange={(e) => setSort(e.target.value as typeof sort)}>
          <option value="listed">{t.notes.sortListed}</option>
          <option value="deliveries">{t.notes.sortDeliveries}</option>
          <option value="last">{t.notes.sortLast}</option>
        </select>
      </label>
      <label className="note-sort">
        <input
          type="checkbox"
          checked={onlyUndelivered}
          onChange={(e) => setOnlyUndelivered(e.target.checked)}
        />{' '}
        {t.notes.undeliveredFilter}
      </label>
      {hasOptions && (
        <div className="note-filter">
          {allFacets.length > 0 && (
            <div className="note-filter-group">
              <span className="note-filter-label">{t.common.facets}</span>
              {allFacets.map((f) => (
                <Tag
                  key={f.value}
                  axis="facet"
                  value={f.value}
                  count={f.count}
                  active={selFacets.has(f.value)}
                  onToggle={toggleFacet}
                />
              ))}
            </div>
          )}
          {allComponents.length > 0 && (
            <div className="note-filter-group">
              <span className="note-filter-label">{t.common.components}</span>
              {allComponents.map((c) => (
                <Tag
                  key={c.value}
                  axis="component"
                  value={c.value}
                  count={c.count}
                  active={selComponents.has(c.value)}
                  onToggle={toggleComponent}
                />
              ))}
            </div>
          )}
          {hasFilter && (
            <button type="button" className="note-filter-clear" onClick={clearFilters}>
              {t.common.clear}
            </button>
          )}
        </div>
      )}
      {mergedId && <p role="status" className="feature-note">{t.notes.mergeDone(mergedId)}</p>}
      {picked.size >= 2 && !merging && (
        <button type="button" className="forbid-primary" onClick={() => setMerging(true)}>
          {t.notes.mergeButton(picked.size)}
        </button>
      )}
      {merging && (
        <MergeEditor
          notes={notes.filter((n) => picked.has(n.id))}
          onCancel={() => setMerging(false)}
          onMerged={(id) => {
            setMerging(false)
            setPicked(new Set())
            setMergedId(id)
            void load.reload()
          }}
        />
      )}
      {notes.length === 0 && <p className="muted">{t.notes.none}</p>}
      {notes.length > 0 && shown.length === 0 && (
        <p className="muted">{t.notes.noneMatch}</p>
      )}
      {ORDER.map((state) => {
        const list = byState.get(state) ?? []
        if (list.length === 0) return null
        return (
          <section key={state} className="entity-group">
            <h2>
              {(t.notes.groupLabels as Record<string, string>)[state] ?? state}{' '}
              <span className="column-count">{list.length}</span>
            </h2>
            <ul className="entity-list">
              {list.map((n) => {
                const hasTags = (n.facets?.length ?? 0) > 0 || (n.components?.length ?? 0) > 0
                return (
                  <li key={n.id} className="note-row">
                    {n.state === 'active' && (
                      <input
                        type="checkbox"
                        aria-label={t.notes.mergeSelect(n.id)}
                        checked={picked.has(n.id)}
                        disabled={merging}
                        onChange={() => toggleIn(setPicked)(n.id)}
                      />
                    )}
                    <a className="entity-row" href={`#/n/${encodeURIComponent(n.id)}`}>
                      <span className="card-id">{n.id}</span>
                      <span className="entity-title">{n.title}</span>
                      {n.superseded_by && (
                        <span className="card-superseded-by">→ {n.superseded_by}</span>
                      )}
                      <span className="muted">{t.notes.deliveries(countOf(n))}</span>
                      {lastOf(n) && (
                        <span className="muted">{t.notes.lastDelivery(lastOf(n).slice(0, 10))}</span>
                      )}
                    </a>
                    {hasTags && (
                      <span className="note-tags">
                        {n.facets?.map((f) => (
                          <Tag
                            key={`f-${f}`}
                            axis="facet"
                            value={f}
                            active={selFacets.has(f)}
                            onToggle={toggleFacet}
                          />
                        ))}
                        {n.components?.map((c) => (
                          <Tag
                            key={`c-${c}`}
                            axis="component"
                            value={c}
                            active={selComponents.has(c)}
                            onToggle={toggleComponent}
                          />
                        ))}
                      </span>
                    )}
                  </li>
                )
              })}
            </ul>
          </section>
        )
      })}
    </main>
  )
}

// MergeEditor merges the picked notes into one (F-0574): the bodies one after
// the other are only the starting point, the person writes the result; the tags
// shown are what the new note inherits. A refusal shows here and writes nothing.
function MergeEditor({
  notes,
  onCancel,
  onMerged,
}: {
  notes: Note[]
  onCancel: () => void
  onMerged: (id: string) => void
}) {
  const { t } = useT()
  const [title, setTitle] = useState('')
  const [body, setBody] = useState('')
  const [reason, setReason] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const tags = [...new Set(notes.flatMap((n) => [...(n.facets ?? []), ...(n.components ?? [])]))]

  const key = notes.map((n) => n.id).join(',')
  useEffect(() => {
    let live = true
    Promise.all(key.split(',').map((id) => fetchNote(id)))
      .then((all) => {
        if (live) setBody(all.map((d) => `## ${d.note.id} ${d.note.title}\n\n${stripFrontmatter(d.doc)}`).join('\n\n'))
      })
      .catch((e: unknown) => {
        if (live) setError(e instanceof Error ? e.message : String(e))
      })
    return () => {
      live = false
    }
  }, [key])

  const confirm = async () => {
    setBusy(true)
    setError('')
    try {
      const out = await mergeNotes(notes.map((n) => n.id), title, body, reason)
      if (out.ok) onMerged(out.note.id)
      else setError(out.error)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="forbid-editor">
      <h2>{t.notes.mergeTitle}</h2>
      <p className="muted">{t.notes.mergeInherits}: {tags.join(', ') || '—'}</p>
      <label className="merge-field">
        {t.notes.mergeTitleLabel}
        <input type="text" value={title} onChange={(e) => setTitle(e.target.value)} />
      </label>
      <label className="merge-field">
        {t.notes.mergeBodyLabel}
        <textarea rows={14} value={body} onChange={(e) => setBody(e.target.value)} />
      </label>
      <label className="merge-field">
        {t.notes.mergeReasonLabel}
        <input type="text" value={reason} onChange={(e) => setReason(e.target.value)} />
      </label>
      <div className="forbid-actions">
        <button type="button" onClick={onCancel}>{t.notes.mergeCancel}</button>
        <button type="button" className="forbid-primary" disabled={busy} onClick={() => void confirm()}>
          {busy ? t.notes.mergeMerging : t.notes.mergeConfirm}
        </button>
      </div>
      {error && <p role="alert" className="form-error">{error}</p>}
    </section>
  )
}

// ForbidEditor edits the forbidden words of an active glossary note (F-0550):
// the list, an input to add, remove per word, and one save that sends the whole
// list; the server's refusal shows as an alert.
function ForbidEditor({ note, onSaved }: { note: Note; onSaved: () => void }) {
  const { t } = useT()
  const saved = note.forbid ?? []
  const [words, setWords] = useState<string[]>(saved)
  const [draft, setDraft] = useState('')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  const word = draft.trim()
  const isDup = (w: string) => words.some((x) => x.toLowerCase() === w.toLowerCase())
  const canAdd = word !== '' && !isDup(word)
  const changed = words.length !== saved.length || words.some((w, i) => w !== saved[i])

  const add = () => {
    if (!canAdd) return
    setWords([...words, word])
    setDraft('')
  }
  const save = async () => {
    const list = canAdd ? [...words, word] : words // the typed word counts
    setSaving(true)
    setError('')
    const out = await saveNoteForbid(note.id, list)
    setSaving(false)
    if (out.ok) onSaved()
    else setError(out.error)
  }
  return (
    <section className="forbid-editor">
      <h2>{t.notes.forbidTitle}</h2>
      <p className="muted">{t.notes.forbidHint}</p>
      {words.length === 0 && <p className="muted">{t.notes.forbidNone}</p>}
      {words.length > 0 && (
        <ul className="forbid-chips">
          {words.map((w) => (
            <li key={w} className="tag forbid-chip">
              <span>{w}</span>
              <button type="button" aria-label={t.notes.forbidRemove(w)} onClick={() => setWords(words.filter((x) => x !== w))}>
                ×
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="forbid-actions">
        <input
          type="text"
          aria-label={t.notes.forbidInput}
          placeholder={t.notes.forbidPlaceholder}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              add()
            }
          }}
        />
        <button type="button" disabled={!canAdd} onClick={add}>{t.notes.forbidAdd}</button>
        <button type="button" className="forbid-primary" disabled={saving || (!changed && !canAdd)} onClick={() => void save()}>
          {saving ? t.notes.forbidSaving : t.notes.forbidSave}
        </button>
      </div>
      {error && <p role="alert" className="form-error">{error}</p>}
    </section>
  )
}

export function NoteDetail({ id }: { id: string }) {
  const load = useLiveLoad(() => fetchNote(id), [id])
  const data = load.data
  const { t } = useT()

  if (!data) return <LoadPending load={load} message={t.notes.loadOneError} />

  const n = data.note
  const stateLabel = (t.notes.stateLabels as Record<string, string>)[n.state] ?? n.state
  return (
    <main className="page">
      <LoadNotice load={load} />
      <a className="back" href="#/notes">{t.notes.back}</a>
      <header className="feature-header">
        <h1>
          <span className="feature-id">{n.id}</span> {n.title}
        </h1>
        <p className="feature-meta">
          <span className={`chip chip-${n.state}`}>{stateLabel}</span>
          {n.facets?.map((f) => (
            <Tag key={`f-${f}`} axis="facet" value={f} />
          ))}
          {n.components?.map((c) => (
            <Tag key={`c-${c}`} axis="component" value={c} />
          ))}
        </p>
        {n.superseded_by && <p className="feature-note">{t.notes.supersededBy(n.superseded_by)}</p>}
        {n.reason && <p className="feature-note">{t.common.reasonLabel} {n.reason}</p>}
      </header>
      {n.components?.includes('glossary') &&
        (n.state === 'active' ? (
          <ForbidEditor key={(n.forbid ?? []).join('\n')} note={n} onSaved={() => void load.reload()} />
        ) : (
          (n.forbid?.length ?? 0) > 0 && (
            <section className="forbid-editor">
              <h2>{t.notes.forbidTitle}</h2>
              <ul className="forbid-chips">
                {n.forbid?.map((w) => (
                  <li key={w} className="tag forbid-chip">{w}</li>
                ))}
              </ul>
            </section>
          )
        ))}
      <ErrataSection content={data.errata} />
      <Backlinks id={id} />
      <article className="doc">
        {data.doc ? (
          n.state === 'active' ? (
            <AnswerableDoc
              id={n.id}
              docPath={`content/notes/${n.id}.md`}
              content={data.doc}
              onSaved={() => void load.reload()}
            />
          ) : (
            <Markdown>{data.doc}</Markdown>
          )
        ) : (
          <p className="muted">{t.common.noDoc}</p>
        )}
      </article>
    </main>
  )
}
