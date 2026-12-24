import type { DreamResult } from './api'
import { DREAMING } from './entityRoute'
import { useT } from './i18n'

// Cartão do dreaming no Dashboard (F-0731): o que as propostas aceitas no
// período fizeram no acervo, ao lado de se o que saiu dele serve.
export default function DashboardDream({ dream }: { dream: DreamResult | null | undefined }) {
  const { t, lang } = useT()
  if (!dream) return null
  const m = t.dashboard.dream
  const delta = dream.chars_after - dream.chars_before
  const sized = dream.chars_before + dream.chars_after > 0 || dream.unsized === 0
  const lines: [string, string | number][] = [
    [m.retired, dream.retired],
    [m.merged, dream.merged ? `${dream.merged} → ${dream.merged_into}` : 0],
    [m.shortened, dream.shortened],
    [m.errata, dream.errata],
    [m.new, dream.new],
    [m.moved, dream.moved ?? 0],
    [m.instructions, dream.instructions],
    [m.runbooks, dream.runbooks ?? 0],
    [m.checks, dream.checks ?? 0],
    [m.text, sized ? m.chars(`${delta > 0 ? '+' : delta < 0 ? '−' : ''}${new Intl.NumberFormat(lang).format(Math.abs(delta))}`) : m.unmeasured],
  ]
  return (
    <section className="dash-card">
      <h2>
        <a href={DREAMING}>{m.title}</a>
      </h2>
      <ul className="dash-list dash-dream">
        {lines.map(([label, value]) => (
          <li key={label}>
            <span>{label}</span>
            <span className="dash-num">{value}</span>
          </li>
        ))}
      </ul>
      {!!(dream.checks || dream.checks_done) && <p className="dash-foot">{m.checksDone(dream.checks_done ?? 0, dream.retired_after_check ?? 0)}</p>}
      {!!dream.runbooks && <p className="dash-foot">{m.runs(dream.runs ?? 0, dream.runs_ok ?? 0, dream.runs_failed ?? 0)}</p>}
      {sized && dream.unsized > 0 && <p className="dash-foot">{m.unsized(dream.unsized)}</p>}
      {!!dream.moved && (
        <p className="dash-foot">
          {m.movedBefore(dream.moved_before_helped ?? 0, dream.moved_before_noise ?? 0)}{' '}
          {dream.moved_answered ? m.movedAfter(dream.moved_after_helped ?? 0, dream.moved_after_noise ?? 0) : m.movedNoAnswer}
        </p>
      )}
      {!!(dream.conflicts || dream.conflicts_resolved || dream.conflicts_rejected) && (
        <p className="dash-foot">{m.conflicts(dream.conflicts ?? 0, dream.conflicts_resolved ?? 0, dream.conflicts_rejected ?? 0)}</p>
      )}
      <p className="dash-foot">{dream.answered ? m.answers(dream.helped, dream.noise) : m.noAnswer}</p>
    </section>
  )
}
