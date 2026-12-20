import { useState } from 'react'
import type { SkillCount, UsageReport } from './api'
import { FixBlock } from './Harness'
import { useInstant, useT } from './i18n'
import { sortRows, type SortState } from './sortPage'
import { withCode } from './withCode'

// O bloco Skills de #/usage (F-0667): por skill, em quantas sessões esteve
// listada, quantas vezes foi chamada e quanto ocupa na listagem. A listada e
// nunca chamada vem primeiro e em destaque; num skill com id o comando que tira
// a promoção só aparece quando o cerne desta máquina o tem (skills.demote).
// F-0681: a skill fora da listagem mais recente (removed) sai da tabela para um
// grupo recolhido, sem destaque nem comando; um clique no cabeçalho ordena as
// duas tabelas pela coluna, como as de Custos (F-0616), com o estado só aqui.

type Key = 'name' | 'scope' | 'sessions' | 'calls' | 'bytes'
const COLS: Key[] = ['name', 'scope', 'sessions', 'calls', 'bytes']
const NUM = new Set<Key>(['sessions', 'calls', 'bytes'])

const never = (s: SkillCount) => s.sessions > 0 && s.calls === 0 && !s.removed

export default function SkillsBlock({ rep }: { rep: UsageReport }) {
  const { t, lang } = useT()
  const instant = useInstant()
  const m = t.usage.skills
  const st = rep.skills
  const rows = st.skills ?? [] // a log from an older build can answer null
  const [sort, setSort] = useState<SortState<Key> | null>(null)
  const num = (n: number) => new Intl.NumberFormat(lang).format(n)
  const value: Record<Key, (s: SkillCount) => string | number | null> = {
    name: (s) => s.name,
    scope: (s) => m.scope[s.scope] ?? null,
    sessions: (s) => s.sessions,
    calls: (s) => s.calls,
    bytes: (s) => (s.sessions === 0 ? null : s.bytes),
  }
  const order = (list: SkillCount[]) => (sort ? sortRows(list, value[sort.key], sort.dir, (s) => `${s.scope}|${s.name}`) : list)
  const onSort = (k: Key) =>
    setSort((cur) => (cur?.key === k ? { key: k, dir: cur.dir === 'desc' ? 'asc' : 'desc' } : { key: k, dir: NUM.has(k) ? 'desc' : 'asc' }))
  const current = rows.filter((s) => !s.removed)
  const removed = rows.filter((s) => s.removed)
  const label: Record<Key, string> = { name: m.colSkill, scope: m.colScope, sessions: m.colSessions, calls: m.colCalls, bytes: m.colBytes }

  const table = (list: SkillCount[], a11y: { 'aria-labelledby': string } | { 'aria-label': string }) => (
    <div className="usage-scroll">
      <table className="manage-table usage-skills" {...a11y}>
        <thead>
          <tr>
            {COLS.map((k) => (
              <th
                key={k}
                className={NUM.has(k) ? 'usage-num' : k === 'scope' ? 'usage-scope' : undefined}
                aria-sort={sort?.key === k ? (sort.dir === 'desc' ? 'descending' : 'ascending') : 'none'}
              >
                <button type="button" className="costs-sort" onClick={() => onSort(k)}>
                  {label[k]}
                </button>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {order(list).map((s) => (
            <tr key={`${s.scope}|${s.name}`} className={never(s) ? 'usage-never' : undefined}>
              <td>
                <code>{s.name}</code>
                {never(s) && (
                  <>
                    {' '}
                    <span className="usage-never-tag">{m.never}</span>
                  </>
                )}
                {never(s) && st.demote && s.id && (
                  <FixBlock command={`cerne skill demote ${s.id}`} label={m.copyDemote(s.name)} />
                )}
              </td>
              <td className="usage-scope">{m.scope[s.scope] ?? '—'}</td>
              <td className="usage-num">{s.sessions}</td>
              <td className="usage-num">{s.calls}</td>
              <td className="usage-num">{s.sessions === 0 ? '—' : num(s.bytes)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )

  return (
    <section className="usage-block">
      <h2 id="usage-skills">{m.title}</h2>
      <p className="muted">{st.log_since === null ? withCode(m.noLog) : m.since(instant(st.log_since, 'datetime'))}</p>
      {st.log_since !== null && rows.length === 0 && <p className="muted">{m.empty(rep.days)}</p>}
      {st.unused > 0 && <p className="usage-review">{m.unused(st.unused, rep.days, num(st.unused_bytes))}</p>}
      {current.length > 0 && table(current, { 'aria-labelledby': 'usage-skills' })}
      {removed.length > 0 && (
        <details className="filter-disclosure usage-removed">
          <summary>{m.removed(removed.length)}</summary>
          <p className="muted">{m.removedNote}</p>
          {table(removed, { 'aria-label': m.removedTable })}
        </details>
      )}
      <p className="muted">{withCode(m.limit)}</p>
    </section>
  )
}
