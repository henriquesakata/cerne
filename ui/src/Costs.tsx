import { Fragment, useEffect, useId, useRef, useState, type ReactNode } from 'react'
import {
  fetchCostDetail,
  fetchCosts,
  type CostCounters,
  type CostDetail,
  type CostFeature,
  type CostOption,
  type CostsReport,
  type CriticCut,
  type CostTiming,
  type ProcessMarker,
} from './api'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { ProcessSideCell, processReasonText, unguardedText } from './Dashboard'
import { useInstant, useT } from './i18n'
import { fmtDur, fmtPct, fmtTok } from './costFormat'
import { instantMs, pageRows, Pager, sortRows, useSortPage } from './sortPage'
import WorkCostsBody from './WorkCosts'
import { outliers, ROLE_ORDER, roleSeg, spend, topShare } from './costStats'
import { CardDots, CostBars, WeekSpend } from './CostCharts'
import { entityHref } from './entityRoute'
import Detail from './UsageDetail'

// Área Custos (F-0391): somente leitura. O servidor (GET /api/costs) já filtra
// e agrega — média, mediana, semanas, composição, cobertura — a partir dos
// carimbos `## Custo`; esta tela só traduz a hash em busca e desenha. Nenhum
// valor é calculado sem dado: o que falta aparece como desconhecido.

// Os parâmetros que a hash carrega, na ordem em que vão para a busca.
const KEYS = ['since', 'until', 'level', 'model', 'vendor', 'effort', 'view', 'sort', 'dir', 'page'] as const
type Key = (typeof KEYS)[number]
type Filter = Exclude<Key, 'since' | 'until' | 'view' | 'sort' | 'dir' | 'page'>

const COUNTERS = ['input', 'cache_creation', 'cache_read', 'output'] as const
// Segment colours are theme tokens (app.css, .costs-seg-N); "unknown" is not a
// role or a model, so it takes the neutral one wherever it falls (F-0424).
const SEG_COUNT = 7
const TOP_TOOLS = 10 // as ferramentas listadas por papel e no período (F-0685)

function parseParams(hash: string): URLSearchParams {
  const raw = new URLSearchParams(hash.split('?')[1] ?? '')
  const out = new URLSearchParams()
  for (const k of KEYS) {
    const v = raw.get(k)
    const ok = k === 'view' ? v === 'work' : k === 'dir' ? v === 'asc' || v === 'desc' : k === 'page' ? /^\d+$/.test(v ?? '') && Number(v) > 1 : true // F-0614/F-0616: closed value sets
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

// agentSeconds: a thread principal mais os subagentes (B-0120) — a mesma base dos
// tokens da linha, que já somam o subagente; tempo de agente, não de relógio.
const agentSeconds = (tm: CostTiming) => tm.active_seconds + (tm.sidechain_time?.active_seconds ?? 0)
// "—" when nothing went in: no rate, never 0% (F-0686).
const fmtRate = (v: number | null | undefined) => (v == null ? '—' : fmtPct(v))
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
      <p className="counts">{works ? t.costs.works.subtitle : t.costs.subtitle}</p>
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
  for (const k of ['sort', 'dir', 'page']) q.delete(k)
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
  // a new object per click: the same line clicked again reopens and scrolls
  const [marker, setMarker] = useState<{ id: string } | null>(null)
  const open = r.markers.find((m) => m.id === marker?.id)
  const panel = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (marker) panel.current?.scrollIntoView?.({ block: 'nearest' })
  }, [marker])
  const pick = (id: string) => setMarker({ id })
  const w = r.weights
  const context = (
    <div className="costs-context">
      <p>{t.costs.coverage(r.coverage.stamped, r.coverage.delivered, r.coverage.epics)}</p>
      <p className="costs-weights">
        {t.costs.weights(
          COUNTERS.map((k) => `${t.costs.weightNames[k]} ${w[k].toLocaleString(lang)}`).join(' · '),
        )}
      </p>
    </div>
  )
  const changes = r.coverage.stamped > 0 && (
    <Detail title={t.costs.changes} count={r.markers.length} openOn={marker}>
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
      </section>
      <CostBars features={r.features} />
      <h2 className="usage-details-title">{t.costs.details}</h2>
      <Detail title={t.costs.table} count={r.features.length} openOn={params.has('sort') || params.has('page')}>
        <FeatureTable features={r.features} params={params} />
      </Detail>
      <CriticCuts r={r} />
      <PeriodTools r={r} />
      {changes}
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
function ordered(m: Record<string, number>): [string, number][] {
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
function Stacked({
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

const modelList = (f: CostFeature) => Object.keys(f.by_model ?? {}).sort()

// B-0024: each model with the efforts it ran at, the heaviest model first —
// "<model> xhigh, <other model> medium"; the flat list when the anchor has no
// pairing.
const modelEfforts = (f: CostFeature) => {
  const pairs = f.model_efforts ?? {}
  const models = Object.keys(pairs).sort(
    (a, b) => (f.weighted_by_model[b] ?? 0) - (f.weighted_by_model[a] ?? 0) || a.localeCompare(b),
  )
  return models.length ? models.map((m) => `${m} ${pairs[m].join('/')}`).join(', ') : f.efforts.join(', ')
}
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

export function CostDetailPage({ id }: { id: string }) {
  const { t, lang } = useT()
  const load = useLiveLoad(() => fetchCostDetail(id), [id])
  const d = load.data
  if (!d) return <LoadPending load={load} message={t.costs.loadOneError} />
  // Weighted values carry the 0.1 of a cache read: whole tokens are enough.
  const num = (v: number) => v.toLocaleString(lang, { maximumFractionDigits: 0 })
  const breakdown = (
    title: string,
    raw: Record<string, CostCounters> | null,
    weighted: Record<string, number>,
    name: (k: string) => string,
    rates?: Record<string, number | null>,
  ) => {
    // An anchor with no breakdown (a pre-F-0384 stamp) is all of it unknown:
    // that one row is the total, so its cache rate is the total's (F-0686).
    const whole = !(raw && Object.keys(raw).length > 0)
    const rows: [string, CostCounters][] = whole
      ? [['unknown', d.tokens]]
      : ordered(weighted).map(([k]) => [k, raw[k] ?? { input: 0, cache_creation: 0, cache_read: 0, output: 0 }])
    return (
      <section>
        <h2>{title}</h2>
        <Stacked
          entries={rows.map(([k]) => [k, name(k), weighted[k] ?? 0])}
          label={(parts) => `${title}: ${parts}`}
          listLabel={title}
        />
        <div className="dash-process-scroll">
          <table aria-label={title}>
            <thead>
              <tr>
                <th>{t.costs.rawCols.name}</th>
                {COUNTERS.map((c) => (
                  <th key={c} className="num">
                    {t.costs.weightNames[c]}
                  </th>
                ))}
                <th className="num">{t.costs.rawCols.weighted}</th>
                <th className="num">{t.costs.rawCols.share}</th>
                {rates && <th className="num">{t.costs.cols.cache}</th>}
              </tr>
            </thead>
            <tbody>
              {rows.map(([k, c]) => (
                <tr key={k}>
                  <th scope="row">{name(k)}</th>
                  {COUNTERS.map((x) => (
                    <td key={x} className="num">
                      {num(c[x])}
                    </td>
                  ))}
                  <td className="num">{num(weighted[k] ?? 0)}</td>
                  <td className="num">{fmtPct(d.weighted ? (weighted[k] ?? 0) / d.weighted : 0)}</td>
                  {rates && <td className="num">{fmtRate(whole ? d.cache_rate : rates[k])}</td>}
                </tr>
              ))}
              <tr className="costs-total">
                <th scope="row">{t.costs.total}</th>
                {COUNTERS.map((x) => (
                  <td key={x} className="num">
                    {num(d.tokens[x])}
                  </td>
                ))}
                <td className="num">{num(d.weighted)}</td>
                <td className="num">100%</td>
                {rates && <td className="num">{fmtRate(d.cache_rate)}</td>}
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    )
  }
  const line = (c: CostCounters) => COUNTERS.map((k) => `${t.costs.weightNames[k]} ${num(c[k])}`).join(' · ')
  return (
    <main className="page costs dash-process">
      <LoadNotice load={load} />
      <a className="back" href="#/costs">
        {t.costs.back}
      </a>
      <header className="feature-header">
        <h1>
          <span className="feature-id">{d.id}</span> {d.title}
        </h1>
        <p className="feature-meta">
          {t.costs.meta(
            d.completed_at ? new Date(d.completed_at).toLocaleDateString(lang, { timeZone: 'UTC' }) : '—',
            d.report.sessions,
            d.report.messages,
          )}
          {' · '}
          {`${t.costs.filterNames.level}: ${d.level ? (t.costs.levels[d.level] ?? d.level) : t.costs.unknownValue}`}
          {' · '}
          {d.effort_source === 'measured'
            ? t.costs.effortMeasured(modelEfforts(d))
            : d.effort_source === 'declared'
              ? t.costs.effortDeclared(d.efforts[0])
              : t.costs.effortUnknown}
          {' · '}
          {t.costs.filterNames.vendor}: {d.vendors.length ? d.vendors.map((v) => t.costs.vendors[v] ?? v).join(', ') : t.costs.unknownValue}
        </p>
        <p>
          <a href={`#/f/${encodeURIComponent(d.id)}`}>{t.costs.openFeature}</a>
        </p>
      </header>
      <dl className="costs-top">
        <div>
          <dt>{t.costs.cols.weighted}</dt>
          <dd>{fmtTok(d.weighted, lang)}</dd>
        </div>
        <div>
          <dt>{t.costs.cols.cache}</dt>
          <dd>{fmtRate(d.cache_rate)}</dd>
        </div>
        <div>
          <dt>{t.costs.cols.gauntlet}</dt>
          <dd>{d.gauntlet_share === null ? '—' : fmtPct(d.gauntlet_share)}</dd>
        </div>
      </dl>
      <TimeSection d={d} />
      <FrictionSection d={d} />
      <CerneSection d={d} />
      <ToolsSection d={d} />
      {breakdown(t.costs.byRole, d.by_role, d.weighted_by_role, (k) => t.costs.roles[k] ?? k, d.cache_rate_by_role)}
      {breakdown(t.costs.byModel, d.by_model, d.weighted_by_model, (k) => (k === 'unknown' ? t.costs.unknownValue : k), d.cache_rate_by_model)}
      {breakdown(t.costs.byEffort, d.by_effort, d.weighted_by_effort, (k) => (k === 'unknown' ? t.costs.unknownValue : k))}
      <dl className="costs-raw">
        <div>
          <dt>{t.costs.sidechain}</dt>
          <dd>{line(d.report.sidechain)}</dd>
        </div>
        <div>
          <dt>{t.costs.unattributed}</dt>
          <dd>
            {line(d.report.unattributed)} <span className="muted">({t.costs.unattributedNote})</span>
          </dd>
        </div>
        <div>
          <dt>{t.costs.writeProviders}</dt>
          <dd>
            {(d.write_providers ?? []).length ? d.write_providers.join(', ') : '—'}{' '}
            <span className="muted">({t.costs.writeProvidersNote})</span>
          </dd>
        </div>
      </dl>
      <section>
        <h2>{t.costs.criticPasses}</h2>
        {(d.critic_passes ?? []).length === 0 ? (
          <p className="muted">{t.costs.noCritic}</p>
        ) : (
          <ul aria-label={t.costs.criticPasses}>
            {d.critic_passes?.map((p) => (
              <li key={p.n} aria-label={t.costs.criticPass(p.n, p.majors)}>
                {t.costs.criticPass(p.n, p.majors)}
                {(['fixed', 'refuted', 'limits'] as const).map(
                  (k) =>
                    (p[k] ?? []).length > 0 && (
                      <div key={k}>
                        <strong>{t.costs.criticDispositions[k]}</strong>
                        <ul>
                          {(p[k] ?? []).map((x, i) => (
                            <li key={i}>{x}</li>
                          ))}
                        </ul>
                      </div>
                    ),
                )}
              </li>
            ))}
          </ul>
        )}
      </section>
      <ReworkSection d={d} />
      <section>
        <h2>{t.costs.rounds}</h2>
        {(d.round_list ?? []).length === 0 ? (
          <p className="muted">{t.costs.noRounds}</p>
        ) : (
          <ul aria-label={t.costs.rounds}>
            {d.round_list?.map((rd) => (
              <li key={rd.n}>{`${t.costs.round(rd.n)} — ${t.costs.outcomes[rd.outcome]}`}</li>
            ))}
          </ul>
        )}
      </section>
    </main>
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

// TimeSection: o tempo ativo do agente por fase e por atividade (F-0528); sem
// medida, uma linha que diz isso — nunca zero.
function TimeSection({ d }: { d: CostDetail }) {
  const { t } = useT()
  const tm = d.time
  if (!tm) {
    return (
      <section>
        <h2>{t.costs.time}</h2>
        <p className="muted">{t.costs.timeNotMeasured}</p>
      </section>
    )
  }
  const table = (title: string, m: Record<string, number>, names: Record<string, string>, order?: string[]) => {
    const keys = Object.keys(m)
      .filter((k) => m[k] > 0)
      .sort((a, b) => (order ? order.indexOf(a) - order.indexOf(b) : m[b] - m[a] || a.localeCompare(b)))
    return (
      <div className="dash-process-scroll">
        <table aria-label={title}>
          <thead>
            <tr>
              <th>{t.costs.rawCols.name}</th>
              <th className="num">{t.costs.time}</th>
              <th className="num">{t.costs.rawCols.share}</th>
            </tr>
          </thead>
          <tbody>
            {keys.map((k) => (
              <tr key={k}>
                <th scope="row">{names[k] ?? k}</th>
                <td className="num">{fmtDur(m[k])}</td>
                <td className="num">{fmtPct(tm.active_seconds ? m[k] / tm.active_seconds : 0)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    )
  }
  const side = tm.sidechain_time
  return (
    <section>
      <h2>{t.costs.time}</h2>
      <p>{t.costs.timeLine(fmtDur(tm.active_seconds), fmtDur(tm.wall_seconds), fmtDur(tm.human_wait_seconds))}</p>
      {table(t.costs.timeByPhase, tm.by_phase, t.costs.phaseNames, ['spec', 'plano', 'implementação', 'revisão', 'sem fase'])}
      {table(t.costs.timeByActivity, tm.by_activity, t.costs.activityNames)}
      {side && <p className="muted">{t.costs.timeSidechain(fmtDur(side.active_seconds))}</p>}
    </section>
  )
}

// FrictionSection: how much the card needed the person and whether the context
// overflowed (F-0687); not measured, one line that says so — never zero. Its
// figures sit a step below the page's own, and the most re-read files are a
// table like every other part of the page.
function FrictionSection({ d }: { d: CostDetail }) {
  const { t, lang } = useT()
  const m = t.costs.friction
  const fr = d.report.friction
  if (!fr) {
    return (
      <section>
        <h2>{m.title}</h2>
        <p className="muted">{m.notMeasured}</p>
      </section>
    )
  }
  const num = (n: number) => new Intl.NumberFormat(lang).format(n)
  const terms: [string, number][] = [
    [m.prompts, fr.prompts],
    [m.interrupts, fr.interrupts],
    [m.compactions, fr.compactions],
    [m.reads, fr.reads],
    [m.distinct, fr.distinct_files],
    [m.rereads, fr.rereads],
  ]
  return (
    <section>
      <h2>{m.title}</h2>
      <dl className="costs-top costs-top-quiet">
        {terms.map(([name, n]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>{num(n)}</dd>
          </div>
        ))}
      </dl>
      {fr.top_rereads && fr.top_rereads.length > 0 && (
        <div className="dash-process-scroll">
          <table aria-label={m.top}>
            <thead>
              <tr>
                <th>{m.top}</th>
                <th className="num">{m.count}</th>
              </tr>
            </thead>
            <tbody>
              {fr.top_rereads.map((p) => (
                <tr key={p.path}>
                  <th scope="row">
                    <code>{p.path}</code>
                  </th>
                  <td className="num">{num(p.count)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}

// ReworkSection (F-0691): o retrabalho do ciclo do card, na regra e no formato da
// tela Processo; sem feature.created é "sem medida", nunca zero.
function ReworkSection({ d }: { d: CostDetail }) {
  const { t } = useT()
  const parts = t.dashboard.reworkParts
  const r = d.rework
  const list = r
    ? ([
        ['spec', r.amendments.spec],
        ['plan', r.amendments.plan],
        ['result', r.amendments.result],
        ['other', r.amendments.other],
        ['reverts', r.reverts],
        ['renewed', r.renewed],
      ] as const)
        .filter(([, n]) => (n ?? 0) > 0)
        .map(([k, n]) => `${parts[k]} ${n}`)
        .join(' · ')
    : ''
  return (
    <section>
      <h2>{t.costs.reworkTitle}</h2>
      <p className={r && r.total > 0 ? undefined : 'muted'}>
        {!r ? t.costs.reworkNotMeasured : r.total === 0 ? t.costs.reworkNone : `${t.dashboard.reworkTopTotal(r.total)} — ${list}`}
      </p>
    </section>
  )
}

// CerneSection: o atrito que o próprio cerne causou no card (F-0689) — chamadas e
// falhas por classe, os 5 comandos que mais falharam, o texto de cada hook e o aviso
// de medida parcial; sem medida, uma linha que diz isso, nunca zero.
function CerneSection({ d }: { d: CostDetail }) {
  const { t, lang } = useT()
  const m = t.costs.cerne
  const c = d.report.cerne
  if (!c) {
    return (
      <section>
        <h2>{m.title}</h2>
        <p className="muted">{m.notMeasured}</p>
      </section>
    )
  }
  const num = (n: number) => new Intl.NumberFormat(lang).format(n)
  const rows = (o: Record<string, number> | undefined) =>
    Object.entries(o ?? {}).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
  // a row's name is the machine's (mono), except the label cerne writes for an
  // unknown top-level word, which is the human voice (DESIGN.md, Two Voices)
  const table = (label: string, head: string, valueHead: string, data: [string, ReactNode, string][], rest?: [string, string]) =>
    data.length > 0 && (
      <div className="dash-process-scroll">
        <table aria-label={label}>
          <thead>
            <tr>
              <th>{head}</th>
              <th className="num">{valueHead}</th>
            </tr>
          </thead>
          <tbody>
            {data.map(([k, name, v]) => (
              <tr key={k}>
                <th scope="row">{name}</th>
                <td className="num">{v}</td>
              </tr>
            ))}
            {rest && (
              <tr>
                <td className="muted">{rest[0]}</td>
                <td className="num">{rest[1]}</td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    )
  // the top 5 commands, and the rest in one row so the column adds up to the failures
  const cmds = rows(c.failed_by_command)
  const left = cmds.slice(5)
  const cmdRest: [string, string] | undefined =
    left.length > 0 ? [m.moreCommands(left.length), num(left.reduce((n, [, v]) => n + v, 0))] : undefined
  return (
    <section>
      <h2>{m.title}</h2>
      <dl className="costs-top costs-top-quiet">
        <div>
          <dt>{m.calls}</dt>
          <dd>{num(c.calls)}</dd>
        </div>
        <div>
          <dt>{m.failed}</dt>
          <dd>{num(c.failed)}</dd>
        </div>
        {c.notes_delivered !== undefined && (
          <>
            <div>
              <dt>{m.notesDelivered}</dt>
              <dd>{num(c.notes_delivered)}</dd>
            </div>
            <div>
              <dt>{m.notesUsed}</dt>
              <dd>{c.notes_used === undefined ? m.notesUseNotMeasured : num(c.notes_used)}</dd>
            </div>
          </>
        )}
      </dl>
      {c.notes_delivered === undefined && <p className="muted">{m.notesNotMeasured}</p>}
      <div className="costs-cuts">
        {table(m.byClass, m.colClass, m.colFailed, rows(c.failed_by_class).map(([k, n]) => [k, <code>{k}</code>, num(n)]))}
        {table(
          m.topCommands,
          m.colCommand,
          m.colFailed,
          cmds.slice(0, 5).map(([k, n]) => [k, k === '' ? m.unknownCommand : <code>{k}</code>, num(n)]),
          cmdRest,
        )}
        {table(m.hooks, m.colHook, m.colBytes, rows(c.hook_bytes).map(([k, n]) => [k, <code>{k}</code>, fmtBytes(n, lang)]))}
      </div>
      <p className="muted">{m.note}</p>
      <p className="muted">{m.failureNote}</p>
      {c.sessions_without_log > 0 && <p className="muted">{m.partial(c.sessions_without_log)}</p>}
    </section>
  )
}

// fmtBytes: o volume devolvido, na unidade que o torna legível.
function fmtBytes(n: number, lang: string): string {
  const f = (v: number) => new Intl.NumberFormat(lang, { maximumFractionDigits: 1 }).format(v)
  // ponytail: 1000 como corte, não 1024 — "1.008 B" se lê como um número com decimais
  return n < 1000 ? `${f(n)} B` : n < 1000 * 1024 ? `${f(n / 1024)} KB` : `${f(n / (1024 * 1024))} MB`
}

type ToolRow = { name: string; calls: number; failed: number; bytes: number; images: number }

// ToolTable: a tabela de ferramentas do detalhe e do período, o nome em mono (o
// mesmo bloco da tela de uso, F-0684); `rest` soma as ferramentas que ficaram fora.
function ToolTable({ label, rows, rest }: { label: string; rows: ToolRow[]; rest?: { n: number; row: ToolRow } }) {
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

// ToolsSection: as ferramentas que o card chamou, por papel — as 10 mais chamadas,
// o resto numa linha — e os subagentes por tipo (F-0685); sem medida, uma linha
// que diz isso, nunca zero.
function ToolsSection({ d }: { d: CostDetail }) {
  const { t } = useT()
  const m = t.costs.tools
  const tl = d.report.tools
  if (!tl) {
    return (
      <section>
        <h2>{m.title}</h2>
        <p className="muted">{m.notMeasured}</p>
      </section>
    )
  }
  const roles = Object.keys(tl.by_role).sort((a, b) => ROLE_ORDER.indexOf(a) - ROLE_ORDER.indexOf(b))
  const subs = Object.entries(tl.subagents ?? {}).sort((a, b) => b[1].count - a[1].count || a[0].localeCompare(b[0]))
  return (
    <section>
      <h2>{m.title}</h2>
      {roles.map((role) => {
        const all: ToolRow[] = Object.entries(tl.by_role[role])
          .map(([name, s]) => ({ name, calls: s.calls, failed: s.failed ?? 0, bytes: s.bytes ?? 0, images: s.images ?? 0 }))
          .sort((a, b) => b.calls - a.calls || a.name.localeCompare(b.name))
        const left = all.slice(TOP_TOOLS)
        const rest = left.length
          ? {
              n: left.length,
              row: left.reduce((x, y) => ({
                ...x,
                calls: x.calls + y.calls,
                failed: x.failed + y.failed,
                bytes: x.bytes + y.bytes,
                images: x.images + y.images,
              })),
            }
          : undefined
        return (
          <div key={role}>
            <h3>{t.costs.roles[role] ?? role}</h3>
            <ToolTable label={m.table(t.costs.roles[role] ?? role)} rows={all.slice(0, TOP_TOOLS)} rest={rest} />
          </div>
        )
      })}
      {subs.length > 0 && (
        <>
          <h3>{m.subagents}</h3>
          <div className="dash-process-scroll">
          <table className="manage-table costs-tools" aria-label={m.subagents}>
            <thead>
              <tr>
                <th>{m.colType}</th>
                <th className="num">{m.colCount}</th>
                <th className="num">{m.colSubCalls}</th>
              </tr>
            </thead>
            <tbody>
              {subs.map(([kind, s]) => (
                <tr key={kind}>
                  <td>
                    <code>{kind}</code>
                  </td>
                  <td className="num">{s.count}</td>
                  <td className="num">{s.calls}</td>
                </tr>
              ))}
            </tbody>
          </table>
          </div>
        </>
      )}
      <p className="muted">{m.note}</p>
    </section>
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
