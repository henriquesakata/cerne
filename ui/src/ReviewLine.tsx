import { useState } from 'react'
import { keepEntity, type Review } from './api'
import { useT } from './i18n'

// The review line of a note, runbook or decision and its action (F-0578):
// when and by whom the entity was last kept, or that it never was. An entity
// that is not active shows the line only — keep applies to the active ones.
export default function ReviewLine({
  kind,
  id,
  review,
  active,
  onKept,
}: {
  kind: 'notes' | 'runbooks' | 'decisions'
  id: string
  review?: Review
  active: boolean
  onKept: () => void
}) {
  const { t } = useT()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const keep = async () => {
    setBusy(true)
    setError('')
    const out = await keepEntity(kind, id)
    setBusy(false)
    if (out.ok) onKept()
    else setError(out.error)
  }
  return (
    <p className="feature-note">
      <span>
        {review
          ? t.common.review.on(review.at.slice(0, 10), !!review.agent, review.by)
          : t.common.review.never}
      </span>
      {active && (
        <>
          {' '}
          <button type="button" disabled={busy} onClick={() => void keep()}>
            {t.common.review.action}
          </button>
        </>
      )}
      {error && <span className="error"> {error}</span>}
    </p>
  )
}
