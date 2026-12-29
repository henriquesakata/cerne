import { useEffect, useRef, useState, type FormEvent } from 'react'
import { BaseError, fetchBaseCitations, fetchBases, linkBase, orderBases, refreshBase, setBaseComponents, unlinkBase, type LinkedBaseView } from './api'
import { FailureView } from './AISettings'
import { formatInstant } from './datetime'
import { useDatePrefs, useT } from './i18n'
import { useProjects } from './live'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'

// The Linked bases page of Settings (F-0768): the bases of knowledge.bases in
// order of priority, each with what its copy holds and why it does not answer.
// The server says whether this place writes: cerne serve only shows.

// A refused write: what was tried, on which base, and the server's words.
type Op = 'refresh' | 'link' | 'order' | 'components' | 'unlink'
type Failure = { op: Op; name: string; error: unknown }
// run is one write and the list read again after it; false when refused.
type Run = (op: Op, name: string, write: () => Promise<void>) => Promise<boolean>

// The fields of the link form, by the field a refusal names.
const fieldId = (field: string) => `bases-new-${field}`

// gitCause is why git says it failed: its first "fatal:" sentence, where the
// last line is only advice. undefined for another error.
const gitCause = (raw: string) => /fatal: (.+?)(?= fatal:| Please |\n|$)/.exec(raw)?.[1]

// Problem is a failure in three parts: what failed, why in one line, what to
// do. The server's text stays under Details.
function Problem({ lead, error }: { lead: string; error: unknown }) {
  const { t } = useT()
  const b = t.bases
  const raw = error instanceof Error ? error.message : String(error)
  const code = error instanceof BaseError ? b.codes[error.code] : undefined
  return (
    <div className="bases-problem" role="alert">
      <FailureView lead={lead} cause={code?.reason ?? gitCause(raw)} raw={raw} fixLabel={b.copyFix} details={b.details} />
      {code && <p>{code.fix}</p>}
    </div>
  )
}

// Components says which components of a base are read and, from the ones its
// notes carry, lets the person choose. A stored one the base no longer has
// stays checked until they take it off.
function Components({ base, writable, busy, onSave }: { base: LinkedBaseView; writable: boolean; busy: string | null; onSave: (components: string[]) => Promise<boolean> }) {
  const { t } = useT()
  const b = t.bases
  const [draft, setDraft] = useState<string[] | null>(null)
  const box = useRef<HTMLDivElement>(null)
  const open = draft !== null
  const wasOpen = useRef(false)
  useEffect(() => {
    if (open) box.current?.querySelector<HTMLElement>('input, .bases-cancel')?.focus()
    else if (wasOpen.current) box.current?.querySelector<HTMLElement>('.settings-switch')?.focus()
    wasOpen.current = open
  }, [open])
  const chosen = base.components ?? []
  const has = base.available ?? []
  const gone = chosen.filter((c) => !has.some((h) => h.name === c))
  const options = [...has.map((h) => ({ name: h.name, label: b.component(h.name, h.count) })), ...gone.map((name) => ({ name, label: b.gone(name) }))]
  const toggle = (name: string) => setDraft((d) => (d?.includes(name) ? d.filter((c) => c !== name) : [...(d ?? []), name]))
  const save = async () => {
    if (await onSave(draft ?? [])) setDraft(null)
  }
  return (
    <div className="bases-components" ref={box}>
      <p>
        {b.components}: {chosen.length ? chosen.join(', ') : b.allComponents}{' '}
        {writable && base.synced_at && draft === null && (
          <button type="button" className="settings-switch" aria-label={b.chooseNamed(base.name)} onClick={() => setDraft(chosen)}>
            {b.choose}
          </button>
        )}
      </p>
      {writable && !base.synced_at && <p className="settings-hint">{b.noList}</p>}
      {draft !== null && (
        <fieldset>
          <legend className="settings-hint">{options.length ? b.chooseHint : b.noComponents}</legend>
          {options.map((o) => (
            <label key={o.name}>
              <input type="checkbox" checked={draft.includes(o.name)} onChange={() => toggle(o.name)} /> {o.label}
            </label>
          ))}
          <p className="ai-actions">
            <button type="button" className="ai-use" aria-disabled={busy !== null || undefined} onClick={busy === null ? save : undefined}>
              {b.save}
            </button>
            <button type="button" className="ai-outline bases-cancel" onClick={() => setDraft(null)}>
              {b.cancel}
            </button>
          </p>
        </fieldset>
      )}
    </div>
  )
}

// Unlink asks how many documents cite the base before it takes it off.
function Unlink({ name, busy, onUnlink }: { name: string; busy: string | null; onUnlink: () => void }) {
  const { t } = useT()
  const b = t.bases
  const [asked, setAsked] = useState<{ cited?: number; error?: unknown } | null>(null)
  const ask = () => {
    setAsked({})
    fetchBaseCitations(name).then(
      (docs) => setAsked((a) => a && { cited: docs.length }),
      (error: unknown) => setAsked((a) => a && { error }),
    )
  }
  const cancel = () => {
    setAsked(null)
    document.getElementById(`unlink-${name}`)?.focus()
  }
  return (
    <>
      <button id={`unlink-${name}`} type="button" className="ai-outline" aria-label={b.unlinkNamed(name)} aria-expanded={asked !== null} aria-disabled={busy !== null || undefined} onClick={busy === null ? ask : undefined}>
        {b.unlink}
      </button>
      {asked && (
        <div className="bases-confirm">
          {asked.error !== undefined ? (
            <Problem lead={b.failed.unlink(name)} error={asked.error} />
          ) : (
            <p role="status">{asked.cited === undefined ? b.counting : b.cited(name, asked.cited)}</p>
          )}
          <p className="ai-actions">
            {asked.cited !== undefined && (
              <button type="button" className="ai-outline bases-danger" aria-disabled={busy !== null || undefined} onClick={busy === null ? onUnlink : undefined}>
                {b.confirmUnlink(name)}
              </button>
            )}
            <button type="button" className="ai-outline" onClick={cancel}>
              {b.cancel}
            </button>
          </p>
        </div>
      )}
    </>
  )
}

// LinkForm keeps what was typed when the link is refused, and focuses the
// field the refusal names.
function LinkForm({ busy, failure, run, onLinked }: { busy: string | null; failure: Failure | null; run: Run; onLinked: (name: string) => void }) {
  const { t } = useT()
  const b = t.bases
  const [typed, setTyped] = useState({ name: '', backend: '', branch: '' })
  const wrong = failure?.op === 'link' && failure.error instanceof BaseError ? failure.error.field : ''
  useEffect(() => {
    if (wrong) document.getElementById(fieldId(wrong))?.focus()
  }, [wrong, failure])
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (busy !== null) return
    const name = typed.name.trim()
    if (!(await run('link', name, () => linkBase(name, typed.backend.trim(), typed.branch.trim())))) return
    setTyped({ name: '', backend: '', branch: '' })
    onLinked(name)
  }
  const field = (id: keyof typeof typed, label: string, hint?: string) => (
    <div>
      <label htmlFor={fieldId(id)}>{label}</label>
      <input
        id={fieldId(id)}
        type="text"
        className="settings-text"
        value={typed[id]}
        spellCheck={false}
        autoCapitalize="off"
        autoComplete="off"
        aria-invalid={wrong === id || undefined}
        aria-describedby={hint ? `${fieldId(id)}-hint` : undefined}
        onChange={(e) => setTyped({ ...typed, [id]: e.target.value })}
      />
      {hint && (
        <p id={`${fieldId(id)}-hint`} className="settings-hint">
          {hint}
        </p>
      )}
    </div>
  )
  return (
    <form className="bases-form" onSubmit={submit} aria-busy={busy?.startsWith('link ') || undefined}>
      <h3 className="settings-title">{b.linkTitle}</h3>
      {field('name', b.name, b.nameHint)}
      {field('backend', b.address, b.addressHint)}
      {field('branch', b.branchOptional)}
      <p>
        <button type="submit" className="ai-use" aria-disabled={busy !== null || undefined}>
          {b.link}
        </button>
      </p>
      <p className="settings-hint" aria-live="polite">
        {busy?.startsWith('link ') ? b.linking : ''}
      </p>
      {failure?.op === 'link' && <Problem lead={b.failed.link()} error={failure.error} />}
    </form>
  )
}

type RowProps = {
  base: LinkedBaseView
  writable: boolean
  busy: string | null
  failure: Failure | null
  onRetry: () => void
  onSave: (components: string[]) => Promise<boolean>
  // Its place in the list, and what moves it or takes it off.
  first: boolean
  last: boolean
  onMove: (by: -1 | 1) => void
  onUnlink: () => void
}

function BaseRow({ base, writable, busy, failure, onRetry, onSave, first, last, onMove, onUnlink }: RowProps) {
  const { t } = useT()
  const b = t.bases
  const prefs = useDatePrefs()
  const titleId = `base-${base.name}`
  const c = base.counts
  return (
    <li className="bases-item" aria-labelledby={titleId}>
      <h3 id={titleId} className="settings-title" tabIndex={-1}>
        {base.name}
      </h3>
      <p className="bases-where">
        <code>{base.address}</code> <span className="settings-hint">{`${b.branch} ${base.branch}`}</span>
      </p>
      {c && <p className="bases-counts">{b.counts(c.note ?? 0, c.decision ?? 0, c.runbook ?? 0)}</p>}
      <p className="settings-hint">{base.synced_at ? b.copy(formatInstant(base.synced_at, 'datetime', prefs)) : b.noCopy}</p>
      {base.state && (
        <div className="bases-state">
          {base.reason ? (
            <>
              <FailureView lead={b.state[base.state]} cause={gitCause(base.reason)} raw={base.reason} fixLabel={b.copyFix} details={b.details} />
              <p>{b.stateFix}</p>
            </>
          ) : (
            <p className="form-error">{b.state[base.state]}</p>
          )}
          {writable && (
            <button type="button" className="ai-outline" aria-label={b.retryNamed(base.name)} aria-disabled={busy !== null || undefined} onClick={busy === null ? onRetry : undefined}>
              {busy === `refresh ${base.name}` ? b.retrying : b.retry}
            </button>
          )}
        </div>
      )}
      <Components base={base} writable={writable} busy={busy} onSave={onSave} />
      {writable && (
        <div className="bases-actions">
          {([[-1, '↑', first, b.up, 'up'], [1, '↓', last, b.down, 'down']] as const).map(([by, arrow, end, label, id]) => (
            <button key={id} id={`${id}-${base.name}`} type="button" className="ai-outline" aria-label={label(base.name)} aria-disabled={end || busy !== null || undefined} onClick={end || busy !== null ? undefined : () => onMove(by)}>
              {arrow}
            </button>
          ))}
          <Unlink name={base.name} busy={busy} onUnlink={onUnlink} />
        </div>
      )}
      {(failure?.op === 'refresh' || failure?.op === 'components' || failure?.op === 'unlink') &&
        failure.name === base.name &&
        // A retry that failed for the reason already shown says only that.
        (failure.op === 'refresh' && base.reason && failure.error instanceof BaseError && failure.error.code === 'access' ? (
          <p className="form-error" role="alert">
            {b.stillFailing(base.name)}
          </p>
        ) : (
          <Problem lead={b.failed[failure.op](base.name)} error={failure.error} />
        ))}
    </li>
  )
}

export default function LinkedBases() {
  const { t } = useT()
  const b = t.bases
  const { activePid } = useProjects()
  const load = useLiveLoad(fetchBases, [activePid])
  // The one write under way: they all change the same list.
  const [busy, setBusy] = useState<string | null>(null)
  const [failure, setFailure] = useState<Failure | null>(null)
  // What the last write did, said to a screen reader and on screen.
  const [said, setSaid] = useState('')
  // Where the focus goes once a write lands: the button pressed may be gone.
  const [focusTo, setFocusTo] = useState<string | null>(null)
  useEffect(() => {
    if (focusTo === null || busy !== null) return
    setFocusTo(null)
    const target = document.getElementById(focusTo)
    target?.focus()
    target?.scrollIntoView?.({ block: 'nearest' })
  }, [focusTo, busy])

  const data = load.data
  if (!data) return <LoadPending load={load} message={b.loadError} />

  const run: Run = async (op, name, write) => {
    setBusy(`${op} ${name}`)
    setFailure(null)
    setSaid('')
    let landed = true
    try {
      await write()
    } catch (error) {
      landed = false
      setFailure({ op, name, error })
    }
    await load.reload()
    setBusy(null)
    return landed
  }
  const move = async (at: number, by: -1 | 1) => {
    const names = data.bases.map((x) => x.name)
    const [name] = names.splice(at, 1)
    names.splice(at + by, 0, name)
    setFocusTo(`${by < 0 ? 'up' : 'down'}-${name}`)
    if (await run('order', name, () => orderBases(names))) setSaid(b.moved(name, at + by + 1, names.length))
  }
  const retry = async (name: string) => {
    if (!(await run('refresh', name, () => refreshBase(name)))) return
    setSaid(b.refreshed(name))
    setFocusTo(`base-${name}`)
  }
  const save = async (name: string, components: string[]) => {
    const landed = await run('components', name, () => setBaseComponents(name, components))
    if (landed) setSaid(b.componentsSaved(name))
    return landed
  }
  // The row goes: its neighbour takes the focus, or the form with none left.
  const unlink = async (at: number) => {
    const { name } = data.bases[at]
    const next = data.bases[at + 1] ?? data.bases[at - 1]
    if (!(await run('unlink', name, () => unlinkBase(name)))) return
    setSaid(b.unlinked(name))
    setFocusTo(next ? `base-${next.name}` : fieldId('name'))
  }
  const linked = (name: string) => {
    setSaid(b.linked(name))
    setFocusTo(`base-${name}`)
  }

  return (
    <section className="ai-panel bases-panel" aria-label={t.settings.groups.knowledge.title}>
      <LoadNotice load={load} />
      {!data.writable && <p className="settings-hint">{b.serve}</p>}
      <p className="bases-said" aria-live="polite">
        {said}
      </p>
      {data.invalid !== undefined ? (
        <div className="bases-state">
          <p className="form-error">{b.invalid}</p>
          <pre className="ai-raw">{data.invalid}</pre>
          <p>{b.invalidFix}</p>
        </div>
      ) : (
        <>
          {data.bases.length === 0 ? (
            <>
              <p>{b.empty}</p>
              {data.writable && <p>{b.firstStep}</p>}
            </>
          ) : (
            <>
              <p className="settings-hint">{b.order}</p>
              {failure?.op === 'order' && <Problem lead={b.failed.order()} error={failure.error} />}
              <ol className="bases-list" aria-label={b.listLabel}>
                {data.bases.map((base, at) => (
                  <BaseRow
                    key={base.name}
                    base={base}
                    writable={data.writable}
                    busy={busy}
                    failure={failure}
                    onRetry={() => retry(base.name)}
                    onSave={(components) => save(base.name, components)}
                    first={at === 0}
                    last={at === data.bases.length - 1}
                    onMove={(by) => move(at, by)}
                    onUnlink={() => unlink(at)}
                  />
                ))}
              </ol>
            </>
          )}
          {data.writable && <LinkForm busy={busy} failure={failure} run={run} onLinked={linked} />}
        </>
      )}
    </section>
  )
}
