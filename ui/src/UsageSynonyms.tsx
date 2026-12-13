import type { SynonymPair, UsageReport } from './api'
import { FixBlock } from './Harness'
import { useT } from './i18n'

// O par de sinônimo em "O que fazer agora" (F-0603 crit. 5 e 6): a busca não
// achou com uma palavra e a mesma sessão achou e leu a nota com outra, duas
// vezes ou mais. Cada par traz o comando que faz a busca trocar a palavra; a
// palavra curta demais para o glossário vem sem comando, com o porquê.

// MIN_FORBID é o mínimo de letras de uma palavra proibida (domain.MinForbidLen).
const MIN_FORBID = 4

export const repeatedPairs = (rep: UsageReport): SynonymPair[] => rep.queries.synonym_pairs.filter((p) => p.count >= 2)

export default function SynonymPairs({ rep }: { rep: UsageReport }) {
  const { t } = useT()
  const m = t.usage.synonyms
  const pairs = repeatedPairs(rep)
  if (pairs.length === 0) return null
  return (
    <div>
      <p>{m.intro}</p>
      <ul className="usage-gaps">
        {pairs.map((p) => (
          <li key={`${p.missed}|${p.found}`}>
            <span className="muted">{m.count(p.count)}</span> {`"${p.missed}" → "${p.found}"`}
            {p.command ? <FixBlock command={p.command} label={m.copy(p.missed)} /> : <p className="muted">{m.short(MIN_FORBID)}</p>}
          </li>
        ))}
      </ul>
    </div>
  )
}
