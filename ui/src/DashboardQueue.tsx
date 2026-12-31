import { useState } from 'react'
import { resolveQueued, type QueuedWrite } from './api'
import { useT } from './i18n'

// The writes the backend refused (F-0806): what each one says, why, and the two
// ways out. Nothing shows with none.
export default function SetAsideWrites({ items = [], onDone }: { items?: QueuedWrite[]; onDone: () => void }) {
  const { t } = useT()
  const m = t.dashboard.setAside
  const [busy, setBusy] = useState<string | null>(null)
  // Kept apart from the list: a retry that fails from outside takes the request off it.
  const [failed, setFailed] = useState<string | null>(null)
  const [written, setWritten] = useState(false)
  if (items.length === 0 && failed === null && !written) return null

  const resolve = (code: string, action: 'retry' | 'drop', what: string) => {
    if (action === 'drop' && !window.confirm(m.dropConfirm(what))) return
    setBusy(code)
    setFailed(null)
    setWritten(false)
    resolveQueued(code, action)
      .then((r) => setWritten(r.already_written === true))
      .catch((e: unknown) => setFailed(e instanceof Error ? e.message : String(e)))
      .finally(() => {
        setBusy(null)
        onDone()
      })
  }
  const ids = (list?: string[]) => (list?.length ? list.join(', ') : m.none)
  const said = (r: QueuedWrite) => {
    if (r.kind !== 'feedback' && r.kind !== 'feedback+skip') return r.text
    const answer = m.answer(ids(r.helped), ids(r.noise))
    return r.kind === 'feedback' ? answer : `${answer} · ${m.durable(r.reason ?? '')}`
  }
  return (
    <section className="dash-attention dash-set-aside">
      <h2>{m.title}</h2>
      {failed !== null && (
        <p className="form-error" role="alert">
          {m.failed(failed)}
        </p>
      )}
      {written && <p role="status">{m.alreadyWritten}</p>}
      <ul>
        {items.map((r) => {
          const what = (m.what[r.kind ?? 'unknown'] ?? m.what.unknown)(ids(r.targets))
          // One that cannot be read has no kind, and can only be discarded.
          const actions = r.kind ? (['retry', 'drop'] as const) : (['drop'] as const)
          return (
            <li key={r.code}>
              <p id={`aside-${r.code}`} className="dash-set-aside-what">{what}</p>
              <p className="dash-set-aside-text">{said(r)}</p>
              <p className="dash-set-aside-reason">{m.reason(r.set_aside ?? '')}</p>
              <div className="dash-set-aside-actions">
                {actions.map((action) => (
                  <button
                    key={action}
                    type="button"
                    className="queue-btn"
                    aria-describedby={`aside-${r.code}`}
                    aria-disabled={busy !== null || undefined}
                    onClick={busy === null ? () => resolve(r.code, action, what) : undefined}
                  >
                    {m[action]}
                  </button>
                ))}
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
