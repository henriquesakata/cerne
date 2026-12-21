import { useCallback, useEffect, useState } from 'react'
import { decideDream, dreamRef, fetchDreamProposals, type DreamDecision, type DreamProposal } from './api'
import { useT } from './i18n'
import Markdown from './Markdown'

// DreamProposals is the Notes tab's section of the proposals the pass over the
// sessions queued (F-0618). It shows only with an open proposal: nothing here
// writes until a click, and every decision is a person's.
export default function DreamProposals() {
  const { t } = useT()
  const [list, setList] = useState<DreamProposal[]>([])
  const [done, setDone] = useState<{ ref: string; kind: DreamProposal['kind']; personal: boolean; res?: DreamDecision }[]>([])
  const load = useCallback(
    () => fetchDreamProposals().then(setList, () => setList([])), // a server without the route shows nothing
    [],
  )
  useEffect(() => {
    void load()
  }, [load])
  if (list.length === 0 && done.length === 0) return null
  return (
    <section className="dream">
      <h2>{t.dream.title(list.length)}</h2>
      <p className="muted">{t.dream.intro}</p>
      {done.map((d) => (
        <div key={d.ref} className="muted" role="status">
          #{d.ref}{' '}
          {!d.res ? (
            t.dream.rejected
          ) : d.personal ? (
            <>
              {t.dream.appliedPersonal}
              {d.res.memory_dir && <> {t.dream.memoryDir(d.res.memory_dir)}</>}
            </>
          ) : d.kind === 'instruction' ? (
            <>
              {t.dream.appliedInstruction}
              <pre className="dream-diff">{d.res.diff}</pre>
            </>
          ) : (
            t.dream.appliedNote(d.res.id)
          )}
        </div>
      ))}
      <ul className="entity-list dream-list">
        {list.map((p) => (
          <DreamRow key={dreamRef(p)} p={p} onDone={(res) => {
            setDone((d) => [...d, { ref: dreamRef(p), kind: p.kind, personal: p.scope === 'personal', res }])
            void load()
          }} />
        ))}
      </ul>
    </section>
  )
}

function DreamRow({ p, onDone }: { p: DreamProposal; onDone: (res?: DreamDecision) => void }) {
  const { t } = useT()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const decide = async (action: 'accept' | 'reject') => {
    setBusy(true)
    const r = await decideDream(dreamRef(p), action)
    setBusy(false)
    if (!r.ok) return setError(r.error)
    setError('')
    onDone(action === 'accept' ? r : undefined)
  }
  const personal = p.scope === 'personal'
  const currentLabel = p.kind === 'instruction' ? t.dream.currentLine : t.dream.current
  return (
    <li className="dream-item" data-testid={`dream-${dreamRef(p)}`}>
      <p className="dream-meta">
        <strong>{t.dream.kind[p.kind]}</strong>{' '}
        <span className="muted">{personal ? t.dream.scopePersonal : t.dream.scopeProject}</span>
        {' · '}
        <span className="muted">{t.dream.sessions(p.count, p.sessions.filter((id) => id.startsWith('pr:')).length, p.sessions.filter((id) => id.startsWith('card:')).length)}</span>
        {p.target && <> <code>{p.target}</code></>}
      </p>
      {personal && <p className="muted">{t.dream.personalNote}</p>}
      {p.title && <p><strong>{p.title}</strong></p>}
      <div className="dream-compare">
        <div>
          <h3>{t.dream.proposed}</h3>
          <div className="doc"><Markdown>{p.text}</Markdown></div>
        </div>
        {p.current && (
          <div>
            <h3>{currentLabel}</h3>
            <div className="doc"><Markdown>{p.current}</Markdown></div>
          </div>
        )}
      </div>
      {p.reason && <p><span className="muted">{t.dream.reason}:</span> {p.reason}</p>}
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
      {error && <p role="alert" className="form-error">{error}</p>}
      <p className="dream-actions">
        <button type="button" className="queue-btn-primary" disabled={busy} onClick={() => void decide('accept')}>{t.dream.accept}</button>
        <button type="button" className="queue-btn" disabled={busy} onClick={() => void decide('reject')}>{t.dream.reject}</button>
      </p>
    </li>
  )
}
