import type { CostCombo, CostsReport, RoleGroup, RolePart } from './api'
import { fmtDur, fmtPct, fmtShare, fmtTok } from './costFormat'
import { useT } from './i18n'
import { Bars, type Bar } from './UsageCharts'

// F-0829: what each model and effort cost in one role, next to the rework of
// the cards. The server groups and counts (app.RoleComparison); this draws.

const ROLES = ['builder', 'critic', 'judge', 'main']

function usePairName() {
  const { t } = useT()
  const m = t.costs.roleModels
  return (model: string, effort: string, none: string) => (!model ? none : `${model} · ${effort === 'unknown' ? m.unknownEffort : effort}`)
}

export function RoleModels({ r, role: asked, level, onRole }: { r: CostsReport; role: string | null; level: string | null; onRole: (role: string) => void }) {
  const { t } = useT()
  const m = t.costs.roleModels
  if (!r.role_models) return null // an older server
  const role = asked && ROLES.includes(asked) ? asked : ROLES[0]
  const c = r.role_models[role]
  const x = c.excluded
  const total = c.entered + x.no_level + x.other_level + x.no_split + x.no_role
  const left = (
    [
      [x.no_level, m.noLevel],
      [x.other_level, m.otherLevel],
      [x.no_split, m.noSplit],
      [x.no_role, m.noRole(m.roleIn[role])],
    ] as const
  ).filter(([n]) => n > 0)
  return (
    <section className="role-models">
      <div className="role-head">
        <h2>{m.title}</h2>
        <div className="role-pick" role="group" aria-label={m.pick}>
          {ROLES.map((k) => (
            <button key={k} type="button" className={k === role ? 'filter active' : 'filter'} aria-pressed={k === role} onClick={() => onRole(k)}>
              {m.roles[k]}
            </button>
          ))}
        </div>
      </div>
      <p className="muted role-counts">
        {c.level && `${m.level(t.costs.levels[c.level] ?? c.level)} · `}
        {[m.entered(c.entered, total), ...left.map(([n, why]) => `${n} ${why}`)].join(' · ')}
      </p>
      {c.groups.length === 0 ? (
        <p className="muted">{level === 'unknown' ? m.unknownLevel : m.none}</p>
      ) : (
        <>
          {!c.comparable && <p>{m.notYet(r.min_sample)}</p>}
          <Charts groups={c.groups} />
          <Groups groups={c.groups} />
        </>
      )}
      <p className="muted">
        {m.notDrawn}
        {(r.old_sum || r.roles_old_sum) && ` ${m.otherSum}`}
      </p>
    </section>
  )
}

const groupKey = (g: RoleGroup) => `${g.model} ${g.effort}`

// Charts: the three measures of the same groups, in the same order.
function Charts({ groups }: { groups: RoleGroup[] }) {
  const { t, lang } = useT()
  const m = t.costs.roleModels
  const name = usePairName()
  const bars = (of: (g: RoleGroup) => { value: number; text: string }): Bar[] =>
    groups.map((g) => ({
      key: groupKey(g),
      dim: g.small,
      label: (
        <>
          {name(g.model, g.effort, m.mixed)}
          {g.small && ' '}
          {g.small && <span className="role-few">{m.few}</span>}
        </>
      ),
      ...of(g),
    }))
  const charts: [string, Bar[], number?][] = [
    [m.cost, bars((g) => ({ value: g.median, text: m.costText(fmtTok(g.median, lang), fmtTok(g.sum, lang), g.n) }))],
    [
      m.rework,
      bars((g) => ({ value: g.rework ? g.rework.with / g.rework.of : 0, text: g.rework ? m.of(g.rework.with, g.rework.of) : m.notMeasured })),
      1,
    ],
    [
      m.time,
      bars((g) => ({
        value: g.time?.median ?? 0,
        text: !g.time ? m.notMeasured : fmtDur(Math.round(g.time.median)) + (g.time.n < g.n ? ` ${m.timed(g.time.n, g.n)}` : ''),
      })),
    ],
  ]
  return (
    <div className="role-charts">
      {charts.map(([title, list, max]) => (
        <div key={title}>
          <h3>{title}</h3>
          <Bars name={title} bars={list} max={max} />
        </div>
      ))}
    </div>
  )
}

// Groups: each group closed, with the critic's and the judge's part said, and
// its cards inside.
function Groups({ groups }: { groups: RoleGroup[] }) {
  const { t, lang } = useT()
  const m = t.costs.roleModels
  const name = usePairName()
  const part = (what: string, p: RolePart | null) => (p ? m.part(what, p.with, p.of) : `${what}: ${m.notMeasured}`)
  const pairs = (list: CostCombo[]) => list.map((p) => `${name(p.model, p.effort, m.notMeasured)} ${fmtShare(p.share)}`).join(', ')
  return (
    <ul className="role-groups">
      {groups.map((g) => (
        <li key={groupKey(g)}>
          <details>
            <summary>
              {`${name(g.model, g.effort, m.mixedWhy)} · ${t.costs.cards(g.n)} · ${part(m.critic, g.critic)} · ${part(m.judge, g.judge)}`}
            </summary>
            <ul>
              {g.cards.map((f) => (
                <li key={f.id}>
                  <a href={`#/costs/${encodeURIComponent(f.id)}`}>{`${f.id} ${f.title}`}</a>{' '}
                  <span className="muted">
                    {m.card(
                      fmtTok(f.weighted, lang),
                      f.agent_seconds === null ? m.notMeasured : fmtDur(f.agent_seconds),
                      f.rework === null ? m.notMeasured : String(f.rework),
                    )}
                    {f.pairs.length > 1 && ` · ${pairs(f.pairs)}`}
                  </span>
                </li>
              ))}
            </ul>
          </details>
        </li>
      ))}
    </ul>
  )
}

// CardCombos: who worked on one card, a bar per role, model and effort, all on
// one scale. The roles are named as in the bars by role above it.
export function CardCombos({ combos, otherSum }: { combos: CostCombo[]; otherSum: boolean }) {
  const { t, lang } = useT()
  const m = t.costs.roleModels
  const name = usePairName()
  const max = Math.max(...combos.map((c) => c.weighted), 1)
  const roles = [...new Set(combos.map((c) => c.role))]
  return (
    <section className="role-combos">
      <h2>{m.who}</h2>
      {otherSum && combos.some((c) => c.model) && <p className="muted">{m.otherSum}</p>}
      {roles.map((role) => {
        const title = t.costs.roles[role] ?? role
        return (
          <div key={role} className="role-combo">
            <h3>{title}</h3>
            <Bars
              name={title}
              max={max}
              bars={combos
                .filter((c) => c.role === role)
                .map((c) => ({
                  key: `${c.model} ${c.effort}`,
                  label: name(c.model, c.effort, m.notMeasured),
                  value: c.weighted,
                  // a row with no model has no weights of its own
                  text: `${fmtTok(c.weighted, lang)} · ${c.share > 0 ? fmtShare(c.share) : fmtPct(0)}${c.model ? '' : ` · ${t.costs.oldSumShort}`}`,
                }))}
            />
          </div>
        )
      })}
    </section>
  )
}
