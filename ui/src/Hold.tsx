import { useRef, useState } from 'react'
import { putHold, type ApproveImpediment, type HoldState } from './api'
import { useT } from './i18n'

// HoldBadge (F-0810) says why a candidate waits. The two states read
// differently: the words carry it, not the colour.
export function HoldBadge({ state }: { state: HoldState | undefined }) {
  const { t } = useT()
  if (!state) return null
  return (
    <span className="badge" title={t.hold.title[state]}>
      {t.hold.badge[state]}
    </span>
  )
}

// useHold (F-0810) is the hold button and what it says afterwards. The notice
// lives apart from the button: a release the spec review approves takes the
// card, and its button, off the screen.
export function useHold(reload: () => void) {
  const { t } = useT()
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState<{ text: string; missing: ApproveImpediment[] } | null>(null)
  const [error, setError] = useState<string | null>(null)
  const status = useRef<HTMLDivElement>(null)

  const write = (id: string, on: boolean) => {
    if (busy) return
    setBusy(true)
    setDone(null)
    setError(null)
    putHold(id, on).then(
      (res) => {
        setBusy(false)
        const missing = res.missing ?? []
        const say = on ? t.hold.held : res.approved ? t.hold.approved : missing.length > 0 ? t.hold.notApproved : t.hold.released
        setDone({ text: say(id), missing })
        if (res.approved) status.current?.focus()
        reload()
      },
      (e: unknown) => {
        setBusy(false)
        setError(e instanceof Error ? e.message : String(e))
      },
    )
  }

  // Only a candidate feature, epic or bug is held; a task follows its parent.
  const button = (id: string, waiting: HoldState | undefined, className?: string) => {
    if (id.startsWith('T-')) return null
    const label = waiting ? t.hold.release : t.hold.hold
    return (
      <button type="button" className={className} aria-disabled={busy || undefined} aria-label={`${label} ${id}`} onClick={() => write(id, !waiting)}>
        {label}
      </button>
    )
  }

  const notice = (
    <>
      {/* Mounted while empty, so what arrives in it is announced. */}
      <div role="status" tabIndex={-1} ref={status} className="actions-status">
        {done && (
          <div className="notice">
            {done.text}
            {done.missing.length > 0 && (
              <ul>
                {done.missing.map((m) => (
                  <li key={m.code + m.message}>{t.feature.impediment(m.code, m.message)}</li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
    </>
  )
  return { button, notice }
}
