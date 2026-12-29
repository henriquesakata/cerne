import {
  useEffect,
  useMemo,
  useState,
  type Dispatch,
  type SetStateAction,
} from 'react'
import AnswerableDoc from './AnswerableDoc'
import Markdown, { BaseRefsContext, stripFrontmatter } from './Markdown'
import ErrataSection from './ErrataSection'
import Backlinks from './Backlinks'
import EnforcedBy from './EnforcedBy'
import { DREAMING, entityHref } from './entityRoute'
import { useDreamCount, useDreamQueue } from './dreamQueue'
import { Waiting } from './PendingSign'
import ReviewLine from './ReviewLine'
import DocAuthors from './DocAuthors'
import Tag, { tagCounts } from './Tag'
import {
  fetchHarvest,
  fetchNote,
  fetchState,
  harvestLeave,
  harvestTake,
  type HarvestItem,
  mergeNotes,
  promoteNotes,
  promoteTable,
  type PromoteFailure,
  type PromoteResult,
  type PromoteRow,
  type PromoteTable,
  saveNoteForbid,
  type Note,
  type NoteDelivery,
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

// undelivered opens with the filter of the notes that never reached an agent
// on (#/notes?undelivered, from the usage screen, F-0590).
export default function Notes({ undelivered: onlyAtStart = false }: { undelivered?: boolean }) {
  const load = useLiveLoad(fetchState)
  const notes = load.data?.notes ?? null
  const [sort, setSort] = useState<'listed' | 'deliveries' | 'last'>('listed')
  const [selFacets, setSelFacets] = useState<Set<string>>(() => new Set())
  const [selComponents, setSelComponents] = useState<Set<string>>(() => new Set())
  const [picked, setPicked] = useState<Set<string>>(() => new Set())
  const [merging, setMerging] = useState(false)
  const [mergedId, setMergedId] = useState('')
  const [onlyUndelivered, setOnlyUndelivered] = useState(onlyAtStart)
  const [onlyUnreviewed, setOnlyUnreviewed] = useState(false)
  const [onlyCandidates, setOnlyCandidates] = useState(false)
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
    setOnlyUnreviewed(false)
    setOnlyCandidates(false)
  }
  const hasFilter = selFacets.size > 0 || selComponents.size > 0 || onlyUndelivered || onlyUnreviewed || onlyCandidates
  const candidates = load.data?.note_candidates ?? {}
  const bases = load.data?.linked_bases ?? []
  const undelivered = new Set(load.data?.undelivered_notes ?? [])
  const unreviewed = new Set(load.data?.unreviewed_notes ?? [])
  const hasOptions = allFacets.length > 0 || allComponents.length > 0

  // AND between axes, OR within an axis (crit. 5): mirrors the CLI's
  // --facet/--component AND while letting a multi-select widen each axis.
  const matches = (n: Note): boolean => {
    const fOk = selFacets.size === 0 || (n.facets ?? []).some((f) => selFacets.has(f))
    const cOk = selComponents.size === 0 || (n.components ?? []).some((c) => selComponents.has(c))
    return fOk && cOk && (!onlyUndelivered || undelivered.has(n.id)) && (!onlyUnreviewed || unreviewed.has(n.id)) && (!onlyCandidates || n.id in candidates)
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
      <HarvestPanel />
      {bases.length > 0 && (
        <PromotePanel
          bases={bases}
          notes={notes.filter((n) => n.state === 'active' && (n.id in candidates || picked.has(n.id)))}
          candidates={candidates}
          onDone={() => void load.reload()}
        />
      )}
      <DreamingButton />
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
      <label className="note-sort">
        <input
          type="checkbox"
          checked={onlyUnreviewed}
          onChange={(e) => setOnlyUnreviewed(e.target.checked)}
        />{' '}
        {t.notes.unreviewedFilter}
      </label>
      {Object.keys(candidates).length > 0 && (
        <label className="note-sort">
          <input type="checkbox" checked={onlyCandidates} onChange={(e) => setOnlyCandidates(e.target.checked)} />{' '}
          {t.notes.candidateFilter}
        </label>
      )}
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
                      {unreviewed.has(n.id) && <span className="chip chip-unreviewed">{t.notes.unreviewedMark}</span>}
                      {n.id in candidates && <span className="chip">{t.notes.candidateMark(candidates[n.id])}</span>}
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

// DeliverySection (F-0577): where each delivery of the note came from. A bash
// delivery's target is the note's trigger, never the command line.
function DeliverySection({ by, recent }: { by?: Record<string, number>; recent?: NoteDelivery[] }) {
  const { t } = useT()
  const labels = t.notes.channelLabels as Record<string, string>
  const label = (ch: string) => labels[ch] ?? ch
  // The same channel order as note show: edit, command, prompt reminder, context pack.
  const counts = ['edit', 'bash', 'prompt', 'context']
    .map((ch) => [ch, by?.[ch] ?? 0] as const)
    .filter(([, n]) => n > 0)
  if (counts.length === 0) return <p className="muted">{t.notes.noDeliveries}</p>
  return (
    <section className="backlinks-section">
      <h2 className="backlinks-title">{t.notes.byChannelTitle}</h2>
      <p>
        {counts.map(([ch, n]) => (
          <span key={ch} className="tag">{`${label(ch)} ${n}`}</span>
        ))}
      </p>
      <h2 className="backlinks-title">{t.notes.recentTitle}</h2>
      <ul>
        {(recent ?? []).map((d, i) => (
          <li key={i}>
            <span className="muted">{d.ts.slice(0, 10)}</span> {label(d.channel)}
            {d.target && <> <code>{d.target}</code></>}
          </li>
        ))}
      </ul>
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
          {data.unreviewed && <span className="chip chip-unreviewed">{t.notes.unreviewedMark}</span>}
          {n.facets?.map((f) => (
            <Tag key={`f-${f}`} axis="facet" value={f} />
          ))}
          {n.components?.map((c) => (
            <Tag key={`c-${c}`} axis="component" value={c} />
          ))}
        </p>
        {n.superseded_by && (
          <p className="feature-note">
            {/* a note that became a runbook (F-0734) */}
            {n.superseded_by.startsWith('RB-') ? <a href={entityHref(n.superseded_by) ?? undefined}>{t.notes.supersededBy(n.superseded_by)}</a> : t.notes.supersededBy(n.superseded_by)}
          </p>
        )}
        {/* F-0767: where the rule went, under today's name, says more than the bare reason */}
        {n.promoted_to ? (
          <p className="feature-note">
            {t.notes.promotedTo(data.promoted_base ? `${data.promoted_base}:${n.promoted_to.id}` : `${n.promoted_to.id} (${n.promoted_to.backend})`)}
          </p>
        ) : (
          n.reason && <p className="feature-note">{t.common.reasonLabel} {n.reason}</p>
        )}
        {n.origin && <p className="feature-note">{t.notes.cameFrom(n.origin.id ?? '', n.origin.backend, n.origin.branch)}</p>}
        <ReviewLine kind="notes" id={n.id} review={n.review} active={n.state === 'active'} onKept={() => void load.reload()} />
        <DocAuthors writes={data.writes ?? []} inline />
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
      <ErrataSection content={data.errata} refs={data.base_refs} />
      <EnforcedBy id={id} on={data.enforced_by} />
      <DeliverySection by={data.by_channel} recent={data.recent_deliveries} />
      <Backlinks id={id} />
      <BaseRefsContext.Provider value={data.base_refs}>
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
      </BaseRefsContext.Provider>
    </main>
  )
}

const csv = (v: string) => v.split(',').map((x) => x.trim()).filter(Boolean)

// HarvestPanel is the Notes tab's "Harvest from local memory" (F-0576): the
// list of the agent's memory items, each decided on its own — register as a
// note (title and tags editable) or leave local. Only a proposed item has
// buttons; the others show why. Nothing is written until a click.
function HarvestPanel() {
  const { t } = useT()
  const [open, setOpen] = useState(false)
  const [items, setItems] = useState<HarvestItem[] | null>(null)
  const [dir, setDir] = useState('')
  const [error, setError] = useState('')
  const load = () =>
    fetchHarvest().then(
      (r) => {
        setItems(r.items)
        setDir(r.dir)
        setError('')
      },
      (e: Error) => setError(e.message),
    )
  useEffect(() => {
    if (open) void load()
  }, [open])
  return (
    <section className="harvest">
      <button type="button" onClick={() => setOpen(!open)}>
        {open ? t.notes.harvestClose : t.notes.harvestOpen}
      </button>
      {open && (
        <>
          <p className="muted">{t.notes.harvestIntro}</p>
          {dir && <p className="muted">{t.notes.harvestDir(dir)}</p>}
          {error && <p role="alert" className="form-error">{error}</p>}
          {!error && !items && <p className="muted">{t.notes.harvestLoading}</p>}
          {items?.length === 0 && <p className="muted">{t.notes.harvestEmpty}</p>}
          <ul className="entity-list">
            {items?.map((it) => (
              <HarvestRow key={`${it.file}:${it.state ?? ''}:${it.title}`} item={it} onDone={() => void load()} />
            ))}
          </ul>
        </>
      )}
    </section>
  )
}

const FACETS = ['code', 'data', 'infra', 'process', 'auth']

// NoteLinks lists notes with a link, title and summary (the closest ones, or the
// ones an item shares a subject with).
function NoteLinks({ list }: { list: NonNullable<HarvestItem['similar']> }) {
  const { t } = useT()
  return (
    <ul className="harvest-notes">
      {list.map((s) => (
        <li key={s.ID}>
          <a href={`#/n/${encodeURIComponent(s.ID)}`}>{s.ID}</a> {t.notes.harvestSimilar(s.Title, s.Gist ?? '')}
        </li>
      ))}
    </ul>
  )
}

function HarvestRow({ item, onDone }: { item: HarvestItem; onDone: () => void }) {
  const { t } = useT()
  const [title, setTitle] = useState(item.title)
  const [facet, setFacet] = useState('')
  const [components, setComponents] = useState('')
  const [error, setError] = useState('')
  const [created, setCreated] = useState('')
  const [warning, setWarning] = useState('')
  const open = !item.state && !created
  const proposed = item.verdict === 'propose' && open
  const similar = item.verdict === 'similar' && open
  const status = created
    ? t.notes.harvestCreated(created)
    : item.state === 'harvested'
      ? t.notes.harvestHarvested(item.note ?? '')
      : item.state === 'left'
        ? t.notes.harvestLeft
        : item.state === 'changed'
          ? t.notes.harvestChanged(item.note ?? '')
          : item.verdict === 'propose'
            ? t.notes.harvestProposed
            : item.verdict === 'machine'
              ? t.notes.harvestMachine
              : item.verdict === 'secret'
                ? t.notes.harvestSecret
                : item.verdict === 'similar'
                  ? t.notes.harvestSimilarState
                  : t.notes.harvestStays
  const take = async (force: boolean) => {
    setError('')
    const out = await harvestTake({
      file: item.file,
      title,
      facets: facet ? [facet] : [],
      components: csv(components),
      ...(force ? { force: true } : {}),
    })
    if (out.ok) {
      setCreated(out.id)
      setWarning(out.warning ?? '')
      onDone()
    } else setError(out.error)
  }
  const leave = async () => {
    setError('')
    const out = await harvestLeave(item.file)
    if (out.ok) onDone()
    else setError(out.error)
  }
  // The server's reason line is a command-line text: it is shown for what stays
  // local, never for a similar item (its guidance is the sentence below).
  const why =
    item.verdict === 'machine'
      ? t.notes.harvestWhyMachine
      : item.verdict === 'secret'
        ? t.notes.harvestWhySecret
        : item.verdict === 'local'
          ? t.notes.harvestWhyLocal
          : ''
  const excerpt = item.verdict === 'similar' ? '' : item.secret_line || item.machine_line || ''
  return (
    <li className="harvest-item">
      <strong>{item.file}</strong> <span className="muted">[{item.type || '-'}]</span> {status && <span className="chip">{status}</span>}
      {open && !proposed && !similar && why && (
        <p className="harvest-reason muted">
          {why} {excerpt && <code className="harvest-excerpt">{excerpt}</code>}
        </p>
      )}
      {warning && <p role="status" className="muted">{warning}</p>}
      {similar && (
        <>
          <p className="harvest-reason">{t.notes.harvestSimilarGuide}</p>
          <NoteLinks list={item.similar ?? []} />
        </>
      )}
      <pre className="harvest-body">{item.body}</pre>
      {proposed && (item.closest?.length ?? 0) > 0 && (
        <div className="harvest-closest">
          <p className="harvest-reason">{t.notes.harvestClosest}</p>
          <NoteLinks list={item.closest ?? []} />
        </div>
      )}
      {(proposed || similar) && (
        <div className="harvest-actions">
          <label className="harvest-field">
            <span>{t.notes.harvestTitle}</span>
            <input value={title} onChange={(e) => setTitle(e.target.value)} />
          </label>
          <label className="harvest-field">
            <span>{t.notes.harvestFacets}</span>
            <select value={facet} onChange={(e) => setFacet(e.target.value)}>
              <option value="">{t.notes.harvestFacetNone}</option>
              {FACETS.map((f) => (
                <option key={f} value={f}>{f}</option>
              ))}
            </select>
          </label>
          <label className="harvest-field">
            <span>{t.notes.harvestComponents}</span>
            <input value={components} onChange={(e) => setComponents(e.target.value)} />
          </label>
          <button type="button" onClick={() => void take(similar)}>{similar ? t.notes.harvestForce : t.notes.harvestTake}</button>
          <button type="button" onClick={() => void leave()}>{t.notes.harvestLeave}</button>
        </div>
      )}
      {error && <p role="alert" className="form-error">{error}</p>}
    </li>
  )
}

// DreamingButton (F-0723) leads to the screen where the proposals of the pass
// over the sessions are decided, and says how many wait. No button with
// dream.enabled off.
function DreamingButton() {
  const { t } = useT()
  const n = useDreamCount()
  if (!useDreamQueue()) return null
  return (
    <p className="notes-dreaming">
      <a className="queue-btn" href={DREAMING}>
        {t.dream.screen}
        {!!n && <Waiting n={n} />}
      </a>
    </p>
  )
}

// PromotePanel is the Notes tab's "Promote to a linked base" (F-0767): the
// candidates (and the notes ticked in the list), the table of 'cerne note
// promote' and one confirmation. What is sent back is the table on the screen,
// so a row that changed since is refused.
function PromotePanel({
  bases,
  notes,
  candidates,
  onDone,
}: {
  bases: string[]
  notes: Note[]
  candidates: Record<string, string>
  onDone: () => void
}) {
  const { t } = useT()
  const [open, setOpen] = useState(false)
  const [to, setTo] = useState(bases[0])
  const [left, setLeft] = useState<Set<string>>(() => new Set())
  const [as, setAs] = useState<Record<string, string>>({})
  const [table, setTable] = useState<PromoteTable | null>(null)
  const [results, setResults] = useState<PromoteResult[] | null>(null)
  const [sent, setSent] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  // A candidate for another base is listed only under its own.
  const listed = notes.filter((n) => !candidates[n.id] || candidates[n.id] === to || !bases.includes(candidates[n.id]))
  const chosen = listed.filter((n) => !left.has(n.id))

  const run = async (act: () => Promise<void>) => {
    setBusy(true)
    setError('')
    try {
      await act()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }
  // say is a code in the viewer's language; the command's words for one the
  // screen does not know.
  const say = (why: { code?: string; values?: Record<string, string> }, fallback: string) =>
    (why.code && (t.notes.promoteFailure[why.code] ?? t.notes.promoteRefusal[why.code])?.(why.values ?? {})) || fallback
  const sayFailure = (f: PromoteFailure) =>
    f.refusals?.length ? f.refusals.map((r) => say(r, r.text)).join('; ') : say(f, f.text)
  const show = (pointed: Record<string, string>) =>
    run(async () => {
      setAs(pointed)
      setResults(null)
      const forced = (id: string) => table?.rows.some((r) => r.id === id && r.force)
      const out = await promoteTable(
        to,
        chosen.map((n) => ({ id: n.id, ...(pointed[n.id] ? { as: pointed[n.id] } : forced(n.id) ? { force: true } : {}) })),
      )
      setTable(out.ok ? out.table : null)
      if (!out.ok) setError(say(out, out.error))
    })
  const confirm = () =>
    run(async () => {
      if (!table) return
      const out = await promoteNotes(table)
      if (!out.ok) return setError(say(out, out.error))
      setResults(out.results)
      setSent(table.base)
      setTable(null)
      onDone()
    })
  const takes = (r: PromoteRow) => r.action !== 'done' && !blocked(r)
  const forceRow = (id: string, force: boolean) =>
    setTable((was) => was && { ...was, rows: was.rows.map((r) => (r.id === id ? { ...r, force: force || undefined } : r)) })
  const outcome = (r: PromoteResult) => {
    if (r.failure) return t.notes.promoteFailed(r.id, sayFailure(r.failure))
    if (r.action === 'done') return `${r.id}: ${t.notes.promoteDone(r.target ?? '')}`
    const did = t.notes.promoteDid[r.action](sent)
    return `${r.id} → ${r.target}: ${did}; ${r.kept ? t.notes.promoteKeptHere : t.notes.promoteRetiredHere}`
  }
  const count = table?.rows.filter(takes).length ?? 0

  return (
    <section className="harvest">
      <button type="button" className="queue-btn" aria-expanded={open} onClick={() => setOpen(!open)}>
        {open ? t.notes.promoteClose : t.notes.promoteOpen}
      </button>
      {open && (
        <>
          <p className="muted">{t.notes.promoteIntro}</p>
          <label className="note-sort">
            {t.notes.promoteBase}{' '}
            <select
              value={to}
              onChange={(e) => {
                setTo(e.target.value)
                setTable(null)
                setAs({})
              }}
            >
              {bases.map((b) => (
                <option key={b} value={b}>{b}</option>
              ))}
            </select>
          </label>
          {listed.length === 0 && <p className="muted">{t.notes.promoteNone}</p>}
          <ul className="harvest-notes promote-list">
            {listed.map((n) => (
              <li key={n.id}>
                <label>
                  <input
                    type="checkbox"
                    checked={!left.has(n.id)}
                    onChange={() => {
                      toggleIn(setLeft)(n.id)
                      setTable(null)
                    }}
                  />{' '}
                  {n.id} {n.title}
                </label>
              </li>
            ))}
          </ul>
          <button type="button" className="queue-btn" disabled={busy || chosen.length === 0} onClick={() => void show(as)}>
            {busy && !table ? t.notes.promoteShowing : t.notes.promoteShow}
          </button>
          {table && (
            <>
              {table.copy_from && <p role="status" className="muted">{t.notes.promoteCopyFrom(table.copy_from)}</p>}
              <ul className="entity-list promote-table">
                {table.rows.map((r) => (
                  <PromoteRowView key={`${r.id} ${r.as ?? ''}`} base={table.base} row={r} busy={busy} onForce={(on) => forceRow(r.id, on)} onPoint={(target) => void show({ ...as, [r.id]: target })} />
                ))}
              </ul>
              <button type="button" className="queue-btn-primary" disabled={busy || count === 0} onClick={() => void confirm()}>
                {busy ? t.notes.promoteBusy : t.notes.promoteConfirm(count, table.base)}
              </button>
            </>
          )}
          {results && (
            <ul role="status" className="harvest-notes">
              {results.map((r) => (
                <li key={r.id} className={r.failure && 'error'}>{outcome(r)}</li>
              ))}
            </ul>
          )}
          {error && <p role="alert" className="form-error">{error}</p>}
        </>
      )}
    </section>
  )
}

// blocked is PromoteRow.Blocked: a row with a reason its force does not pass.
const blocked = (r: PromoteRow) => (r.refusals ?? []).some((p) => !r.force || !p.force)

// PromoteRowView is one note of the table, in the command's words. A refused
// row says why first and nothing of what would happen to it.
function PromoteRowView({
  base,
  row,
  busy,
  onForce,
  onPoint,
}: {
  base: string
  row: PromoteRow
  busy: boolean
  onForce: (on: boolean) => void
  onPoint: (target: string) => void
}) {
  const { t } = useT()
  const [other, setOther] = useState(row.as ?? '')
  const refused = blocked(row)
  const named = (n: { id: string; title: string }) => `${n.id}  ${n.title}`.trim()
  const target = row.target ? named(row.target) : ''
  const action =
    row.action === 'done'
      ? t.notes.promoteDone(row.target?.id ?? '')
      : refused
        ? ''
        : row.action === 'finish'
          ? t.notes.promoteFinish(base, target)
          : row.action === 'point'
            ? target && t.notes.promotePoint(base, target)
            : row.title && t.notes.promoteCreate(base)
  const words = t.notes.promoteWords as Record<string, string>
  // "trigger bash:git push": the kind is a word of the screen, the rest is data.
  const notSent = (s: string) => {
    const kind = Object.keys(words).find((k) => s.startsWith(k + ' '))
    return kind ? words[kind] + s.slice(kind.length) : s
  }
  const similar = row.similar?.[0]
  // A similar note is named by its refusal.
  const closestLine =
    row.action !== 'create' || similar
      ? ''
      : row.by_words
        ? t.notes.promoteClosest(named(row.by_words))
        : row.no_index
          ? t.notes.promoteNoIndex
          : refused
            ? ''
            : t.notes.promoteNoClosest
  // The note a refusal says to point at comes before the closest one.
  const told = row.refusals?.find((p) => ['differs', 'glossary', 'gone_superseded'].includes(p.code))?.values
  const pointAt = told?.new ?? told?.target ?? (similar ?? row.by_words)?.id
  const refusals = (row.refusals ?? []).map((p) => {
    const why = t.notes.promoteRefusal[p.code]?.(p.values ?? {}) ?? p.text
    const passed = p.force && row.force
    return (
      <p key={p.code + p.text} className={passed ? 'harvest-reason' : 'harvest-reason form-error'}>
        {passed ? t.notes.promotePassed(why) : t.notes.promoteRefused(why)}
      </p>
    )
  })
  const open = row.title && row.action !== 'done'
  return (
    <li className="harvest-item">
      <strong>{row.id}</strong> {row.title}
      {refused && refusals}
      {action && <p className="harvest-reason promote-effect">{action}</p>}
      {open && (
        <>
          {!refused && (
            <p className="harvest-reason promote-effect">
              {row.keeps?.length ? t.notes.promoteKept(row.keeps.map((k) => words[k] ?? k).join(', ')) : t.notes.promoteRetired}
            </p>
          )}
          {closestLine && <p className="harvest-reason">{closestLine}</p>}
          {!refused && !!row.not_sent?.length && <p className="harvest-reason promote-not-sent">{t.notes.promoteNotSent(row.not_sent.map(notSent).join(' · '))}</p>}
          {!!row.origin_ids?.length && <p className="harvest-reason">{t.notes.promoteOrigin(row.origin_ids.map((id) => `origin:${id}`).join(' · '))}</p>}
          {!!row.only_here?.length && <p className="harvest-reason">{t.notes.promoteOnlyHere(row.only_here.join(' · '))}</p>}
        </>
      )}
      {!refused && refusals}
      {open && (
        <div className="harvest-actions">
          {row.refusals?.some((p) => p.force) && (
            <label className="promote-force">
              <input type="checkbox" checked={!!row.force} onChange={(e) => onForce(e.target.checked)} /> {t.notes.promoteForce}
            </label>
          )}
          {row.as ? (
            <button type="button" className="queue-btn" disabled={busy} onClick={() => onPoint('')}>{t.notes.promoteUnpoint}</button>
          ) : (
            pointAt && (
              <button type="button" className="queue-btn" disabled={busy} onClick={() => onPoint(pointAt)}>{t.notes.promotePointAt(pointAt)}</button>
            )
          )}
          <label className="harvest-field promote-as">
            <span>{t.notes.promoteAs}</span>
            <input value={other} placeholder={`${base}:N-…`} onChange={(e) => setOther(e.target.value)} />
          </label>
          <button type="button" className="queue-btn" disabled={busy || !other.trim() || other.trim() === row.as} onClick={() => onPoint(other.trim())}>{t.notes.promoteAsApply}</button>
        </div>
      )}
    </li>
  )
}
