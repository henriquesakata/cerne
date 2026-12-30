import type { ModelWeights } from './api'
import { useT } from './i18n'

// ModelWeightList is the weights each model's tokens were summed by (F-0776);
// nothing from a server that sends none.
export function ModelWeightList({ list }: { list?: ModelWeights[] | null }) {
  const { t, lang } = useT()
  if (!list?.length) return null
  const n = (v: number) => v.toLocaleString(lang, { maximumFractionDigits: 5 })
  const names = t.costs.weightNames
  return (
    <div className="costs-weights">
      <p>{list.every((w) => w.old) ? t.costs.weightsNone : t.costs.weights}</p>
      <details>
        <summary>{t.costs.weightsList}</summary>
        <div className="dash-process-scroll">
          <table aria-label={t.costs.weightsList}>
            <thead>
              <tr>
                <th>{t.costs.weightsModel}</th>
                {[names.input, names.cache_creation, t.costs.oneHour, names.cache_read, names.output].map((h) => (
                  <th key={h} className="num">{h}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {list.map((w) => (
                <tr key={w.model}>
                  <td>{w.model}{w.old && ` (${t.costs.noPrice})`}</td>
                  {[w.input, w.cache_creation, w.cache_creation_1h || w.cache_creation, w.cache_read, w.output].map((v, i) => (
                    <td key={i} className="num">{n(v)}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  )
}
