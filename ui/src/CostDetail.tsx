import { useEffect, useState, type ReactNode } from 'react'
import { fetchCostDetail, fetchCosts, type CostCounters, type CostDetail, type CostFeature, type CostsReport } from './api'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { useT } from './i18n'
import { fmtBytes, fmtDur, fmtMs, fmtPct, fmtRate, fmtShare, fmtTimes, fmtTok } from './costFormat'
import { activityTime, agentSeconds, levelPosition, ROLE_ORDER, roleSeg, tokenTypes, topTools, type LevelPosition } from './costStats'
import { LevelHistogram, ReviewTrail } from './CostCharts'
import { Bars } from './UsageCharts'
import Detail from './UsageDetail'
import { CardCombos } from './RoleModels'
import { ModelWeightList } from './ModelWeightList'
import { COUNTERS, modelList, ordered, Stacked, ToolTable, type ToolRow } from './Costs'

// The cost page of one card (#/costs/<id>), read only.

const TOP_TOOLS = 10 // as ferramentas listadas por papel (F-0685)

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
export function CostDetailPage({ id }: { id: string }) {
  const { t, lang } = useT()
  const load = useLiveLoad(() => fetchCostDetail(id), [id])
  const d = load.data
  // How many times the line above asked for the unattributed detail (F-0705).
  const [asked, setAsked] = useState(0)
  useEffect(() => {
    // after Detail opened itself
    if (asked) document.getElementById('costs-other')!.closest('summary')!.focus()
  }, [asked])
  // The list gives the level's cards, the weights and the minimum sample. It is
  // ten times slower than the card (F-0704), so it starts after it and nothing
  // waits for it.
  const query = d ? new URLSearchParams({ level: d.level || 'unknown' }).toString() : ''
  const list = useLiveLoad(async () => (query ? fetchCosts(query) : new Promise<CostsReport>(() => {})), [query])
  if (!d) return <LoadPending load={load} message={t.costs.loadOneError} />
  const m = t.costs.card
  const level = d.level ? (t.costs.levels[d.level] ?? d.level) : ''
  // An answer without the fields (another server) counts as a failure.
  const cmp = list.data?.features ? list.data : null
  // A refresh that fails leaves the comparison already on screen.
  const failure = cmp ? null : (list.error ?? (list.data ? m.incomplete : null))
  // The level's cards and this one in one sum: the flat one when either side is
  // in it, by the flat totals each carries (F-0776).
  const oldSides = !!(cmp?.old_sum || d.old_total)
  const sided = <T extends CostFeature>(f: T): T => (oldSides ? { ...f, weighted: f.weighted_flat } : f)
  const here = sided(d)
  const peers = cmp?.features.map(sided) ?? []
  const position = cmp && d.level ? levelPosition(here, peers, cmp.min_sample) : null
  const tokens = tokenTypes(d.weighted_by_type)
  const old = (part: 'roles' | 'efforts') => d.old_sum?.includes(part) && <p className="muted">{t.costs.oldSum}</p>
  const agent = d.time ? agentSeconds(d.time) : 0
  const activity = activityTime(d.time)
  const tools = topTools(d.report.tools)
  const byRole = d.by_role && Object.keys(d.by_role).length > 0
  const name = (k: string) => (k === 'unknown' ? t.costs.unknownValue : k)
  const role = (k: string) => t.costs.roles[k] ?? k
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
          {`${t.costs.filterNames.level}: ${level || t.costs.unknownValue}`}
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
      {d.old_total && <p className="muted">{t.costs.oldCard}</p>}
      <Indicators d={d} position={position} oldRatio={oldSides && !d.old_total} />
      {!!d.weighted_unattributed && (
        <p className="muted costs-outside">
          {m.leftOut(fmtTok(d.weighted_unattributed, lang) + (!d.old_total && d.old_sum?.includes('unattributed') ? ` (${t.costs.oldSumShort})` : ''))}{' '}
          <button type="button" onClick={() => setAsked(asked + 1)}>
            {m.seeLeftOut}
          </button>
        </p>
      )}
      <section className="costs-compare-level">
        <h2>{d.level ? m.level(level) : m.noLevelTitle}</h2>
        {!d.level ? (
          <p className="muted">{m.noLevel}</p>
        ) : failure ? (
          <p className="muted">{m.failed(failure)}</p>
        ) : !cmp || !position ? (
          <p className="muted costs-reserved" role="status">
            {m.loading}
          </p>
        ) : 'small' in position ? (
          <p className="muted">{m.small(position.small, level, cmp.min_sample)}</p>
        ) : (
          <>
            <LevelHistogram card={here} group={peers} position={position} level={level} since={cmp.since} until={cmp.until} />
            {oldSides && <p className="muted">{m.oldComparison}</p>}
          </>
        )}
      </section>
      <div className="costs-three">
        <section>
          <h2>{t.costs.byRole}</h2>
          {byRole ? (
            <>
              <Stacked
                entries={ordered(d.weighted_by_role).map(([k, v]) => [k, role(k), v])}
                label={(parts) => `${t.costs.byRole}: ${parts}`}
                listLabel={t.costs.byRole}
                segOf={roleSeg}
              />
              {/* F-0705: with no main thread bound, the shares are of the others only; an
                  unmeasured part may hold it, so then nothing is said */}
              {!d.weighted_by_role.main && !d.weighted_by_role.unknown && <p className="muted">{m.noMain}</p>}
              {old('roles')}
            </>
          ) : (
            <p className="muted">{t.costs.notMeasured}</p>
          )}
        </section>
        {(
          [
            [t.costs.byModel, d.weighted_by_model],
            [t.costs.byEffort, d.weighted_by_effort],
          ] as const
        ).map(([title, weighted]) => (
          <section key={title}>
            <h2>{title}</h2>
            <Stacked entries={ordered(weighted).map(([k, v]) => [k, name(k), v])} label={(parts) => `${title}: ${parts}`} listLabel={title} />
            {title === t.costs.byEffort && old('efforts')}
          </section>
        ))}
      </div>
      {!!d.combos?.length && <CardCombos combos={d.combos} otherSum={!!d.old_total || !!d.old_sum?.includes('roles')} />}
      <div className="costs-bars-grid costs-pairs">
        <section>
          <h2>{m.byToken}</h2>
          {tokens ? (
            <Bars
              name={m.byToken}
              bars={tokens.map((x) => ({
                key: x.key,
                label: t.costs.weightNames[x.key as keyof CostCounters],
                value: x.value,
                text: `${fmtShare(x.value / (d.weighted || 1))} · ${fmtTok(x.value, lang)}`,
              }))}
            />
          ) : (
            <p className="muted">{m.noWeights}</p>
          )}
          <ModelWeightList list={d.model_weights} />
        </section>
        <section>
          <h2>{m.byActivity}</h2>
          {activity ? (
            <Bars
              name={m.byActivity}
              bars={activity.map((x) => ({
                key: x.key,
                label: t.costs.activityNames[x.key] ?? x.key,
                value: x.value,
                text: `${fmtShare(x.value / (agent || 1))} · ${fmtDur(x.value)}`,
              }))}
            />
          ) : (
            <p className="muted">{t.costs.notMeasured}</p>
          )}
        </section>
        <section>
          <h2>{m.topTools}</h2>
          {tools ? (
            <Bars
              name={m.topTools}
              bars={[
                ...tools.top.map((x) => ({
                  key: x.name,
                  label: <code>{x.name}</code>,
                  title: x.name,
                  value: x.calls,
                  text: m.toolValue(x.calls, x.failed),
                })),
                ...(tools.rest
                  ? [
                      {
                        key: '',
                        label: t.costs.tools.other(tools.rest.n),
                        value: tools.rest.calls,
                        text: m.toolValue(tools.rest.calls, tools.rest.failed),
                        tone: 'faint' as const,
                      },
                    ]
                  : []),
              ]}
            />
          ) : (
            <p className="muted">{t.costs.notMeasured}</p>
          )}
        </section>
        <section>
          <h2>{m.review}</h2>
          <ReviewTrail passes={d.critic_passes} rounds={d.round_list} />
        </section>
      </div>
      <h2 className="usage-details-title">{t.costs.details}</h2>
      <Detail title={m.tokenTables}>
        <TokenTables d={d} />
      </Detail>
      <Detail title={t.costs.time}>
        <TimeSection d={d} />
      </Detail>
      <Detail title={t.costs.tools.title} count={tools ? tools.top.length + (tools.rest?.n ?? 0) : undefined}>
        <ToolsSection d={d} />
      </Detail>
      <Detail title={t.costs.friction.title}>
        <FrictionSection d={d} />
      </Detail>
      <Detail title={t.costs.cerne.title}>
        <CerneSection d={d} />
      </Detail>
      <Detail title={t.costs.criticPasses} count={d.critic_passes?.length || undefined}>
        <CriticPasses d={d} />
      </Detail>
      <Detail title={t.costs.reworkTitle} count={d.rework?.total}>
        <ReworkSection d={d} />
      </Detail>
      <Detail id="costs-other" title={m.other} openOn={asked}>
        <Others d={d} />
      </Detail>
    </main>
  )
}

// Indicators: the card's four numbers (F-0704), each with what gives it sense.
// A measure the card does not have says so, never zero.
function Indicators({ d, position, oldRatio }: { d: CostDetail; position: LevelPosition | null; oldRatio: boolean }) {
  const { t, lang } = useT()
  const m = t.costs.card
  const none = t.costs.notMeasured
  const ratio = position && !('small' in position) ? position.ratio : null
  const compactions = d.report.friction?.compactions
  const played = d.round_list ?? []
  const items: [string, string, string?][] = [
    [
      t.costs.cols.weighted,
      fmtTok(d.weighted, lang),
      ratio === null ? undefined : m.times(fmtTimes(ratio, lang)) + (oldRatio ? ` · ${t.costs.oldSumShort}` : ''),
    ],
    [t.costs.cols.active, d.time ? fmtDur(agentSeconds(d.time)) : none, d.time ? m.subagents(fmtDur(d.time.sidechain_time?.active_seconds ?? 0)) : undefined],
    [t.costs.cols.cache, fmtRate(d.cache_rate), compactions === undefined ? m.noCompactions : m.compactions(compactions)],
    [
      t.costs.cols.gauntlet,
      d.gauntlet_share === null ? none : fmtPct(d.gauntlet_share),
      [
        played.length === 0 ? m.noRound : m.rounds(played.length, t.costs.outcomes[played[played.length - 1].outcome]),
        // flat parts beside a total that is not
        !d.old_total && d.old_sum?.includes('roles') && t.costs.oldSumShort,
      ]
        .filter(Boolean)
        .join(' · '),
    ],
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

// TokenTables: the raw counters behind the three bars.
function TokenTables({ d }: { d: CostDetail }) {
  const { t, lang } = useT()
  // Weighted values carry the 0.1 of a cache read: whole tokens are enough.
  const num = (v: number) => v.toLocaleString(lang, { maximumFractionDigits: 0 })
  const table = (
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
    // The parts of a breakdown in the old sum add up to their own total, never
    // to the card's: shares and the total row stay in one unit (F-0776).
    const sum = whole ? d.weighted : rows.reduce((a, [k]) => a + (weighted[k] ?? 0), 0)
    return (
      <>
        <h3>{title}</h3>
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
                  <td className="num">{fmtPct(sum ? (weighted[k] ?? (whole ? d.weighted : 0)) / sum : 0)}</td>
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
                <td className="num">{num(sum)}</td>
                <td className="num">100%</td>
                {rates && <td className="num">{fmtRate(d.cache_rate)}</td>}
              </tr>
            </tbody>
          </table>
        </div>
      </>
    )
  }
  const name = (k: string) => (k === 'unknown' ? t.costs.unknownValue : k)
  return (
    <>
      {table(t.costs.byRole, d.by_role, d.weighted_by_role, (k) => t.costs.roles[k] ?? k, d.cache_rate_by_role)}
      {table(t.costs.byModel, d.by_model, d.weighted_by_model, name, d.cache_rate_by_model)}
      {table(t.costs.byEffort, d.by_effort, d.weighted_by_effort, name)}
    </>
  )
}

function CriticPasses({ d }: { d: CostDetail }) {
  const { t } = useT()
  if ((d.critic_passes ?? []).length === 0) return <p className="muted">{t.costs.noCritic}</p>
  return (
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
  )
}

function Others({ d }: { d: CostDetail }) {
  const { t, lang } = useT()
  const line = (c: CostCounters) => COUNTERS.map((k) => `${t.costs.weightNames[k]} ${c[k].toLocaleString(lang, { maximumFractionDigits: 0 })}`).join(' · ')
  return (
    <dl className="costs-raw">
      <div>
        <dt>{t.costs.sidechain}</dt>
        <dd>{line(d.report.sidechain)}</dd>
      </div>
      <div>
        <dt>{t.costs.unattributed}</dt>
        <dd>
          {d.weighted_unattributed !== undefined && `${t.costs.rawCols.weighted} ${fmtTok(d.weighted_unattributed, lang)} · `}
          {line(d.report.unattributed)} <span className="muted">({t.costs.unattributedNote})</span>
          {d.old_sum?.includes('unattributed') && <span className="muted"> {t.costs.oldSum}</span>}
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
  )
}

// TimeSection: o tempo ativo do agente por fase e por atividade (F-0528); sem
// medida, uma linha que diz isso — nunca zero.
function TimeSection({ d }: { d: CostDetail }) {
  const { t } = useT()
  const tm = d.time
  if (!tm) {
    return (
      <>
        <p className="muted">{t.costs.timeNotMeasured}</p>
      </>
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
    <>
      <p>{t.costs.timeLine(fmtDur(tm.active_seconds), fmtDur(tm.wall_seconds), fmtDur(tm.human_wait_seconds))}</p>
      {table(t.costs.timeByPhase, tm.by_phase, t.costs.phaseNames, ['spec', 'plano', 'implementação', 'revisão', 'sem fase'])}
      {table(t.costs.timeByActivity, tm.by_activity, t.costs.activityNames)}
      {side && <p className="muted">{t.costs.timeSidechain(fmtDur(side.active_seconds))}</p>}
    </>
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
      <>
        <p className="muted">{m.notMeasured}</p>
      </>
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
    <>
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
    </>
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
    <>
      <p className={r && r.total > 0 ? undefined : 'muted'}>
        {!r ? t.costs.reworkNotMeasured : r.total === 0 ? t.costs.reworkNone : `${t.dashboard.reworkTopTotal(r.total)} — ${list}`}
      </p>
    </>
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
      <>
        <p className="muted">{m.notMeasured}</p>
      </>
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
    <>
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
      <CerneTime c={c} />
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
    </>
  )
}

// CerneTime: cada comando do cerne do card com o tempo que levou e o que escreveu,
// do que mais demorou para o que menos demorou, e os totais (F-0781); o que não
// tem medida diz isso, nunca zero.
function CerneTime({ c }: { c: NonNullable<CostDetail['report']['cerne']> }) {
  const { t, lang } = useT()
  const m = t.costs.cerne
  if (!c.by_command) return <p className="muted">{m.timeNotMeasured}</p>
  const rows = Object.entries(c.by_command).sort(
    (a, b) => (b[1].ms ?? -1) - (a[1].ms ?? -1) || b[1].calls - a[1].calls || a[0].localeCompare(b[0]),
  )
  const num = (n: number) => new Intl.NumberFormat(lang).format(n)
  const cells = (calls: number, x?: { ms?: number; bytes?: number }) => (
    <>
      <td className="num">{num(calls)}</td>
      <td className={x?.ms === undefined ? 'num costs-unmeasured' : 'num'}>
        {x?.ms === undefined ? t.costs.notMeasured : fmtMs(x.ms, lang)}
      </td>
      <td className={x?.ms === undefined ? 'num costs-unmeasured' : 'num'}>
        {x?.ms === undefined ? t.costs.notMeasured : fmtBytes(x.bytes ?? 0, lang)}
      </td>
    </>
  )
  return (
    <>
      <div className="dash-process-scroll">
        <table aria-label={m.byTime}>
          <thead>
            <tr>
              <th>{m.colCommand}</th>
              <th className="num">{m.calls}</th>
              <th className="num">{m.colTime}</th>
              <th className="num">{m.colBytes}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map(([k, v]) => (
              <tr key={k}>
                <th scope="row">{k === '' ? m.unknownCommand : <code>{k}</code>}</th>
                {cells(v.calls, v)}
              </tr>
            ))}
            <tr className="costs-total">
              <th scope="row">{t.costs.total}</th>
              {cells(
                rows.reduce((n, [, v]) => n + v.calls, 0),
                c.total,
              )}
            </tr>
          </tbody>
        </table>
      </div>
      {!!c.unmeasured && <p className="muted">{m.unmeasured(c.unmeasured)}</p>}
      <p className="muted">{m.timeNote}</p>
    </>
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
      <>
        <p className="muted">{m.notMeasured}</p>
      </>
    )
  }
  const roles = Object.keys(tl.by_role).sort((a, b) => ROLE_ORDER.indexOf(a) - ROLE_ORDER.indexOf(b))
  const subs = Object.entries(tl.subagents ?? {}).sort((a, b) => b[1].count - a[1].count || a[0].localeCompare(b[0]))
  return (
    <>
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
    </>
  )
}
