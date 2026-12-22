import { useEffect, useState, type ReactNode } from 'react'
import {
  fetchState,
  fetchLint,
  fetchSavings,
  fetchFlowStats,
  fetchWork,
  fetchEvents,
  fetchUsage,
  type Feature,
  type FeatureState,
  type Stats,
  type FlowMetrics,
  type Work,
  type LifecycleEvent,
} from './api'
import { useLiveVersion, useProjects } from './live'
import { useT, type Messages } from './i18n'

// Dashboard (F-0132): a resposta de um olhar a "como está o projeto?".
// Cada card tem fetch/erro próprios — um endpoint falhando não derruba a
// página — e todos re-buscam pelo live refresh existente.

const STATE_ORDER: FeatureState[] = [
  'candidate',
  'approved',
  'in_development',
  'implemented',
  'done',
  'rejected',
  'superseded',
]

// useCard encapsula o padrão fetch+live+erro de um card independente.
function useCard<T>(load: () => Promise<T>): { data: T | null; error: string | null } {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<string | null>(null)
  const version = useLiveVersion()
  useEffect(() => {
    load()
      .then((d) => {
        setData(d)
        setError(null)
      })
      .catch((e: unknown) => setError(e instanceof Error ? e.message : String(e)))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [version])
  return { data, error }
}

function Card({
  title,
  href,
  error,
  className,
  children,
}: {
  title: string
  href: string
  error: string | null
  className?: string
  children: ReactNode
}) {
  const { t } = useT()
  return (
    <section className={className ? `dash-card ${className}` : 'dash-card'}>
      <h2>
        <a href={href}>{title}</a>
      </h2>
      {error ? <p className="form-error">{t.dashboard.cardError}</p> : children}
    </section>
  )
}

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

function LocalBackendBand() {
  const { data } = useCard(fetchState)
  return <LocalBackendNotice path={data?.local_backend} />
}

// AttentionBand (F-0233): a única coisa nesta tela que a CLI não faz sozinha.
// Fica fora do .dash-grid de propósito — é uma linha de razão, não um nono card.
function AttentionBand() {
  const { t } = useT()
  const state = useCard(fetchState)
  const lint = useCard(fetchLint)

  // Enquanto qualquer um dos dois não respondeu, não afirmamos "nada aguarda":
  // uma faixa vazia por falta de dado mentiria sobre o estado do projeto.
  if (!state.data || !lint.data) return null

  const { approve, accept, lint: debts, total } = gateCounts(state.data.features, lint.data)

  return (
    <section className="dash-attention">
      <h2>{t.dashboard.attention}</h2>
      {total === 0 ? (
        <p className="dash-attention-clear">{t.dashboard.attentionClear}</p>
      ) : (
        <ul className="dash-attention-list">
          {approve > 0 && (
            <li>
              <a href="#/backlog">
                <span className="chip chip-candidate">{t.state.candidate}</span>
                <span className="dash-attention-label">{t.dashboard.attentionApprove(approve)}</span>
              </a>
            </li>
          )}
          {accept > 0 && (
            <li>
              <a href="#/kanban">
                <span className="chip chip-implemented">{t.state.implemented}</span>
                <span className="dash-attention-label">{t.dashboard.attentionAccept(accept)}</span>
              </a>
            </li>
          )}
          {debts > 0 && (
            <li>
              <a href="#/lint">
                <span className="chip chip-lint">{t.dashboard.attentionLintChip}</span>
                <span className="dash-attention-label">{t.dashboard.attentionLint(debts)}</span>
              </a>
            </li>
          )}
        </ul>
      )}
    </section>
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

function FirstStepsBand() {
  const { data } = useCard(fetchState)
  return <FirstStepsBlock steps={data?.first_steps} knowledge={data?.knowledge} />
}

export default function Dashboard() {
  const { t } = useT()
  // features.enabled = false (F-0589): sem fluxo de cards, a faixa de gates, o
  // aviso do modo leve e os cartões de feature não têm o que mostrar.
  const { projects, activePid } = useProjects()
  const flow = projects.find((p) => p.pid === activePid)?.features !== false
  return (
    <main className="page">
      <h1>{t.dashboard.title}</h1>
      <p className="counts">{t.dashboard.subtitle}</p>
      <FirstStepsBand />
      <LocalBackendBand />
      {flow && <LightModeBand />}
      {flow && <AttentionBand />}
      {/* Composição (F-0233): a faixa de gates lidera fora do grid — é o único
          trabalho que a CLI não faz por você. No grid, largura segue densidade:
          linha 1 = heatmap (F-0145, intocado); linha 2 = contadores 1/3 cada
          (F-0132, intocado); linha 3 = Épicos, o card mais denso, em largura
          total; linha 4 = Atividade + Eventos, duas listas equivalentes ao
          meio; linha 5 = Flow Metrics como faixa rasa de números, não card. */}
      <div className="dash-grid">
        <HeatmapCard />
        {flow && <RosterCard />}
        <LintCard />
        <SavingsCard />
        {/* 6 colunas: sem o fluxo ele fecha a linha de Lint e Acervo; com o
            fluxo essa linha já tem Features, então ele ganha a linha inteira. */}
        <UsageCard className={flow ? 'dash-span-full' : 'dash-span-2'} />
        {flow && <EpicsCard />}
        <ActivityCard />
        <EventsCard />
        {flow && <FlowStatsCard />}
      </div>
    </main>
  )
}

// UsageCard (F-0590): os últimos 7 dias de uso da base pelos agentes, em
// qualquer projeto — com o fluxo de features ligado ou desligado (E-0010).
const usageWeek = () => fetchUsage(7)

function UsageCard({ className }: { className: string }) {
  const { t } = useT()
  const { data, error } = useCard(usageWeek)
  const created = data ? Object.values(data.knowledge.created).reduce((a, c) => a + c.agent + c.human, 0) : 0
  // F-0591 crit. 10: sem chamada de agente na semana não há taxa a mostrar.
  const calls = data?.calls
  const errorRate = calls && calls.by_actor.agent > 0 ? `${Math.round(calls.agent_error_rate * 100)}%` : '—'
  const rows: [string, number | string][] = [
    [t.dashboard.usageKnowledge, created],
    [t.dashboard.usageQueries, data?.queries.total ?? 0],
    [t.dashboard.usageNoResult, data?.queries.no_result ?? 0],
    [t.dashboard.usageErrors, errorRate],
    [t.dashboard.usageFindings, calls && calls.by_actor.agent > 0 ? calls.agent_findings : '—'],
  ]
  return (
    <Card title={t.dashboard.usage} href="#/usage" error={error} className={className}>
      {data && (
        <ul className="dash-list">
          {rows.map(([label, n]) => (
            <li key={label}>
              <span>{label}</span>
              <span className="dash-num">{n}</span>
            </li>
          ))}
        </ul>
      )}
      <p className="dash-foot">{t.dashboard.usageFoot}</p>
    </Card>
  )
}

function LightModeBand() {
  const { data } = useCard(fetchState)
  return <LightModeNotice gauntlet={data?.gauntlet} />
}

// HeatmapCard (F-0145): contribution graph diário dos eventos de lifecycle —
// 52 semanas em colunas (domingo→sábado), intensidade em 4 quartis do pico.
function HeatmapCard() {
  const { t, lang } = useT()
  const { data, error } = useCard<LifecycleEvent[]>(fetchEvents)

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
    <Card title={t.dashboard.heatmap} href="#/history" error={error} className="dash-span-full">
      <div className="heatmap">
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
      <p className="dash-foot">{t.dashboard.heatmapFoot(total)}</p>
    </Card>
  )
}

function RosterCard() {
  const { t } = useT()
  const { data, error } = useCard(fetchState)
  const features = data?.features ?? []
  const counts = new Map<FeatureState, number>()
  for (const f of features) counts.set(f.state, (counts.get(f.state) ?? 0) + 1)
  return (
    <Card title={t.dashboard.roster} href="#/kanban" error={error} className="dash-span-2">
      <ul className="dash-list">
        {STATE_ORDER.filter((s) => (counts.get(s) ?? 0) > 0).map((s) => (
          <li key={s}>
            <span className={`chip chip-${s}`}>{t.state[s]}</span>
            <span className="dash-num">{counts.get(s)}</span>
          </li>
        ))}
      </ul>
      <p className="dash-foot">{t.dashboard.totalFeatures(features.length)}</p>
    </Card>
  )
}

function EpicsCard() {
  const { t } = useT()
  const { data, error } = useCard(fetchState)
  const features = data?.features ?? []
  const byParent = new Map<string, Feature[]>()
  for (const f of features) {
    if (!f.parent) continue
    byParent.set(f.parent, [...(byParent.get(f.parent) ?? []), f])
  }
  const epics = features.filter((f) => byParent.has(f.id))
  return (
    <Card title={t.dashboard.epics} href="#/kanban" error={error} className="dash-span-full">
      {epics.length === 0 && <p className="muted">{t.dashboard.noEpics}</p>}
      <ul className="dash-list">
        {epics.slice(0, 6).map((e) => {
          const kids = byParent.get(e.id) ?? []
          const concluded = kids.filter(
            (k) => k.state === 'implemented' || k.state === 'done',
          ).length
          return (
            <li key={e.id}>
              <a className="dash-link" href={`#/f/${encodeURIComponent(e.id)}`}>
                {e.title}
              </a>
              <span className="dash-num">
                {concluded}/{kids.length}
              </span>
            </li>
          )
        })}
      </ul>
      {epics.length > 0 && (
        <p className="dash-foot">{t.dashboard.epicsFoot(Math.min(6, epics.length), epics.length)}</p>
      )}
    </Card>
  )
}

function LintCard() {
  const { t } = useT()
  const { data, error } = useCard(fetchLint)
  const findings = data ?? []
  const byRule = new Map<string, number>()
  for (const f of findings) byRule.set(f.rule, (byRule.get(f.rule) ?? 0) + 1)
  return (
    <Card title={t.dashboard.lint} href="#/lint" error={error} className="dash-span-2">
      {findings.length === 0 ? (
        <p className="dash-ok">{t.dashboard.lintClean}</p>
      ) : (
        <ul className="dash-list">
          {[...byRule.entries()].sort((a, b) => b[1] - a[1]).map(([rule, n]) => (
            <li key={rule}>
              <span className="badge">{rule}</span>
              <span className="dash-num">{n}</span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}

function SavingsCard() {
  const { t, lang } = useT()
  const { data, error } = useCard<Stats>(fetchSavings)
  return (
    <Card title={t.dashboard.savings} href="#/stats" error={error} className="dash-span-2">
      {data && (
        <>
          <p className="dash-big">
            {data.saved_pct.toLocaleString(lang, { maximumFractionDigits: 1 })}%
          </p>
          <p className="dash-foot">
            {t.dashboard.savingsFoot(
              Math.round(data.saved_tokens_est / 1000),
            )}
          </p>
        </>
      )}
    </Card>
  )
}

// fmtDays converts a Go time.Duration (nanoseconds) to a rounded-days label.
function fmtDays(ns: number, lang: string): string {
  const days = ns / (24 * 60 * 60 * 1e9)
  return `${days.toLocaleString(lang, { maximumFractionDigits: 1 })}d`
}

function FlowStatsCard() {
  const { t, lang } = useT()
  const { data, error } = useCard<FlowMetrics>(fetchFlowStats)
  const throughputValues = Object.values(data?.ThroughputByMonth ?? {})
  const avgThroughput = throughputValues.length
    ? throughputValues.reduce((a, b) => a + b, 0) / throughputValues.length
    : 0
  return (
    <Card
      title={t.dashboard.flowStats}
      href="#/history"
      error={error}
      className="dash-span-full dash-band"
    >
      {data && (
        (data.Features?.length ?? 0) === 0 ? (
          <p className="muted">{t.dashboard.flowStatsEmpty}</p>
        ) : (
          // Três indicadores de igual peso: um número gigante para um deles
          // implicaria uma hierarquia que os dados não têm (F-0233).
          <dl className="dash-stats">
            <div>
              <dt>{t.dashboard.flowLead}</dt>
              <dd>{fmtDays(data.LeadMedian, lang)}</dd>
            </div>
            <div>
              <dt>{t.dashboard.flowCycle}</dt>
              <dd>{fmtDays(data.CycleMedian, lang)}</dd>
            </div>
            <div>
              <dt>{t.dashboard.flowThroughput}</dt>
              <dd>{(Math.round(avgThroughput * 10) / 10).toLocaleString(lang)}</dd>
            </div>
          </dl>
        )
      )}
    </Card>
  )
}

function ActivityCard() {
  const { t } = useT()
  const { data, error } = useCard<Work[]>(fetchWork)
  const active = (data ?? []).filter((w) => w.state === 'active')
  return (
    <Card title={t.dashboard.activity} href="#/activity" error={error} className="dash-span-half">
      {active.length === 0 ? (
        <p className="muted">{t.activity.emptyActive}</p>
      ) : (
        <ul className="dash-list">
          {active.slice(0, 5).map((w) => (
            <li key={w.id}>
              <span className="card-id">{w.id}</span>
              <span className="dash-work-title">{w.title}</span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}

function EventsCard() {
  const { t, lang } = useT()
  const { data, error } = useCard<LifecycleEvent[]>(fetchEvents)
  // O endpoint já devolve newest-first (handleEvents inverte a ordem do log).
  const recent = (data ?? []).slice(0, 5)
  return (
    <Card title={t.dashboard.events} href="#/history" error={error} className="dash-span-half">
      {recent.length === 0 && <p className="muted">{t.dashboard.noEvents}</p>}
      <ul className="dash-list">
        {recent.map((ev, i) => (
          <li key={i}>
            <span className="card-id">{ev.entity_id}</span>
            <span className="dash-event-type">{ev.type}</span>
            <span className="dash-num muted">
              {new Date(ev.at).toLocaleDateString(lang)}
            </span>
          </li>
        ))}
      </ul>
    </Card>
  )
}

