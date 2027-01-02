import { Fragment, useEffect, useRef, useState } from 'react'
import { decideDream, dreamRef, fetchDreamDecided, fetchDreamDue, type DreamCard, type DreamDecision, type DreamProposal } from './api'
import { localIds } from './baseIds'
import { useDreamQueue } from './dreamQueue'
import { DREAMING, entityHref } from './entityRoute'
import { useInstant, useT, type Messages } from './i18n'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import Lessons from './Lessons'
import Markdown, { CodeBlock } from './Markdown'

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
// A contradiction waits for a side, so it is never in a batch (F-0735), and so
// does a check that waits for the module or the capability of its card (B-0169, B-0170).
const canMark = (p: DreamProposal) => p.scope === 'project' && p.kind !== 'instruction' && p.kind !== 'conflict' && !p.modules && !p.capabilities && !p.stale_why

// A proposal that only says when a note holds is listed under that condition
// (F-0748); "" for any other.
const conditionOf = (p: DreamProposal) => (p.kind === 'trigger' && p.new_when?.length && !p.new_components && !p.stale_why ? [...p.new_when].sort().join(', ') : '')

// firedText says in how many past cards the new condition would have fired.
function firedText(p: DreamProposal, t: Messages): string {
  if (p.new_when?.includes('always')) return t.dream.everyCard
  if (p.new_when?.includes('subject')) return t.dream.onlySubject
  const f = p.fired
  if (!f) return t.dream.notCounted
  return f.cards === 0 ? t.dream.noRecord : t.dream.fired(f.matched, f.cards, f.no_record)
}

const missTexts = (p: DreamProposal, t: Messages) => [
  p.missed?.length ? t.dream.missedOn(p.missed.join(', ')) : '',
  p.relearned?.length ? t.dream.learnedBy(p.relearned.join(', ')) : '',
].filter(Boolean)

// conditionFacts is what a note of a group is decided with, in one line.
function conditionFacts(p: DreamProposal, t: Messages): string {
  const answered = (p.notes ?? []).filter((n) => n.helped + n.noise > 0).map((n) => t.dream.answered(n.helped, n.noise, n.starred))
  return [firedText(p, t), ...missTexts(p, t), ...answered, p.gist ? t.dream.newLine(p.gist) : ''].filter(Boolean).join(' · ')
}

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
  const due = useLiveLoad(fetchDreamDue).data ?? 0 // unread: nothing is said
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
  const send = async (proposal: DreamProposal, action: 'accept' | 'reject', after: string[], keep?: string, reason?: string, card?: DreamCard) => {
    const at = dreamRef(proposal)
    setAsked((a) => ({ ...a, [at]: { p: proposal } }))
    // Only what the person said goes: the side that holds, or that both do.
    const r = await (card ? decideDream(at, action, '', undefined, card) : keep ? decideDream(at, action, '', keep) : reason ? decideDream(at, action, reason) : decideDream(at, action))
    if (r.ok) {
      setDone((d) => ({ ...d, [at]: { p: proposal, after, res: action === 'accept' ? r : undefined, keep, left: at !== ref } }))
      setAsked(({ [at]: _, ...rest }) => rest)
    } else setAsked((a) => ({ ...a, [at]: { p: proposal, error: r.error } }))
    return r
  }
  const decide = async (proposal: DreamProposal, action: 'accept' | 'reject', keep?: string, reason?: string, card?: DreamCard) => {
    if (busy || batch) return
    const refs = open.map(dreamRef)
    await send(proposal, action, refs.slice(refs.indexOf(ref) + 1), keep, reason, card)
    void load.reload()
  }
  const markable = open.filter(canMark)
  const chosen = markable.filter((o) => marked.includes(dreamRef(o)))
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
  const groups = new Map<string, DreamProposal[]>()
  if (state === 'open') for (const o of shown) if (conditionOf(o)) groups.set(conditionOf(o), [...(groups.get(conditionOf(o)) ?? []), o])
  const loose = shown.filter((o) => state !== 'open' || !conditionOf(o))
  const rowOf = (o: DreamProposal, grouped: boolean) => {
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
          {grouped ? (
            <>
              <span className="dreaming-row-meta">{conditionFacts(o, t)}</span>
              <span className="dreaming-row-title"><code>{targets(o)}</code> {o.target_title}</span>
            </>
          ) : (
            <>
              <span className="dreaming-row-meta"><Meta p={o} /></span>
              <span className="dreaming-row-title">{joins(o) && <><code>{targets(o)}</code> </>}<Title p={o} /></span>
            </>
          )}
        </a>
      </li>
    )
  }
  const next = decided && (open.find((o) => decided.after.includes(dreamRef(o))) ?? open[0])
  const back = last.current.ref

  return (
    <main className={ref ? 'dreaming dreaming-picked' : 'dreaming'}>
      <header className="dreaming-head">
        <LoadNotice load={load} />
        <h1 ref={title} tabIndex={-1}>{t.dream.screen}</h1>
        <p>{t.dream.intro}</p>
        {due > 0 && <p>{t.dream.notesDue(due)} <span className="dreaming-due"><code>cerne dream --notes --due</code>.</span></p>}
        {load.data.lessons_due?.map((d) => <p key={d.component}>{t.dream.lessonsDue(d.component, d.cards)} <code>cerne dream --lessons {d.component}</code>.</p>)}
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
          {state === 'open' && (batch || markable.length > 0) && (
            <p className="dream-actions">
              <label className="dreaming-mark dreaming-mark-all">
                <input
                  type="checkbox"
                  checked={markable.length > 0 && chosen.length === markable.length}
                  ref={(box) => { if (box) box.indeterminate = chosen.length > 0 && chosen.length < markable.length }}
                  disabled={!!batch}
                  onChange={(e) => setMarked(e.target.checked ? markable.map(dreamRef) : [])}
                />
                {t.dream.markAll}
              </label>
              <button type="button" className="queue-btn" aria-disabled={!!batch || busy || chosen.length === 0 || undefined} onClick={() => void acceptMarked()}>
                {batch ? t.dream.accepting(batch.i, batch.n) : t.dream.acceptMany(chosen.length)}
              </button>
            </p>
          )}
        </div>
        {state === 'open' && batch === null && markable.length > 0 && open.some((o) => o.kind === 'conflict') && <p className="muted">{t.dream.oneByOne}</p>}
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
            {[...groups].map(([condition, members]) => {
              const refs = members.filter(canMark).map(dreamRef)
              const some = refs.filter((r) => marked.includes(r)).length
              return (
                <Fragment key={condition}>
                  {refs.length > 0 && (
                    <li className="dreaming-group">
                      <label className="dreaming-mark">
                        <input
                          type="checkbox"
                          aria-label={t.dream.markGroup(condition)}
                          checked={some === refs.length}
                          ref={(box) => { if (box) box.indeterminate = some > 0 && some < refs.length }}
                          disabled={!!batch}
                          onChange={(e) => setMarked([...marked.filter((m) => !refs.includes(m)), ...(e.target.checked ? refs : [])])}
                        />
                        <code>{condition}</code>
                        <span className="dreaming-row-meta">{t.dream.groupNotes(members.length)}</span>
                      </label>
                    </li>
                  )}
                  {members.map((o) => rowOf(o, true))}
                </Fragment>
              )
            })}
            {groups.size > 0 && loose.length > 0 && <li className="dreaming-group dreaming-row-meta">{t.dream.otherProposals}</li>}
            {loose.map((o) => rowOf(o, false))}
          </ul>
        )}
      </section>
      {(ref || shown.length > 0) && (
        <section className="dreaming-panel" aria-label={t.dream.panelLabel}>
          {ref && <a className="dreaming-back" href={stateHref(state)}>{t.dream.back}</a>}
          {decided ? (
            <Decided d={decided} next={next} heading={panel} />
          ) : p ? (
            <Proposal key={ref} p={p} heading={panel} busy={busy || !!batch} error={ask?.error} decide={(action, keep, reason, card) => void decide(p, action, keep, reason, card)} />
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

// Meta is the kind and what tells two proposals apart in the list. The panel
// says the use in its own block (F-0739), so its head leaves it out.
function Meta({ p, head }: { p: DreamProposal; head?: boolean }) {
  const { t } = useT()
  const instant = useInstant()
  const from = (kind: string) => p.sessions.filter((id) => id.startsWith(kind)).length
  const more = (
    isPast(p) ? instant(p.decided_at ?? '', 'date') : p.stale_why === 'check-open' ? t.dream.waitsFor(p.stale_note ?? '') : p.stale_why === 'flow-off' ? t.dream.waitsForFlow : p.stale_why ? <strong className="dreaming-stale">{t.dream.stale}</strong> : p.kind === 'conflict' ? (p.sides ?? []).map((s) => s.id).join(' × ') : p.kind === 'trigger' ? <PlaceLine p={p} /> : p.kind === 'check' && p.check ? t.dream.checkAt(t.dream.checkHow[p.check.how], p.check.where) : p.kind === 'runbook' && p.target ? (p.keeps ? t.dream.splitsRunbook : t.dream.becomesRunbook) : onRunbook(p) ? t.dream.addsToRunbook(p.target ?? '') : p.lessons ? t.dream.lessonsFrom(p.lessons.cards.length) : p.from === 'notes' ? (head ? null : <Use p={p} />) : t.dream.sessions(p.count, from('pr:'), from('card:'))
  )
  return (
    <>
      <strong>{t.dream.kind[p.kind]}</strong>{more && <> · {more}</>}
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
type Decide = (action: 'accept' | 'reject', keep?: string, reason?: string, card?: DreamCard) => void

function Proposal({ p, heading, busy, error, decide }: { p: DreamProposal; heading: Heading; busy: boolean; error?: string; decide: Decide }) {
  const { t } = useT()
  const [module, setModule] = useState('')
  const [capability, setCapability] = useState('')
  // What nothing says of the card: its module (B-0169), its capability (B-0170).
  const modules = p.stale_why ? undefined : p.modules
  const capabilities = p.stale_why ? undefined : p.capabilities
  const waits = (!!modules && !module) || (!!capabilities && !capability)
  const card = modules || capabilities ? { ...(module && { module }), ...(capability && { capability }) } : undefined
  const bothHold = p.kind === 'conflict' && !p.stale_why && !!p.sides // answered beside the quotes
  return (
    <>
      <header className="dreaming-panel-head">
        <p className="dreaming-row-meta"><Meta p={p} head /></p>
        <h2 ref={heading} tabIndex={-1}><Title p={p} /></h2>
        <Blocked p={p} />
        {modules && <label className="dream-module">
          {t.dream.checkModule}
          <select className="settings-select" value={module} onChange={(e) => setModule(e.target.value)}>
            <option value="" disabled>{t.dream.checkModulePick}</option>
            {modules.map((m) => <option key={m}>{m}</option>)}
          </select>
        </label>}
        {capabilities && <label className="dream-module">
          {t.dream.checkCapability}
          <select className="settings-select" value={capability} onChange={(e) => setCapability(e.target.value)}>
            <option value="" disabled>{t.dream.checkCapabilityPick}</option>
            {capabilities.map((c) => <option key={c.id} value={c.id}>{c.path}</option>)}
          </select>
        </label>}
        {!bothHold && <p className="dream-actions">
          {!p.stale_why && p.kind !== 'conflict' && <button type="button" className="queue-btn-primary" aria-disabled={busy || waits || undefined} onClick={() => { if (!waits) decide('accept', undefined, undefined, card) }}>{t.dream.accept}</button>}
          <button type="button" className="queue-btn" aria-disabled={busy || undefined} onClick={() => decide('reject')}>{t.dream.reject}</button>
        </p>}
        {error && <p role="alert" className="form-error">{error}</p>}
      </header>
      <Body p={p} change={<Change p={p} />} own={p.kind === 'conflict' && <Answers p={p} busy={busy} decide={decide} />} />
    </>
  )
}

// Blocked is why the proposal cannot be accepted now, beside the button that is missing.
function Blocked({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const id = p.stale_note ?? ''
  if (p.kind === 'conflict') {
    if (!p.stale_why && p.sides) return null
    return <p>{p.stale_why && `${t.dream.conflictStale(id)} `}{!p.sides && `${t.dream.conflictIncomplete} `}{t.dream.staleHint}</p>
  }
  if (!p.stale_why) return null
  if (p.stale_why === 'check-open') return <p>{t.dream.waitsForCard} <Entity id={id} />{t.dream.waitsForWhy}</p>
  if (p.stale_why === 'flow-off') return <p>{t.dream.flowOff}</p>
  return <p>{onRunbook(p) && id === p.target ? t.dream.runbookGone(id) : t.dream.staleWhy[p.kind === 'trigger' && p.stale_why === 'changed' ? 'moved' : p.stale_why](id)} {t.dream.staleHint}</p>
}

// Body is a proposal in blocks (F-0739), the same order for every kind: why,
// what changes, what is lost, the text or what the kind has in its place, and
// what it stands on.
function Body({ p, change, own }: { p: DreamProposal; change: React.ReactNode; own?: React.ReactNode }) {
  return (
    <div className="dream-item">
      <Reason p={p} />
      {change}
      <Losses p={p} />
      {own || (p.kind === 'trigger' ? <Place p={p} /> : p.kind === 'check' ? <Check p={p} /> : p.kind === 'lessons' ? <LessonsPage p={p} /> : <Texts p={p} />)}
      <Proof p={p} />
      <Excerpts p={p} />
      <Cites p={p} />
      <CardAnswers p={p} />
    </div>
  )
}

function Block({ title, children }: { title: React.ReactNode; children: React.ReactNode }) {
  return (
    <section className="dream-block">
      <h3>{title}</h3>
      {children}
    </section>
  )
}

// Fold is a block closed to its title, whose count says whether it is worth opening.
function Fold({ title, count, open, children }: { title: string; count: number; open?: boolean; children: React.ReactNode }) {
  return (
    <details className="dream-block" open={open}>
      <summary><h3>{title} ({count})</h3></summary>
      {children}
    </details>
  )
}

// Linked is a sentence with its ids as links and its `names` in mono.
function Linked({ children }: { children: string }) {
  return <>{children.split(new RegExp('(`[^`]+`|' + localIds(/\b[A-Z]{1,2}-\d{4,}\b/).source + ')', 'u')).map((x, i) => (i % 2 === 0 ? x : x[0] === '`' ? <code key={i}>{x.slice(1, -1)}</code> : <Entity key={i} id={x} />))}</>
}

// Reason comes first: it is what weighs most in the decision. The retirement of
// a pass over the sessions says why in its text, having no new one to propose.
function Reason({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const more = p.kind === 'retire' && p.from !== 'notes' ? p.text : ''
  if (!p.reason && !p.why && !more) return null
  return (
    <Block title={t.dream.reason}>
      <p className="dream-reason">{p.why && <strong>{t.dream.why[p.why]}: </strong>}<Linked>{p.reason}</Linked></p>
      {more && <Doc>{more}</Doc>}
    </Block>
  )
}

const chars = (s = '') => [...s].length

// noteSize is the characters of the notes' text before and after the accept, by
// the rule of 'cerne dream pending' (SumDreamNotes): a runbook is no note. Null
// when no note's text changes, or when it did not open. An erratum also gets a
// heading with its date, left out here.
function noteSize(p: DreamProposal): [number, number] | null {
  if (p.scope === 'personal' || onRunbook(p) || ['trigger', 'instruction', 'check', 'conflict', 'lessons'].includes(p.kind) || (p.kind === 'runbook' && !p.target)) return null
  if (p.kind === 'new') return [0, chars(p.text)]
  const was = p.chars_before
  if (!was) return null
  if (p.kind === 'errata') return [was, was + chars(p.text)]
  return [was, p.kind === 'retire' ? 0 : chars(p.kind === 'runbook' ? p.keeps : p.text)]
}

function useSize() {
  const { t, lang } = useT()
  const num = (n: number, sign?: 'exceptZero') => new Intl.NumberFormat(lang, { signDisplay: sign }).format(n).replace('-', '−')
  return ([was, now]: [number, number]) => (was ? t.dream.sizeChange(num(was), num(now), num(Math.round(((now - was) / was) * 100), 'exceptZero')) : t.dream.sizeNew(num(now)))
}

// Change is what the accept does, in one line, then the figures of it.
function Change({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const sizeText = useSize()
  const size = noteSize(p)
  const facts: [string, React.ReactNode][] = []
  if (p.title && p.target_title && p.title !== p.target_title) facts.push([onRunbook(p) ? t.dream.runbookCurrent : t.dream.current, p.kind === 'merge' ? <><Entity id={p.target!.split(',')[0]} /> {p.target_title}</> : p.target_title])
  if (p.source_note) facts.push([t.dream.fromNote, <Entity id={p.source_note} />])
  if (size) facts.push([t.dream.size, sizeText(size)])
  if (p.notes?.length || p.unmeasured) facts.push([t.dream.usage, p.unmeasured ? t.dream.usageUnmeasured : <Use p={p} />])
  return (
    <Block title={t.dream.changes}>
      {p.kind === 'conflict' ? <Outcomes p={p} /> : <p><Linked>{effect(p, t)}</Linked></p>}
      {facts.length > 0 && (
        <dl className="dream-facts">
          {facts.map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}
        </dl>
      )}
    </Block>
  )
}

function effect(p: DreamProposal, t: Messages): string {
  const e = t.dream.effect
  const id = targets(p)
  if (p.scope === 'personal') return t.dream.personalNote
  switch (p.kind) {
    case 'errata': return e.errata(id)
    case 'supersede': return e.supersede(id)
    case 'merge': return e.merge(id)
    case 'retire': return p.why === 'duplicate' && p.proof?.[0]?.note ? e.repeated(id, p.proof[0].note) : e.retire(id)
    case 'instruction': return e.instruction(id)
    case 'trigger': return e.trigger(id)
    case 'check': return t.dream.checkAccept(id)
    case 'lessons': return p.current ? e.newLessons(id) : e.lessons(id)
    case 'runbook': return !p.target ? e.newRunbook : p.keeps ? e.split(id) : e.toRunbook(id)
    default: return e.new
  }
}

// Outcomes is what each answer to a contradiction does to the other side.
function Outcomes({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const sizeText = useSize()
  const sides = p.sides ?? []
  const notes = sides.flatMap((s, i) => (isNote(s.id) ? [i] : []))
  const was = notes.reduce((n, i) => n + chars(p.sides_seen?.[i]?.current), 0)
  return (
    <ul className="dream-excerpts">
      {sides.map((s, i) => {
        const other = p.sides![1 - i]
        if (!other) return null
        const before = chars(p.sides_seen?.[1 - i]?.current)
        const e = t.dream.effect
        return (
          <li key={s.id}>
            {t.dream.ifHolds(s.id)}, <Linked>{isNote(other.id) ? e.supersede(other.id) : e.yours(other.id)}</Linked>
            {isNote(other.id) && before > 0 && <> {sizeText([before, chars(s.other)])}.</>}
          </li>
        )
      })}
      {eachCase(p) && (
        <li>
          {t.dream.eachCase}, <Linked>{sides.map((s) => (isNote(s.id) ? t.dream.effect.supersede(s.id) : t.dream.effect.yours(s.id))).join(' ')}</Linked>
          {was > 0 && <> {sizeText([was, notes.reduce((n, i) => n + chars(sides[i].own?.text), 0)])}.</>}
        </li>
      )}
    </ul>
  )
}

const isNote = (id: string) => id.startsWith('N-')

// EACH is the answer that each side holds in its case (F-0740), offered only
// with the condition and both texts.
const EACH = 'both'
const eachCase = (p: DreamProposal) => !!p.when && !!p.sides?.every((s) => s.own?.text)

// losses is what the accept takes away, an item each; null when the kind does not say.
function losses(p: DreamProposal, t: Messages): React.ReactNode[] | null {
  const item = (k: 'when' | 'components' | 'links', x: string) => <>{t.dream.lostItem[k]}: {k === 'links' ? <Entity id={x} /> : <code>{x}</code>}</>
  if (p.kind === 'conflict') {
    if (isPast(p) || !p.sides?.some((s) => isNote(s.id))) return null
    const ifHolds = p.sides.flatMap((s, i) => (isNote(p.sides![1 - i]?.id ?? '') ? (s.removed ?? []).map((x) => <>{t.dream.ifHolds(s.id)}: <Linked>{x}</Linked></>) : []))
    const each = eachCase(p) ? p.sides.flatMap((s) => (s.own?.removed ?? []).map((x) => <>{t.dream.eachCase}, <Entity id={s.id} />: <Linked>{x}</Linked></>)) : []
    return [...ifHolds, ...each]
  }
  if (p.kind === 'trigger') return placeLists(p).flatMap((l) => left(l).map((x) => item(l.key, x)))
  if (p.lost) return (['when', 'components', 'links'] as const).flatMap((k) => (p.lost?.[k] ?? []).map((x) => item(k, x)))
  // a decided one does not bring the triggers that went with its note
  if (isPast(p) && p.kind === 'runbook' && !p.keeps && !p.removed?.length) return null
  if (p.from !== 'notes' || p.kind === 'retire' || p.kind === 'check' || onRunbook(p)) return null
  return [...(p.removed ?? []), ...(p.keeps ? [] : p.note_triggers ?? []).map(t.dream.triggerGoes)].map((x) => <Linked>{x}</Linked>)
}

function Losses({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const items = losses(p, t)
  if (!items) return null
  return (
    <Block title={items.length ? `${t.dream.lost} (${items.length})` : t.dream.lost}>
      {p.lost && <p><Linked>{t.dream.lostStays(p.proof?.[0]?.note ?? '')}</Linked></p>}
      {items.length ? <ul className="dream-lost">{items.map((x, i) => <li key={i}>{x}</li>)}</ul> : <p>{t.dream.lostNone}</p>}
    </Block>
  )
}

// Doc puts a text's own headings below the h3 of the block that holds it.
const Doc = ({ children }: { children: string }) => <div className="doc"><Markdown under={4}>{children}</Markdown></div>

// LessonsPage is the page of a component (F-0752): what a new version changes in
// the one in force, then the page whole.
function LessonsPage({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const d = p.lessons_diff
  const lines = d && ([
    [t.dream.lessonsAdded(d.added.length), d.added],
    [t.dream.lessonsRemoved(d.removed.length), d.removed],
    [t.dream.lessonsChanged(d.changed.length), d.changed.map((c) => `${t.dream.before}: ${c.before}\n\n  ${t.dream.after}: ${c.after}`)],
  ] as [string, string[]][])
  return (
    <>
      {lines?.map(([title, items]) => items.length > 0 && (
        <Block key={title} title={title}><div className="doc"><Lessons>{items.map((x) => `- ${x}`).join('\n')}</Lessons></div></Block>
      ))}
      <Block title={t.dream.text}><div className="doc"><Lessons under={4}>{p.text.replace(/^# .*\n+/, '')}</Lessons></div></Block>
    </>
  )
}

const VIEWS = ['proposed', 'current', 'side'] as const

// Texts shows one text at a time, the proposed one first. A decided proposal
// has no current one: the notes may have changed since.
function Texts({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const [view, setView] = useState<(typeof VIEWS)[number]>('proposed')
  const next = p.kind === 'retire' ? '' : p.text
  const now = isPast(p) ? '' : p.current
  if (!next && !now) return null
  const shown = next && now ? view : next ? 'proposed' : 'current'
  // the choice already names the one text on screen, but not that it is a
  // runbook, nor that a retired note shows today's
  const named = shown === 'side' || p.kind === 'runbook' || !next
  return (
    <Block title={t.dream.text}>
      {next && now && (
        <span className="lang-toggle dream-views" role="group" aria-label={t.dream.textShown}>
          {VIEWS.map((v) => (
            <button key={v} type="button" className={v === shown ? 'lang-option active' : 'lang-option'} aria-pressed={v === shown} onClick={() => setView(v)}>{t.dream.views[v]}</button>
          ))}
        </span>
      )}
      <div className={shown === 'side' ? 'dream-compare' : undefined}>
        {shown !== 'current' && (
          <div>
            {named && <h4>{p.kind === 'runbook' ? t.dream.runbookProposed : t.dream.proposed}</h4>}
            <Doc>{next}</Doc>
            {p.keeps && <><h4>{t.dream.keeps}</h4><Doc>{p.keeps}</Doc></>}
            {p.gist && <><h4>{t.dream.gist}</h4><p>{p.gist}</p></>}
          </div>
        )}
        {shown !== 'proposed' && (
          <div>
            {named && <h4>{p.kind === 'instruction' ? t.dream.currentLine : onRunbook(p) ? t.dream.runbookCurrent : t.dream.current}</h4>}
            <Doc>{now}</Doc>
          </div>
        )}
      </div>
    </Block>
  )
}

// BOTH_HOLD is the reason written for the answer that both sides hold.
const BOTH_HOLD = 'both hold'

// Answers is the two sides of a contradiction (F-0735): each quote with its
// stake above its answer, side by side; then how to find out and the texts each
// answer writes. None is marked nor recommended.
function Answers({ p, busy, decide }: { p: DreamProposal; busy: boolean; decide: Decide }) {
  const { t } = useT()
  const sides = p.sides
  const settle = p.settle && <><h4>{t.dream.settle}</h4><p>{p.settle}</p></>
  if (!sides) return settle && <Block title={t.dream.answers}>{settle}</Block>
  return (
    <>
      <Block title={t.dream.answers}>
        <div className="dream-compare dream-sides">
          {sides.map((s, i) => (
            <div key={s.id}>
              <h4><Entity id={s.id} /> {p.sides_seen?.[i]?.title}</h4>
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
        {!p.stale_why && eachCase(p) && (
          <>
            <p><strong>{t.dream.ifDepends}</strong> <Linked>{p.when!}</Linked></p>
            <p className="dream-actions">
              <button type="button" className="queue-btn" aria-disabled={busy || undefined} onClick={() => decide('accept', EACH)}>{t.dream.eachCase}</button>
            </p>
          </>
        )}
        {!p.stale_why && (
          <>
            <p>{t.dream.bothHoldDoes}</p>
            <p className="dream-actions">
              <button type="button" className="queue-btn" aria-disabled={busy || undefined} onClick={() => decide('reject', undefined, BOTH_HOLD)}>{t.dream.bothHold}</button>
            </p>
          </>
        )}
        {settle}
      </Block>
      {sides.map((s) => <Block key={s.id} title={t.dream.ifHolds(s.id)}><Outcome p={p} keep={s.id} /></Block>)}
      {eachCase(p) && (
        <Block title={t.dream.eachCaseTexts}>
          {sides.map((s, i) => <Replacement key={s.id} p={p} i={i} text={s.own!.text} reason="each in its case" />)}
        </Block>
      )}
    </>
  )
}

// Outcome is what happens to the other side when keep holds.
function Outcome({ p, keep }: { p: DreamProposal; keep: string }) {
  const i = p.sides?.findIndex((s) => s.id === keep) ?? -1
  const won = p.sides?.[i]
  if (!won) return null
  return <Replacement p={p} i={1 - i} text={won.other} reason={`${keep} holds`} />
}

// Replacement is what side i becomes: a note is rewritten; a decision or an
// instruction file stays for the person to edit.
function Replacement({ p, i, text, reason, record }: { p: DreamProposal; i: number; text: string; reason: string; record?: string[] }) {
  const { t } = useT()
  const side = p.sides?.[i]
  if (!side) return null
  const seen = p.sides_seen?.[i]
  const note = isNote(side.id)
  const each = reason === 'each in its case'
  const [decision, file] = each ? [t.dream.eachDecision, t.dream.eachFile] : [t.dream.keptDecision, t.dream.keptFile]
  return (
    <>
      <p>{note ? t.dream.wouldSay(side.id) : side.id.startsWith('D-') ? decision(side.id) : file(side.id, seen?.line ?? 0)}</p>
      {record ? (
        <>
          {/* the source: a copy of the rendered text loses its headings, and
              with them the Decision section */}
          <div className="dream-source"><CodeBlock><code>{`${text}\n`}</code></CodeBlock></div>
          <p>{t.dream.compareFirst(side.id)}</p>
          <p>{record.length > 1 ? t.dream.saveAndRun : t.dream.recordFirst}</p>
          {record.map((c) => <p key={c}><code>{c}</code></p>)}
        </>
      ) : (
        <>
          <Doc>{text}</Doc>
          {side.id.startsWith('D-') && (each ? <p>{t.dream.commandsAfter}</p> : <p><code>cerne decision supersede {side.id} --by D-NNNN --reason "{reason}"</code></p>)}
        </>
      )}
      {each && !note && <p>{t.dream.untilThen}</p>}
      {note && seen?.current && (
        <details className="dream-more">
          <summary>{t.dream.saysNow(side.id)}</summary>
          <Doc>{seen.current}</Doc>
        </details>
      )}
    </>
  )
}

// cited is a text of "each in its case" once accepted (F-0740): each id of a
// replaced note becomes its successor's; made is them, in the order of the sides.
function cited(p: DreamProposal, text: string, made: (string | undefined)[]) {
  const old = (p.sides ?? []).map((s) => s.id).filter(isNote)
  return text.replace(localIds(/\bN-\d+\b/g), (id) => made[old.indexOf(id)] ?? id)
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
    <Block title={t.dream.kind.trigger}>
    <div className="dream-compare">
      {[false, true].map((after) => (
        <div key={String(after)}>
          <h4>{after ? t.dream.after : t.dream.before}</h4>
          {lists.filter(changes).map(({ key, was, now }) => {
            const [shown, other] = after ? [now, was] : [was, now]
            return (
              <Fragment key={key}>
                <h5>{t.dream.lostKind[key]}</h5>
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
    {!!p.new_when?.length && !isPast(p) && <p className="muted">{[firedText(p, t), ...missTexts(p, t)].join(' · ')}</p>}
    {p.gist && <p>{t.dream.newLineAccepted(p.gist)}</p>}
    {same.map(({ key, now }) => (
      <p key={key} className="muted">{t.dream.lostKind[key]}, {t.dream.unchanged}: {now.length ? <code>{now.join(', ')}</code> : t.dream.nothing}</p>
    ))}
    </Block>
  )
}

// citedFilesMax is how many citing files show before the disclosure; the same
// in 'cerne dream pending' (dreamCitedFilesMax).
const citedFilesMax = 5

// Cites is who still points at a note that leaves or changes.
function Cites({ p }: { p: DreamProposal }) {
  const { t } = useT()
  if (p.from !== 'notes' || isPast(p) || p.stale_why || p.kind === 'trigger' || p.kind === 'check' || p.kind === 'conflict' || onRunbook(p)) return null
  const files = p.cited_files ?? []
  const docs = p.cited_docs ?? []
  const count = files.length + docs.length
  const file = (f: string) => <li key={f}><code>{f}</code></li>
  if (p.cites_unread) return <Block title={t.dream.cites}><p>{t.dream.citesUnread}</p></Block>
  if (!count) return <Block title={`${t.dream.cites} (0)`}><p>{t.dream.citesNone}</p></Block>
  return (
    <Fold title={t.dream.cites} count={count}>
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
    </Fold>
  )
}

// CardAnswers is what the cards said of each note (F-0730), counted in cards.
function CardAnswers({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const answered = (p.notes ?? []).filter((n) => n.helped + n.noise > 0)
  if (p.feedback_unread) return <Block title={t.dream.cards}><p>{t.dream.cardsUnread}</p></Block>
  if (!answered.length) return null
  return (
    <Fold title={t.dream.cards} count={new Set(answered.flatMap((n) => [...(n.helped_cards ?? []), ...(n.noise_cards ?? [])])).size}>
      <ul className="dream-excerpts">
        {answered.map((n) => (
          <li key={n.id}>
            <Entity id={n.id} />: {t.dream.cardsHelped(n.helped)}<Cards ids={n.helped_cards} />{t.dream.withStar(n.starred)}, {t.dream.cardsNoise(n.noise)}<Cards ids={n.noise_cards} />
            {!!n.feedback?.length && (
              <ul className="dream-contexts">
                {n.feedback.map((f) => <li key={f.context}><Where context={f.context} />: {t.dream.cardsContext(f.helped, f.noise, f.starred)}</li>)}
              </ul>
            )}
          </li>
        ))}
      </ul>
    </Fold>
  )
}

// Proof is the quotes a proposal of the pass over the notes stands on, open on
// a retirement, which has nothing else to show for it.
function Proof({ p }: { p: DreamProposal }) {
  const { t } = useT()
  if (!p.proof?.length) return null
  return (
    <Fold title={t.dream.proof} count={p.proof.length} open={p.kind === 'retire'}>
      <ul className="dream-excerpts">
        {p.proof.map((e, i) => (
          <li key={i}>
            {e.file ? <code>{e.file}</code> : <Entity id={e.entity ?? e.note ?? ''} />}
            {e.text ? <>: <q>{e.text}</q></> : ` ${t.dream.sameAs}`}
          </li>
        ))}
      </ul>
    </Fold>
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
  if (!k) return <Block title={t.dream.kind.check}><p>{t.dream.checkGone} {!isPast(p) && t.dream.staleHint}</p></Block>
  return (
    <Block title={t.dream.kind.check}>
      {k.warns && <p>{t.dream.checkWarns}</p>}
      <h4>{t.dream.checkRule}</h4>
      <p>{k.rule}</p>
      <div className="dream-compare">
        {([[t.dream.passes, k.passes], [t.dream.fails, k.fails]] as const).map(([label, code]) => (
          <div key={label}>
            <h4>{label}</h4>
            {caseGroups(code).map((g, i) => (
              <div key={i}>
                {g.head && <h5>{g.head}</h5>}
                {g.cases.map((c, j) => <pre key={j} className="dream-diff dream-case">{c}</pre>)}
              </div>
            ))}
          </div>
        ))}
      </div>
      <h4>{t.dream.checkWhere}</h4>
      <p>{t.dream.checkHow[k.how]}: <code>{k.where}</code></p>
      <h4>{t.dream.checkMessage}</h4>
      <p>{k.message}</p>
    </Block>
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
  const labels: Record<string, string> = { ...t.notes.channelLabels, link: t.dream.cardsLink, search: t.dream.searched }
  return labels[context] ? <>{labels[context]}</> : <code>{context.replace(/^path:/, '')}</code>
}

// Excerpts is where a proposal of the pass over the sessions came from, open:
// it is what justifies the accept.
function Excerpts({ p }: { p: DreamProposal }) {
  const { t } = useT()
  if (p.from === 'notes' || p.kind === 'lessons') return null
  return (
    <Fold title={t.dream.excerpts} count={p.excerpts.length} open>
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
    </Fold>
  )
}

// Past is a proposal already decided (F-0738): the decision, what it made or
// changed, and what was proposed. Nothing in it is read from today's notes, for
// they may have changed since, and there is nothing to press.
function Past({ p, heading }: { p: DreamProposal; heading: Heading }) {
  const { t } = useT()
  const instant = useInstant()
  const accepted = p.status === 'accepted'
  const lost = p.kind === 'conflict' ? (p.sides ?? []).filter((s) => p.result && (p.kept === EACH ? isNote(s.id) : s.id !== p.kept)).map((s) => s.id) : p.kind === 'lessons' ? [] : (p.target ?? '').split(',').filter((id) => id && id !== p.result)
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
      <Body
        p={p}
        change={(p.reject_reason || p.kept || p.result || p.source_note || lost.length > 0) && (
          <Block title={t.dream.decision}>
            {p.reject_reason && <p>{t.dream.rejectedWhy}: {p.kind === 'conflict' && p.reject_reason === BOTH_HOLD ? t.dream.bothHold : p.reject_reason}</p>}
            {p.kept && <p>{p.kept === EACH ? t.dream.eachCase : t.dream.holds(p.kept)}.</p>}
            {p.result && <p>{onRunbook(p) ? t.dream.runbookCorrected : t.dream.made[p.kind]}: <Entity id={p.result} />{p.result_also && <>, <Entity id={p.result_also} /></>}</p>}
            {p.result_note && <p>{t.dream.keeps}: <Entity id={p.result_note} /></p>}
            {lost.length > 0 && (
              <p>{swapped ? t.dream.insteadOf : t.dream.about}: {lost.map((id, i) => <Fragment key={id}>{i > 0 && ', '}<Entity id={id} /></Fragment>)} {lost.length === 1 && p.title && p.target_title}</p>
            )}
            {p.source_note && <p>{t.dream.fromNote} <Entity id={p.source_note} /></p>}
          </Block>
        )}
        own={p.kind === 'conflict' && <PastSides p={p} />}
      />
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
      <Block title={t.dream.answers}>
        <div className="dream-compare dream-sides">
          {sides.map((s) => (
            <div key={s.id}>
              <h4><Entity id={s.id} /></h4>
              <p><q>{s.quote}</q></p>
              {s.stake && <p><strong>{t.dream.ifItHolds}</strong> {s.stake}</p>}
            </div>
          ))}
        </div>
        {p.settle && <><h4>{t.dream.settle}</h4><p>{p.settle}</p></>}
      </Block>
      {p.kept === EACH ? eachCase(p) && ( // an older cerne that rewrote the queue dropped the texts
        <Block title={t.dream.eachCaseTexts}>
          <p><strong>{t.dream.ifDepends}</strong> <Linked>{p.when!}</Linked></p>
          {sides.map((s) => <Fragment key={s.id}><h4><Entity id={s.id} /></h4><Doc>{cited(p, s.own?.text ?? '', [p.result, p.result_also])}</Doc></Fragment>)}
        </Block>
      ) : sides.filter((s) => !p.kept || s.id === p.kept).map((s) => (
        <Block key={s.id} title={p.kept ? t.dream.proposed : t.dream.ifHolds(s.id)}><Doc>{s.other}</Doc></Block>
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
        ) : p.kind === 'conflict' && keep === EACH ? (
          <>
            <p>{t.dream.eachAccepted}</p>
            <p>{t.dream.appliedNote} {[res.id, res.also].filter(Boolean).map((id, i) => <Fragment key={id}>{i > 0 && ', '}<a href={`#/n/${id}`}>{id}</a></Fragment>)}.</p>
            {p.sides?.map((s, i) => !isNote(s.id) && <Fragment key={s.id}><p>{t.dream.editIsYours}</p><Replacement p={p} i={i} text={cited(p, s.own!.text, [res.id, res.also])} reason="each in its case" record={s.id.startsWith('D-') ? res.record : undefined} /></Fragment>)}
          </>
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
        ) : p.kind === 'lessons' ? (
          <p>{t.dream.appliedLessons} <Entity id={res.id} />.</p>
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
