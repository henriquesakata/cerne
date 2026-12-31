import { useEffect, useLayoutEffect, useRef, useState, type FormEvent, type Ref } from 'react'
import { putHold, type ApproveImpediment, type HoldFields, type HoldMark, type HoldState } from './api'
import { useT } from './i18n'
import { localDay } from './PlannedMark'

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

  // row is the form that asked (F-0814): it hears of its save, and says its own
  // refusal beside its fields instead of in the notice.
  const write = (id: string, on: boolean, fields?: HoldFields, row?: { saved: () => void; refused: (why: string) => void }) => {
    if (busy) return
    setBusy(true)
    setDone(null)
    setError(null)
    ;(fields ? putHold(id, on, fields) : putHold(id, on)).then(
      (res) => {
        setBusy(false)
        const missing = res.missing ?? []
        const say = on ? t.hold.held : res.approved ? t.hold.approved : missing.length > 0 ? t.hold.notApproved : t.hold.released
        setDone({ text: say(id), missing })
        if (res.approved) status.current?.focus()
        row?.saved()
        reload()
      },
      (e: unknown) => {
        setBusy(false)
        ;(row?.refused ?? setError)(e instanceof Error ? e.message : String(e))
      },
    )
  }

  // The Backlog row's button: it releases at once, and asks for the fields
  // (HoldControl) before it marks. A task follows its parent there, and is
  // marked on its own page.
  const button = (id: string, waiting: HoldState | undefined, ref: Ref<HTMLButtonElement>, ask: () => void, className?: string) => {
    if (id.startsWith('T-')) return null
    const label = waiting ? t.hold.release : t.hold.hold
    return (
      <button
        ref={ref}
        type="button"
        className={className}
        aria-disabled={busy || undefined}
        aria-label={`${label} ${id}`}
        onClick={() => (waiting ? write(id, false) : ask())}
      >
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
  return { button, notice, write, busy }
}

// HoldControl (F-0811) is the mark's form: the reason, the optional date and
// the buttons, on the card page and, given close (F-0814), in a Backlog row. The
// fields are uncontrolled, so a refusal keeps what was typed, and only what
// differs from the stored value is sent: fixing the reason of an overdue mark
// does not send its past date again.
export function HoldControl({
  id,
  waiting,
  mark,
  holding,
  close,
}: {
  id: string
  waiting: HoldState | undefined
  mark: HoldMark | undefined
  holding: ReturnType<typeof useHold>
  // The row's form only marks: it opens on the reason and closes on save, Cancel
  // or Esc. refocus says whether the focus was still its to give back.
  close?: (refocus: boolean) => void
}) {
  const { t } = useT()
  const marked = !!mark || waiting === 'marked'
  const form = useRef<HTMLFormElement>(null)
  const reason = useRef<HTMLTextAreaElement>(null)
  const until = useRef<HTMLInputElement>(null)
  const [badDate, setBadDate] = useState<'incomplete' | 'past' | null>(null)
  const [refusal, setRefusal] = useState<string | null>(null)

  // A released card starts its next mark from nothing (on the card page: a row's
  // open form keeps what is being typed, F-0814). Only the change resets:
  // an effect still pending from the mount would erase what was just typed
  // (the same trap as B-0128).
  const was = useRef(marked)
  useEffect(() => {
    if (was.current && !marked && !close) form.current?.reset()
    was.current = marked
  }, [marked, close])

  // A field once edited stops following its defaultValue. One that still says
  // what was stored takes the value another writer left; unsaved text stays. In
  // the same commit, so nothing typed after the paint is in the way.
  const stored = useRef({ reason: mark?.reason ?? '', until: mark?.until ?? '' })
  useLayoutEffect(() => {
    const was = stored.current
    const now = { reason: mark?.reason ?? '', until: mark?.until ?? '' }
    if (now.reason !== was.reason && reason.current!.value.trim() === was.reason) reason.current!.value = now.reason
    if (now.until !== was.until && until.current!.value === was.until) until.current!.value = now.until
    stored.current = now
  }, [mark?.reason, mark?.until])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (holding.busy) return
    // A half-typed date reads as '', which would clear the stored one. A stored
    // date that passed and did not change is fine.
    const { value, defaultValue, validity } = until.current!
    const past = value !== '' && value !== defaultValue && value < localDay()
    const bad = validity.badInput ? 'incomplete' : past ? 'past' : null
    setBadDate(bad)
    setRefusal(null)
    if (bad) return
    const fields: HoldFields = {}
    if (reason.current!.value !== reason.current!.defaultValue) fields.reason = reason.current!.value
    if (until.current!.value !== until.current!.defaultValue) fields.until = until.current!.value
    const el = form.current!
    holding.write(
      id,
      true,
      Object.keys(fields).length > 0 ? fields : undefined,
      close && {
        refused: setRefusal,
        saved: () => {
          // Cancelled while it was saving: nothing left to close. Focus taken
          // elsewhere meanwhile stays there.
          if (el.isConnected) close(document.activeElement === document.body || el.contains(document.activeElement))
        },
      },
    )
  }
  const mainLabel = marked && !close ? t.wait.save : t.hold.hold
  const button = close ? 'backlog-card-refine' : undefined
  const named = (label: string) => (close ? `${label} ${id}` : undefined)

  return (
    <form
      ref={form}
      className="action-form"
      noValidate
      onSubmit={submit}
      onKeyDown={(e) => {
        if (!close || e.key !== 'Escape' || e.nativeEvent.isComposing) return
        e.preventDefault()
        e.stopPropagation()
        close(true)
      }}
    >
      <label>
        {t.wait.reasonField}
        <textarea ref={reason} autoFocus={!!close} aria-label={named(t.wait.reasonField)} rows={2} maxLength={500} defaultValue={mark?.reason ?? ''} />
      </label>
      <label>
        {t.wait.untilField}
        <input ref={until} type="date" aria-label={named(t.wait.untilField)} defaultValue={mark?.until ?? ''} />
      </label>
      {(badDate || refusal) && (
        <p role="alert" className="form-error">
          {badDate ? t.wait.badDate[badDate] : refusal}
        </p>
      )}
      <div className="action-buttons">
        <button type="submit" className={button} aria-disabled={holding.busy || undefined} aria-label={`${mainLabel} ${id}`}>
          {mainLabel}
        </button>
        {close && (
          <button type="button" className={button} aria-label={`${t.common.cancel} ${id}`} onClick={() => close(true)}>
            {t.common.cancel}
          </button>
        )}
        {!close && (marked || waiting) && (
          <button
            type="button"
            aria-disabled={holding.busy || undefined}
            aria-label={`${t.hold.release} ${id}`}
            onClick={() => {
              setBadDate(null)
              holding.write(id, false)
            }}
          >
            {t.hold.release}
          </button>
        )}
      </div>
    </form>
  )
}
