import { useEffect, useState } from 'react'
import { fetchRecentQueries, fetchUsage, type QueryCount, type UsageKind, type UsageReport } from './api'
import { FixBlock } from './Harness'
import { useInstant, useT } from './i18n'
import { useProjects } from './live'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'

// Uso dos agentes (#/usage, F-0590): o que os agentes registraram, o que
// procuraram e o que não acharam, com o que fazer a seguir. Cada bloco é uma
// seção própria, para outro bloco (F-0591) entrar sem mexer nos demais.

const KINDS: UsageKind[] = ['note', 'reference', 'runbook', 'decision', 'research']
const PERIODS = [7, 30]
const WEEK = 7 * 24 * 60 * 60 * 1000

// noteCommand is the command that records a gap as a note, quoted for the
// shell: inside double quotes, \ " $ and ` would still expand.
const noteCommand = (q: string) => `cerne note new "${q.replace(/[\\"$`]/g, '\\$&')}"`

export default function Usage() {
  const { t } = useT()
  const [days, setDays] = useState(7)
  const load = useLiveLoad(() => fetchUsage(days), [days])
  return (
    <main className="page">
      <h1>{t.usage.title}</h1>
      <p className="counts">{t.usage.subtitle}</p>
      <RecentQueries />
      {load.data === null ? (
        <LoadPending load={load} message={t.usage.loadError} />
      ) : (
        <>
          <LoadNotice load={load} />
          <div className="usage-period" role="group" aria-label={t.usage.period}>
            {PERIODS.map((n) => (
              <button key={n} type="button" aria-pressed={n === days} className={n === days ? 'active' : undefined} onClick={() => setDays(n)}>
                {t.usage.days(n)}
              </button>
            ))}
          </div>
          <Signals rep={load.data} />
          <KnowledgeBlock rep={load.data} />
          <QueriesBlock rep={load.data} />
          <QueryTable title={t.usage.top} rows={load.data.queries.top} />
          <QueryTable title={t.usage.topNoResult} rows={load.data.queries.top_no_result} />
          <DeliveredBlock rep={load.data} />
        </>
      )}
    </main>
  )
}

// RecentQueries (critérios 13 e 14): as 20 últimas, da mais nova para a mais
// velha; o evento "queries" do projeto ativo busca de novo, sem tirar a lista
// da tela enquanto a resposta não chega.
function RecentQueries() {
  const { t } = useT()
  const instant = useInstant()
  const { queries } = useProjects()
  const load = useLiveLoad(fetchRecentQueries)
  const { reload } = load
  useEffect(() => {
    if (queries > 0) void reload()
  }, [queries, reload])
  const rows = load.data
  return (
    <section className="usage-block">
      <h2 id="usage-recent">{t.usage.recent}</h2>
      <p className="muted">{t.usage.recentLive}</p>
      {rows === null ? (
        <LoadPending load={load} message={t.usage.loadError} />
      ) : rows.length === 0 ? (
        <p className="muted">{t.usage.recentEmpty}</p>
      ) : (
        <table className="manage-table" aria-labelledby="usage-recent">
          <thead>
            <tr>
              <th>{t.usage.colTime}</th>
              <th>{t.usage.colActor}</th>
              <th>{t.usage.colChannel}</th>
              <th>{t.usage.colCommand}</th>
              <th>{t.usage.colQuery}</th>
              <th>{t.usage.colResults}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((q, i) => (
              <tr key={`${q.ts}-${i}`}>
                <td>{instant(q.ts, 'short')}</td>
                <td>{t.usage.actor[q.actor] ?? q.actor}</td>
                <td>{t.usage.channel[q.channel] ?? q.channel}</td>
                <td>{q.cmd}</td>
                <td>
                  <a href={`#/search/${encodeURIComponent(q.query)}`} title={t.usage.openSearch(q.query)}>
                    {q.query}
                  </a>
                </td>
                <td>
                  <span className={q.results === 0 ? 'usage-zero' : undefined}>{q.results}</span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}

// Signals (critérios 6 a 9): cada sinal termina num comando ou num filtro.
function Signals({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const instant = useInstant()
  const q = rep.queries
  const gaps = q.top_no_result.filter((c) => c.count >= 2)
  const silent = rep.knowledge.total > 0 && (q.agent_last === null || Date.now() - Date.parse(q.agent_last) > WEEK)
  const undelivered = rep.notes.undelivered
  return (
    <section className="usage-block">
      <h2>{t.usage.next}</h2>
      <p className="muted">
        {q.log_since === null ? t.usage.noLog : t.usage.countedSince(instant(q.log_since, 'datetime'))}
      </p>
      {!silent && undelivered === 0 && gaps.length === 0 && <p>{t.usage.nothingToDo}</p>}
      {silent && (
        <div>
          <p>{t.usage.silent}</p>
          <ul>
            <li>
              <code>cerne hook install</code> — {t.usage.silentHook}
            </li>
            <li>
              <code>cerne mcp</code> — {t.usage.silentMcp}
            </li>
          </ul>
        </div>
      )}
      {undelivered > 0 && (
        <p>
          {t.usage.undelivered(undelivered)} <a href="#/notes?undelivered">{t.usage.undeliveredLink}</a>
        </p>
      )}
      {gaps.length > 0 && (
        <div>
          <p>{t.usage.gaps}</p>
          <ul className="usage-gaps">
            {gaps.map((g) => (
              <li key={g.query}>
                <span className="muted">{t.usage.gapCount(g.count)}</span>
                <FixBlock command={noteCommand(g.query)} label={t.usage.copyGap(g.query)} />
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

function KnowledgeBlock({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const k = rep.knowledge
  return (
    <section className="usage-block">
      <h2>{t.usage.knowledge}</h2>
      <table className="manage-table">
        <thead>
          <tr>
            <th>{t.usage.colKind}</th>
            <th>{t.usage.colAgent}</th>
            <th>{t.usage.colHuman}</th>
          </tr>
        </thead>
        <tbody>
          {KINDS.map((kind) => (
            <tr key={kind}>
              <td>{t.usage.kind[kind]}</td>
              <td>{k.created[kind]?.agent ?? 0}</td>
              <td>{k.created[kind]?.human ?? 0}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className="muted">{t.usage.corrections(k.superseded, k.kept)}</p>
    </section>
  )
}

function QueriesBlock({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const q = rep.queries
  const split = (title: string, m: Record<string, number>, label: (k: string) => string) => (
    <div>
      <h3>{title}</h3>
      <ul className="dash-list">
        {Object.entries(m).map(([k, n]) => (
          <li key={k}>
            <span>{label(k)}</span>
            <span className="dash-num">{n}</span>
          </li>
        ))}
      </ul>
    </div>
  )
  return (
    <section className="usage-block">
      <h2>{t.usage.queries}</h2>
      <p>{t.usage.queriesTotal(q.total, q.no_result)}</p>
      <div className="usage-splits">
        {split(t.usage.byCommand, q.by_command, (k) => k)}
        {split(t.usage.byChannel, q.by_channel, (k) => t.usage.channel[k] ?? k)}
        {split(t.usage.byActor, q.by_actor, (k) => t.usage.actor[k] ?? k)}
      </div>
    </section>
  )
}

function QueryTable({ title, rows }: { title: string; rows: QueryCount[] }) {
  const { t } = useT()
  const instant = useInstant()
  return (
    <section className="usage-block">
      <h2>{title}</h2>
      {rows.length === 0 ? (
        <p className="muted">{t.usage.none}</p>
      ) : (
        <table className="manage-table">
          <thead>
            <tr>
              <th>{t.usage.colQuery}</th>
              <th>{t.usage.colCount}</th>
              <th>{t.usage.colLast}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.query}>
                <td>
                  <a href={`#/search/${encodeURIComponent(r.query)}`}>{r.query}</a>
                </td>
                <td>{r.count}</td>
                <td>{instant(r.last, 'datetime')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}

function DeliveredBlock({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const rows = rep.notes.top_delivered
  return (
    <section className="usage-block">
      <h2>{t.usage.delivered}</h2>
      {rows.length === 0 ? (
        <p className="muted">{t.usage.none}</p>
      ) : (
        <table className="manage-table">
          <thead>
            <tr>
              <th>{t.usage.colKind}</th>
              <th>{t.usage.colDeliveries}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((n) => (
              <tr key={n.id}>
                <td>
                  <a href={`#/n/${encodeURIComponent(n.id)}`}>
                    {n.id} {n.title}
                  </a>
                </td>
                <td>{n.count}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
