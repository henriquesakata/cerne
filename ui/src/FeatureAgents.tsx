import { type ReactNode } from 'react'
import { fetchFeatureAgents, type AgentRole, type AgentSession, type DreamOrigin } from './api'
import { FixBlock } from './Harness'
import { useInstant, useT } from './i18n'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'

// FeatureAgents (F-0486): the sessions of this machine that worked on the card
// — who opened it, wrote each document, implemented or reviewed it — with
// where each one is and, for Claude Code, how to open it again.
// dreamed (B-0171): the dreaming created the card.
export default function FeatureAgents({ id, dreamed }: { id: string; dreamed?: DreamOrigin }) {
  const { t } = useT()
  const load = useLiveLoad(() => fetchFeatureAgents(id), [id])

  const origin = dreamed && <DreamLine origin={dreamed} />
  if (load.data === null) {
    return (
      <Panel>
        {origin}
        <LoadPending load={load} message={t.agents.loadError} />
      </Panel>
    )
  }
  if ('unavailable' in load.data) {
    return (
      <Panel note={dreamed && t.agents.dreamed}>
        {origin}
        <p className="muted">{t.agents.localOnly}</p>
      </Panel>
    )
  }
  const sessions = load.data.sessions
  // The collapsed line says when the latest session acted and which one it
  // was, so the viewer can tell whether opening is worth it (F-0494 crit. 2).
  const latest = latestSession(sessions)
  const note = latest?.info.last
    ? t.agents.latest(t.notif.age((Date.now() - Date.parse(latest.info.last)) / 60000), sessionTitle(latest, t.agents.untitled))
    : dreamed && t.agents.dreamed

  return (
    <Panel count={sessions.length + (dreamed ? 1 : 0)} note={note}>
      {origin}
      <LoadNotice load={load} />
      {sessions.length === 0 ? (
        <p className="muted">{t.agents.none}</p>
      ) : (
        <>
          <p className="muted">{t.agents.intro}</p>
          <ul className="agents-list">
            {sessions.map((s) => (
              <AgentRow key={s.session} s={s} />
            ))}
          </ul>
        </>
      )}
    </Panel>
  )
}

function DreamLine({ origin }: { origin: DreamOrigin }) {
  const { t } = useT()
  return (
    <p>
      {t.agents.dreamed}
      {origin.work && (
        <>
          {' '}
          {t.agents.dreamedOn} <a href="#/activity">{origin.work}</a>
          {origin.work_title && ` — ${origin.work_title}`}
        </>
      )}
    </p>
  )
}

// Panel (F-0494) starts collapsed: most visits come to read the documents
// below it. A native <details> gives the click, the keyboard and the expanded
// state, and keeps its content mounted. Every branch renders it at the root, so the open state the
// viewer chose outlives the load.
function Panel({ count, note, children }: { count?: number; note?: string; children: ReactNode }) {
  const { t } = useT()
  return (
    <details className="agents">
      <summary>
        <h2>{t.agents.title}</h2>
        {count !== undefined && <span className="column-count">{count}</span>}
        {note && (
          <span className="agents-latest" title={note}>
            {note}
          </span>
        )}
      </summary>
      {children}
    </details>
  )
}

// latestSession is the session that acted last on the card; with no activity
// time anywhere, the first listed.
function latestSession(sessions: AgentSession[]): AgentSession | null {
  const timed = sessions.reduce<AgentSession | null>(
    (a, s) => (s.info.last && (!a || Date.parse(s.info.last) > Date.parse(a.info.last ?? '')) ? s : a),
    null,
  )
  return timed ?? sessions[0] ?? null
}

// sessionTitle is the title the Claude Code app shows; a session with none
// (`claude -p`, another harness) is named by its id's first 8 characters, so
// two of them never read the same.
function sessionTitle(s: AgentSession, untitled: (short: string) => string): string {
  return s.info.title || untitled(s.session.slice(0, 8))
}

// shellQuote single-quotes s for a POSIX shell: the folder comes from a
// transcript, and a pasted command must never expand what is inside it.
function shellQuote(s: string): string {
  return `'${s.replaceAll("'", `'\\''`)}'`
}

// resumeCommand opens the session again from its folder. Only a Claude Code
// session resumes with claude.
function resumeCommand(s: AgentSession): string | null {
  if (s.harness !== 'claude-code') return null
  const resume = `claude --resume ${s.session}`
  return s.info.cwd ? `cd ${shellQuote(s.info.cwd)} && ${resume}` : resume
}

function AgentRow({ s }: { s: AgentSession }) {
  const { t } = useT()
  const instant = useInstant()
  const title = sessionTitle(s, t.agents.untitled)
  const role = (r: AgentRole) => {
    const what = t.agents.role(r.kind, r.work ?? '', r.work_title ?? '')
    return r.agent ? `${what} (${t.agents.subagent(r.agent_type ?? '')})` : what
  }
  const resume = resumeCommand(s)
  return (
    <li className="agents-row">
      <strong>{title}</strong>
      <p>{s.roles.map(role).join(' · ')}</p>
      {s.info.found ? (
        <p className="muted">
          {s.info.cwd && <code>{s.info.cwd}</code>}
          {s.info.branch && (
            <>
              {' · '}
              {t.agents.branch} <code>{s.info.branch}</code>
            </>
          )}
          {s.info.pr && (
            <>
              {' · '}
              <a href={s.info.pr} target="_blank" rel="noreferrer">
                {s.info.pr}
              </a>
            </>
          )}
          {s.info.last && (
            <>
              {' · '}
              {t.agents.lastActivity(instant(s.info.last, 'full'))}
            </>
          )}
        </p>
      ) : (
        <p className="muted">{t.agents.noTranscript(s.session, s.harness)}</p>
      )}
      {resume && <FixBlock command={resume} label={t.agents.resume} />}
    </li>
  )
}
