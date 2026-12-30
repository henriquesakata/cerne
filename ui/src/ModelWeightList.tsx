import type { ModelWeights } from './api'
import { useT } from './i18n'

const RATES = ['input', 'cache_creation', 'cache_read', 'output'] as const

// ModelWeightList is the weights each model's tokens were summed by (F-0776);
// nothing from a server that sends none.
export function ModelWeightList({ list }: { list?: ModelWeights[] | null }) {
  const { t, lang } = useT()
  if (!list?.length) return null
  const n = (v: number) => v.toLocaleString(lang, { maximumFractionDigits: 5 })
  return (
    <div className="costs-weights">
      <p>{t.costs.weights}</p>
      <ul aria-label={t.costs.weightsList}>
        {list.map((w) => (
          <li key={w.model}>
            {`${w.model}: ${RATES.map((k) => `${t.costs.weightNames[k]} ${n(w[k])}`).join(' · ')}`}
            {!!w.cache_creation_1h && w.cache_creation_1h !== w.cache_creation && ` · ${t.costs.oneHour} ${n(w.cache_creation_1h)}`}
            {w.old && ` (${t.costs.noPrice})`}
          </li>
        ))}
      </ul>
    </div>
  )
}
