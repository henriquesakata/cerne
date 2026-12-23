import { useEffect, useId, useState } from 'react'
import {
  answerClarification,
  fetchDecision,
  fetchFeature,
  fetchNote,
  fetchReference,
  fetchRunbook,
  keepEntity,
  postLint,
  postTransition,
  transitionBody,
  type FeatureDetail,
  type LintAnswer,
  type LintFinding,
  type SaveOutcome,
} from './api'
import ApprovalDiff from './ApprovalDiff'
import { markerSpans, parseClarification } from './clarify'
import { entityHref } from './entityRoute'
import { useT } from './i18n'
import { ClarifyAnswers } from './Markdown'
import ReasonField, { EMPTY_REASON, reasonOf } from './ReasonField'

// The questions on top of the Lint screen (F-0726): the findings only the
// person can clear, each answered through the operation that already exists.

const MAX_ASKED = 5

// What holds an agent's work comes first; a warning comes last.
const FIRST = ['spec-changed-after-approval', 'open-clarification', 'stale-ready']
const rank = (f: LintFinding) => {
  const i = FIRST.indexOf(f.rule)
  return i >= 0 ? i : FIRST.length + (f.advisory ? 1 : 0)
}

export type KeyedFinding = LintFinding & { key: string }

// Two findings may read the same (two markers asking the same words), so the
// key carries which one of them it is.
export function keyed(findings: LintFinding[]): KeyedFinding[] {
  const seen = new Map<string, number>()
  return findings.map((f) => {
    const same = [f.rule, f.entity, f.file, f.detail].join('|')
    const n = seen.get(same) ?? 0
    seen.set(same, n + 1)
    return { ...f, key: `${same}|${n}` }
  })
}

// The reason a finding already carries, without the command that follows it.
// The question itself already says what these two quote.
const why = (f: LintFinding) => {
  if (f.rule === 'open-clarification' || f.rule === 'instruction-in-content') return ''
  const i = f.detail.lastIndexOf(' — ')
  return i < 0 ? f.detail : f.detail.slice(0, i)
}

const KINDS: Record<string, string> = { N: 'notes', D: 'decisions', R: 'references', RB: 'runbooks' }
const kindOf = (id: string) => KINDS[id.split('-')[0]]

export default function LintQuestions({
  findings,
  onAnswered,
}: {
  findings: KeyedFinding[]
  onAnswered: (f: KeyedFinding) => void
}) {
  const { t } = useT()
  const headingId = useId()
  const [later, setLater] = useState<string[]>([])
  const open = findings.filter((f) => f.owner === 'person' && f.answers?.length && !f.deferred && !later.includes(f.key))
  const asked = [...open].sort((a, b) => rank(a) - rank(b)).slice(0, MAX_ASKED)
  if (asked.length === 0) return null
  return (
    <section className="lint-asks entity-group" aria-labelledby={headingId}>
      <h2 id={headingId}>
        {t.lint.asks} <span className="column-count">{t.lint.asksCount(asked.length, open.length)}</span>
      </h2>
      <ul>
        {asked.map((f) => (
          <Question
            key={f.key}
            finding={f}
            // Two open markers may ask the same words: which one of them.
            nth={findings.filter((o) => o.file === f.file && o.detail === f.detail).indexOf(f)}
            onAnswered={() => onAnswered(f)}
            onLater={() => setLater((all) => [...all, f.key])}
          />
        ))}
      </ul>
    </section>
  )
}

// The form open under a question: an answer that needs a second step.
type Form = { answer: LintAnswer; id: string }

function Question({
  finding: f,
  nth,
  onAnswered,
  onLater,
}: {
  finding: LintFinding
  nth: number
  onAnswered: () => void
  onLater: () => void
}) {
  const { t } = useT()
  const [form, setForm] = useState<Form | null>(null)
  const [reason, setReason] = useState(EMPTY_REASON)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [delta, setDelta] = useState<FeatureDetail['approval_delta'] | null>(null)
  const targets = f.targets ?? []
  const id = targets[0]?.id ?? f.entity ?? ''

  const run = (write: () => Promise<SaveOutcome>, done: () => void = onAnswered) => {
    setBusy(true)
    setError(null)
    void write()
      .catch((e: unknown): SaveOutcome => ({ ok: false, error: e instanceof Error ? e.message : String(e) }))
      .then((res) => {
        setBusy(false)
        if (res.ok) done()
        else setError(res.error)
      })
  }
  // from: the card may have moved since the list was read; the server then
  // refuses instead of acting on what the person did not see.
  const transition = (action: 'accept' | 'revert', from: 'approved' | 'implemented', why?: string) =>
    run(() => postTransition(id, transitionBody(action, undefined, why, from)))
  const open = (answer: LintAnswer, target = id) => {
    setReason(EMPTY_REASON)
    setError(null)
    setForm({ answer, id: target })
  }
  const label: Record<LintAnswer, string> = {
    keep: t.lint.keep,
    retire: t.lint.retire,
    resolve: t.lint.resolve,
    drop: t.lint.drop,
    ack: t.lint.ack,
    accept: t.lint.accept,
    'send-back': t.lint.sendBack,
    reapprove: t.lint.reapprove,
    backlog: t.lint.backlog,
    answer: '',
  }

  const click = (answer: LintAnswer) => {
    switch (answer) {
      case 'keep':
        return run(() => keepEntity(kindOf(id) as 'notes' | 'runbooks' | 'decisions', id))
      case 'resolve':
        return run(() => postLint(`pendings/${id}/resolve`, {}))
      case 'reapprove':
        return reapprove()
      default:
        return open(answer)
    }
  }

  const submit = ({ answer, id }: Form, why: string) => {
    switch (answer) {
      case 'retire':
        return run(() => postLint(`${kindOf(id)}/${id}/retire`, { reason: why }))
      case 'drop':
        return run(() => postLint(`pendings/${id}/drop`, { reason: why }))
      case 'ack':
        return run(() => postLint('lint/ack', { id, reason: why }))
      case 'send-back':
        return transition('revert', 'implemented', why)
      case 'backlog':
        return transition('revert', 'approved', why)
    }
  }

  // What is approved is what was read: the spec may have moved since it was
  // shown. seen_spec has the server refuse one that moves after this read.
  const reapprove = () =>
    run(async () => {
      const { approval_delta: now } = await fetchFeature(id)
      if (!now) return { ok: false, error: t.lint.noChange }
      if (now.digest !== delta?.digest) {
        setDelta(now)
        return { ok: false, error: t.lint.specMoved }
      }
      return postTransition(id, { ...transitionBody('approve', undefined, undefined, 'approved'), seen_spec: now.digest })
    })

  const showChange = () =>
    run(
      async () => {
        const detail = await fetchFeature(id)
        if (!detail.approval_delta) return { ok: false, error: t.lint.noChange }
        setDelta(detail.approval_delta)
        return { ok: true }
      },
      () => {},
    )

  const options = form?.answer === 'backlog' ? t.reasonField.approved : []
  const typed = reasonOf(options, reason).reason

  return (
    <li>
      <p className="lint-ask">{t.lint.ask[f.rule as keyof typeof t.lint.ask] ?? f.rule}</p>
      <p className="lint-ask-about">
        {targets.map(({ id, title }) => {
          const href = id.startsWith('P-') ? '#/pendings' : entityHref(id)
          const name = title ? `${id} ${title}` : id
          return href ? (
            <a key={id} href={href}>
              {name}
            </a>
          ) : (
            <span key={id}>{name}</span>
          )
        })}
        {f.answers?.includes('accept') && <a href={entityHref(id) ?? '#/'}>{t.lint.readResult}</a>}
      </p>
      {why(f) && <p className="lint-why">{why(f)}</p>}
      {/* The person judges the quoted text itself. */}
      {f.rule === 'instruction-in-content' && <p className="lint-detail">{f.detail}</p>}
      {f.answers?.includes('answer') && <Doubt finding={f} nth={nth} busy={busy} run={run} />}
      {f.answers?.includes('reapprove') && (
        <>
          <button type="button" className="queue-btn" aria-expanded={delta !== null} onClick={() => (delta ? setDelta(null) : showChange())}>
            {t.lint.showChange}
          </button>
          {delta && <ApprovalDiff delta={delta} />}
        </>
      )}
      <div className="lint-answers">
        {f.answers
          ?.filter((a) => a !== 'answer')
          .flatMap((a) =>
            a === 'retire' && targets.length > 1
              ? targets.map((target) => (
                  <button key={target.id} type="button" className="queue-btn" disabled={busy} onClick={() => open('retire', target.id)}>
                    {t.lint.retireOne(target.id)}
                  </button>
                ))
              : [
                  <button
                    key={a}
                    type="button"
                    className="queue-btn"
                    // Both decide on a change: neither opens before it was shown.
                    disabled={busy || ((a === 'reapprove' || a === 'backlog') && delta === null)}
                    onClick={() => click(a)}
                  >
                    {label[a]}
                  </button>,
                ],
          )}
        <button
          type="button"
          className="queue-btn"
          disabled={busy}
          onClick={() =>
            run(
              () => postLint('lint/defer', { rule: f.rule, entity: f.entity, file: f.file, detail: f.detail }),
              onLater,
            )
          }
        >
          {t.lint.later}
        </button>
      </div>
      {form?.answer === 'accept' && (
        // The same second click the card page asks for.
        <div className="action-form">
          <div className="dream-actions">
          <button
            type="button"
            className="queue-btn-primary"
            disabled={busy}
            onClick={() => transition('accept', 'implemented')}
          >
            {t.feature.confirmFinal.accept}
          </button>
          <button type="button" className="queue-btn" disabled={busy} onClick={() => setForm(null)}>
            {t.common.cancel}
          </button>
          </div>
        </div>
      )}
      {form && form.answer !== 'accept' && (
        <form
          key={`${form.answer}:${form.id}`}
          className="action-form"
          onSubmit={(e) => {
            e.preventDefault()
            if (typed) submit(form, typed)
          }}
        >
          {options.length > 0 ? (
            <ReasonField options={options} value={reason} onChange={setReason} autoFocus />
          ) : (
            <label>
              {t.feature.reasonRequired}
              <textarea
                rows={3}
                value={reason.text}
                onChange={(e) => setReason({ pick: null, text: e.target.value })}
                autoFocus
              />
            </label>
          )}
          <div className="dream-actions">
          <button type="submit" className="queue-btn-primary" disabled={busy || !typed}>
            {t.feature.confirmAction(
              form.answer === 'retire' && targets.length > 1 ? t.lint.retireOne(form.id) : label[form.answer],
            )}
          </button>
          <button type="button" className="queue-btn" disabled={busy} onClick={() => setForm(null)}>
            {t.common.cancel}
          </button>
          </div>
        </form>
      )}
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
    </li>
  )
}

// readDoc reads the document a clarification finding points at, from where its
// own page reads it; null when the screen has no page that answers it.
async function readDoc(entity: string, file: string): Promise<string | null> {
  const [, dir, , name] = file.split('/')
  switch (dir) {
    case 'features':
      return (await fetchFeature(entity)).docs[name?.replace(/\.md$/, '') as 'spec' | 'plan' | 'result'] ?? null
    case 'decisions':
      return (await fetchDecision(entity)).doc
    case 'notes':
      return (await fetchNote(entity)).doc
    case 'references':
      return (await fetchReference(entity)).doc
    case 'runbooks':
      return (await fetchRunbook(entity)).doc
  }
  return null
}

function findMarker(content: string | null, question: string, nth: number) {
  return markerSpans(content ?? '')
    .filter((s) => !s.resolved)
    .flatMap((span) => {
      const info = parseClarification(span.raw)
      return info && info.question === question ? [{ ...span, info }] : []
    })[nth]
}

function Doubt({
  finding: f,
  nth,
  busy,
  run,
}: {
  finding: LintFinding
  nth: number
  busy: boolean
  run: (write: () => Promise<SaveOutcome>) => void
}) {
  const { t } = useT()
  const entity = f.entity ?? ''
  const file = f.file ?? ''
  const question = f.detail.replace(/^open clarification( \(no question\)|: )/, '')
  // undefined while loading, null when the marker is not there to answer.
  const [marker, setMarker] = useState<ReturnType<typeof findMarker> | null>()

  useEffect(() => {
    let live = true
    void readDoc(entity, file)
      .catch(() => null)
      .then((content) => {
        if (live) setMarker(findMarker(content, question, nth) ?? null)
      })
    return () => {
      live = false
    }
  }, [entity, file, question, nth])

  const answer = (text: string) =>
    run(async () => {
      // Read again: an answer to a sibling question moved the offsets.
      const content = await readDoc(entity, file)
      const now = findMarker(content, question, nth)
      if (content === null || !now) return { ok: false, error: t.lint.docGone }
      return answerClarification(entity, file, content, now.raw, now.offset, text)
    })

  return (
    <div className="lint-doubt">
      <p>{question || t.clarify.noQuestion}</p>
      {marker === null && <p className="muted">{t.lint.docGone}</p>}
      {marker && (
        <fieldset disabled={busy} aria-label={question || t.clarify.noQuestion}>
          <ClarifyAnswers info={marker.info} onSubmit={answer} />
        </fieldset>
      )}
    </div>
  )
}
