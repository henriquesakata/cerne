import { Fragment, useEffect, useId, useRef, useState } from 'react'
import {
  fetchCosts,
  fetchProcessPerf,
  type ProcessReport,
  type CostCounters,
  type CostFeature,
  type CostOption,
  type CostsReport,
  type CriticCut,
  type ProcessMarker,
} from './api'
import { ModelWeightList } from './ModelWeightList'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { ProcessChanges, ProcessSeriesBlock, ProcessSideCell, processReasonText, ReworkBlock, unguardedText } from './ProcessPanel'
import { useInstant, useT } from './i18n'
import { fmtBytes, fmtDur, fmtPct, fmtRate, fmtTok } from './costFormat'
import { instantMs, pageRows, Pager, sortRows, useSortPage } from './sortPage'
import WorkCostsBody from './WorkCosts'
import { agentSeconds, outliers, ROLE_ORDER, roleSeg, spend, topShare } from './costStats'
import { CardDots, CostBars, WeekSpend } from './CostCharts'
import { entityHref } from './entityRoute'
import Detail from './UsageDetail'
import { CostFlow } from './CostFlow'
import { RoleModels } from './RoleModels'

// Área Custos (F-0391): somente leitura. O servidor (GET /api/costs) já filtra
// e agrega — média, mediana, semanas, composição, cobertura — a partir dos
// carimbos `## Custo`; esta tela só traduz a hash em busca e desenha. Nenhum
// valor é calculado sem dado: o que falta aparece como desconhecido.

// Os parâmetros que a hash carrega, na ordem em que vão para a busca.
const KEYS = ['since', 'until', 'level', 'model', 'vendor', 'effort', 'view', 'sort', 'dir', 'page', 'marker', 'dream', 'role'] as const
type Key = (typeof KEYS)[number]
type Filter = Exclude<Key, 'since' | 'until' | 'view' | 'sort' | 'dir' | 'page' | 'marker' | 'dream' | 'role'>

export const COUNTERS = ['input', 'cache_creation', 'cache_read', 'output'] as const
// Segment colours are theme tokens (app.css, .costs-seg-N); "unknown" is not a
// role or a model, so it takes the neutral one wherever it falls (F-0424).
const SEG_COUNT = 7

function parseParams(hash: string): URLSearchParams {
  const raw = new URLSearchParams(hash.split('?')[1] ?? '')
  const out = new URLSearchParams()
  for (const k of KEYS) {
    const v = raw.get(k)
    const ok = k === 'view' ? v === 'work' : k === 'dir' ? v === 'asc' || v === 'desc' : k === 'page' ? /^\d+$/.test(v ?? '') && Number(v) > 1 : k === 'marker' ? /^D-\d+$/.test(v ?? '') : k === 'dream' ? v === '1' : true // F-0614/F-0616: closed value sets
    if (v && ok) out.set(k, v)
  }
  return out
}

// setParams writes a patch ('' deletes a key). Any change but the page itself
// sends the table back to page 1 (F-0616).
function setParams(params: URLSearchParams, patch: Partial<Record<Key, string>>) {
  const p = new URLSearchParams(params)
  if (!('page' in patch)) p.delete('page')
  for (const [k, v] of Object.entries(patch)) {
    if (v) p.set(k, v)
    else p.delete(k)
  }
  const q = parseParams(`?${p.toString()}`).toString()
  window.location.hash = `#/costs${q ? `?${q}` : ''}`
}
const setParam = (params: URLSearchParams, key: Key, value: string) => setParams(params, { [key]: value })

const fmtDelta = (a: number, b: number) => {
  if (a === 0) return '—'
  const d = Math.round(((b - a) / a) * 100)
  return `${d >= 0 ? '+' : '−'}${Math.abs(d)}%`
}

// Costs: duas abas, Features (a tela de sempre) e Trabalhos (F-0614), cada uma
// só com os seus dados. A aba vive na hash (`?view=work`); com o fluxo de
// features desligado (F-0589) só há trabalhos, sem seletor.
// features null: the project's flag is not known yet, so neither tab is drawn.
export default function Costs({ hash, features = true }: { hash: string; features?: boolean | null }) {
  const { t } = useT()
  const params = parseParams(hash)
  const works = features === false || params.get('view') === 'work'
  return (
    <main className="page costs dash-process">
      <h1>{t.costs.title}</h1>
      <p className="counts">{works ? (features === false ? t.costs.works.subtitleSolo : t.costs.works.subtitle) : t.costs.subtitle}</p>
      {features === true && <Tabs works={works} params={params} />}
      {features === null ? null : works ? <WorkCostsBody params={params} onPeriod={(k, v) => setParam(params, k, v)} onParams={(patch) => setParams(params, patch)} /> : <FeaturesTab params={params} />}
    </main>
  )
}

// Tabs troca de aba mantendo só o período: os filtros são da aba Features.
function Tabs({ works, params }: { works: boolean; params: URLSearchParams }) {
  const { t } = useT()
  const go = (view: boolean) => {
    const p = new URLSearchParams()
    for (const k of ['since', 'until'] as const) {
      const v = params.get(k)
      if (v) p.set(k, v)
    }
    if (view) p.set('view', 'work')
    const q = p.toString()
    window.location.hash = `#/costs${q ? `?${q}` : ''}`
  }
  return (
    <div role="tablist" aria-label={t.costs.tabs.label} className="tabs costs-tabs">
      {([false, true] as const).map((isWorks) => (
        <button
          key={String(isWorks)}
          type="button"
          role="tab"
          aria-selected={works === isWorks}
          className={works === isWorks ? 'tab active' : 'tab'}
          onClick={() => go(isWorks)}
        >
          {isWorks ? t.costs.tabs.works : t.costs.tabs.features}
        </button>
      ))}
    </div>
  )
}

function FeaturesTab({ params }: { params: URLSearchParams }) {
  const { t } = useT()
  // the server knows the filters only: sorting and paging happen here, with no refetch (F-0616)
  const q = new URLSearchParams(params)
  for (const k of ['sort', 'dir', 'page', 'marker', 'role']) q.delete(k)
  const query = q.toString()
  const load = useLiveLoad(() => fetchCosts(query), [query])
  const r = load.data
  return r === null ? (
    <LoadPending load={load} message={t.costs.loadError} />
  ) : (
    <>
      <LoadNotice load={load} />
      <CostsBody r={r} params={params} />
    </>
  )
}

function CostsBody({ r, params }: { r: CostsReport; params: URLSearchParams }) {
  const { t, lang } = useT()
  // a new object per click: the same line clicked again reopens and scrolls;
  // the hash can name one too (F-0708), from the dashboard
  const linked = params.get('marker')
  const [marker, setMarker] = useState<{ id: string } | null>(() => (linked ? { id: linked } : null))
  useEffect(() => {
    if (linked) setMarker({ id: linked })
  }, [linked])
  // the process panel is fetched on the first opening of its blocks, or for a
  // linked change the period does not hold
  const [wanted, setWanted] = useState(false)
  const inPeriod = r.markers.find((m) => m.id === marker?.id)
  const needPanel = wanted || (!!marker && !inPeriod)
  const process = useLiveLoad(() => (needPanel ? fetchProcessPerf() : Promise.resolve(null)), [needPanel])
  const open = inPeriod ?? process.data?.markers.find((m) => m.id === marker?.id)
  const panel = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (marker && open) panel.current?.scrollIntoView?.({ block: 'nearest' })
  }, [marker, open?.id])
  const pick = (id: string) => setMarker({ id })
  const context = (
    <div className="costs-context">
      <p>{t.costs.coverage(r.coverage.stamped, r.coverage.delivered, r.coverage.epics)}</p>
      {r.old_sum && <p className="muted">{t.costs.oldTotals}</p>}
      <ModelWeightList list={r.model_weights} />
    </div>
  )
  const changes = (r.coverage.stamped > 0 || open) && (
    <Detail title={t.costs.changes} count={r.markers.length} openOn={open ? marker : null}>
      <p className="muted">{t.costs.markersHelp}</p>
      {r.markers.length === 0 ? (
        <p className="muted">{t.costs.noMarkers}</p>
      ) : (
        <ul className="costs-markers">
          {r.markers.map((m) => (
            <li key={m.id}>
              <button type="button" className="filter" onClick={() => pick(m.id)}>
                {m.id} · {new Date(m.at).toLocaleDateString(lang, { timeZone: 'UTC' })} · {m.title}
              </button>
            </li>
          ))}
        </ul>
      )}
      <div ref={panel}>{open && <MarkerPanel m={open} r={r} onClose={() => setMarker(null)} />}</div>
      <p className="muted">
        {t.costs.howMarker} <code>cerne decision new "…" --facet process --component metric</code>
      </p>
    </Detail>
  )
  const history = <ProcessDetails data={process.data} failed={!!process.error} onOpen={() => setWanted(true)} />
  if (r.coverage.stamped === 0 || r.features.length === 0) {
    return (
      <>
        <Filters r={r} params={params} />
        {context}
        {r.coverage.stamped === 0 ? (
          <>
            <p className="muted">{t.costs.empty}</p>
            <p className="muted">
              {t.costs.howStamp} <code>cerne cost F-NNNN --stamp</code>
            </p>
          </>
        ) : (
          <>
            <p className="muted">{t.costs.noMatch}</p>
            {/* the filters hide the cards, never the period's own signal */}
            {(r.unstamped ?? []).length > 0 && <Look r={r} curve={{ cards: [], share: 0 }} />}
          </>
        )}
        {changes}
        {history}
      </>
    )
  }
  const curve = outliers(r.features, r.min_sample)
  return (
    <>
      <Filters r={r} params={params} />
      <Indicators r={r} />
      {context}
      {r.coverage.matched !== r.coverage.stamped && <p className="muted">{t.costs.matched(r.coverage.matched, r.coverage.stamped)}</p>}
      <Look r={r} curve={curve} />
      <div className="costs-analysis">
        <section>
          <h2>{t.costs.weekly}</h2>
          <Weekly r={r} onMarker={pick} />
        </section>
        <section className="costs-composition">
          <h2>{t.costs.composition}</h2>
          <Stacked
            entries={ordered(r.roles).map(([role, v]) => [role, t.costs.roles[role] ?? role, v])}
            label={t.costs.compositionLabel}
            listLabel={t.costs.composition}
            segOf={roleSeg}
          />
          {r.roles_old_sum && <p className="muted">{t.costs.oldSum}</p>}
          <p className="muted">
            {t.costs.rolesCoverage(
              r.features.filter((f) => f.by_role && Object.keys(f.by_role).length > 0).length,
              r.features.length,
            )}
          </p>
        </section>
      </div>
      <section>
        <h2>{t.costs.charts.dots}</h2>
        <CardDots features={r.features} outliers={new Set(curve.cards.map((f) => f.id))} since={r.since} until={r.until} />
      </section>
      <section>
        <h2>{t.costs.charts.spend}</h2>
        <WeekSpend features={r.features} since={r.since} until={r.until} />
        {r.roles_old_sum && <p className="muted">{t.costs.oldSum}</p>}
      </section>
      <CostBars features={r.features} />
      <CostFlow r={r} filtered={['model', 'vendor', 'effort'].some((k) => params.get(k))} />
      <RoleModels r={r} role={params.get('role')} level={params.get('level')} onRole={(role) => setParams(params, { role, page: params.get('page') ?? '' })} />
      <h2 className="usage-details-title">{t.costs.details}</h2>
      <Detail title={t.costs.table} count={r.features.length} openOn={params.has('sort') || params.has('page')}>
        <FeatureTable features={r.features} params={params} />
      </Detail>
      <CriticCuts r={r} />
      <PeriodTools r={r} />
      {changes}
      {history}
    </>
  )
}

// ProcessDetails: what the process panel holds beyond this tab's period — the
// whole series, every change and the rework — folded, fetched when opened
// (F-0708).
function ProcessDetails({ data, failed, onOpen }: { data: ProcessReport | null; failed: boolean; onOpen: () => void }) {
  const { t } = useT()
  const m = t.costs.process
  const blocks = [
    [m.series, data?.weeks.length, data && <ProcessSeriesBlock data={data} />],
    [m.changes, data?.markers.length, data && <ProcessChanges data={data} />],
    [m.rework, data?.rework.n, data && <ReworkBlock rework={data.rework} />],
  ] as const
  return (
    <>
      {blocks.map(([title, count, body]) => (
        <Detail key={title} title={title} count={count} onOpen={onOpen}>
          {body || (failed && <p className="form-error">{t.dashboard.cardError}</p>)}
        </Detail>
      ))}
    </>
  )
}

// Indicators: the four numbers of the period (F-0703), each with what it counts.
function Indicators({ r }: { r: CostsReport }) {
  const { t, lang } = useT()
  const top = topShare(r.features)
  const items: [string, string, string?][] = [
    [t.costs.spend, fmtTok(spend(r.features), lang), t.costs.cards(r.features.length)],
    [t.costs.median, fmtTok(r.median, lang), t.costs.meanOf(fmtTok(r.mean, lang))],
    [t.costs.topShare, top ? fmtPct(top.share) : '—', top ? t.costs.cards(top.n) : undefined],
    [t.costs.cacheMedian, fmtRate(r.cache_rate_median)],
  ]
  return (
    <dl className="costs-top" role="group" aria-label={t.costs.summary}>
      {items.map(([name, value, note]) => (
        <div key={name}>
          <dt>{name}</dt>
          <dd>{value}</dd>
          {note && <dd className="costs-top-note">{note}</dd>}
        </div>
      ))}
    </dl>
  )
}

// Look: one closed line per thing worth opening, with its count (F-0703). The
// deliveries with no cost have no card to filter, so they follow the period only.
function Look({ r, curve }: { r: CostsReport; curve: ReturnType<typeof outliers> }) {
  const { t, lang } = useT()
  const m = t.costs.look
  const unstamped = r.unstamped ?? [] // absent on an older server
  return (
    <section className="usage-next costs-look">
      <h2>{m.title}</h2>
      {curve.cards.length === 0 && unstamped.length === 0 && <p className="muted">{m.none}</p>}
      {curve.cards.length > 0 && (
        <details className="usage-signal">
          <summary>{m.outliers(curve.cards.length, fmtPct(curve.share))}</summary>
          <ul>
            {curve.cards.map((f) => (
              <li key={f.id}>
                <a href={`#/costs/${encodeURIComponent(f.id)}`}>{`${f.id} ${f.title}`}</a>{' '}
                <span className="muted">{`${t.costs.levels[f.level] ?? f.level} · ${fmtTok(f.weighted, lang)}`}</span>
              </li>
            ))}
          </ul>
        </details>
      )}
      {unstamped.length > 0 && (
        <details className="usage-signal">
          <summary>{m.unstamped(unstamped.length)}</summary>
          <p className="muted">{m.periodOnly}</p>
          <p>
            {t.costs.howRecord} <code>cerne cost F-NNNN --stamp</code>
          </p>
          <ul>
            {unstamped.map((f) => (
              <li key={f.id}>
                <a href={entityHref(f.id) ?? undefined}>{f.id}</a> {f.title}
              </li>
            ))}
          </ul>
        </details>
      )}
    </section>
  )
}

// ordered: papéis na ordem fixa, os desconhecidos do catálogo no fim.
export function ordered(m: Record<string, number>): [string, number][] {
  const keys = Object.keys(m).sort((a, b) => {
    const ia = ROLE_ORDER.indexOf(a)
    const ib = ROLE_ORDER.indexOf(b)
    return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib) || a.localeCompare(b)
  })
  return keys.map((k) => [k, m[k]])
}

function Filters({ r, params }: { r: CostsReport; params: URLSearchParams }) {
  const { t } = useT()
  const id = useId()
  const of = r.coverage.stamped
  const label = (f: Filter, v: string) => {
    if (v === 'unknown') return t.costs.unknownValue
    if (f === 'level') return t.costs.levels[v] ?? v
    if (f === 'vendor') return t.costs.vendors[v] ?? v
    return v
  }
  const filters: { key: Filter; options: CostOption[]; covered: number }[] = [
    { key: 'level', options: r.options.levels, covered: r.coverage.level },
    { key: 'model', options: r.options.models, covered: r.coverage.model },
    { key: 'vendor', options: r.options.vendors, covered: r.coverage.vendor },
    { key: 'effort', options: r.options.efforts, covered: r.coverage.effort },
  ]
  const active = filters.filter((f) => params.get(f.key)).length
  return (
    <div className="costs-controls">
      {(['since', 'until'] as const).map((k) => (
        <div key={k} className="costs-field">
          <label htmlFor={`${id}-${k}`}>{t.costs[k]}</label>
          <input
            id={`${id}-${k}`}
            type="date"
            value={params.get(k) ?? r[k]}
            onChange={(e) => setParam(params, k, e.target.value)}
          />
        </div>
      ))}
      <details className="filter-disclosure" open={active > 0}>
        <summary>
          {t.costs.filters}
          <span className="column-count">{active}</span>
        </summary>
        <div className="costs-filter-grid">
          {filters.map(({ key, options, covered }) => {
            const value = params.get(key) ?? ''
            // A value from the hash the period does not hold still shows, with n 0.
            const shown = value && !options.some((o) => o.value === value) ? [...options, { value, n: 0 }] : options
            return (
              <div key={key} className="costs-field">
                <label htmlFor={`${id}-${key}`}>{t.costs.filterNames[key]}</label>
                <select id={`${id}-${key}`} value={value} onChange={(e) => setParam(params, key, e.target.value)}>
                  <option value="">{t.costs.all}</option>
                  {shown.map((o) => (
                    <option key={o.value} value={o.value}>
                      {`${label(key, o.value)} (${o.n})`}
                    </option>
                  ))}
                </select>
                <small>{t.costs.filterCoverage[key](covered, of)}</small>
              </div>
            )
          })}
        </div>
      </details>
    </div>
  )
}

const DAY_MS = 24 * 60 * 60 * 1000

// Weekly: a mediana de cada semana (ponto) com o n, numa escala de tempo do
// período; cada mudança é uma linha tracejada clicável. Abaixo de 3 semanas o
// gráfico não diz nada e cede lugar ao aviso; a tabela fica sempre.
function Weekly({ r, onMarker }: { r: CostsReport; onMarker: (id: string) => void }) {
  const { t, lang } = useT()
  return (
    <>
      {r.weeks.length < 3 ? (
        <p className="muted">{t.costs.fewPoints}</p>
      ) : (
        <div className="dash-process-scroll">
          <WeeklyChart r={r} onMarker={onMarker} />
        </div>
      )}
      <details className="filter-disclosure">
        <summary>
          {t.costs.weeksDetail}
          <span className="column-count">{r.weeks.length}</span>
        </summary>
        <div className="dash-process-scroll">
          <table aria-label={t.costs.weekly}>
            <thead>
              <tr>
                <th>{t.dashboard.processWeekCols.week}</th>
                <th className="num">{t.costs.compareRows.median}</th>
                <th className="num">{t.costs.compareRows.mean}</th>
                <th className="num">{t.costs.compareRows.n}</th>
              </tr>
            </thead>
            <tbody>
              {r.weeks.map((w) => (
                <tr key={w.week}>
                  <td>{w.week}</td>
                  <td className="num">{fmtTok(w.median, lang)}</td>
                  <td className="num">{fmtTok(w.mean, lang)}</td>
                  <td className="num">{w.n}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <Compare weeks={r.weeks} />
      </details>
    </>
  )
}

function WeeklyChart({ r, onMarker }: { r: CostsReport; onMarker: (id: string) => void }) {
  const { t, lang } = useT()
  const W = 640
  const LEFT = 56
  const RIGHT = 16
  const TOP = 26
  const PLOT = 140
  const H = TOP + PLOT + 18
  const lo = Date.parse(`${r.since}T00:00:00Z`)
  // the running week ends after `until`: its point sits mid-week and needs the room
  const hi = Math.max(Date.parse(`${r.until}T00:00:00Z`) + DAY_MS, ...r.weeks.map((w) => Date.parse(w.start) + 7 * DAY_MS))
  const x = (ms: number) => LEFT + ((ms - lo) / Math.max(hi - lo, 1)) * (W - LEFT - RIGHT)
  const top = Math.max(...r.weeks.map((w) => w.median), 1)
  const y = (v: number) => TOP + PLOT - (v / top) * PLOT
  return (
    <svg
      viewBox={`0 0 ${W} ${H}`}
      role="img"
      aria-label={t.costs.weeklyLabel(r.weeks.length, r.markers.map((m) => m.id).join(', '))}
    >
      {[0, top / 2, top].map((v) => (
        <g key={v}>
          <line className="tick" x1={LEFT} x2={W - RIGHT} y1={y(v)} y2={y(v)} />
          <text className="tick-label" x={LEFT - 6} y={y(v) + 4} textAnchor="end">
            {fmtTok(v, lang)}
          </text>
        </g>
      ))}
      <line className="axis" x1={LEFT} x2={LEFT} y1={TOP} y2={TOP + PLOT} />
      {r.weeks.map((w) => {
        const cx = x(Math.max(Date.parse(w.start) + 3.5 * DAY_MS, lo))
        return (
          <g key={w.week}>
            <circle cx={cx} cy={y(w.median)} r={4}>
              <title>{t.costs.weekPoint(w.week, fmtTok(w.median, lang), w.n)}</title>
            </circle>
            <text x={cx} y={y(w.median) - 8} textAnchor="middle">
              {`n=${w.n}`}
            </text>
            <text x={cx} y={H - 4} textAnchor="middle">
              {w.week.slice(5)}
            </text>
          </g>
        )
      })}
      {r.markers.map((m) => {
        const mx = x(Date.parse(m.at))
        return (
          // A mouse shortcut only: the Changes section's buttons are the
          // accessible path to the same panel.
          <g key={m.id} className="costs-marker" aria-hidden="true" onClick={() => onMarker(m.id)}>
            <line x1={mx} x2={mx} y1={TOP} y2={TOP + PLOT} strokeDasharray="4 3" />
            <rect x={mx - 6} y={TOP} width={12} height={PLOT} fill="transparent" />
            <text x={mx + 3} y={TOP - 8}>
              {m.id}
            </text>
          </g>
        )
      })}
    </svg>
  )
}

function Compare({ weeks }: { weeks: CostsReport['weeks'] }) {
  const { t, lang } = useT()
  const id = useId()
  const [pick, setPick] = useState<{ a?: string; b?: string }>({})
  if (weeks.length < 2) return null
  const find = (w: string | undefined, fallback: number) => weeks.find((x) => x.week === w) ?? weeks[fallback]
  const a = find(pick.a, weeks.length - 2)
  const b = find(pick.b, weeks.length - 1)
  const select = (side: 'a' | 'b', label: string, value: string) => (
    <div className="costs-field">
      <label htmlFor={`${id}-${side}`}>{label}</label>
      <select id={`${id}-${side}`} value={value} onChange={(e) => setPick({ ...pick, [side]: e.target.value })}>
        {weeks.map((w) => (
          <option key={w.week} value={w.week}>
            {w.week}
          </option>
        ))}
      </select>
    </div>
  )
  const rows: [string, number, number, (v: number) => string][] = [
    [t.costs.compareRows.median, a.median, b.median, (v) => fmtTok(v, lang)],
    [t.costs.compareRows.mean, a.mean, b.mean, (v) => fmtTok(v, lang)],
    [t.costs.compareRows.n, a.n, b.n, String],
  ]
  return (
    <>
      <h3>{t.costs.compare}</h3>
      <div className="costs-compare-pick">
        {select('a', t.costs.weekA, a.week)}
        {select('b', t.costs.weekB, b.week)}
      </div>
      <div className="dash-process-scroll">
        <table aria-label={t.costs.compare}>
          <thead>
            <tr>
              <th />
              <th className="num">{a.week}</th>
              <th className="num">{b.week}</th>
              <th className="num">{t.costs.delta}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map(([name, va, vb, fmt]) => (
              <tr key={name}>
                <th scope="row">{name}</th>
                <td className="num">{fmt(va)}</td>
                <td className="num">{fmt(vb)}</td>
                <td className="num">{fmtDelta(va, vb)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  )
}

// Stacked: a barra empilhada de uma composição e a legenda com fração e valor.
// Cada entrada é [chave, rótulo, valor]; a chave escolhe a cor.
export function Stacked({
  entries,
  label,
  listLabel,
  segOf,
}: {
  entries: [string, string, number][]
  label: (parts: string) => string
  listLabel: string
  segOf?: (key: string) => string // a fixed colour per key; without it, by position
}) {
  const { lang } = useT()
  const total = entries.reduce((s, [, , v]) => s + v, 0)
  const pct = entries.map(([, , v]) => fmtPct(total ? v / total : 0))
  const tok = entries.map(([, , v]) => fmtTok(v, lang))
  const parts = entries.map(([, name], i) => `${name} ${pct[i]} · ${tok[i]}`)
  let n = 0
  const seg = entries.map(([key]) =>
    segOf ? segOf(key) : key === 'unknown' ? 'costs-seg-unknown' : `costs-seg-${(n++ % SEG_COUNT) + 1}`,
  )
  let at = 0
  return (
    <>
      <svg className="costs-bar" viewBox="0 0 640 20" preserveAspectRatio="none" role="img" aria-label={label(parts.join('; '))}>
        {entries.map(([key, , v], i) => {
          const w = total ? (v / total) * 640 : 0
          const rect = <rect key={key} className={seg[i]} x={at} y={0} width={w} height={20} />
          at += w
          return rect
        })}
      </svg>
      <ul className="costs-legend" aria-label={listLabel}>
        {entries.map(([key, name], i) => (
          <li key={key}>
            <span className={`costs-swatch ${seg[i]}`} aria-hidden="true" />
            {name}{' '}
            <span className="costs-legend-value">
              <span>{pct[i]}</span> · <span>{tok[i]}</span>
            </span>
          </li>
        ))}
      </ul>
    </>
  )
}

type SortKey = 'id' | 'title' | 'level' | 'weighted' | 'active' | 'cache' | 'interventions' | 'gauntlet' | 'critic' | 'models' | 'rounds' | 'defeats' | 'delivered'

export const modelList = (f: CostFeature) => Object.keys(f.by_model ?? {}).sort()

const models = (f: CostFeature) => modelList(f).join(', ')
const NUM_COLS = new Set<SortKey>(['weighted', 'active', 'cache', 'interventions', 'gauntlet', 'critic', 'rounds'])

// null = no value: sorts last in both directions (F-0616). The key order is the
// column order: the measured numbers right after the title, then the delivery
// the table opens sorted by — in view from 1024 px — and the process metadata last.
const sortValue: Record<SortKey, (f: CostFeature) => string | number | null> = {
  id: (f) => f.id,
  title: (f) => f.title,
  level: (f) => f.level,
  weighted: (f) => f.weighted,
  active: (f) => (f.time ? agentSeconds(f.time) : null),
  cache: (f) => f.cache_rate ?? null,
  interventions: (f) => f.interventions ?? null,
  gauntlet: (f) => f.gauntlet_share,
  critic: (f) => f.critic?.majors ?? null,
  delivered: (f) => instantMs(f.completed_at),
  models,
  rounds: (f) => f.rounds,
  defeats: (f) => f.defeats,
}

const SORT_KEYS = Object.keys(sortValue) as SortKey[]

function FeatureTable({ features, params }: { features: CostFeature[]; params: URLSearchParams }) {
  const { t, lang } = useT()
  const instant = useInstant()
  const { sort, page: want, onSort, onPage, topRef } = useSortPage<SortKey>(
    params,
    (patch) => setParams(params, patch),
    { key: 'delivered', dir: 'desc' },
    SORT_KEYS,
  )
  const sorted = sortRows(features, sortValue[sort.key], sort.dir, (f) => f.id)
  const { rows, page, pages } = pageRows(sorted, want)
  return (
    <>
      <div className="dash-process-scroll" ref={topRef} tabIndex={-1}>
        <table className="costs-features" aria-label={t.costs.table}>
          <thead>
            <tr>
              {SORT_KEYS.map((k) => (
                <th
                  key={k}
                  className={NUM_COLS.has(k) ? 'num' : undefined}
                  aria-sort={sort.key === k ? (sort.dir === 'desc' ? 'descending' : 'ascending') : 'none'}
                >
                  <button
                    type="button"
                    className="costs-sort"
                    onClick={() => onSort(k)}
                  >
                    {t.costs.cols[k]}
                  </button>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((f) => (
              <tr key={f.id}>
                <td className="costs-id">
                  <a href={`#/costs/${encodeURIComponent(f.id)}`}>{f.id}</a>
                </td>
                <td className="costs-title">{f.title}</td>
                <td className="costs-level">{f.level ? (t.costs.levels[f.level] ?? f.level) : t.costs.unknownValue}</td>
                <td className="num">{fmtTok(f.weighted, lang)}</td>
                <td className="num">
                  {f.time ? (
                    <span title={t.costs.agentTimeTitle(fmtDur(f.time.active_seconds), fmtDur(f.time.sidechain_time?.active_seconds ?? 0))}>
                      {fmtDur(agentSeconds(f.time))}
                    </span>
                  ) : (
                    <span title={t.costs.notMeasured}>—</span>
                  )}
                </td>
                <td className="num">{fmtRate(f.cache_rate)}</td>
                <td className="num">
                  {f.interventions == null ? <span title={t.costs.notMeasured}>—</span> : new Intl.NumberFormat(lang).format(f.interventions)}
                </td>
                <td className="num">{f.gauntlet_share === null ? '—' : fmtPct(f.gauntlet_share)}</td>
                <td className="num">{f.critic ? f.critic.majors : <span className="muted">{t.costs.noCritic}</span>}</td>
                <td className="costs-meta">
                  {f.completed_at ? (
                    <time dateTime={f.completed_at} title={instant(f.completed_at, 'full')}>
                      {instant(f.completed_at, 'date') || f.completed_at}
                    </time>
                  ) : (
                    '—'
                  )}
                </td>
                <td className="costs-models">
                  {modelList(f).length === 0
                    ? '—'
                    : modelList(f).map((m, i) => (
                        <Fragment key={m}>
                          {i > 0 && ', '}
                          <span>{m}</span>
                        </Fragment>
                      ))}
                </td>
                <td className="num">{f.rounds}</td>
                <td className={f.defeats > 0 ? 'costs-defeat' : undefined}>{f.defeats > 0 ? t.costs.yes : t.costs.no}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <Pager page={page} pages={pages} total={sorted.length} onPage={onPage} />
    </>
  )
}

function MarkerPanel({ m, r, onClose }: { m: ProcessMarker; r: CostsReport; onClose: () => void }) {
  const { t, lang } = useT()
  const cols = t.dashboard.processCols
  return (
    <section className="costs-marker-panel" aria-label={`${m.id} — ${m.title}`}>
      <h3>
        {m.id} · {new Date(m.at).toLocaleDateString(lang, { timeZone: 'UTC' })} · {m.title}
      </h3>
      <div className="dash-process-scroll">
        <table>
          <thead>
            <tr>
              <th>{cols.before}</th>
              <th>{cols.after}</th>
              <th>{cols.verdict}</th>
            </tr>
          </thead>
          <tbody>
            <tr>
              <td>
                <ProcessSideCell side={m.before} />
              </td>
              <td>
                <ProcessSideCell side={m.after} />
              </td>
              <td>
                <strong>
                  {t.dashboard.processVerdicts[m.verdict]}
                  {unguardedText(m, t)}
                </strong>
                <br />
                {processReasonText(m, r, t, lang)}
                {m.old_sum && <p className="muted">{t.costs.oldSum}</p>}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <button type="button" className="filter" onClick={onClose}>
        {t.costs.close}
      </button>
    </section>
  )
}

// CriticCuts: the median of the critic's majors per level and per component,
// over the cards that have a record (F-0688); nothing when no card has one.
// Levels keep their own order; components lead with where the critic finds
// the most, the cut with no component last.
function CriticCuts({ r }: { r: CostsReport }) {
  const { t, lang } = useT()
  const num = (n: number) => new Intl.NumberFormat(lang, { maximumFractionDigits: 1 }).format(n)
  const table = (title: string, head: string, cuts: CriticCut[], none: string, name: (v: string) => string) => (
    <div className="dash-process-scroll">
      <table aria-label={title}>
        <caption>{title}</caption>
        <thead>
          <tr>
            <th>{head}</th>
            <th className="num">{t.costs.criticCols.n}</th>
            <th className="num">{t.costs.criticCols.majors}</th>
            <th className="num">{t.costs.criticCols.median}</th>
          </tr>
        </thead>
        <tbody>
          {cuts.map((c) => (
            <tr key={c.value}>
              <th scope="row">{c.value === 'unknown' ? none : name(c.value)}</th>
              <td className="num">{num(c.n)}</td>
              <td className="num">{num(c.majors)}</td>
              <td className="num">{num(c.median)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
  const levels = r.critic_by_level ?? []
  const components = [...(r.critic_by_component ?? [])].sort(
    (a, b) =>
      Number(a.value === 'unknown') - Number(b.value === 'unknown') ||
      b.median - a.median ||
      b.n - a.n ||
      a.value.localeCompare(b.value),
  )
  if (levels.length === 0 && components.length === 0) return null
  // the totals over the filtered cards, summed from what the list shows
  const rec = r.features.flatMap((f) => (f.critic ? [f.critic] : []))
  const sum = (k: 'majors' | 'fixed' | 'refuted' | 'limits') => rec.reduce((n, c) => n + c[k], 0)
  return (
    <Detail title={t.costs.cols.critic} count={rec.length}>
      <p>
        {t.costs.criticSummary(sum('majors'), rec.length, sum('fixed'), sum('refuted'), sum('limits'), r.features.length - rec.length)}
      </p>
      <div className="costs-cuts">
        {levels.length > 0 && table(t.costs.criticByLevel, t.costs.cols.level, levels, t.costs.criticNoLevel, (v) => t.costs.levels[v] ?? v)}
        {components.length > 0 && table(t.costs.criticByComponent, t.costs.criticCols.component, components, t.costs.criticNoComponent, (v) => v)}
      </div>
    </Detail>
  )
}

export type ToolRow = { name: string; calls: number; failed: number; bytes: number; images: number }

// ToolTable: a tabela de ferramentas do detalhe e do período, o nome em mono (o
// mesmo bloco da tela de uso, F-0684); `rest` soma as ferramentas que ficaram fora.
export function ToolTable({ label, rows, rest }: { label: string; rows: ToolRow[]; rest?: { n: number; row: ToolRow } }) {
  const { t, lang } = useT()
  const m = t.costs.tools
  const num = (n: number) => new Intl.NumberFormat(lang).format(n)
  const returned = (r: ToolRow) => (r.images > 0 ? `${fmtBytes(r.bytes, lang)} · ${m.images(r.images)}` : fmtBytes(r.bytes, lang))
  return (
    <div className="dash-process-scroll">
      <table className="manage-table costs-tools" aria-label={label}>
        <thead>
          <tr>
            <th>{m.colTool}</th>
            <th className="num">{m.colCalls}</th>
            <th className="num">{m.colFailed}</th>
            <th className="num">{m.colReturned}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.name}>
              <td>
                <code>{r.name}</code>
              </td>
              <td className="num">{num(r.calls)}</td>
              <td className="num">{num(r.failed)}</td>
              <td className="num">{returned(r)}</td>
            </tr>
          ))}
          {rest && (
            <tr>
              <td className="muted">{m.other(rest.n)}</td>
              <td className="num">{num(rest.row.calls)}</td>
              <td className="num">{num(rest.row.failed)}</td>
              <td className="num">{returned(rest.row)}</td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  )
}

// PeriodTools: as ferramentas mais chamadas nos cards do filtro, somadas das
// âncoras; os cards sem medida são contados à parte (F-0685).
function PeriodTools({ r }: { r: CostsReport }) {
  const { t } = useT()
  const m = t.costs.tools
  const tl = r.tools
  if (!tl) return null // um servidor mais antigo não manda a soma
  const cards = tl.measured + tl.not_measured
  return (
    <Detail title={m.periodTitle} count={m.periodCount(tl.measured, cards)}>
      {tl.measured === 0 ? (
        <p className="muted">{m.periodNotMeasured(tl.not_measured)}</p>
      ) : (
        <>
          {tl.not_measured > 0 && <p className="muted">{m.periodGap(tl.not_measured, cards)}</p>}
          <ToolTable label={m.periodTitle} rows={tl.top} />
        </>
      )}
    </Detail>
  )
}
