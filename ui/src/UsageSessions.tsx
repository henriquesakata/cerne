import type { UsageReport } from './api'
import { FixBlock } from './Harness'
import { useInstant, useT } from './i18n'
import { shellQuote, tried } from './Usage'

// What only the order of an agent's calls shows (F-0664), inside "Onde os
// agentes erram": the same failure again, the call after a gate refusal, how
// sessions begin. Each part appears only with data; no table, so the counts
// of the F-0591 table stay the only ones there. The calls with no session
// close the parts: placed first, the note read as part of Human gates.
export default function CallSessions({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const instant = useInstant()
  const m = t.usage.calls.sessions
  const s = rep.calls.sessions
  // A log read without call stats serializes null lists.
  const repeated = s.repeated ?? []
  const afterRefusal = s.after_refusal ?? []
  const otherStarts = s.other_starts ?? []
  return (
    <>
      {repeated.length > 0 && (
        <div>
          <h3>{m.repeated}</h3>
          <ul className="usage-gaps usage-sessions">
            {repeated.map((e) => {
              const what = tried(e)
              return (
                <li key={`${e.cmd}|${e.class}|${e.word ?? ''}`}>
                  <span>{m.repeatedText(<code>{`cerne ${what}`}</code>, t.usage.calls.cls[e.class] ?? e.class, e.count)}</span>
                  <FixBlock command={`cerne guide ${shellQuote(what)}`} label={t.usage.calls.copyGuide(what)} />
                </li>
              )
            })}
          </ul>
        </div>
      )}
      {afterRefusal.length > 0 && (
        <div>
          <h3>{m.afterRefusal}</h3>
          <ul className="dash-list usage-sessions">
            {afterRefusal.map((a) => (
              <li key={`${a.cmd}|${a.class}|${a.next}`}>
                <span>{m.afterText(<code>{`cerne ${a.cmd}`}</code>, a.next ? <code>{`cerne ${a.next}`}</code> : null)}</span>
                <span className="dash-num">
                  {a.count} · {instant(a.last, 'datetime')}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}
      {s.sessions > 0 && (
        <div>
          <h3>{m.starts}</h3>
          <p>{m.startsText(s.started_right, s.sessions)}</p>
          {otherStarts.length > 0 && (
            <>
              <p className="muted">{m.others}</p>
              <ul className="dash-list usage-sessions">
                {otherStarts.map((o) => (
                  <li key={o.cmd}>
                    <code>{`cerne ${o.cmd}`}</code>
                    <span className="dash-num">{o.count}</span>
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      )}
      {s.no_session > 0 && <p className="muted">{m.noSession(s.no_session)}</p>}
    </>
  )
}
