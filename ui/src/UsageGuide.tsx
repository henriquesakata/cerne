import type { UsageReport } from './api'
import { FixBlock } from './Harness'
import { useInstant, useT } from './i18n'
import { shellQuote, tried } from './Usage'
import { withCode } from './withCode'

// As perguntas ao cerne guide (F-0666): as que não acharam seção e as que
// foram seguidas de uma falha de comando na mesma sessão. A resposta de uma
// pergunta sem seção é uma entrada da FAQ do cerne, nunca uma nota do projeto.

// guideGaps são as perguntas sem seção repetidas duas vezes ou mais.
export const guideGaps = (rep: UsageReport) => (rep.queries.guide_no_section ?? []).filter((g) => g.count >= 2)

// guideMisses são as respostas que não serviram (F-0676): cada item já é uma
// pergunta seguida de falha de comando na mesma sessão, então uma vez basta.
export const guideMisses = (rep: UsageReport) => rep.calls.guide_unhelpful ?? []

// GuideGaps são os itens de "O que fazer agora" do guide (F-0676): primeiro as
// respostas que não serviram (têm prova), depois as perguntas sem seção. A
// pergunta já vem no comando, como na lacuna de busca ao lado.
export function GuideGaps({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const m = t.usage.guide
  const gaps = guideGaps(rep)
  const misses = guideMisses(rep)
  return (
    <>
      {misses.length > 0 && (
        <div>
          <p>{withCode(m.misses)}</p>
          <ul className="usage-gaps">
            {misses.map((e) => (
              <li key={`${e.query}|${e.cmd}|${e.word ?? ''}|${e.class}`}>
                <span>
                  {m.unhelpfulText(
                    e.query,
                    e.first ? <Section ref_={e.first} /> : m.noFirst,
                    <code>{`cerne ${tried(e)}`}</code>,
                    t.usage.calls.cls[e.class] ?? e.class,
                    e.count,
                  )}
                </span>
                <FixBlock command={`cerne guide ${shellQuote(e.query)}`} label={t.usage.calls.copyGuide(e.query)} />
              </li>
            ))}
          </ul>
        </div>
      )}
      {gaps.length > 0 && (
        <div>
          <p>{withCode(m.gaps)}</p>
          <ul className="usage-gaps">
            {gaps.map((g) => (
              <li key={g.query}>
                <span className="muted">{m.gapCount(g.count)}</span>
                <FixBlock command={`cerne guide ${shellQuote(g.query)}`} label={t.usage.calls.copyGuide(g.query)} />
              </li>
            ))}
          </ul>
        </div>
      )}
    </>
  )
}

// Section names the first section a question got (<origin>:<title>) in words:
// the origin as a phrase, the help of a command as code, any other title in
// quotes, cut at 90 characters (a FAQ title runs to about 300), whole on hover.
function Section({ ref_ }: { ref_: string }) {
  const { t } = useT()
  const i = ref_.indexOf(':')
  const origin = ref_.slice(0, i)
  const title = ref_.slice(i + 1)
  const short = title.length > 90 ? `${title.slice(0, 89).trimEnd()}…` : title
  return (
    <>
      {t.usage.guide.origin[origin] ?? origin}{' '}
      {origin === 'help' ? <code>{title}</code> : <q title={short === title ? undefined : title}>{short}</q>}
    </>
  )
}

export default function GuideBlock({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const instant = useInstant()
  const m = t.usage.guide
  const none = rep.queries.guide_no_section ?? []
  const unhelpful = rep.calls.guide_unhelpful ?? []
  return (
    <section className="usage-block">
      <h2>{m.title}</h2>
      <div>
        <h3>{m.noSection}</h3>
        {none.length === 0 ? (
          <p className="muted">{t.usage.none}</p>
        ) : (
          <ul className="dash-list">
            {none.map((g) => (
              <li key={g.query}>
                <span>{g.query}</span>
                <span className="dash-num">
                  {g.count} · {instant(g.last, 'datetime')}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
      {unhelpful.length > 0 && (
        <div>
          <h3>{m.unhelpful}</h3>
          <ul className="usage-gaps">
            {unhelpful.map((e) => (
              <li key={`${e.query}|${e.cmd}|${e.word ?? ''}|${e.class}`}>
                <span>
                  {m.unhelpfulText(
                    e.query,
                    e.first ? <Section ref_={e.first} /> : m.noFirst,
                    <code>{`cerne ${tried(e)}`}</code>,
                    t.usage.calls.cls[e.class] ?? e.class,
                    e.count,
                  )}
                </span>
                <FixBlock command={`cerne guide ${shellQuote(e.query)}`} label={t.usage.calls.copyGuide(e.query)} />
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}
