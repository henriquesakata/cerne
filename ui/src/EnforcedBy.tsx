import type { Enforcement } from './api'
import { useT } from './i18n'

// EnforcedBy (F-0754) lists the checks in the code that confirm the rule of a
// note or decision: where each is, when it fails and, on a note, what another
// agent found when it tried to break the rule. Nothing without a check.
export default function EnforcedBy({ id, on }: { id: string; on?: Enforcement[] }) {
  const { t, lang } = useT()
  // The date reads as the one of the header, in the same page (DocAuthors).
  const day = (iso: string) => new Date(iso).toLocaleDateString(lang, { timeZone: 'UTC' })
  if (!on?.length) return null
  return (
    <section className="backlinks-section">
      <h2 className="backlinks-title">{t.enforced.title}</h2>
      <ul className="enforced-list">
        {on.map((e) => {
          const k = e.check
          const rare = k?.attempts.filter((a) => a.rare).length ?? 0
          const state = e.state && t.enforced.state[e.state]
          const why = state && e.state === 'checked' && rare > 0 ? `${state} ${t.enforced.rareCount(rare)}` : state
          return (
            <li key={`${e.file}:${e.line}`}>
              <p>
                <code>{`${e.file}:${e.line}`}</code> · {e.ci ? t.enforced.ciOnly : t.enforced.beforePush}
              </p>
              {why && (
                <p>
                  {k ? `${why} ${t.enforced.by(k.model ? `${k.model} (${k.by})` : k.by, day(k.at))}` : why}
                  {k?.mark_author === 'unknown' && ` ${t.enforced.authorUnknown}`}
                </p>
              )}
              {why && e.state !== 'checked' && (
                <p>
                  {t.enforced.ask} <code>{`cerne note check ${id}`}</code>
                </p>
              )}
              {k && (
                <details>
                  <summary>{t.enforced.tried(k.attempts.length)}</summary>
                  <ul>
                    {k.attempts.map((a, i) => (
                      <li key={i}>
                        {!a.caught && a.bypass ? (
                          <>
                            <strong>{t.enforced.bypassed}</strong> <code>{a.bypass}</code>: {a.tried}
                          </>
                        ) : (
                          <>
                            <strong>{a.caught ? t.enforced.caught : a.rare ? t.enforced.rare : t.enforced.passed}</strong> {a.tried}
                          </>
                        )}
                        {a.rare && <p>{`${t.enforced.whyRare} ${a.rare}`}</p>}
                        <pre>{a.output ? `$ ${a.command}\n${a.output}` : `$ ${a.command}`}</pre>
                      </li>
                    ))}
                  </ul>
                </details>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}
