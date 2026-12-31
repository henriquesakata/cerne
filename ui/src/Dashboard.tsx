import { useDreamCount } from './dreamQueue'
import { DREAMING } from './entityRoute'
import PendingSign from './PendingSign'
import { useLayoutEffect, useRef } from 'react'
import {
  fetchDashboard,
  fetchEvents,
  fetchLint,
  fetchSavings,
  fetchState,
  fetchUsage,
  fetchWork,
  type DashboardReport,
  type Feature,
  type LifecycleEvent,
  type Work,
} from './api'
import { DashboardGraphs, DashboardIndicators, hasPrevious } from './DashboardCharts'
import DashboardDream from './DashboardDream'
import DashboardNotes from './DashboardNotes'
import SetAsideWrites from './DashboardQueue'
import { useProjects } from './live'
import { useLiveLoad, type LiveLoad } from './liveLoad'
import { useT } from './i18n'

// Dashboard (F-0132, F-0708): "how is the project doing?" in one look. The page
// fetches the state, the events, the works and the lint once and hands them
// down; the summary of the numbers has its own load, so nothing waits for it,
// and each load fails on its own.

const PERIODS = [7, 28, 90]
const LISTED = 8 // lines of each list in "in progress"; the rest is one link away

// gateCounts extrai o que só um humano resolve: candidate aguarda approve,
// implemented aguarda accept (F-0131), e o lint é a dívida documental aberta —
// só a que bloqueia: o achado consultivo não é pendência (F-0316, P-0002).
// Puro para poder ser testado sem render.
export function gateCounts(
  features: Feature[],
  findings: { rule: string; advisory?: boolean }[],
): { approve: number; accept: number; lint: number; total: number } {
  const approve = features.filter((f) => f.state === 'candidate').length
  const accept = features.filter((f) => f.state === 'implemented').length
  const lint = findings.filter((f) => !f.advisory).length
  return { approve, accept, lint, total: approve + accept + lint }
}

// LightModeNotice (F-0364): o projeto escolheu rodar sem o Gauntlet — escolha
// visível, nunca silenciosa. Nada com o Gauntlet ligado ou sem o campo.
export function LightModeNotice({ gauntlet }: { gauntlet?: string }) {
  const { t } = useT()
  if (gauntlet !== 'off') return null
  return (
    <p className="dash-light-mode">
      {t.dashboard.lightMode} <a href="#/settings">{t.dashboard.lightModeLink}</a>.
    </p>
  )
}

// LocalBackendNotice (F-0643): the backend is a local folder with no remote.
export function LocalBackendNotice({ path }: { path?: string }) {
  const { t } = useT()
  if (!path) return null
  return (
    <p className="notice notice-warning dash-local-backend" role="status">
      {t.dashboard.localBackend(path)} <code>cerne backend move &lt;url&gt;</code>
    </p>
  )
}

// FirstStepsBlock (T-0011): the first-use checklist, served by the backend
// (app.FirstSteps). An empty list (after the first accept) renders nothing.
export function FirstStepsBlock({ steps, knowledge }: { steps?: { key: string; done: boolean }[]; knowledge?: boolean }) {
  const { t } = useT()
  if (!steps || steps.length === 0) return null
  const d = t.dashboard
  const text: Record<string, React.ReactNode> = {
    interview: d.firstStepInterview,
    ask: d.firstStepAsk,
    approve: (
      <>
        {d.firstStepApprove} <a href="#/kanban">Kanban</a>.
      </>
    ),
    accept: d.firstStepAccept,
    note: d.firstStepNote,
    reference: d.firstStepReference,
  }
  return (
    <section className="dash-attention">
      <h2>{d.firstSteps}</h2>
      <ol className="dash-first-steps">
        {steps.map((s) => (
          <li key={s.key}>
            <span aria-hidden="true">{s.done ? '✓' : '○'}</span>
            <span className="sr-only">{s.done ? d.firstStepsDone : d.firstStepsTodo}</span> {text[s.key]}
          </li>
        ))}
      </ol>
      {knowledge && <p>{d.firstStepAskLine}</p>}
      <p className="dash-light-mode">
        <a href="https://github.com/henriquesakata/cerne/blob/main/docs/first-week.md">{d.firstStepsGuide}</a>
      </p>
    </section>
  )
}

// useSummary loads the report of the period, one request at a time.
function useSummary(days: number): LiveLoad<DashboardReport> {
  const flying = useRef<{ days: number; report: Promise<DashboardReport> } | null>(null)
  return useLiveLoad(() => {
    // ponytail: a change that lands mid-request shows on the next one
    if (flying.current?.days !== days) {
      const report = fetchDashboard(days).finally(() => {
        flying.current = null
      })
      flying.current = { days, report }
    }
    return flying.current.report
  }, [days])
}

// Attention (F-0233, F-0708): what waits for a person. With the flow off it is
// what the knowledge base asks for.
function Attention({
  flow,
  features,
  findings,
  failed,
  summary,
}: {
  flow: boolean
  features: Feature[] | undefined
  findings: { rule: string; advisory?: boolean }[] | null
  failed: boolean // a part of it will not come
  summary: LiveLoad<DashboardReport>
}) {
  const { t } = useT()
  const d = t.dashboard
  const { approve, accept, lint } = gateCounts(features ?? [], findings ?? [])
  const base = summary.data?.base?.attention
  const dreams = useDreamCount()
  const item = (on: unknown, href: string, text: string, chip?: [string, string]) => (on ? { href, text, chip } : null)
  const proposals = item(dreams, DREAMING, t.dream.waiting(dreams ?? 0)) // F-0723
  const debts = item(lint, '#/lint', d.attentionLint(lint), ['chip-lint', d.attentionLintChip])
  const items = (
    flow
      ? [
          item(approve, '#/backlog', d.attentionApprove(approve), ['chip-candidate', t.state.candidate]),
          item(accept, '#/kanban', d.attentionAccept(accept), ['chip-implemented', t.state.implemented]),
          proposals,
          debts,
        ]
      : [
          proposals,
          item(base?.unreviewed_notes, '#/notes', d.unreviewedNotes(base?.unreviewed_notes ?? 0)),
          item(base?.stalled_runs.length, '#/activity', d.stalledRuns(base?.stalled_runs.length ?? 0)),
          debts,
          item(base?.unanswered, '#/usage', d.unanswered(base?.unanswered ?? 0)),
          item(base?.rarely_queried, '#/usage', d.rarelyQueried),
        ]
  ).filter((i) => i !== null)
  // what is known shows at once; "nothing waits for you" waits for the rest
  const missing = !features || !findings || dreams === null || (!flow && !base)
  if (failed && items.length === 0 && missing) return null
  return (
    <section className="dash-attention">
      <h2>{flow ? d.attention : d.baseAttention}</h2>
      {items.length === 0 ? (
        <p className="dash-attention-clear">{missing ? t.common.loading : flow ? d.attentionClear : d.baseClear}</p>
      ) : (
        <ul className="dash-attention-list">
          {items.map((i) => (
            <li key={`${i.href} ${i.text}`}>
              <a href={i.href}>
                {i.chip && <span className={`chip ${i.chip[0]}`}>{i.chip[1]}</span>}
                {i === proposals && <PendingSign />}
                <span className="dash-attention-label">{i.text}</span>
              </a>
            </li>
          ))}
          {missing && !failed && <li className="dash-attention-clear">{t.common.loading}</li>}
        </ul>
      )}
    </section>
  )
}

// HeatmapCard (F-0145): contribution graph diário dos eventos de lifecycle —
// 52 semanas em colunas (domingo→sábado), intensidade em 4 quartis do pico.
function HeatmapCard({ data, error }: { data: LifecycleEvent[] | null; error: string | null }) {
  const { t, lang } = useT()
  // A narrow screen opens on the latest weeks, as the charts do (T-0023).
  const box = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    if (box.current) box.current.scrollLeft = box.current.scrollWidth
  }, [])

  const dayKey = (d: Date) =>
    `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

  const counts = new Map<string, number>()
  for (const ev of data ?? []) {
    const k = dayKey(new Date(ev.at))
    counts.set(k, (counts.get(k) ?? 0) + 1)
  }

  // Janela: 52 semanas terminando no sábado da semana corrente.
  const today = new Date()
  const end = new Date(today.getFullYear(), today.getMonth(), today.getDate() + (6 - today.getDay()))
  const days: Date[] = []
  for (let i = 52 * 7 - 1; i >= 0; i--) {
    days.push(new Date(end.getFullYear(), end.getMonth(), end.getDate() - i))
  }

  const perDay = days.map((d) => counts.get(dayKey(d)) ?? 0)
  const max = Math.max(0, ...perDay)
  const total = perDay.reduce((a, n) => a + n, 0)
  const level = (n: number) => (n === 0 || max === 0 ? 0 : Math.max(1, Math.ceil((4 * n) / max)))

  // Rótulo de mês na coluna cuja semana contém o dia 1.
  const months: { col: number; label: string }[] = []
  for (let w = 0; w < 52; w++) {
    const first = days[w * 7]
    if (first.getDate() <= 7) {
      months.push({ col: w, label: first.toLocaleDateString(lang, { month: 'short' }) })
    }
  }

  return (
    <section className="dash-card">
      <h2>
        <a href="#/history">{t.dashboard.heatmap}</a>
      </h2>
      {error && !data && <p className="form-error">{t.dashboard.cardError}</p>}
      <div className="heatmap" ref={box}>
        <div className="heatmap-months">
          {months.map((m) => (
            <span key={m.col} style={{ gridColumn: `${m.col + 1} / span 3` }}>
              {m.label}
            </span>
          ))}
        </div>
        <div className="heatmap-grid">
          {days.map((d, i) => {
            const n = perDay[i]
            return d > today ? (
              <span key={i} className="heat heat-void" />
            ) : (
              <span
                key={i}
                className={`heat heat-${level(n)}`}
                title={t.dashboard.heatmapCell(n, d.toLocaleDateString(lang))}
              />
            )
          })}
        </div>
      </div>
      {!(error && !data) && <p className="dash-foot">{t.dashboard.heatmapFoot(total)}</p>}
    </section>
  )
}

// InProgress (F-0708): the cards in development, the active works and the open
// epics. A concluded, rejected or superseded epic is not in progress.
function InProgress({ flow, features, works, error }: { flow: boolean; features: Feature[] | undefined; works: Work[] | null; error: boolean }) {
  const { t } = useT()
  const d = t.dashboard
  const kids = new Map<string, Feature[]>()
  for (const f of features ?? []) if (f.parent) kids.set(f.parent, [...(kids.get(f.parent) ?? []), f])
  const epics = flow ? (features ?? []).filter((f) => kids.has(f.id) && !['done', 'rejected', 'superseded'].includes(f.state)) : []
  const cards = flow ? (features ?? []).filter((f) => f.state === 'in_development' && !kids.has(f.id)) : []
  const active = (works ?? []).filter((w) => w.state === 'active')
  const feature = (f: Feature) => (
    <a className="dash-link" href={`#/f/${encodeURIComponent(f.id)}`}>{`${f.id} ${f.title}`}</a>
  )
  const list = <T extends { id: string }>(title: string, items: T[], href: string, line: (item: T) => React.ReactNode) =>
    items.length > 0 && (
      <div>
        <h3>{title}</h3>
        <ul className="dash-list">
          {items.slice(0, LISTED).map((i) => (
            <li key={i.id}>{line(i)}</li>
          ))}
        </ul>
        {items.length > LISTED && (
          <p className="dash-foot">
            <a href={href}>{d.more(items.length - LISTED)}</a>
          </p>
        )}
      </div>
    )
  return (
    <section className="dash-card dash-progress">
      <h2>{d.inProgress}</h2>
      {error && <p className="form-error">{d.cardError}</p>}
      {!error && cards.length + active.length + epics.length === 0 && (
        <p className="muted">{works && (features || !flow) ? d.nothingInProgress : t.common.loading}</p>
      )}
      <div className="dash-progress-lists">
        {list(d.inDevelopment, cards, '#/kanban', feature)}
        {list(d.activeWorks, active, '#/activity', (w) => (
          <a className="dash-link" href="#/activity">{`${w.id} ${w.title}`}</a>
        ))}
        {list(d.openEpics, epics, '#/kanban', (e) => {
          const all = kids.get(e.id) ?? []
          const done = all.filter((k) => k.state === 'implemented' || k.state === 'done').length
          return (
            <>
              {feature(e)}
              <progress max={all.length} value={done} aria-label={e.title} />
              <span className="dash-num">{`${done}/${all.length}`}</span>
            </>
          )
        })}
      </div>
    </section>
  )
}

// Footer: the reading numbers that are no chart, each with its screen.
function Footer({ days }: { days: number }) {
  const { t, lang } = useT()
  const d = t.dashboard.footer
  const savings = useLiveLoad(fetchSavings)
  const usage = useLiveLoad(() => fetchUsage(days), [days])
  const u = usage.data
  const pct = (v: number) => `${v.toLocaleString(lang, { maximumFractionDigits: 1 })}%`
  const num = (v: number | undefined) => (v === undefined ? '—' : v.toLocaleString(lang))
  const created = u ? Object.values(u.knowledge.created).reduce((a, c) => a + c.agent + c.human, 0) : undefined
  const items: [string, string][] = [
    ['#/stats', d.savings(savings.data ? pct(savings.data.saved_pct) : '—')],
    ['#/usage', d.searches(num(u ? (u.queries.by_actor.agent ?? 0) : undefined))],
    // no agent call, no rate (F-0591)
    ['#/usage', d.errorRate(u && u.calls.by_actor.agent > 0 ? pct(Math.round(u.calls.agent_error_rate * 100)) : '—')],
    ['#/usage', d.knowledge(num(created))],
  ]
  return (
    <ul className="dash-footer" aria-label={d.name}>
      {items.map(([href, text], i) => (
        <li key={i}>
          <a href={href}>{text}</a>
        </li>
      ))}
    </ul>
  )
}

export default function Dashboard({ hash = window.location.hash }: { hash?: string }) {
  const { t } = useT()
  const d = t.dashboard
  // features.enabled = false (F-0589): no card flow, so no gates, no light-mode
  // notice and no card anywhere.
  const { projects, activePid } = useProjects()
  const flow = projects.find((p) => p.pid === activePid)?.features !== false
  const asked = Number(new URLSearchParams(hash.split('?')[1]).get('days'))
  const days = PERIODS.includes(asked) ? asked : 28
  const state = useLiveLoad(fetchState)
  const lint = useLiveLoad(fetchLint)
  const work = useLiveLoad(fetchWork)
  const events = useLiveLoad(fetchEvents)
  const summary = useSummary(days)
  const features = state.data?.features
  return (
    <main className="page dash">
      <div className="dash-head">
        <h1>{d.title}</h1>
        <p className="counts">{summary.data && !hasPrevious(summary.data) ? d.period.alone(days) : d.period.compared(days)}</p>
        <nav className="dash-period" aria-label={d.period.name}>
          {PERIODS.map((n) => (
            <a key={n} href={`#/?days=${n}`} aria-current={n === days ? 'true' : undefined}>
              {d.period.days(n)}
            </a>
          ))}
        </nav>
      </div>
      <FirstStepsBlock steps={state.data?.first_steps} knowledge={state.data?.knowledge} />
      <LocalBackendNotice path={state.data?.local_backend} />
      <SetAsideWrites items={state.data?.set_aside_writes} onDone={state.reload} />
      {flow && <LightModeNotice gauntlet={state.data?.gauntlet} />}
      {(state.error || lint.error) && !(features && lint.data) && <p className="form-error">{d.cardError}</p>}
      <Attention flow={flow} features={features} findings={lint.data} failed={!!(state.error || lint.error || (!flow && summary.error))} summary={summary} />
      <HeatmapCard data={events.data} error={events.error} />
      {summary.data ? (
        <>
          <DashboardIndicators rep={summary.data} />
          <DashboardGraphs rep={summary.data} />
        </>
      ) : summary.error ? (
        <p className="form-error">{d.summaryFailed}</p>
      ) : (
        <p className="status dash-pending">{t.common.loading}</p>
      )}
      <DashboardDream dream={summary.data?.dream} />
      <DashboardNotes history={summary.data?.notes_history} since={summary.data?.since} until={summary.data?.until} minSample={summary.data?.min_sample} />
      <InProgress flow={flow} features={features} works={work.data} error={(!!work.error && !work.data) || (flow && !!state.error && !features)} />
      <Footer days={days} />
    </main>
  )
}
