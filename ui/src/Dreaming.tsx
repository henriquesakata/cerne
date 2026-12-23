import { useEffect, useRef, useState } from 'react'
import { decideDream, dreamRef, type DreamDecision, type DreamProposal } from './api'
import { useDreamQueue } from './dreamQueue'
import { DREAMING } from './entityRoute'
import { useT } from './i18n'
import { LoadNotice, LoadPending } from './liveLoad'
import Markdown from './Markdown'

export const isDreaming = (hash: string) => hash === DREAMING || hash.startsWith(`${DREAMING}/`)

// A decision made on this screen: the proposal as it was, since the reread
// drops it from the queue, and the ones that came after it in the list.
type Done = { p: DreamProposal; after: string[]; res?: DreamDecision }

// A decision asked for and not taken yet: on its way, or refused with a reason.
type Asked = { p: DreamProposal; error?: string }

// Dreaming (F-0723) is where a person decides what the pass over the sessions
// proposed (F-0618): the open proposals on one side, a line each, and the
// chosen one on the other. Nothing here writes until a click. The chosen one is
// in the address, so Back closes it and a link opens it.
export default function Dreaming({ hash }: { hash: string }) {
  const { t } = useT()
  const load = useDreamQueue()
  const [done, setDone] = useState<Record<string, Done>>({})
  const [asked, setAsked] = useState<Record<string, Asked>>({})
  const ref = hash.slice(DREAMING.length + 1)
  const title = useRef<HTMLHeadingElement>(null)
  const panel = useRef<HTMLHeadingElement>(null)
  const row = useRef<HTMLAnchorElement>(null)
  const decided = done[ref]

  // The chosen line, or the button just pressed, may leave the page (one column,
  // a decision): the focus follows what the person opened, and goes back to the
  // line when they close it.
  const at = `${ref}${decided ? ' done' : ''}`
  const last = useRef({ at, ref })
  useEffect(() => {
    const prev = last.current
    if (prev.at === at) return
    last.current = { at, ref }
    if (ref) {
      panel.current?.focus()
      const box = panel.current?.closest('.dreaming-panel')
      if (box) box.scrollTop = 0
    } else (row.current ?? title.current)?.focus()
  }, [at, ref])

  if (!load) return null
  if (load.data === null)
    return (
      <main className="page">
        <h1>{t.dream.screen}</h1>
        <LoadPending load={load} message={t.dream.loadError} />
      </main>
    )

  const open = load.data.filter((p) => !done[dreamRef(p)])
  const ask = asked[ref]
  const busy = !!ask && ask.error === undefined
  // The server commits before it answers, and the queue is reread on that
  // commit: a decision on its way keeps its proposal on the panel (crit. 18).
  const p = open.find((o) => dreamRef(o) === ref) ?? (busy ? ask.p : undefined)
  const decide = async (proposal: DreamProposal, action: 'accept' | 'reject') => {
    if (busy) return
    const refs = open.map(dreamRef)
    const after = refs.slice(refs.indexOf(ref) + 1)
    setAsked((a) => ({ ...a, [ref]: { p: proposal } }))
    const r = await decideDream(ref, action)
    if (r.ok) setDone((d) => ({ ...d, [ref]: { p: proposal, after, res: action === 'accept' ? r : undefined } }))
    else setAsked((a) => ({ ...a, [ref]: { p: proposal, error: r.error } }))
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
      <section className="dreaming-list" aria-label={t.dream.listLabel(open.length)}>
        {open.length === 0 ? (
          <div className="dreaming-empty">
            <p>{t.dream.empty}</p>
            <p>
              {t.dream.emptyRun} <code>cerne dream</code>. {t.dream.emptyKey} <a href="#/settings/ai">{t.dream.emptySettings}</a>.
            </p>
          </div>
        ) : (
          <ul>
            {open.map((o) => {
              const r = dreamRef(o)
              return (
                <li key={r}>
                  <a
                    href={`${DREAMING}/${r}`}
                    className="dreaming-row"
                    aria-current={r === ref ? 'true' : undefined}
                    ref={r === ref || (!ref && r === back) ? row : undefined}
                  >
                    <span className="dreaming-row-meta"><Meta p={o} /></span>
                    <span className="dreaming-row-title"><Title p={o} /></span>
                  </a>
                </li>
              )
            })}
          </ul>
        )}
      </section>
      {(ref || open.length > 0) && (
        <section className="dreaming-panel" aria-label={t.dream.panelLabel}>
          {ref && <a className="dreaming-back" href={DREAMING}>{t.dream.back}</a>}
          {decided ? (
            <Decided d={decided} next={next} heading={panel} />
          ) : p ? (
            <Proposal key={ref} p={p} heading={panel} busy={busy} error={ask?.error} decide={(action) => void decide(p, action)} />
          ) : ref ? (
            <>
              <h2 ref={panel} tabIndex={-1}>{t.dream.gone(ref)}</h2>
              <p>{t.dream.goneWhy} <a href={DREAMING}>{t.dream.goneList}</a></p>
            </>
          ) : (
            <p className="dreaming-pick">{t.dream.pick}</p>
          )}
        </section>
      )}
    </main>
  )
}

function Meta({ p }: { p: DreamProposal }) {
  const { t } = useT()
  const from = (kind: string) => p.sessions.filter((id) => id.startsWith(kind)).length
  return (
    <>
      <strong>{t.dream.kind[p.kind]}</strong> · {t.dream.sessions(p.count, from('pr:'), from('card:'))}
      {p.scope === 'personal' && <> · {t.dream.machineOnly}</>}
    </>
  )
}

// Title is the proposal in one line: its own title, else what it changes, else
// the first line of its text (the title the note would get).
function Title({ p }: { p: DreamProposal }) {
  if (p.title) return <>{p.title}</>
  if (p.target)
    return (
      <>
        <code>{p.target.split(',').join(', ')}</code> {p.target_title}
      </>
    )
  return <>{p.text.trim().split('\n')[0].replace(/^[#\s]+/, '').slice(0, 80)}</>
}

type Heading = React.RefObject<HTMLHeadingElement | null>

// The buttons lock with aria-disabled, which keeps the focus on the pressed one (F-0302).
function Proposal({ p, heading, busy, error, decide }: { p: DreamProposal; heading: Heading; busy: boolean; error?: string; decide: (action: 'accept' | 'reject') => void }) {
  const { t } = useT()
  return (
    <>
      <header className="dreaming-panel-head">
        <p className="dreaming-row-meta"><Meta p={p} /></p>
        <h2 ref={heading} tabIndex={-1}><Title p={p} /></h2>
        <p className="dream-actions">
          <button type="button" className="queue-btn-primary" aria-disabled={busy || undefined} onClick={() => decide('accept')}>{t.dream.accept}</button>
          <button type="button" className="queue-btn" aria-disabled={busy || undefined} onClick={() => decide('reject')}>{t.dream.reject}</button>
        </p>
        {error && <p role="alert" className="form-error">{error}</p>}
      </header>
      <div className="dream-item">
        {p.title && p.target && <p><code>{p.target.split(',').join(', ')}</code> {p.target_title}</p>}
        {p.scope === 'personal' && <p>{t.dream.personalNote}</p>}
        <div className="dream-compare">
          <div>
            <h3>{t.dream.proposed}</h3>
            <div className="doc"><Markdown>{p.text}</Markdown></div>
          </div>
          {p.current && (
            <div>
              <h3>{p.kind === 'instruction' ? t.dream.currentLine : t.dream.current}</h3>
              <div className="doc"><Markdown>{p.current}</Markdown></div>
            </div>
          )}
        </div>
        {p.reason && (
          <>
            <h3>{t.dream.reason}</h3>
            <p>{p.reason}</p>
          </>
        )}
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
      </div>
    </>
  )
}

// Decided says what the decision did and offers the next proposal.
function Decided({ d: { p, res }, next, heading }: { d: Done; next?: DreamProposal; heading: Heading }) {
  const { t } = useT()
  return (
    <>
      <h2 ref={heading} tabIndex={-1}><Title p={p} /></h2>
      <div role="status">
        {!res ? (
          <p>{t.dream.rejected}</p>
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
