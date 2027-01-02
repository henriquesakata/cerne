import type { ReactNode } from 'react'
import type { UsageKind, UsageReport } from './api'
import { useInstant, useT } from './i18n'
import { Bars, DayColumns, useDay, type DayPoint } from './UsageCharts'
import { useBytes } from './UsageHooks'

// The top of #/usage (F-0702): the four indicators and the charts. Each title
// says what the chart answers; the line under it is computed from the report
// and states no trend the data does not have.

const KINDS: UsageKind[] = ['note', 'reference', 'runbook', 'decision', 'research']
// How many errors by command and agents get a bar of their own.
const TOP_ERRORS = 5
const TOP_AGENTS = 8

function useNumbers() {
  const { lang } = useT()
  const num = (n: number) => new Intl.NumberFormat(lang).format(n)
  const pct = (part: number, whole: number, digits = 0) =>
    new Intl.NumberFormat(lang, { style: 'percent', maximumFractionDigits: digits }).format(whole === 0 ? 0 : part / whole)
  return { num, pct }
}

// useSince is the words for a measure that began inside the period; null when
// it covers the whole of it.
function useSince(rep: UsageReport) {
  const { t } = useT()
  const instant = useInstant()
  return (at: string | null | undefined) =>
    at && Date.parse(at) > Date.parse(rep.since) ? t.usage.charts.since(instant(at, 'date')) : null
}

export function Indicators({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const m = t.usage.kpi
  const { num, pct } = useNumbers()
  const since = useSince(rep)
  const c = rep.calls
  const calls = c.by_actor.agent
  const s = rep.queries.searches
  const { use_since: used, measured_deliveries: sent = 0, measured_used: read = 0 } = rep.notes
  const items = [
    { label: m.calls, value: num(calls), sub: [m.period(rep.days), since(c.log_since)] },
    { label: m.errorRate, value: calls ? pct(c.agent_errors, calls, 1) : '—', sub: [m.errors(c.agent_errors), since(c.log_since)] },
    {
      label: m.read,
      value: s?.total ? pct(s.read, s.total) : '—',
      sub: s ? [m.searches(s.read, s.total), s.no_session + s.pending > 0 ? m.noMeasure(s.no_session + s.pending) : null, since(rep.queries.log_since)] : [],
    },
    { label: m.used, value: used && sent ? pct(read, sent) : '—', sub: used ? [m.deliveries(read, sent), since(used)] : [m.notMeasured] },
  ]
  return (
    <ul className="usage-kpis" aria-label={m.name}>
      {items.map((i) => (
        <li key={i.label}>
          <span className="usage-kpi-label">{i.label}</span>
          <strong>{i.value}</strong>
          <span className="usage-kpi-sub">{i.sub.filter(Boolean).join(' · ')}</span>
        </li>
      ))}
    </ul>
  )
}

// Chart is one question with its answer drawn, or a sentence when there is
// nothing to draw.
function Chart({ title, empty, take, since, children }: { title: string; empty: string | false; take?: string; since?: string | null; children: ReactNode }) {
  return (
    <section className="usage-chart">
      <h3>{title}</h3>
      {empty ? (
        <p className="muted">{empty}</p>
      ) : (
        <>
          <p className="muted">
            {take}
            {since && ` (${since})`}
          </p>
          {children}
        </>
      )}
    </section>
  )
}

export function Charts({ rep }: { rep: UsageReport }) {
  return (
    <>
      <h2 className="sr-only">
        <ChartsTitle />
      </h2>
      <div className="usage-charts">
        <DayCharts rep={rep} />
        <ErrorsChart rep={rep} />
        <SearchesChart rep={rep} />
        <NotesChart rep={rep} />
        <HooksChart rep={rep} />
        <ToolsChart rep={rep} />
        <KnowledgeChart rep={rep} />
        {/* Last, so that its two charts share a row. */}
        <AnswersCharts rep={rep} />
      </div>
    </>
  )
}

function ChartsTitle() {
  return useT().t.usage.charts.title
}

function DayCharts({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const day = useDay()
  const m = t.usage.charts
  const { num, pct } = useNumbers()
  const since = useSince(rep)
  const daily = rep.calls.daily
  if (!daily) return null
  const none = rep.calls.by_actor.agent === 0 && m.noCallsInPeriod
  const point = (d: (typeof daily)[number], value: number | null, text: (v: number) => string): DayPoint => ({
    day: d.day,
    measured: d.measured,
    value: d.measured ? value : null,
    text: !d.measured ? m.unmeasured : value === null ? m.noCalls : text(value),
  })
  const calls = daily.map((d) => point(d, d.calls, num))
  const rates = daily.map((d) => point(d, d.calls ? (d.errors / d.calls) * 100 : null, (v) => pct(v, 100, 1)))
  const measured = daily.filter((d) => d.measured)
  const withCalls = rates.filter((p) => p.value !== null)
  const peak = measured.reduce((a, b) => (b.calls > a.calls ? b : a), measured[0])
  const today = daily[daily.length - 1]
  const first = withCalls[0]
  const last = withCalls[withCalls.length - 1]
  return (
    <>
      <Chart
        title={m.calls}
        empty={none}
        take={measured.length < 2 ? m.oneDay : m.callsTake(num(peak.calls), day(peak.day), num(today.calls))}
        since={since(rep.calls.log_since)}
      >
        <DayColumns name={m.calls} points={calls} format={(v) => num(Math.round(v))} />
      </Chart>
      <Chart
        title={m.rate}
        empty={none}
        take={measured.length < 2 ? m.oneDay : withCalls.length < 2 ? m.oneDayWithCalls : m.rateTake(day(first.day), first.text, day(last.day), last.text)}
        since={since(rep.calls.log_since)}
      >
        <DayColumns name={m.rate} points={rates} format={(v) => pct(v, 100, 1)} tone="danger" />
      </Chart>
    </>
  )
}

function ErrorsChart({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const instant = useInstant()
  const m = t.usage.charts
  const { num, pct } = useNumbers()
  const since = useSince(rep)
  const all = rep.calls.errors_by_command
  if (!all) return null
  const total = rep.calls.agent_errors
  const name = (cmd: string) => `cerne ${cmd}`.trim()
  const value = (n: number) => `${num(n)} · ${pct(n, total)}`
  const rest = all.slice(TOP_ERRORS)
  const restCount = rest.reduce((n, e) => n + e.count, 0)
  const top = all[0]
  return (
    <Chart
      title={m.errors}
      empty={all.length === 0 && m.noErrors}
      take={top && m.errorsTake(name(top.cmd), top.count, total, instant(top.last, 'date'))}
      since={since(rep.calls.log_since)}
    >
      <Bars
        name={m.errors}
        bars={[
          ...all.slice(0, TOP_ERRORS).map((e) => ({
            key: e.cmd,
            label: <code>{name(e.cmd)}</code>,
            title: name(e.cmd),
            value: e.count,
            text: value(e.count),
            tone: 'danger' as const,
          })),
          ...(rest.length ? [{ key: ' others', label: m.otherCommands(rest.length), value: restCount, text: value(restCount), tone: 'faint' as const }] : []),
        ]}
      />
    </Chart>
  )
}

function SearchesChart({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const m = t.usage.charts
  const { num, pct } = useNumbers()
  const since = useSince(rep)
  const s = rep.queries.searches
  if (!s) return null
  const bar = (key: string, label: string, n: number, tone?: 'danger' | 'faint') => ({
    key,
    label,
    value: n,
    text: `${num(n)} · ${pct(n, s.total)}`,
    tone,
  })
  return (
    <Chart
      title={m.searches}
      empty={s.total === 0 && m.noSearches}
      take={m.searchesTake(s.read, s.total)}
      since={since(rep.queries.log_since)}
    >
      <Bars
        name={m.searches}
        bars={[
          bar('read', m.outcome.read, s.read),
          bar('unread', m.outcome.unread, s.unread),
          bar('none', m.outcome.noResult, s.no_result, 'danger'),
          bar('unmeasured', m.outcome.noMeasure, s.no_session + s.pending, 'faint'),
        ]}
      />
    </Chart>
  )
}

function NotesChart({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const m = t.usage.charts
  const instant = useInstant()
  const rows = rep.notes.top_delivered
  const from = rep.notes.use_since
  const measured = !!from
  return (
    <Chart
      title={m.notes}
      empty={rows.length === 0 && m.noNotes}
      take={from ? m.notesTake(instant(from, 'date')) : m.notesNotMeasured}
    >
      <Bars
        name={m.notes}
        bars={rows.map((n) => ({
          key: n.id,
          label: `${n.id} ${n.title}`,
          title: `${n.id} ${n.title}`,
          value: n.count,
          part: measured ? n.used : undefined,
          text: measured ? m.noteUses(n.count, n.used ?? 0) : m.noteDeliveries(n.count),
        }))}
      />
    </Chart>
  )
}

function HooksChart({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const m = t.usage.charts
  const names = t.usage.hooks
  const { pct } = useNumbers()
  const size = useBytes()
  const since = useSince(rep)
  const h = rep.hooks
  const rows = [...h.hooks].sort((a, b) => b.total - a.total)
  const top = rows[0]
  const part = top?.name === 'session-start' ? [...h.parts].sort((a, b) => b.total - a.total)[0] : undefined
  const label = (name: string) => names.names[name] ?? name
  return (
    <Chart
      title={m.prompt}
      empty={rows.length === 0 && names.none}
      take={
        top &&
        m.promptTake(label(top.name), pct(top.total, h.total), part ? `${names.parts[part.name] ?? part.name} (${size(part.total)})` : '')
      }
      since={since(h.log_since)}
    >
      <Bars name={m.prompt} bars={rows.map((s) => ({ key: s.name, label: label(s.name), value: s.total, text: size(s.total) }))} />
    </Chart>
  )
}

function ToolsChart({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const m = t.usage.charts
  const { num, pct } = useNumbers()
  const since = useSince(rep)
  const agents = [...(rep.tools?.agents ?? [])].sort((a, b) => b.calls - a.calls)
  const calls = agents.reduce((n, a) => n + a.calls, 0)
  const failed = agents.reduce((n, a) => n + a.failed, 0)
  const rest = agents.slice(TOP_AGENTS)
  const bar = (key: string, label: ReactNode, c: number, f: number) => ({
    key,
    label,
    value: c,
    part: f,
    text: f > 0 ? `${num(c)} · ${m.failures(f, num(f))}` : num(c),
  })
  return (
    <Chart
      title={m.tools}
      empty={agents.length === 0 && m.noTools}
      take={m.toolsTake(num(failed), num(calls), pct(failed, calls, 1))}
      since={since(rep.tools?.log_since)}
    >
      <div className="usage-failures">
        <Bars
          name={m.tools}
          bars={[
            ...agents.slice(0, TOP_AGENTS).map((a) => bar(a.agent, <code>{a.agent}</code>, a.calls, a.failed)),
            ...(rest.length
              ? [bar(' others', m.otherAgents(rest.length), rest.reduce((n, a) => n + a.calls, 0), rest.reduce((n, a) => n + a.failed, 0))]
              : []),
          ]}
        />
      </div>
    </Chart>
  )
}

// F-0828: what the models answering cerne ask spent. Input and output have a
// scale each, since input counts the cache and would hide the output.
function AnswersCharts({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const m = t.usage.charts
  const { num } = useNumbers()
  if (!rep.answers) return null // an older server
  const measured = rep.answers.filter((a) => a.measured > 0)
  const name = (model: string) => model || t.ai.unknownModel
  const questions = (n: number) => m.questions(n, num(n))
  const unmeasured = rep.answers
    .filter((a) => a.unmeasured > 0)
    .map((a) => `${name(a.model)} (${questions(a.unmeasured)})`)
    .join(', ')
  const chart = (title: string, of: (a: (typeof measured)[number]) => number) => {
    const rows = [...measured].sort((a, b) => of(b) - of(a))
    const total = rows.reduce((n, a) => n + of(a), 0)
    const asked = rows.reduce((n, a) => n + a.measured, 0)
    return (
      <div className="usage-models">
        <Chart title={title} empty={false} take={m.answersTake(m.tokens(total, num(total)), asked, questions(asked))}>
          <Bars
            name={title}
            bars={rows.map((a) => ({
              key: a.model,
              label: <code>{name(a.model)}</code>,
              value: of(a),
              text: `${m.tokens(of(a), num(of(a)))} · ${questions(a.measured)}`,
            }))}
          />
        </Chart>
      </div>
    )
  }
  return (
    <>
      {measured.length === 0 ? (
        <Chart title={m.answers} empty={m.noAnswers}>
          {null}
        </Chart>
      ) : (
        <>
          {chart(m.answersIn, (a) => a.input_tokens)}
          {chart(m.answersOut, (a) => a.output_tokens)}
        </>
      )}
      {unmeasured && <p className="muted usage-unmeasured">{m.unmeasuredAnswers(unmeasured)}</p>}
    </>
  )
}

function KnowledgeChart({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const m = t.usage.charts
  const { num } = useNumbers()
  const rows = KINDS.map((kind) => ({ kind, ...(rep.knowledge.created[kind] ?? { agent: 0, human: 0 }) }))
  const total = rows.reduce((n, r) => n + r.agent + r.human, 0)
  return (
    <Chart title={m.knowledge} empty={total === 0 && m.noKnowledge} take={m.knowledgeTake(num(rows.reduce((n, r) => n + r.agent, 0)), num(rows.reduce((n, r) => n + r.human, 0)))}>
      <Bars
        name={m.knowledge}
        bars={rows.map((r) => {
          const n = r.agent + r.human
          return { key: r.kind, label: t.usage.kind[r.kind], value: n, text: num(n) }
        })}
      />
    </Chart>
  )
}
