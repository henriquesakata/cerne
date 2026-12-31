import { useLayoutEffect, useRef, type ReactElement, type ReactNode } from 'react'
import type { DashboardBase, DashboardCards, DashboardChange, DashboardColumn, DashboardIndicator, DashboardReport } from './api'
import { WeekColumns, type Column } from './CostCharts'
import { fmtShare, fmtSpan, fmtTok } from './costFormat'
import { isoWeek, roleSeg } from './costStats'
import { useT } from './i18n'
import { ProcessSeries } from './ProcessPanel'
import { Bars, useDay, type Bar } from './UsageCharts'
import { weekChange } from './weekChange'
import { running, useSaid } from './weekSaid'

// The dashboard's indicators and charts (F-0708), from the one summary of
// GET /api/dashboard. Every value is also text; a block with too little data is
// not drawn.

const DAY_MS = 24 * 60 * 60 * 1000
const FULL = 1100
const SMALL = 'dash-third' // three to a line; the last line fills its width
const HALF = 540

export const DASH_ROLES = ['builder', 'review', 'main', 'other'] as const
// The colours of the costs screen; "review" (critic and judge) takes the
// judge's, the one that reads apart from both of its neighbours.
export const DASH_SEG: Record<string, string> = {
  builder: roleSeg('builder'),
  review: roleSeg('judge'),
  main: roleSeg('main'),
  other: roleSeg('other'),
}
// A type or a kind keeps its colour whatever its rank.
const TYPES = ['feature', 'bug', 'epic', 'task']
const KINDS = ['note', 'reference', 'decision', 'runbook', 'research']
const segOf = (keys: string[]) => (key: string) => `costs-seg-${keys.indexOf(key) + 1}`

// The indicators that are a median or a share: a side under the minimum sample
// says nothing. Of them, those that are worse when they rise wear the alert.
const SAMPLED = ['cost_median', 'lead_median_seconds', 'defeat_share', 'search_read_share']
const WORSE_UP = ['cost_median', 'lead_median_seconds', 'defeat_share']
const SHARES = ['defeat_share', 'search_read_share']

const FLOW_KEYS = ['deliveries', 'spend', 'cost_median', 'lead_median_seconds', 'defeat_share']
const BASE_KEYS = ['new_knowledge', 'searches', 'search_read_share', 'works_closed', 'work_spend']

// hasPrevious: whether any number has an earlier period beside it. With none the
// page says so once, by its title, and not on every number.
export const hasPrevious = (rep: DashboardReport) => Object.values(rep.indicators).some((i) => i.previous !== null)

export function DashboardIndicators({ rep }: { rep: DashboardReport }) {
  const { t, lang } = useT()
  const d = t.dashboard.kpi
  const num = (v: number) => v.toLocaleString(lang, { maximumFractionDigits: 0 })
  const format = (key: string, v: number) =>
    SHARES.includes(key)
      ? `${num(Math.round(v * 100))}%`
      : key === 'lead_median_seconds'
        ? fmtSpan(v, lang)
        : key === 'spend' || key === 'cost_median' || key === 'work_spend'
          ? fmtTok(v, lang)
          : num(v)
  const change = (key: string, i: DashboardIndicator): { text: string; worse: boolean } => {
    // no period before, or (the works' spend) no measure of it
    if (i.previous_n === null || (key === 'work_spend' && i.previous === null)) return { text: d.noPrevious, worse: false }
    if (i.value === null || i.previous === null || (SAMPLED.includes(key) && Math.min(i.n, i.previous_n) < rep.min_sample))
      return { text: rep.cards ? d.fewCards : d.fewSearches, worse: false }
    const before = (key === 'new_knowledge' ? d.beforeNew : d.before)(format(key, i.previous))
    const share = SHARES.includes(key)
    // nothing to take a percentage of
    if (!share && i.previous === 0) return { text: i.value === 0 ? d.steady : before, worse: false }
    const diff = Math.round(share ? (i.value - i.previous) * 100 : (i.value / i.previous - 1) * 100)
    const signed = `${diff > 0 ? '+' : '−'}${num(Math.abs(diff))}${share ? ` ${d.points}` : '%'}`
    return { text: `${diff === 0 ? d.steady : signed} · ${before}`, worse: diff > 0 && WORSE_UP.includes(key) }
  }
  const sub = (key: string, i: DashboardIndicator) => {
    if (key === 'spend') return d.cardsWithCost(i.n)
    if (key === 'work_spend') return d.worksWithCost(i.n)
    if (key === 'new_knowledge') return d.newInPeriod(i.value ?? 0)
    if (key === 'search_read_share' && i.value !== null) return d.readOfSearches(Math.round(i.value * i.n), i.n)
    return null
  }
  return (
    <ul className="dash-kpis" aria-label={d.name}>
      {(rep.cards ? FLOW_KEYS : BASE_KEYS).map((key) => {
        const i = rep.indicators[key]
        if (!i) return null
        // the base's size leads; what it compares is what entered it
        const shown = key === 'new_knowledge' ? (rep.base?.live_total ?? 0) : i.value
        const c = change(key, i)
        const note = sub(key, i)
        return (
          <li key={key}>
            <strong>{shown === null ? '—' : format(key, shown)}</strong>
            <span className="dash-kpi-label">{d.labels[key]}</span>
            {note && <span className="dash-kpi-sub">{note}</span>}
            {hasPrevious(rep) && (
              <span className={c.worse ? 'dash-kpi-delta worse' : 'dash-kpi-delta'}>
                {c.text}
                {c.worse && <span className="sr-only"> ({d.worse})</span>}
              </span>
            )}
          </li>
        )
      })}
    </ul>
  )
}

type BlockProps = { title: string; href: string; said?: ReactNode; saidLast?: boolean; note?: string; span: string; children: ReactNode }

function Block({ title, href, said, saidLast, note, span, children }: BlockProps) {
  const sentence = said && <p className="dash-said">{said}</p>
  return (
    <section className={`dash-card ${span}`}>
      <h2>
        <a href={href}>{title}</a>
      </h2>
      {!saidLast && sentence}
      {note && <p className="muted dash-note">{note}</p>}
      {saidLast && sentence}
      {children}
    </section>
  )
}

// drawable is the one rule of a column chart: two columns with a value.
const drawable = (cols: { total: number }[]) => cols.filter((c) => c.total > 0).length >= 2

// useTotalSaid is the sentence of a chart of weekly totals; none when its
// columns are days.
function useTotalSaid(rep: DashboardReport) {
  const say = useSaid()
  return (cols: DashboardColumn[], value: (v: number) => string, before: (v: number) => string) => {
    if (rep.bucket === 'day') return undefined
    const weeks = cols.map((c) => {
      const start = Date.parse(`${c.start}T00:00:00Z`)
      return { label: isoWeek(start).slice(5), value: c.total, running: running(start, rep.until) }
    })
    return say(weekChange(weeks, { type: 'total' }), value, before)
  }
}

// useColumns draws the report's columns with WeekColumns.
function useColumns(rep: DashboardReport) {
  const { t, lang } = useT()
  const short = useDay()
  const d = t.dashboard.charts
  return function draw(
    title: string,
    cols: (DashboardColumn & { empty?: boolean })[],
    {
      parts = [],
      name = (p: string) => p,
      seg = () => '',
      whole,
      width = HALF,
      format,
      marks = [],
      shares = false,
    }: {
      parts?: readonly string[]
      name?: (part: string) => string
      seg?: (part: string) => string
      whole?: string // one series: no parts, this colour
      width?: number
      format?: (v: number) => string
      marks?: { id: string; at: string }[]
      shares?: boolean // each week's share: weeks even where the rest is in days, and nothing to add up
    },
  ) {
    const byDay = rep.bucket === 'day' && !shares
    const columns: Column[] = cols.map((c) => {
      const start = Date.parse(`${c.start}T00:00:00Z`)
      return { week: byDay ? c.start : isoWeek(start), start, total: c.total, byRole: whole ? {} : c.parts, empty: c.empty }
    })
    const total = columns.reduce((a, c) => a + c.total, 0)
    return (
      <WeekColumns
        weeks={columns}
        total={total}
        since={cols[0].start}
        until={rep.until}
        // the report's last day is the running one; no clock of this machine
        now={Date.parse(`${rep.until}T12:00:00Z`)}
        span={byDay ? DAY_MS : 7 * DAY_MS}
        labelOf={byDay ? (c) => short(c.week) : undefined}
        order={(a, b) => parts.indexOf(a) - parts.indexOf(b)}
        name={name}
        seg={seg}
        whole={whole}
        width={width}
        format={format}
        marks={marks}
        emptyText={d.noDelivery}
        label={(n) => [d.columnsLabel(title, n, byDay), ...(shares ? [] : [`total ${fmtTok(total, lang)}`]), ...marks.map((m) => m.id)].join(', ')}
        partsName={d.legend(title)}
        weeksName={d.values(title)}
      />
    )
  }
}

export function DashboardGraphs({ rep }: { rep: DashboardReport }) {
  const { t } = useT()
  const cards = useCardBlocks(rep)
  const base = useBaseBlocks(rep)
  // a narrow screen shows part of a drawing: the latest weeks, not the oldest
  const box = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    for (const el of box.current?.querySelectorAll('.dash-process-scroll') ?? []) el.scrollLeft = el.scrollWidth
  }, [rep.days])
  const blocks = (rep.cards ? cards(rep.cards) : rep.base ? base(rep.base) : []).filter((b): b is ReactElement<{ span: string }> => !!b)
  const small = blocks.filter((b) => b.props.span === SMALL)
  if (blocks.length === 0) return <p className="muted dash-empty">{rep.cards ? t.dashboard.charts.emptyCards : t.dashboard.charts.emptyBase}</p>
  return (
    <div className="dash-process dash-charts" ref={box}>
      {rep.cards?.old_sum && <p className="muted">{t.dashboard.charts.oldNote}</p>}
      <div className="dash-grid">{blocks.filter((b) => b.props.span !== SMALL)}</div>
      {small.length > 0 && <div className="dash-small">{small}</div>}
    </div>
  )
}

function useCardBlocks(rep: DashboardReport) {
  const { t, lang } = useT()
  const d = t.dashboard.charts
  const draw = useColumns(rep)
  const day = (iso: string) => new Date(iso).toLocaleDateString(lang, { timeZone: 'UTC' })
  const flowSaid = useFlowSaid(rep)
  // The sentence of a change, from the panel's own verdict: never a second one.
  const effect = (c: DashboardChange) => said(c) + (c.verdict === 'melhorou' && !c.guarded ? `; ${d.unguarded}` : '')
  const said = (c: DashboardChange) => {
    const moved = () => {
      if (c.before === null || c.after === null || c.before === 0) return d.cannotTell
      const ratio = c.after / c.before
      return (ratio < 1 ? d.costFell : d.costRose)(Math.round(Math.abs(ratio - 1) * 100))
    }
    switch (c.code) {
      case 'cost':
        return moved()
      case 'cost_and_quality_worse':
        return `${moved()}; ${d.qualityWorse}`
      case 'quality_guard':
      case 'quality_worse_cost_flat':
        return d.qualityWorse
      case 'quality_better_cost_flat':
        return d.qualityBetter
      case 'window_cut':
        return d.windowCut
      default:
        return d.cannotTell
    }
  }
  return (c: DashboardCards) => {
    const weeks = c.cost_weeks
    const last = weeks[weeks.length - 1]
    // the note quotes a number to trust, when there is one
    const quoted = [...weeks].reverse().find((w) => w.n >= rep.min_sample) ?? last
    const said = flowSaid(c)
    const partial = (start: number) => running(start, rep.until)
    // the weeks of the other charts, to the running one; one with no delivery is empty
    const rework: (DashboardColumn & { empty?: boolean })[] = []
    const byStart = new Map(c.rework_weeks.map((w) => [Date.parse(w.start), w]))
    const firsts = [...byStart.keys(), ...(rep.bucket === 'week' && c.delivered.length > 0 ? [Date.parse(c.delivered[0].start)] : [])]
    for (let at = Math.min(...firsts); at <= Date.parse(rep.until); at += 7 * DAY_MS) {
      const w = byStart.get(at)
      rework.push({ start: new Date(at).toISOString().slice(0, 10), total: w ? Math.round(w.share * 100) : 0, parts: {}, empty: !w })
    }
    const spent = c.models.reduce((a, m) => a + m.weighted, 0)
    const models: Bar[] = c.models.map((m) => ({
      key: m.model,
      label: m.model === 'unknown' ? t.costs.unknownValue : m.model,
      title: m.model,
      value: m.weighted,
      text: `${fmtShare(m.weighted / spent)} · ${fmtTok(m.weighted, lang)}`,
    }))
    const top: Bar[] = c.top_cards.map((f) => ({
      key: f.id,
      label: <a href={`#/costs/${encodeURIComponent(f.id)}`}>{`${f.id} ${f.title}`}</a>,
      title: f.title,
      value: f.weighted,
      text: fmtTok(f.weighted, lang),
    }))
    return [
      weeks.length >= 2 && (
        <Block
          key="evolution"
          title={d.evolution}
          href="#/costs"
          span="dash-span-full"
          said={said.cost}
          // with two weeks to compare, the sentence says what the note quoted;
          // without them the note stays ahead of the notice
          saidLast={!said.compared}
          note={said.compared ? d.evolutionSpan(day(weeks[0].start), day(last.start)) : d.evolutionNote(day(weeks[0].start), day(last.start), fmtTok(quoted.median, lang), quoted.week.slice(5), quoted.n, rep.min_sample)}
        >
          <div className="dash-process-scroll">
            <ProcessSeries
              report={{ weeks, markers: c.changes }}
              minSample={rep.min_sample}
              width={FULL}
              format={(v) => fmtTok(v, lang)}
              partial={partial}
            />
          </div>
          <ul className="sr-only">
            {weeks.map((w) => (
              <li key={w.week}>{t.dashboard.processWeek(partial(Date.parse(w.start)) ? `${w.week} (${t.costs.charts.partial})` : w.week, fmtTok(w.median, lang), w.n, w.n < rep.min_sample)}</li>
            ))}
          </ul>
          {c.changes.length > 0 && (
            <ul className="dash-changes">
              {c.changes
                .slice(-3)
                .reverse()
                .map((m) => (
                  <li key={m.id}>
                    <a href={`#/costs?marker=${encodeURIComponent(m.id)}`}>{`${m.id} · ${m.title} · ${day(m.at)} · ${effect(m)}${m.old_sum ? ` · ${t.costs.oldSumShort}` : ''}`}</a>
                  </li>
                ))}
            </ul>
          )}
        </Block>
      ),
      drawable(c.delivered) && (
        <Block key="delivered" title={d.delivered} href="#/history" span="dash-span-half" said={said.delivered}>
          {draw(d.delivered, c.delivered, { parts: TYPES, name: (p) => d.types[p] ?? p, seg: segOf(TYPES) })}
        </Block>
      ),
      drawable(c.spend) && (
        <Block key="spend" title={d.spend} href="#/costs" span="dash-span-half" said={said.spend} note={[c.spend_old_sum ? d.spendOldNote : d.spendNote, c.unpriced && d.unpricedNote].filter(Boolean).join(' ')}>
          {draw(d.spend, c.spend, { parts: DASH_ROLES, name: (p) => d.roles[p] ?? p, seg: (p) => DASH_SEG[p] ?? 'costs-seg-unknown' })}
        </Block>
      ),
      c.rework_weeks.length >= 2 && rework.some((w) => w.total > 0) && (
        <Block key="rework" title={d.rework} href="#/costs" span={SMALL} said={said.rework} note={d.reworkNote}>
          {draw(d.rework, rework, { whole: 'costs-seg-1', width: 360, format: (v) => `${Math.round(v)}%`, shares: true })}
        </Block>
      ),
      models.length > 0 && (
        <Block key="models" title={d.models} href="#/costs" span={SMALL}>
          <Bars name={d.models} bars={models} />
        </Block>
      ),
      top.length > 0 && (
        <Block key="top" title={d.topCards} href="#/costs" span={SMALL}>
          <Bars name={d.topCards} bars={top} />
        </Block>
      ),
    ]
  }
}

// useFlowSaid is the sentences of the feature flow's charts (F-0817). The
// consumption and the rework are in weeks even on a project in days.
function useFlowSaid(rep: DashboardReport) {
  const { t, lang } = useT()
  const m = t.dashboard.change
  const say = useSaid()
  const total = useTotalSaid(rep)
  const num = (v: number) => v.toLocaleString(lang)
  const tok = (v: number) => fmtTok(v, lang)
  const pct = (v: number) => `${Math.round(v * 100)}%`
  return (c: DashboardCards) => {
    const perCard = { type: 'perCard', good: 'down', minSample: rep.min_sample } as const
    const at = (w: { week: string; start: string; n: number }) => ({ label: w.week.slice(5), n: w.n, running: running(Date.parse(w.start), rep.until) })
    const cost = weekChange(c.cost_weeks.map((w) => ({ ...at(w), value: w.median })), perCard)
    const rework = weekChange(c.rework_weeks.map((w) => ({ ...at(w), value: w.share })), { ...perCard, points: true })
    return {
      compared: !cost.why,
      cost: say(cost, (v) => m.perCard(tok(v)), tok),
      delivered: total(c.delivered, (v) => m.deliveries(num(v), v), num),
      spend: total(c.spend, tok, tok),
      rework: say(rework, (v) => m.rework(pct(v)), pct, { points: true }),
    }
  }
}

function useBaseBlocks(rep: DashboardReport) {
  const { t, lang } = useT()
  const d = t.dashboard.charts
  const draw = useColumns(rep)
  const total = useTotalSaid(rep)
  const num = (v: number) => v.toLocaleString(lang, { maximumFractionDigits: 0 })
  const tok = (v: number) => fmtTok(v, lang)
  return (b: DashboardBase) => {
    const list = (key: string, title: string, href: string, bars: Bar[], note?: string) =>
      bars.length > 0 && (
        <Block key={key} title={title} href={href} span={SMALL} note={note}>
          <Bars name={title} bars={bars} />
        </Block>
      )
    const kinds: Bar[] = b.kinds.map((k) => ({ key: k.kind, label: d.kinds[k.kind] ?? k.kind, value: k.n, text: num(k.n), seg: segOf(KINDS)(k.kind) }))
    const themes: Bar[] = b.themes.map((th) => ({
      key: th.component,
      label: <a href={`#/search/${encodeURIComponent(th.component)}`}>{th.component}</a>,
      title: th.component,
      value: th.n,
      part: th.new,
      text: d.themeValue(th.n, th.new),
    }))
    const s = b.searches
    const outcomes: Bar[] = s
      ? (['read', 'unread', 'no_result'] as const).map((k) => ({ key: k, label: d.outcomes[k], value: s[k], text: `${num(s[k])} · ${fmtShare(s[k] / s.total)}` }))
      : []
    const skills: Bar[] = b.skills.map((k) => ({ key: k.name, label: k.name, title: k.name, value: k.calls, text: num(k.calls) }))
    return [
      drawable(b.created) && (
        <Block key="created" title={d.created} href="#/history" span="dash-span-half" said={total(b.created, (v) => t.dashboard.change.created(num(v), v), num)}>
          {draw(d.created, b.created, { parts: KINDS, name: (p) => d.kinds[p] ?? p, seg: segOf(KINDS) })}
        </Block>
      ),
      drawable(b.closed_works) && (
        <Block key="closed" title={d.closed} href="#/activity" span="dash-span-half" said={total(b.closed_works, (v) => t.dashboard.change.works(num(v), v), num)}>
          {draw(d.closed, b.closed_works, { whole: 'costs-seg-1' })}
        </Block>
      ),
      themes.length > 0 && (
        <Block key="themes" title={d.themes} href="#/search" span="dash-span-half" note={d.themesNote}>
          <Bars name={d.themes} bars={themes} />
        </Block>
      ),
      kinds.length > 0 && (
        <Block key="kinds" title={d.live} href="#/stats" span="dash-span-half">
          <Bars name={d.live} bars={kinds} />
        </Block>
      ),
      list(
        'runbooks',
        d.runbooks,
        '#/runbooks',
        b.runbooks.map((r) => ({
          key: r.id,
          label: <a href={`#/rb/${encodeURIComponent(r.id)}`}>{`${r.id} ${r.title}`}</a>,
          title: r.title,
          value: r.runs,
          part: r.deviated,
          text: d.runbookValue(r.runs, r.deviated),
        })),
      ),
      list(
        'gaps',
        d.gaps,
        '#/usage',
        b.gaps.map((g) => ({
          key: g.query,
          label: <a href={`#/search/${encodeURIComponent(g.query)}`}>{g.query}</a>,
          title: g.query,
          value: g.count,
          text: num(g.count),
        })),
      ),
      list('searches', d.searches, '#/usage', outcomes, s && s.no_session + s.pending > 0 ? d.unmeasured(s.no_session + s.pending) : undefined),
      list(
        'notes',
        d.notes,
        '#/notes',
        b.notes.map((n) => ({
          key: n.id,
          label: <a href={`#/n/${encodeURIComponent(n.id)}`}>{`${n.id} ${n.title}`}</a>,
          title: n.title,
          value: n.count,
          part: b.use_since ? n.used : 0,
          text: b.use_since ? d.noteValue(n.count, n.used) : num(n.count),
        })),
      ),
      drawable(b.work_spend) && (
        <Block key="workspend" title={d.workSpend} href="#/costs?view=work" span={SMALL} said={total(b.work_spend, tok, tok)} note={[b.old_sum_works && t.costs.works.oldSum(b.old_sum_works), b.unpriced && d.unpricedNote].filter(Boolean).join(' ') || undefined}>
          {draw(d.workSpend, b.work_spend, { whole: 'costs-seg-1', width: 360, marks: b.changes })}
        </Block>
      ),
      list(
        'topworks',
        d.topWorks,
        '#/costs?view=work',
        b.top_works.map((w) => ({ key: w.id, label: `${w.id} ${w.title}`, title: w.title, value: w.weighted, text: fmtTok(w.weighted, lang) })),
      ),
      list(
        'agents',
        d.agents,
        '#/usage',
        b.agents.map((a) => ({ key: a.agent, label: a.agent, title: a.agent, value: a.calls, part: a.failed, text: d.agentValue(a.calls, a.failed) })),
      ),
      list('skills', d.skills, '#/usage', skills),
    ]
  }
}
