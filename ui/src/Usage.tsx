import { useEffect, useState, type ReactNode } from 'react'
import { fetchRecentQueries, fetchUsage, type CallError, type QueryCount, type UnreadCount, type UsageKind, type UsageReport } from './api'
import { entityHref } from './entityRoute'
import { FixBlock } from './Harness'
import { useInstant, useT } from './i18n'
import { useProjects } from './live'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import Detail from './UsageDetail'
import DreamBlock from './UsageDream'
import GuideBlock, { GuideGaps, guideGaps, GuideMisses, guideMisses } from './UsageGuide'
import HooksBlock from './UsageHooks'
import { Charts, Indicators } from './UsageOverview'
import SkillsBlock, { neverCalled } from './UsageSkills'
import SpeedBlock from './UsageSpeed'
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

// F-0702: the numbers, what to do and the charts on top; every block of
// before folds below, closed.
export default function Usage() {
  const { t } = useT()
  const [days, setDays] = useState(7)
  const load = useLiveLoad(() => fetchUsage(days), [days])
  const rep = load.data
  return (
    <main className="page">
      <div className="usage-head">
        <h1>{t.usage.title}</h1>
        <div className="usage-period" role="group" aria-label={t.usage.period}>
          {PERIODS.map((n) => (
            <button key={n} type="button" aria-pressed={n === days} className={n === days ? 'active' : undefined} onClick={() => setDays(n)}>
              {t.usage.days(n)}
            </button>
          ))}
        </div>
      </div>
      <p className="counts">{t.usage.subtitle}</p>
      {rep === null ? (
        <LoadPending load={load} message={t.usage.loadError} />
      ) : (
        <>
          <LoadNotice load={load} />
          <Indicators rep={rep} />
          <Signals rep={rep} />
          <Charts rep={rep} />
        </>
      )}
      <h2 className="usage-details-title">{t.usage.details}</h2>
      <RecentQueries />
      {rep !== null && (
        <>
          <CallsBlock rep={rep} />
          <SpeedBlock rep={rep} />
          <QueriesBlock rep={rep} />
          <QueryTable title={t.usage.top} rows={rep.queries.top} />
          <QueryTable title={t.usage.topNoResult} rows={rep.queries.top_no_result} />
          <UnreadTable rep={rep} />
          <GuideBlock rep={rep} />
          <DeliveredBlock rep={rep} />
          <KnowledgeBlock rep={rep} />
          <HooksBlock rep={rep} />
          <SkillsBlock rep={rep} />
          <ToolsBlock rep={rep} />
          <DreamBlock dream={rep.dream} />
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
    <Detail id="usage-recent" title={t.usage.recent} count={rows?.length}>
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
    </Detail>
  )
}

// Signal is one kind of thing to do: a closed line with its count; open, the
// items and the commands to copy.
function Signal({ title, children }: { title: string; children: ReactNode }) {
  return (
    <details className="usage-signal">
      <summary>{title}</summary>
      {children}
    </details>
  )
}

// Signals (critérios 6 a 9): cada sinal termina num comando ou num filtro. Um
// sinal aqui não se repete em outro bloco (F-0702).
function Signals({ rep }: { rep: UsageReport }) {
  const { t, lang } = useT()
  const instant = useInstant()
  const m = t.usage.signals
  const q = rep.queries
  // A gap a shown synonym pair came from has its answer under another word:
  // the pair's advice replaces the note one (F-0603).
  const pairs = repeatedPairs(rep)
  const gaps = q.top_no_result.filter((c) => c.count >= 2 && !pairs.some((p) => p.queries.includes(c.query)))
  const unread = q.top_unread.filter((c) => c.count >= 2 && c.top.length > 0)
  const silent = rep.knowledge.total > 0 && (q.agent_last === null || Date.now() - Date.parse(q.agent_last) > WEEK)
  const undelivered = rep.notes.undelivered
  const misses = guideMisses(rep).length
  const noSection = guideGaps(rep).length
  const skills = rep.skills.unused > 0 ? (rep.skills.skills ?? []).filter(neverCalled) : []
  const quiet = !silent && undelivered + misses + noSection + gaps.length + unread.length + pairs.length + rep.skills.unused === 0
  return (
    <section className="usage-block usage-next">
      <h2>{t.usage.next}</h2>
      <p className="muted">
        {q.log_since === null ? t.usage.noLog : t.usage.countedSince(instant(q.log_since, 'datetime'))}
      </p>
      {quiet && <p>{t.usage.nothingToDo}</p>}
      {silent && (
        <Signal title={m.silent}>
          <p>{t.usage.silent}</p>
          <ul>
            <li>
              <code>cerne hook install</code> — {t.usage.silentHook}
            </li>
            <li>
              <code>cerne mcp</code> — {t.usage.silentMcp}
            </li>
          </ul>
        </Signal>
      )}
      {misses > 0 && (
        <Signal title={m.misses(misses)}>
          <GuideMisses rep={rep} />
        </Signal>
      )}
      {noSection > 0 && (
        <Signal title={m.noSection(noSection)}>
          <GuideGaps rep={rep} />
        </Signal>
      )}
      {gaps.length > 0 && (
        <Signal title={m.gaps(gaps.length)}>
          <p>{t.usage.gaps}</p>
          <ul className="usage-gaps">
            {gaps.map((g) => (
              <li key={g.query}>
                <span className="muted">{t.usage.gapCount(g.count)}</span>
                <FixBlock command={noteCommand(g.query)} label={t.usage.copyGap(g.query)} />
              </li>
            ))}
          </ul>
        </Signal>
      )}
      {unread.length > 0 && (
        <Signal title={m.unread(unread.length)}>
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
        </Signal>
      )}
      {pairs.length > 0 && (
        <Signal title={m.synonyms(pairs.length)}>
          <SynonymPairs rep={rep} />
        </Signal>
      )}
      {undelivered > 0 && (
        <Signal title={m.undelivered(undelivered)}>
          <p>
            {t.usage.undelivered(undelivered)} <a href="#/notes?undelivered">{t.usage.undeliveredLink}</a>
          </p>
        </Signal>
      )}
      {rep.skills.unused > 0 && (
        <Signal title={m.skills(rep.skills.unused)}>
          <p>{t.usage.skills.unused(rep.skills.unused, rep.days, new Intl.NumberFormat(lang).format(rep.skills.unused_bytes))}</p>
          <ul className="usage-gaps">
            {skills.map((s) => (
              <li key={`${s.scope}|${s.name}`}>
                <code>{s.name}</code>
                {rep.skills.demote && s.id && <FixBlock command={`cerne skill demote ${s.id}`} label={t.usage.skills.copyDemote(s.name)} />}
              </li>
            ))}
          </ul>
        </Signal>
      )}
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
    <Detail id="usage-calls" title={m.title} count={c.top_agent_errors.length}>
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
    </Detail>
  )
}

function KnowledgeBlock({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const k = rep.knowledge
  return (
    <Detail title={t.usage.knowledge} count={KINDS.reduce((n, kind) => n + (k.created[kind]?.agent ?? 0) + (k.created[kind]?.human ?? 0), 0)}>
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
    </Detail>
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
    <Detail title={t.usage.queries} count={q.total}>
      <p>{t.usage.queriesTotal(q.total, q.no_result)}</p>
      <div className="usage-splits">
        {split(t.usage.byCommand, q.by_command, (k) => k)}
        {split(t.usage.byChannel, q.by_channel, (k) => t.usage.channel[k] ?? k)}
        {split(t.usage.byActor, q.by_actor, (k) => t.usage.actor[k] ?? k)}
      </div>
    </Detail>
  )
}

function QueryTable({ title, rows }: { title: string; rows: QueryCount[] }) {
  const { t } = useT()
  const instant = useInstant()
  return (
    <Detail title={title} count={rows.length}>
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
    </Detail>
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
    <Detail title={t.usage.topUnread} count={rows.length}>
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
    </Detail>
  )
}

function DeliveredBlock({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const rows = rep.notes.top_delivered
  const instant = useInstant()
  const { use_since: since, measured_deliveries: sent = 0, measured_used: used = 0 } = rep.notes
  return (
    <Detail title={t.usage.delivered} count={rows.length}>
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
    </Detail>
  )
}
