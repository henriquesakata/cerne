import { useState } from 'react'
import { BaseError, fetchBases, refreshBase, type LinkedBaseView } from './api'
import { FailureView } from './AISettings'
import { formatInstant } from './datetime'
import { useDatePrefs, useT } from './i18n'
import { useProjects } from './live'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'

// The Linked bases page of Settings (F-0768): the bases of knowledge.bases in
// order of priority, each with what its copy holds and why it does not answer.
// The server says whether this place writes: cerne serve only shows.

// A refused write: what was tried, on which base, and the server's words.
type Failure = { op: 'refresh'; name: string; error: unknown }

// Problem is a failure in three parts: what failed, why in one line, what to
// do. The server's text stays under Details.
function Problem({ lead, error }: { lead: string; error: unknown }) {
  const { t } = useT()
  const b = t.bases
  const raw = error instanceof Error ? error.message : String(error)
  const code = error instanceof BaseError ? b.codes[error.code] : undefined
  return (
    <div className="bases-problem" role="alert">
      <FailureView lead={lead} cause={code?.reason} raw={raw} fixLabel={b.copyFix} details={b.details} />
      {code && <p>{code.fix}</p>}
    </div>
  )
}

function BaseRow({ base, writable, busy, failure, onRetry }: { base: LinkedBaseView; writable: boolean; busy: string | null; failure: Failure | null; onRetry: () => void }) {
  const { t } = useT()
  const b = t.bases
  const prefs = useDatePrefs()
  const titleId = `base-${base.name}`
  const c = base.counts
  return (
    <li className="bases-item" aria-labelledby={titleId}>
      <h3 id={titleId} className="settings-title">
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
              <FailureView lead={b.state[base.state]} raw={base.reason} fixLabel={b.copyFix} details={b.details} />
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
      {failure?.name === base.name && <Problem lead={b.failed[failure.op](base.name)} error={failure.error} />}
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

  const data = load.data
  if (!data) return <LoadPending load={load} message={b.loadError} />

  // run is one write and the list read again after it, landed or refused.
  const run = async (op: Failure['op'], name: string, write: () => Promise<void>) => {
    setBusy(`${op} ${name}`)
    setFailure(null)
    try {
      await write()
    } catch (error) {
      setFailure({ op, name, error })
    }
    await load.reload()
    setBusy(null)
  }

  return (
    <section className="ai-panel bases-panel" aria-label={t.settings.groups.knowledge.title}>
      <LoadNotice load={load} />
      {!data.writable && <p className="settings-hint">{b.serve}</p>}
      {data.invalid !== undefined ? (
        <div className="bases-state">
          <p className="form-error">{b.invalid}</p>
          <pre className="ai-raw">{data.invalid}</pre>
          <p>{b.invalidFix}</p>
        </div>
      ) : data.bases.length === 0 ? (
        <>
          <p>{b.empty}</p>
          {data.writable && <p>{b.firstStep}</p>}
        </>
      ) : (
        <>
          <p className="settings-hint">{b.order}</p>
          <ol className="bases-list" aria-label={b.listLabel}>
            {data.bases.map((base) => (
              <BaseRow key={base.name} base={base} writable={data.writable} busy={busy} failure={failure} onRetry={() => run('refresh', base.name, () => refreshBase(base.name))} />
            ))}
          </ol>
        </>
      )}
    </section>
  )
}
