import { Fragment, useEffect, useRef, useState } from 'react'
import { decideDream, dreamRef, fetchDreamDecided, type DreamDecision, type DreamProposal } from './api'
import { useDreamQueue } from './dreamQueue'
import { DREAMING, entityHref } from './entityRoute'
import { useInstant, useT } from './i18n'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import Markdown from './Markdown'

export const isDreaming = (hash: string) => hash === DREAMING || hash.startsWith(`${DREAMING}/`)

// A decision made on this screen: the proposal as it was, since the reread
// drops it from the queue, and the ones that came after it in the list.
// Once the person leaves it, it opens as any other decided one (F-0738).
type Done = { p: DreamProposal; after: string[]; res?: DreamDecision; keep?: string; left?: boolean }

// The states of the filter (F-0738). In the address the pending ones are the
// screen itself; a reference is always a number, so it is never one of these.
const STATES = ['open', 'accepted', 'rejected'] as const
type State = (typeof STATES)[number]
const stateHref = (s: State) => (s === 'open' ? DREAMING : `${DREAMING}/${s}`)

const isPast = (p: DreamProposal) => p.status === 'accepted' || p.status === 'rejected'
const noneDecided = async (): Promise<DreamProposal[]> => []

// A decision asked for and not taken yet: on its way, or refused with a reason.
type Asked = { p: DreamProposal; error?: string }

// Several at once (F-0724) is for the notes of the project: a personal proposal
// or an instruction gives back something the person must read, and a stale one
// can only be rejected.
// A contradiction waits for a side, so it is never in a batch (F-0735).
const canMark = (p: DreamProposal) => p.scope === 'project' && p.kind !== 'instruction' && p.kind !== 'conflict' && !p.stale_why

// Dreaming (F-0723) is where a person decides what the pass over the sessions
// proposed (F-0618), or the one over the notes (F-0724): the open proposals on one side, a line each, and the
// chosen one on the other. Nothing here writes until a click. The chosen one is
// in the address, so Back closes it and a link opens it. The filter above the
// list counts each state and leads to what was already decided (F-0738).
export default function Dreaming({ hash }: { hash: string }) {
  const { t } = useT()
  const load = useDreamQueue()
  const [done, setDone] = useState<Record<string, Done>>({})
  const [asked, setAsked] = useState<Record<string, Asked>>({})
  const [marked, setMarked] = useState<string[]>([])
  const [batch, setBatch] = useState<{ i: number; n: number } | null>(null)
  const [report, setReport] = useState<{ ok: number; failed: { p: DreamProposal; error: string }[] } | null>(null)
  const said = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (report) said.current?.focus() // the rows that had the focus are gone
  }, [report])
  const path = hash.slice(DREAMING.length + 1)
  const tab = STATES.find((s) => s !== 'open' && s === path)
  const ref = tab ? '' : path
  const title = useRef<HTMLHeadingElement>(null)
  const panel = useRef<HTMLHeadingElement>(null)
  const row = useRef<HTMLAnchorElement>(null)
  const decided = done[ref]?.left ? undefined : done[ref]

  // The chosen line, or the button just pressed, may leave the page (one column,
  // a decision): the focus follows what the person opened, and goes back to the
  // line when they close it.
  const at = `${ref}${decided ? ' done' : ''}`
  const last = useRef({ at, ref })
  useEffect(() => {
    const prev = last.current
    if (prev.at === at) return
    last.current = { at, ref }
    if (prev.ref !== ref) setDone((d) => (d[prev.ref] ? { ...d, [prev.ref]: { ...d[prev.ref], left: true } } : d))
    if (ref) {
      panel.current?.focus()
      const box = panel.current?.closest('.dreaming-panel')
      if (box) box.scrollTop = 0
    } else if (!document.activeElement?.closest('.dreaming-tools .filters')) (row.current ?? title.current)?.focus() // the filter keeps the focus it has
  }, [at, ref])

  // The decided ones are read only for who asks for them: a state of the
  // filter, or an address that is neither open nor on its way (F-0738).
  const open = (load?.data?.proposals ?? []).filter((p) => !done[dreamRef(p)])
  const ask = asked[ref]
  const busy = !!ask && ask.error === undefined
  const wantsPast = !!tab || (!!ref && !!load?.data && !decided && !busy && !open.some((o) => dreamRef(o) === ref))
  const history = useLiveLoad(wantsPast ? fetchDreamDecided : noneDecided, [wantsPast])

  if (!load) return null
  if (load.data === null)
    return (
      <main className="page">
        <h1>{t.dream.screen}</h1>
        <LoadPending load={load} message={t.dream.loadError} />
      </main>
    )

  const past = wantsPast ? (history.data ?? []) : []
  const pastOne = past.find((o) => dreamRef(o) === ref)
  const state: State = tab ?? pastOne?.status ?? 'open'
  const shown = state === 'open' ? open : past.filter((o) => o.status === state)
  // A decision made here counts at once: until the reread drops it from the
  // queue, it is added to what the server had counted.
  const mine = load.data.proposals.flatMap((o) => done[dreamRef(o)] ?? [])
  const waiting = open.filter((o) => !o.stale_why).length
  const counts: Record<State, number> = {
    open: waiting,
    accepted: load.data.accepted + mine.filter((d) => d.res).length,
    rejected: load.data.rejected + mine.filter((d) => !d.res).length,
  }
  // The server commits before it answers, and the queue is reread on that
  // commit: a decision on its way keeps its proposal on the panel (crit. 18).
  const p = open.find((o) => dreamRef(o) === ref) ?? (busy ? ask.p : undefined)
  const send = async (proposal: DreamProposal, action: 'accept' | 'reject', after: string[], keep?: string, reason?: string) => {
    const at = dreamRef(proposal)
    setAsked((a) => ({ ...a, [at]: { p: proposal } }))
    // Only what the person said goes: the side that holds, or that both do.
    const r = await (keep ? decideDream(at, action, '', keep) : reason ? decideDream(at, action, reason) : decideDream(at, action))
    if (r.ok) {
      setDone((d) => ({ ...d, [at]: { p: proposal, after, res: action === 'accept' ? r : undefined, keep, left: at !== ref } }))
      setAsked(({ [at]: _, ...rest }) => rest)
    } else setAsked((a) => ({ ...a, [at]: { p: proposal, error: r.error } }))
    return r
  }
  const decide = async (proposal: DreamProposal, action: 'accept' | 'reject', keep?: string, reason?: string) => {
    if (busy || batch) return
    const refs = open.map(dreamRef)
    await send(proposal, action, refs.slice(refs.indexOf(ref) + 1), keep, reason)
    void load.reload()
  }
  const chosen = open.filter((o) => canMark(o) && marked.includes(dreamRef(o)))
  const acceptMarked = async () => {
    if (busy || batch || chosen.length === 0) return
    setReport(null)
    const failed: { p: DreamProposal; error: string }[] = []
    for (const [i, o] of chosen.entries()) {
      setBatch({ i: i + 1, n: chosen.length })
      const r = await send(o, 'accept', [])
      if (!r.ok) failed.push({ p: o, error: r.error })
    }
    setBatch(null)
    setMarked([])
    setReport({ ok: chosen.length - failed.length, failed })
    void load.reload()
  }
  const next = decided && (open.find((o) => decided.after.includes(dreamRef(o))) ?? open[0])
  const back = last.current.ref

  return (
    <main className={ref ? 'dreaming dreaming-picked' : 'dreaming'}>
      <header className="dreaming-head">
        <LoadNotice load={load} />
        <h1 ref={title} tabIndex={-1}>{t.dream.screen}</h1>
        <p>{t.dream.intro}</p>
      </header>
      <section className="dreaming-list" aria-label={t.dream.listLabel[state](shown.length)}>
        <div className="dreaming-tools">
          <div className="filters" role="group" aria-label={t.dream.stateFilter}>
            {STATES.map((s) => (
              <button key={s} type="button" className={s === state ? 'filter active' : 'filter'} aria-pressed={s === state} onClick={() => { window.location.hash = stateHref(s) }}>
                {t.dream.states[s]} <span className="column-count">{counts[s]}</span>
              </button>
            ))}
          </div>
          {state === 'open' && open.length > waiting && <p className="muted">{t.dream.blocked(open.length - waiting)}</p>}
          {state === 'open' && (batch || open.some(canMark)) && (
            <p className="dream-actions">
              <button type="button" className="queue-btn" aria-disabled={!!batch || busy || chosen.length === 0 || undefined} onClick={() => void acceptMarked()}>
                {batch ? t.dream.accepting(batch.i, batch.n) : t.dream.acceptMany(chosen.length)}
              </button>
            </p>
          )}
        </div>
        {state === 'open' && batch === null && open.some(canMark) && open.some((o) => o.kind === 'conflict') && <p className="muted">{t.dream.oneByOne}</p>}
        {state === 'open' && report && (
          <div role="status" className="dreaming-report" ref={said} tabIndex={-1}>
            {report.ok > 0 && <p>{t.dream.acceptedMany(report.ok)}</p>}
            {report.failed.length > 0 && (
              <>
                <p>{t.dream.failedMany(report.failed.length)}</p>
                <ul>
                  {report.failed.map(({ p: f, error }) => <li key={dreamRef(f)}>{titleText(f)}: {error}</li>)}
                </ul>
              </>
            )}
          </div>
        )}
        {state !== 'open' && history.data !== null && <LoadNotice load={history} />}
        {state !== 'open' && history.data === null ? (
          <LoadPending load={history} message={t.dream.loadError} />
        ) : shown.length === 0 && state !== 'open' ? (
          <p className="dreaming-empty">{t.dream.emptyState[state]}</p>
        ) : shown.length === 0 ? (
          <div className="dreaming-empty">
            <p>{t.dream.empty}</p>
            <p>
              {t.dream.emptyRun} <code>cerne dream</code>. {t.dream.emptyKey} <a href="#/settings/ai">{t.dream.emptySettings}</a>.
            </p>
          </div>
        ) : (
          <ul>
            {shown.map((o) => {
              const r = dreamRef(o)
              return (
                <li key={r}>
                  {state === 'open' && canMark(o) && (
                    <label className="dreaming-mark">
                      <input
                        type="checkbox"
                        aria-label={t.dream.mark(titleText(o))}
                        checked={marked.includes(r)}
                        disabled={!!batch}
                        onChange={(e) => setMarked(e.target.checked ? [...marked, r] : marked.filter((m) => m !== r))}
                      />
                    </label>
                  )}
                  <a
                    href={`${DREAMING}/${r}`}
                    className="dreaming-row"
                    aria-current={r === ref ? 'true' : undefined}
                    ref={r === ref || (!ref && r === back) ? row : undefined}
                  >
                    <span className="dreaming-row-meta"><Meta p={o} /></span>
                    <span className="dreaming-row-title">{joins(o) && <><code>{targets(o)}</code> </>}<Title p={o} /></span>
                  </a>
                </li>
              )
            })}
          </ul>
        )}
      </section>
      {(ref || shown.length > 0) && (
        <section className="dreaming-panel" aria-label={t.dream.panelLabel}>
          {ref && <a className="dreaming-back" href={stateHref(state)}>{t.dream.back}</a>}
          {decided ? (
            <Decided d={decided} next={next} heading={panel} />
          ) : p ? (
            <Proposal key={ref} p={p} heading={panel} busy={busy || !!batch} error={ask?.error} decide={(action, keep, reason) => void decide(p, action, keep, reason)} />
          ) : pastOne ? (
            <Past key={ref} p={pastOne} heading={panel} />
          ) : ref && history.data === null ? (
            <LoadPending load={history} message={t.dream.loadError} />
          ) : ref ? (
            <>
              <h2 ref={panel} tabIndex={-1}>{t.dream.gone(ref)}</h2>
              <p>{t.dream.goneWhy} <a href={DREAMING}>{t.dream.goneList}</a></p>
            </>
          ) : (
            <p className="dreaming-pick">{state === 'open' ? t.dream.pick : t.dream.pickPast}</p>
          )}
        </section>
      )}
    </main>
  )
}

function Meta({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const instant = useInstant()
  const from = (kind: string) => p.sessions.filter((id) => id.startsWith(kind)).length
  return (
    <>
      <strong>{t.dream.kind[p.kind]}</strong> · {isPast(p) ? instant(p.decided_at ?? '', 'date') : p.stale_why === 'check-open' ? t.dream.waitsFor(p.stale_note ?? '') : p.stale_why === 'flow-off' ? t.dream.waitsForFlow : p.stale_why ? <strong className="dreaming-stale">{t.dream.stale}</strong> : p.kind === 'conflict' ? (p.sides ?? []).map((s) => s.id).join(' × ') : p.kind === 'trigger' ? <PlaceLine p={p} /> : p.kind === 'check' && p.check ? t.dream.checkAt(t.dream.checkHow[p.check.how], p.check.where) : p.kind === 'runbook' && p.target ? (p.keeps ? t.dream.splitsRunbook : t.dream.becomesRunbook) : onRunbook(p) ? t.dream.addsToRunbook(p.target ?? '') : p.from === 'notes' ? <Use p={p} /> : t.dream.sessions(p.count, from('pr:'), from('card:'))}
      {p.scope === 'personal' && <> · {t.dream.machineOnly}</>}
    </>
  )
}

// Use is how often the notes of a proposal reached an agent and were read.
function Use({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const sum = (key: 'deliveries' | 'uses') => (p.notes ?? []).reduce((n, note) => n + note[key], 0)
  return <>{p.unmeasured ? t.dream.unmeasured : t.dream.use(sum('deliveries'), sum('uses'))}</>
}

// onRunbook: an erratum of a runbook (F-0734), which changes no note.
const onRunbook = (p: DreamProposal) => p.kind === 'errata' && !!p.target?.startsWith('RB-')

const targets = (p: DreamProposal) => (p.target ?? '').split(',').join(', ')
const firstLine = (p: DreamProposal) => p.text.trim().split('\n')[0].replace(/^[#\s]+/, '').slice(0, 80)

// joins: a proposal of the pass over the notes with a title of its own, which
// does not say in the list which notes it changes.
const joins = (p: DreamProposal) => p.from === 'notes' && !!p.title && !!p.target

// titleText is a row's title where no element fits: a label, a sentence.
const titleText = (p: DreamProposal) => p.kind === 'conflict' ? (p.question || targets(p)) : p.title ? (joins(p) ? `${targets(p)} ${p.title}` : p.title) : (p.target ? `${targets(p)} ${p.target_title ?? ''}`.trim() : firstLine(p))

// Title is the proposal in one line: its own title, else what it changes, else
// the first line of its text (the title the note would get).
function Title({ p }: { p: DreamProposal }) {
  if (p.kind === 'conflict') return <>{p.question || targets(p)}</>
  if (p.title) return <>{p.title}</>
  if (p.target)
    return (
      <>
        <code>{targets(p)}</code> {p.target_title}
      </>
    )
  return <>{firstLine(p)}</>
}

type Heading = React.RefObject<HTMLHeadingElement | null>

// The buttons lock with aria-disabled, which keeps the focus on the pressed one (F-0302).
type Decide = (action: 'accept' | 'reject', keep?: string, reason?: string) => void

function Proposal({ p, heading, busy, error, decide }: { p: DreamProposal; heading: Heading; busy: boolean; error?: string; decide: Decide }) {
  const { t } = useT()
  const bothHold = p.kind === 'conflict' && !p.stale_why && !!p.sides // answered beside the quotes
  return (
    <>
      <header className="dreaming-panel-head">
        <p className="dreaming-row-meta"><Meta p={p} /></p>
        <h2 ref={heading} tabIndex={-1}><Title p={p} /></h2>
        {!bothHold && <p className="dream-actions">
          {!p.stale_why && p.kind !== 'conflict' && <button type="button" className="queue-btn-primary" aria-disabled={busy || undefined} onClick={() => decide('accept')}>{t.dream.accept}</button>}
          <button type="button" className="queue-btn" aria-disabled={busy || undefined} onClick={() => decide('reject')}>{t.dream.reject}</button>
        </p>}
        {error && <p role="alert" className="form-error">{error}</p>}
      </header>
      {p.kind === 'conflict' ? (
        <Conflict p={p} busy={busy} decide={decide} />
      ) : (
      <div className="dream-item">
        {p.stale_why === 'check-open' && <p>{t.dream.waitsForCard} <Entity id={p.stale_note ?? ''} />{t.dream.waitsForWhy}</p>}
        {p.stale_why === 'flow-off' && <p>{t.dream.flowOff}</p>}
        {p.stale_why && p.stale_why !== 'check-open' && p.stale_why !== 'flow-off' && <p>{onRunbook(p) && p.stale_note === p.target ? t.dream.runbookGone(p.stale_note ?? '') : t.dream.staleWhy[p.kind === 'trigger' && p.stale_why === 'changed' ? 'moved' : p.stale_why](p.stale_note ?? '')} {t.dream.staleHint}</p>}
        {p.source_note && <p>{t.dream.fromNote} <Entity id={p.source_note} /></p>}
        {p.title && p.target && <p><code>{targets(p)}</code> {p.target_title}</p>}
        {p.scope === 'personal' && <p>{t.dream.personalNote}</p>}
        {p.kind === 'check' ? <Check p={p} /> : p.kind === 'trigger' ? <Place p={p} /> : (
          <div className="dream-compare">
            <div>
              <h3>{p.kind === 'runbook' ? t.dream.runbookProposed : t.dream.proposed}</h3>
              {p.from === 'notes' && p.kind === 'retire' ? <p>{t.dream.leaves}</p> : <div className="doc"><Markdown>{p.text}</Markdown></div>}
            </div>
            {p.current && (
              <div>
                <h3>{p.kind === 'instruction' ? t.dream.currentLine : onRunbook(p) ? t.dream.runbookCurrent : t.dream.current}</h3>
                <div className="doc"><Markdown>{p.current}</Markdown></div>
              </div>
            )}
          </div>
        )}
        {p.kind === 'runbook' && p.target && (
          p.keeps ? (
            <div>
              <h3>{t.dream.keeps}</h3>
              <div className="doc"><Markdown>{p.keeps}</Markdown></div>
            </div>
          ) : (
            <>
              <p>{t.dream.leavesToRunbook}</p>
              {!!p.note_triggers?.length && <p>{t.dream.triggersGo(p.note_triggers.join(', '))}</p>}
            </>
          )
        )}
        {p.reason && (
          <>
            <h3>{t.dream.reason}</h3>
            <p>{p.why && `${t.dream.why[p.why]}: `}{p.reason}</p>
          </>
        )}
        {p.kind === 'check' ? <Proof p={p} /> : p.from === 'notes' ? <Evidence p={p} /> : <Excerpts p={p} />}
      </div>
      )}
    </>
  )
}

// BOTH_HOLD is the reason written for the answer that both sides hold.
const BOTH_HOLD = 'both hold'

// Conflict is the two sides of a contradiction (F-0735): each quote with its
// stake above its answer, side by side; then how to find out, the reason and
// the texts each answer writes. None is marked nor recommended.
function Conflict({ p, busy, decide }: { p: DreamProposal; busy: boolean; decide: Decide }) {
  const { t } = useT()
  const sides = p.sides ?? []
  return (
    <div className="dream-item">
      {p.stale_why && <p>{t.dream.conflictStale(p.stale_note ?? '')} {t.dream.staleHint}</p>}
      {!p.sides && <p>{t.dream.conflictIncomplete} {t.dream.staleHint}</p>}
      <div className="dream-compare dream-sides">
        {sides.map((s, i) => (
          <div key={s.id}>
            <h3><Entity id={s.id} /> {p.sides_seen?.[i]?.title}</h3>
            <p><q>{s.quote}</q></p>
            {s.stake && <p><strong>{t.dream.ifItHolds}</strong> {s.stake}</p>}
            {!p.stale_why && (
              <p className="dream-actions">
                <button type="button" className="queue-btn" aria-disabled={busy || undefined} onClick={() => decide('accept', s.id)}>{t.dream.holds(s.id)}</button>
              </p>
            )}
          </div>
        ))}
      </div>
      {!p.stale_why && p.sides && (
        <p className="dream-actions">
          <button type="button" className="queue-btn" aria-disabled={busy || undefined} onClick={() => decide('reject', undefined, BOTH_HOLD)}>{t.dream.bothHold}</button>
          <span className="muted">{t.dream.bothHoldDoes}</span>
        </p>
      )}
      {p.settle && (
        <>
          <h3>{t.dream.settle}</h3>
          <p>{p.settle}</p>
        </>
      )}
      {p.reason && (
        <>
          <h3>{t.dream.reason}</h3>
          <p>{p.reason}</p>
        </>
      )}
      {sides.map((s) => (
        <section key={s.id}>
          <h3>{t.dream.ifHolds(s.id)}</h3>
          <Outcome p={p} keep={s.id} />
        </section>
      ))}
    </div>
  )
}

// Outcome is what happens to the other side when keep holds: a note is
// rewritten; a decision or an instruction file stays for the person to edit.
function Outcome({ p, keep }: { p: DreamProposal; keep: string }) {
  const { t } = useT()
  const i = p.sides?.findIndex((s) => s.id === keep) ?? -1
  const won = p.sides?.[i]
  const lost = p.sides?.[1 - i]
  if (!won || !lost) return null
  const seen = p.sides_seen?.[1 - i]
  const note = lost.id.startsWith('N-')
  return (
    <>
      <p>{note ? t.dream.wouldSay(lost.id) : lost.id.startsWith('D-') ? t.dream.keptDecision(lost.id) : t.dream.keptFile(lost.id, seen?.line ?? 0)}</p>
      <div className="doc"><Markdown>{won.other}</Markdown></div>
      {lost.id.startsWith('D-') && <p><code>cerne decision supersede {lost.id} --by D-NNNN --reason "{keep} holds"</code></p>}
      {note && (
        <>
          {!!won.removed?.length && (
            <>
              <p>{t.dream.removed}</p>
              <ul className="dream-excerpts">{won.removed.map((x) => <li key={x}>{x}</li>)}</ul>
            </>
          )}
          {seen?.current && (
            <details className="dream-more">
              <summary>{t.dream.saysNow(lost.id)}</summary>
              <div className="doc"><Markdown>{seen.current}</Markdown></div>
            </details>
          )}
        </>
      )}
    </>
  )
}

type PlaceList = { key: 'when' | 'components'; was: string[]; now: string[] }

const placeLists = (p: DreamProposal): PlaceList[] => [
  { key: 'when', was: p.when_before ?? [], now: p.new_when ?? p.when_before ?? [] },
  { key: 'components', was: p.components_before ?? [], now: p.new_components ?? p.components_before ?? [] },
]
const left = (l: PlaceList) => l.was.filter((x) => !l.now.includes(x))
const came = (l: PlaceList) => l.now.filter((x) => !l.was.includes(x))
const changes = (l: PlaceList) => left(l).length + came(l).length > 0

// PlaceLine says in the list what a "trigger" proposal changes, two names a side.
function PlaceLine({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const some = (xs: string[]) => xs.slice(0, 2).join(', ') + (xs.length > 2 ? ` +${xs.length - 2}` : '')
  const goes = placeLists(p).flatMap(left)
  const comes = placeLists(p).flatMap(came)
  return <>{[goes.length && `${t.dream.goes}: ${some(goes)}`, comes.length && `${t.dream.comes}: ${some(comes)}`].filter(Boolean).join(' · ')}</>
}

// Place is what a "trigger" proposal changes (F-0732): the triggers and the
// components before and after. What leaves and what enters is said in words.
function Place({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const lists = placeLists(p)
  const same = lists.filter((l) => !changes(l))
  return (
    <>
    <div className="dream-compare">
      {[false, true].map((after) => (
        <div key={String(after)}>
          <h3>{after ? t.dream.after : t.dream.before}</h3>
          {lists.filter(changes).map(({ key, was, now }) => {
            const [shown, other] = after ? [now, was] : [was, now]
            return (
              <Fragment key={key}>
                <h4>{t.dream.lostKind[key]}</h4>
                {shown.length ? (
                  <ul className="dream-excerpts">
                    {shown.map((x) => <li key={x}><code>{x}</code>{!other.includes(x) && ` (${after ? t.dream.comes : t.dream.goes})`}</li>)}
                  </ul>
                ) : (
                  <p>{t.dream.nothing}</p>
                )}
              </Fragment>
            )
          })}
        </div>
      ))}
    </div>
    {same.map(({ key, now }) => (
      <p key={key} className="muted">{t.dream.lostKind[key]}, {t.dream.unchanged}: {now.length ? <code>{now.join(', ')}</code> : t.dream.nothing}</p>
    ))}
    </>
  )
}

// citedFilesMax is how many citing files show before the disclosure; the same
// in 'cerne dream pending' (dreamCitedFilesMax).
const citedFilesMax = 5

// Evidence is what a proposal of the pass over the notes stands on (F-0724):
// the quotes cerne checked, what the new text drops and who cites the old id.
function Evidence({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const files = p.cited_files ?? []
  const docs = p.cited_docs ?? []
  const file = (f: string) => <li key={f}><code>{f}</code></li>
  const answered = (p.notes ?? []).filter((n) => n.helped + n.noise > 0)
  return (
    <>
      {p.gist && (
        <>
          <h3>{t.dream.gist}</h3>
          <p>{p.gist}</p>
        </>
      )}
      <Proof p={p} />
      {p.lost && (
        <>
          <h3>{t.dream.lost}</h3>
          <p>{t.dream.lostStays(p.proof?.[0]?.note ?? '')}</p>
          <ul className="dream-excerpts">
            {(['when', 'components', 'links'] as const).map((k) => !!p.lost?.[k]?.length && <li key={k}>{t.dream.lostKind[k]}: {p.lost[k].join(', ')}</li>)}
          </ul>
        </>
      )}
      {p.kind !== 'retire' && p.kind !== 'trigger' && !onRunbook(p) && (
        <>
          <h3>{t.dream.removed}</h3>
          {p.removed?.length ? <ul className="dream-excerpts">{p.removed.map((x, i) => <li key={i}>{x}</li>)}</ul> : <p>{t.dream.removedNone}</p>}
        </>
      )}
      {(p.feedback_unread || answered.length > 0) && (
        <>
          <h3>{t.dream.cards}</h3>
          {p.feedback_unread ? (
            <p>{t.dream.cardsUnread}</p>
          ) : (
            <ul className="dream-excerpts">
              {answered.map((n) => (
                <li key={n.id}>
                  <Entity id={n.id} />: {t.dream.cardsHelped(n.helped)}<Cards ids={n.helped_cards} />, {t.dream.cardsNoise(n.noise)}<Cards ids={n.noise_cards} />
                  {!!n.feedback?.length && (
                    <ul className="dream-contexts">
                      {n.feedback.map((f) => <li key={f.context}><Where context={f.context} />: {t.dream.cardsContext(f.helped, f.noise)}</li>)}
                    </ul>
                  )}
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {!isPast(p) && !p.stale_why && p.kind !== 'trigger' && !onRunbook(p) && (
        <>
          <h3>{t.dream.cites}</h3>
          {p.cites_unread ? (
            <p>{t.dream.citesUnread}</p>
          ) : files.length + docs.length === 0 ? (
            <p>{t.dream.citesNone}</p>
          ) : (
            <>
              <ul className="dream-excerpts">
                {docs.map((id) => <li key={id}><Entity id={id} /></li>)}
                {files.slice(0, citedFilesMax).map(file)}
              </ul>
              {files.length > citedFilesMax && (
                <details className="dream-more">
                  <summary>{t.dream.citesMore(files.length - citedFilesMax)}</summary>
                  <ul className="dream-excerpts">{files.slice(citedFilesMax).map(file)}</ul>
                </details>
              )}
            </>
          )}
        </>
      )}
    </>
  )
}

// Proof is the quotes a proposal of the pass over the notes stands on.
function Proof({ p }: { p: DreamProposal }) {
  const { t } = useT()
  if (!p.proof?.length) return null
  return (
    <>
      <h3>{t.dream.proof}</h3>
      <ul className="dream-excerpts">
        {p.proof.map((e, i) => (
          <li key={i}>
            {e.file ? <code>{e.file}</code> : <Entity id={e.entity ?? e.note ?? ''} />}
            {e.text ? <>: <q>{e.text}</q></> : ` ${t.dream.sameAs}`}
          </li>
        ))}
      </ul>
    </>
  )
}

// caseGroups reads an example as the server does (doclang.DreamExampleGroups):
// a run of comment lines heads the cases below it and is no case.
const isComment = (l: string) => /^(\/\/|# |-- |\/\*|<!--)/.test(l.trim())
function caseGroups(text: string): { head: string; cases: string[] }[] {
  const out: { head: string; cases: string[] }[] = []
  for (const line of text.split('\n')) {
    const flat = line.trim()
    const last = out[out.length - 1]
    if (!flat) continue
    if (!isComment(flat)) (last ?? out[out.push({ head: '', cases: [] }) - 1]).cases.push(line)
    else if (last && !last.cases.length && last.head) last.head += '\n' + flat
    else out.push({ head: flat, cases: [] })
  }
  return out.filter((g) => g.cases.length)
}

// Check is what a "check" proposal asks for (F-0736): the rule, the
// two examples side by side, then the place and the message.
function Check({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const k = p.check
  if (!k) return <p>{t.dream.checkGone} {!isPast(p) && t.dream.staleHint}</p>
  return (
    <>
      {!isPast(p) && <p>{t.dream.checkAccept(p.target ?? '')}</p>}
      {k.warns && <p>{t.dream.checkWarns}</p>}
      <h3>{t.dream.checkRule}</h3>
      <p>{k.rule}</p>
      <div className="dream-compare">
        {([[t.dream.passes, k.passes], [t.dream.fails, k.fails]] as const).map(([label, code]) => (
          <div key={label}>
            <h3>{label}</h3>
            {caseGroups(code).map((g, i) => (
              <div key={i}>
                {g.head && <h4>{g.head}</h4>}
                {g.cases.map((c, j) => <pre key={j} className="dream-diff dream-case">{c}</pre>)}
              </div>
            ))}
          </div>
        ))}
      </div>
      <h3>{t.dream.checkWhere}</h3>
      <p>{t.dream.checkHow[k.how]}: <code>{k.where}</code></p>
      <h3>{t.dream.checkMessage}</h3>
      <p>{k.message}</p>
    </>
  )
}

function Entity({ id }: { id: string }) {
  const href = entityHref(id)
  return href ? <a href={href}><code>{id}</code></a> : <code>{id}</code>
}

// Cards names the cards behind a count.
function Cards({ ids }: { ids?: string[] }) {
  return ids?.length ? <> ({ids.map((id, i) => <Fragment key={id}>{i > 0 && ', '}<Entity id={id} /></Fragment>)})</> : null
}

// Where names the context a note was shown in: a channel in words, a file by its
// path, a component as cerne writes it.
function Where({ context }: { context: string }) {
  const { t } = useT()
  const labels: Record<string, string> = { ...t.notes.channelLabels, link: t.dream.cardsLink }
  return labels[context] ? <>{labels[context]}</> : <code>{context.replace(/^path:/, '')}</code>
}

// Excerpts is where a proposal of the pass over the sessions came from.
function Excerpts({ p }: { p: DreamProposal }) {
  const { t } = useT()
  return (
    <>
      <h3>{t.dream.excerpts}</h3>
      <ul className="dream-excerpts">
        {p.excerpts.map((e, i) => {
          const cardId = e.session.startsWith('card:') ? e.session.slice(5) : ''
          return (
            <li key={i}>
              <span className="muted">{cardId ? `${t.dream.card} ` : e.session.startsWith('pr:') ? 'PR ' : `${t.dream.session} `}</span>
              {cardId ? (
                <a href={`#/f/${cardId}`}><code>{cardId}</code></a>
              ) : e.url && /^https?:\/\//i.test(e.url) ? (
                <a href={e.url} target="_blank" rel="noreferrer noopener"><code>{e.session}</code></a>
              ) : (
                <code>{e.session}</code>
              )}
              {e.machine && <><span className="muted"> · {t.dream.machine} </span><code>{e.machine}</code></>}
              : <q>{e.text}</q>
            </li>
          )
        })}
      </ul>
    </>
  )
}

// Past is a proposal already decided (F-0738): the decision, what it made or
// changed, and what was proposed. Nothing in it is read from today's notes, for
// they may have changed since, and there is nothing to press.
function Past({ p, heading }: { p: DreamProposal; heading: Heading }) {
  const { t } = useT()
  const instant = useInstant()
  const accepted = p.status === 'accepted'
  const lost = p.kind === 'conflict' ? (p.sides ?? []).filter((s) => p.result && s.id !== p.kept).map((s) => s.id) : (p.target ?? '').split(',').filter((id) => id && id !== p.result)
  const swapped = !!p.result && ['supersede', 'merge', 'runbook', 'conflict'].includes(p.kind)
  return (
    <>
      <header className="dreaming-panel-head">
        <p className="dreaming-row-meta"><strong>{t.dream.kind[p.kind]}</strong>{p.scope === 'personal' && <> · {t.dream.machineOnly}</>}</p>
        <h2 ref={heading} tabIndex={-1}><Title p={p} /></h2>
        <p>
          <strong>{accepted ? t.dream.wasAccepted : t.dream.wasRejected}</strong>{' '}
          {t.dream.decidedBy(instant(p.decided_at ?? '', 'datetime'), HUMAN.includes(p.decided_by ?? '') ? t.dream.aPerson : p.decided_by ?? '')}
        </p>
      </header>
      <div className="dream-item">
        {p.reject_reason && <p>{t.dream.rejectedWhy}: {p.kind === 'conflict' && p.reject_reason === BOTH_HOLD ? t.dream.bothHold : p.reject_reason}</p>}
        {p.kept && <p>{t.dream.holds(p.kept)}.</p>}
        {p.result && <p>{onRunbook(p) ? t.dream.runbookCorrected : t.dream.made[p.kind]}: <Entity id={p.result} /></p>}
        {p.result_note && <p>{t.dream.keeps}: <Entity id={p.result_note} /></p>}
        {lost.length > 0 && (
          <p>{swapped ? t.dream.insteadOf : t.dream.about}: {lost.map((id, i) => <Fragment key={id}>{i > 0 && ', '}<Entity id={id} /></Fragment>)} {lost.length === 1 && p.title && p.target_title}</p>
        )}
        {p.source_note && <p>{t.dream.fromNote} <Entity id={p.source_note} /></p>}
        {p.kind === 'conflict' ? <PastSides p={p} /> : p.kind === 'check' ? <Check p={p} /> : p.kind === 'trigger' ? <Place p={p} /> : p.text && (
          <>
            <h3>{p.kind === 'runbook' ? t.dream.runbookProposed : t.dream.proposed}</h3>
            <div className="doc"><Markdown>{p.text}</Markdown></div>
          </>
        )}
        {p.keeps && (
          <>
            <h3>{t.dream.keeps}</h3>
            <div className="doc"><Markdown>{p.keeps}</Markdown></div>
          </>
        )}
        {p.reason && (
          <>
            <h3>{t.dream.reason}</h3>
            <p>{p.why && `${t.dream.why[p.why]}: `}{p.reason}</p>
          </>
        )}
        {p.kind === 'conflict' ? null : p.kind === 'check' ? <Proof p={p} /> : p.from === 'notes' ? <Evidence p={p} /> : <Excerpts p={p} />}
      </div>
    </>
  )
}

// HUMAN is how the log names who decides without an actor of their own: only a
// person decides a proposal.
const HUMAN = ['', 'local', 'human']

// PastSides is a contradiction already decided: both quotes, and what the side
// that held said of the other one. With both holding, what each said.
function PastSides({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const sides = p.sides ?? []
  return (
    <>
      <div className="dream-compare dream-sides">
        {sides.map((s) => (
          <div key={s.id}>
            <h3><Entity id={s.id} /></h3>
            <p><q>{s.quote}</q></p>
            {s.stake && <p><strong>{t.dream.ifItHolds}</strong> {s.stake}</p>}
          </div>
        ))}
      </div>
      {p.settle && (
        <>
          <h3>{t.dream.settle}</h3>
          <p>{p.settle}</p>
        </>
      )}
      {sides.filter((s) => !p.kept || s.id === p.kept).map((s) => (
        <section key={s.id}>
          <h3>{p.kept ? t.dream.proposed : t.dream.ifHolds(s.id)}</h3>
          <div className="doc"><Markdown>{s.other}</Markdown></div>
        </section>
      ))}
    </>
  )
}

// Decided says what the decision did and offers the next proposal.
function Decided({ d: { p, res, keep }, next, heading }: { d: Done; next?: DreamProposal; heading: Heading }) {
  const { t } = useT()
  return (
    <>
      <h2 ref={heading} tabIndex={-1}><Title p={p} /></h2>
      <div role="status">
        {!res ? (
          <p>{t.dream.rejected}</p>
        ) : p.kind === 'conflict' && keep ? (
          <>
            <p>{t.dream.conflictHeld(keep)}</p>
            {res.id ? <p>{t.dream.appliedNote} <a href={`#/n/${res.id}`}>{res.id}</a>.</p> : <><p>{t.dream.editIsYours}</p><Outcome p={p} keep={keep} /></>}
          </>
        ) : p.scope === 'personal' ? (
          <>
            <p>{t.dream.appliedPersonal}</p>
            <div className="doc"><Markdown>{p.text}</Markdown></div>
            {res.memory_dir && <p>{t.dream.memoryDir(res.memory_dir)}</p>}
          </>
        ) : p.kind === 'instruction' ? (
          <>
            <p>{t.dream.appliedInstruction}</p>
            <pre className="dream-diff">{res.diff}</pre>
          </>
        ) : p.kind === 'check' ? (
          <p>{t.dream.appliedCheck} <Entity id={res.id} />.</p>
        ) : p.kind === 'runbook' || onRunbook(p) ? (
          <p>{t.dream.appliedRunbook} <Entity id={res.id} />.</p>
        ) : (
          <p>{t.dream.appliedNote} <a href={`#/n/${res.id}`}>{res.id}</a>.</p>
        )}
      </div>
      {next && (
        <p>
          {t.dream.next} <a href={`${DREAMING}/${dreamRef(next)}`}><Title p={next} /></a>
        </p>
      )}
    </>
  )
}
