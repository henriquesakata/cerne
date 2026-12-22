import type { GuideMiss, UsageReport } from './api'
import { FixBlock } from './Harness'
import { useInstant, useT } from './i18n'
import Detail from './UsageDetail'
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

// GuideMisses e GuideGaps são os sinais do guide em "O que fazer agora"
// (F-0676): as respostas que não serviram (têm prova) e as perguntas sem
// seção. A pergunta já vem no comando, como na lacuna de busca ao lado.
export function GuideMisses({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  return (
    <>
      <p>{withCode(t.usage.guide.misses)}</p>
      <MissList misses={guideMisses(rep)} />
    </>
  )
}

export function GuideGaps({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const m = t.usage.guide
  return (
    <>
      <p>{withCode(m.gaps)}</p>
      <ul className="usage-gaps">
        {guideGaps(rep).map((g) => (
          <li key={g.query}>
            <span className="muted">{m.gapCount(g.count)}</span>
            <FixBlock command={`cerne guide ${shellQuote(g.query)}`} label={t.usage.calls.copyGuide(g.query)} />
          </li>
        ))}
      </ul>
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

// MissList lists the answers that did not help, each with the guide command
// to copy: in "O que fazer agora" only (F-0702).
function MissList({ misses }: { misses: GuideMiss[] }) {
  const { t } = useT()
  const m = t.usage.guide
  return (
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
  )
}

export default function GuideBlock({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const instant = useInstant()
  const m = t.usage.guide
  const none = rep.queries.guide_no_section ?? []
  return (
    <Detail title={m.title} count={none.length}>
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
    </Detail>
  )
}
