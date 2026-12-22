import type { ReactNode } from 'react'
import { fetchCostDetail, type CostCounters, type CostDetail, type CostFeature } from './api'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { useT } from './i18n'
import { fmtBytes, fmtDur, fmtPct, fmtRate, fmtTok } from './costFormat'
import { ROLE_ORDER } from './costStats'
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
