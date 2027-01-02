import { useState, type CSSProperties } from 'react'
import type { CostsReport } from './api'
import { flowLayout, type FlowBand, type FlowItem } from './flowLayout'
import { fmtShare, fmtTok } from './costFormat'
import { modelSeg } from './costStats'
import { useT } from './i18n'
import Detail from './UsageDetail'

// F-0836: where each model spent, from the model to the role and to the level
// of the card. The server adds the cards up (app.CostFlow); this draws.

// What the pointer is on: a band, or one item of a column.
type Spot = { model?: string; role?: string; level?: string }

const same = (spot: Spot, b: FlowBand) =>
  (spot.model === undefined || spot.model === b.model) &&
  (spot.role === undefined || spot.role === b.role) &&
  // a band of the first side adds the levels up: it goes on to the one pointed
  // at when that is a band, and is no part of a level pointed at alone
  (spot.level === undefined || (b.level === undefined ? spot.model !== undefined : spot.level === b.level))

export function CostFlow({ r, filtered }: { r: CostsReport; filtered: boolean }) {
  const { t, lang } = useT()
  const m = t.costs.flow
  const f = r.flow
  if (!f) return null // an older server
  const of = r.features.length
  return (
    <section className="cost-flow">
      <h2>{m.title}</h2>
      {f.cards === 0 ? (
        <p className="muted">{m.none}</p>
      ) : (
        <>
          <p className="muted">
            {[t.costs.roleModels.entered(f.cards, of), ...(of > f.cards ? [m.left(of - f.cards)] : []), m.total(fmtTok(f.weighted, lang))].join(' · ')}
            {filtered && ` ${m.whole}`}
          </p>
          <Chart flow={f} models={r.options.models.map((o) => o.value).filter((v) => v !== 'unknown')} />
          {(r.old_sum || r.roles_old_sum) && <p className="muted">{t.costs.roleModels.otherSum}</p>}
          <Numbers flow={f} />
        </>
      )}
    </section>
  )
}

type Props = { flow: NonNullable<CostsReport['flow']> }

function useNames() {
  const { t } = useT()
  const m = t.costs.flow
  return {
    model: (k: string) => (k === 'unknown' ? t.costs.unknownValue : k),
    role: (k: string) => t.costs.roleModels.roles[k] ?? m.roles[k] ?? k,
    level: (k: string) => m.levels[k] ?? k,
  }
}

function Chart({ flow, models }: Props & { models: string[] }) {
  const { t, lang } = useT()
  const m = t.costs.flow
  const name = useNames()
  const [spot, setSpot] = useState<Spot | null>(null)
  const g = flowLayout(flow.rows, flow.weighted)
  const seg = modelSeg(models)
  // the column of the models fits the longest name, a space and its share
  const longest = Math.max(...g.models.map((i) => name.model(i.key).length))
  const said = (names: string[], value: number) => `${names.join(' → ')}: ${fmtTok(value, lang)} · ${fmtShare(value / flow.weighted)}`

  const bands = (list: FlowBand[]) => (
    <svg viewBox={`0 0 100 ${g.height}`} preserveAspectRatio="none" aria-hidden="true">
      {list.map((b) => (
        <path
          key={`${b.model} ${b.role} ${b.level}`}
          className={`flow-band ${seg(b.model)}${spot ? (same(spot, b) ? ' on' : ' off') : ''}`}
          d={`M0,${b.y0}C50,${b.y0} 50,${b.y1} 100,${b.y1}V${b.y1 + b.h}C50,${b.y1 + b.h} 50,${b.y0 + b.h} 0,${b.y0 + b.h}Z`}
          onMouseEnter={() => setSpot({ model: b.model, role: b.role, level: b.level })}
        />
      ))}
    </svg>
  )
  const column = (kind: 'model' | 'role' | 'level', items: FlowItem[]) => (
    <div className={`flow-column flow-${kind}`}>
      {items.map((i) => (
        <div
          key={i.key}
          className="flow-item"
          style={{ '--y': `${i.y}px`, '--h': `${i.h}px` } as CSSProperties}
          onMouseEnter={() => setSpot({ [kind]: i.key })}
        >
          <span className={`flow-node${kind === 'model' ? ` ${seg(i.key)}` : ''}`} />
          <span className="flow-name">
            {name[kind](i.key)} <b>{fmtShare(i.value / flow.weighted)}</b>
          </span>
        </div>
      ))}
    </div>
  )
  const spotNames = spot && [
    ...(spot.model === undefined ? [] : [name.model(spot.model)]),
    ...(spot.role === undefined ? [] : [name.role(spot.role)]),
    ...(spot.level === undefined ? [] : [name.level(spot.level)]),
  ]
  const spotValue = spot
    ? flow.rows
        .filter((x) => (spot.model ?? x.model) === x.model && (spot.role ?? x.role) === x.role && (spot.level ?? x.level) === x.level)
        .reduce((n, x) => n + x.weighted, 0)
    : 0
  return (
    <>
      <div className="flow-scroll" style={{ '--name': `${longest + 5}ch` } as CSSProperties}>
        <div className="flow-heads" aria-hidden="true">
          {[m.cols.model, m.cols.role, m.cols.level].map((c) => (
            <span key={c}>{c}</span>
          ))}
        </div>
        <div className="flow-chart" role="img" aria-label={m.label} style={{ height: g.height }} onMouseLeave={() => setSpot(null)}>
          {column('model', g.models)}
          {bands(g.first)}
          {column('role', g.roles)}
          {bands(g.second)}
          {column('level', g.levels)}
        </div>
      </div>
      <p className="flow-said muted">{spotNames ? said(spotNames, spotValue) : m.hint}</p>
    </>
  )
}

function Numbers({ flow }: Props) {
  const { t, lang } = useT()
  const m = t.costs.flow
  const name = useNames()
  return (
    <Detail title={m.numbers} count={flow.rows.length}>
      <table aria-label={m.numbers}>
        <thead>
          <tr>
            {[m.cols.model, m.cols.role, m.cols.level, t.costs.cols.weighted, m.cols.share, m.cols.cards].map((c) => (
              <th key={c} scope="col">
                {c}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {flow.rows.map((x) => (
            <tr key={`${x.model} ${x.role} ${x.level}`}>
              <td>{name.model(x.model)}</td>
              <td>{name.role(x.role)}</td>
              <td>{name.level(x.level)}</td>
              <td>{fmtTok(x.weighted, lang)}</td>
              <td>{fmtShare(x.weighted / flow.weighted)}</td>
              <td>{x.cards}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </Detail>
  )
}
