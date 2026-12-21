import { useEffect, useState } from 'react'
import { fetchRecentQueries, fetchUsage, type CallError, type QueryCount, type UnreadCount, type UsageKind, type UsageReport } from './api'
import { entityHref } from './entityRoute'
import { FixBlock } from './Harness'
import { useInstant, useT } from './i18n'
import { useProjects } from './live'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import GuideBlock, { GuideGaps, guideGaps, guideMisses } from './UsageGuide'
import HooksBlock from './UsageHooks'
import SkillsBlock from './UsageSkills'
import ToolsBlock from './UsageTools'
import CallSessions from './UsageSessions'
import SynonymPairs, { repeatedPairs } from './UsageSynonyms'
import { withCode } from './withCode'

// Uso dos agentes (#/usage, F-0590): o que os agentes registraram, o que
// procuraram e o que não acharam, com o que fazer a seguir. Cada bloco é uma
// seção própria, para outro bloco (F-0591) entrar sem mexer nos demais.

const KINDS: UsageKind[] = ['note', 'reference', 'runbook', 'decision', 'research']
const PERIODS = [7, 30]
const WEEK = 7 * 24 * 60 * 60 * 1000

// shellQuote puts q inside double quotes for the shell: there, \ " $ and `
// would still expand.
export const shellQuote = (q: string) => `"${q.replace(/[\\"$`]/g, '\\$&')}"`

// noteCommand is the command that records a gap as a note.
const noteCommand = (q: string) => `cerne note new ${shellQuote(q)}`

// gistCommand is the command that rewrites a note's gist, the text left for
// the owner to write (F-0602 crit. 7).
const gistCommand = (id: string) => `cerne note gist ${id} "<…>"`

// IdRef is an id as a link to its entity's page, or plain text when its kind
// has none. The Search screen's glossary swap uses it too (F-0603).
export function IdRef({ id }: { id: string }) {
  const href = entityHref(id)
  return href ? (
    <a className="usage-id" href={href}>
      {id}
    </a>
  ) : (
    <span className="usage-id">{id}</span>
  )
}

// REVIEW is how many times an agent error repeats before its guidance is
// marked for review (F-0591 crit. 8).
const REVIEW = 3

// tried is what the agent ran, as cerne recognized it: the command path and
// the word it did not know; never an argument value.
export const tried = (e: CallError) => [e.cmd, e.word].filter(Boolean).join(' ')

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
          <CallsBlock rep={load.data} />
          <KnowledgeBlock rep={load.data} />
          <QueriesBlock rep={load.data} />
          <QueryTable title={t.usage.top} rows={load.data.queries.top} />
          <div className="usage-pair">
            <QueryTable title={t.usage.topNoResult} rows={load.data.queries.top_no_result} />
            <UnreadTable rep={load.data} />
          </div>
          <GuideBlock rep={load.data} />
          <DeliveredBlock rep={load.data} />
          <HooksBlock rep={load.data} />
          <SkillsBlock rep={load.data} />
          <ToolsBlock rep={load.data} />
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
  // A gap a shown synonym pair came from has its answer under another word:
  // the pair's advice replaces the note one (F-0603).
  const pairs = repeatedPairs(rep)
  const gaps = q.top_no_result.filter((c) => c.count >= 2 && !pairs.some((p) => p.queries.includes(c.query)))
  const unread = q.top_unread.filter((c) => c.count >= 2 && c.top.length > 0)
  const silent = rep.knowledge.total > 0 && (q.agent_last === null || Date.now() - Date.parse(q.agent_last) > WEEK)
  const undelivered = rep.notes.undelivered
  return (
    <section className="usage-block">
      <h2>{t.usage.next}</h2>
      <p className="muted">
        {q.log_since === null ? t.usage.noLog : t.usage.countedSince(instant(q.log_since, 'datetime'))}
      </p>
      {!silent && undelivered === 0 && gaps.length === 0 && unread.length === 0 && pairs.length === 0 && guideGaps(rep).length === 0 && guideMisses(rep).length === 0 && <p>{t.usage.nothingToDo}</p>}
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
      {unread.length > 0 && (
        <div>
          <p>{t.usage.unread}</p>
          <ul className="usage-gaps">
            {unread.map((u) => {
              const first = u.top[0]
              return (
                <li key={u.query}>
                  <span className="muted">{t.usage.unreadCount(u.count)}</span> {t.usage.unreadFirst(u.query)}: <IdRef id={first} />
                  {first.startsWith('N-') && <FixBlock command={gistCommand(first)} label={t.usage.copyGist(first)} />}
                </li>
              )
            })}
          </ul>
        </div>
      )}
      <SynonymPairs rep={rep} />
      <GuideGaps rep={rep} />
    </section>
  )
}

// CallsBlock (F-0591 critérios 7 a 9; F-0665): a taxa de erro das chamadas de agente,
// as pendências que o cerne achou, à parte, os erros mais repetidos (os de três vezes ou mais com o cerne guide para
// conferir a orientação) e, à parte, o agente esbarrando num gate humano.
function CallsBlock({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const instant = useInstant()
  const c = rep.calls
  const m = t.usage.calls
  return (
    <section className="usage-block">
      <h2 id="usage-calls">{m.title}</h2>
      <p className="muted">{c.log_since === null ? m.noLog : m.since(instant(c.log_since, 'datetime'))}</p>
      <p>{c.by_actor.agent === 0 ? m.noAgent : m.rate(Math.round(c.agent_error_rate * 100), c.agent_errors, c.by_actor.agent)}</p>
      {c.agent_findings > 0 && <p>{m.findings(c.agent_findings)}</p>}
      {c.by_actor.agent > 0 && c.top_agent_errors.length === 0 && <p className="muted">{m.noErrors}</p>}
      {c.top_agent_errors.length > 0 && (
        <table className="manage-table" aria-labelledby="usage-calls">
          <thead>
            <tr>
              <th>{m.colTried}</th>
              <th>{m.colClass}</th>
              <th>{m.colSuggestion}</th>
              <th>{t.usage.colCount}</th>
              <th>{t.usage.colLast}</th>
            </tr>
          </thead>
          <tbody>
            {c.top_agent_errors.map((e) => {
              const what = tried(e)
              return (
                <tr key={`${e.cmd}|${e.class}|${e.word ?? ''}|${e.suggestion ?? ''}`}>
                  <td>
                    <code>{`cerne ${what}`.trim()}</code>
                    {e.count >= REVIEW && (
                      <div>
                        <p className="usage-review">{m.review}</p>
                        <FixBlock command={`cerne guide ${shellQuote(what)}`} label={m.copyGuide(what)} />
                      </div>
                    )}
                  </td>
                  <td>{m.cls[e.class] ?? e.class}</td>
                  <td>{e.suggestion ? <code>{e.suggestion}</code> : m.action[e.class] ? withCode(m.action[e.class]) : '—'}</td>
                  <td>{e.count}</td>
                  <td>{instant(e.last, 'datetime')}</td>
                </tr>
              )
            })}
          </tbody>
        </table>
      )}
      {c.human_gate_hits > 0 && (
        <div>
          <h3>{m.humanGate}</h3>
          <p>{m.humanGateText(c.human_gate_hits)}</p>
          <ul className="dash-list">
            {c.human_gate.map((g) => (
              <li key={g.cmd}>
                <code>{`cerne ${g.cmd}`}</code>
                <span className="dash-num">{g.count}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
      <CallSessions rep={rep} />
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
              <th className="usage-num">{t.usage.colCount}</th>
              <th className="usage-when">{t.usage.colLast}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.query}>
                <td>
                  <a href={`#/search/${encodeURIComponent(r.query)}`}>{r.query}</a>
                </td>
                <td className="usage-num">{r.count}</td>
                <td className="usage-when">{instant(r.last, 'datetime')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}

// UnreadTable (F-0602 crit. 6): as buscas que acharam algo e não levaram a
// nenhuma leitura, com os ids que devolveram como link para a entidade. As
// colunas são as de "Perguntas sem resposta", ao lado: os ids vão sob a
// consulta, e a contagem fica embaixo da lista, como no bloco Conhecimento.
function UnreadTable({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const instant = useInstant()
  const q = rep.queries
  const rows: UnreadCount[] = q.top_unread
  // The list stops at the server's cap: the searches it leaves out are the
  // ones the listed queries do not account for.
  const notListed = q.unread - rows.reduce((n, r) => n + r.count, 0)
  return (
    <section className="usage-block">
      <h2>{t.usage.topUnread}</h2>
      {rows.length === 0 ? (
        <p className="muted">{t.usage.none}</p>
      ) : (
        <table className="manage-table usage-unread">
          <thead>
            <tr>
              <th>{t.usage.colQuery}</th>
              <th className="usage-num">{t.usage.colCount}</th>
              <th className="usage-when">{t.usage.colLast}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.query}>
                <td>
                  <a href={`#/search/${encodeURIComponent(r.query)}`}>{r.query}</a>
                  <div className="usage-returned">
                    <span>{t.usage.colReturned}</span>
                    {r.top.map((id) => (
                      <IdRef key={id} id={id} />
                    ))}
                  </div>
                </td>
                <td className="usage-num">{r.count}</td>
                <td className="usage-when">{instant(r.last, 'datetime')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {q.unread + q.unread_outside > 0 && (
        <p className="muted">
          <span>{t.usage.unreadTotal(q.unread, q.unread_outside)}</span>
          {notListed > 0 && (
            <>
              {' '}
              <span>{t.usage.unreadNotListed(notListed, rows.length)}</span>
            </>
          )}
        </p>
      )}
    </section>
  )
}

function DeliveredBlock({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const rows = rep.notes.top_delivered
  const instant = useInstant()
  const { use_since: since, measured_deliveries: sent = 0, measured_used: used = 0 } = rep.notes
  return (
    <section className="usage-block">
      <h2>{t.usage.delivered}</h2>
      <p className="muted">{since ? t.usage.useSince(instant(since, 'datetime')) : t.usage.useNotMeasured}</p>
      {since && <p>{t.usage.useTotal(sent, used)}</p>}
      {rows.length === 0 ? (
        <p className="muted">{t.usage.none}</p>
      ) : (
        <table className="manage-table">
          <thead>
            <tr>
              <th>{t.usage.colKind}</th>
              <th className="usage-num">{t.usage.colDeliveries}</th>
              {since && <th className="usage-num">{t.usage.colUsed}</th>}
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
                <td className="usage-num">{n.count}</td>
                {since && <td className="usage-num">{n.used ?? 0}</td>}
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
