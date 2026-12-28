import {
  useMemo,
  useState,
  type Dispatch,
  type SetStateAction,
} from 'react'
import AnswerableDoc from './AnswerableDoc'
import Markdown, { BaseRefsContext } from './Markdown'
import ErrataSection from './ErrataSection'
import Backlinks from './Backlinks'
import EnforcedBy from './EnforcedBy'
import ReviewLine from './ReviewLine'
import DocAuthors from './DocAuthors'
import Tag, { tagCounts } from './Tag'
import {
  fetchDecision,
  fetchState,
  type Decision,
} from './api'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { useT } from './i18n'

const ORDER = ['active', 'superseded', 'retired']

// toggleIn returns a handler that adds/removes a value from a Set state,
// always producing a fresh Set so React sees the change.
function toggleIn(setter: Dispatch<SetStateAction<Set<string>>>) {
  return (v: string) =>
    setter((prev) => {
      const next = new Set(prev)
      if (next.has(v)) next.delete(v)
      else next.add(v)
      return next
    })
}

export default function Decisions() {
  const load = useLiveLoad(fetchState)
  const decisions = load.data?.decisions ?? null
  const [selFacets, setSelFacets] = useState<Set<string>>(() => new Set())
  const [selComponents, setSelComponents] = useState<Set<string>>(() => new Set())
  const { t } = useT()

  // Filter options are derived from every loaded decision (not the filtered
  // set), so the available chips stay stable as the user narrows down.
  const allFacets = useMemo(
    () => tagCounts((decisions ?? []).flatMap((d) => d.facets ?? [])),
    [decisions],
  )
  const allComponents = useMemo(
    () => tagCounts((decisions ?? []).flatMap((d) => d.components ?? [])),
    [decisions],
  )

  if (!decisions) return <LoadPending load={load} message={t.decisions.loadError} />

  const toggleFacet = toggleIn(setSelFacets)
  const toggleComponent = toggleIn(setSelComponents)
  const clearFilters = () => {
    setSelFacets(new Set())
    setSelComponents(new Set())
  }
  const hasFilter = selFacets.size > 0 || selComponents.size > 0
  const hasOptions = allFacets.length > 0 || allComponents.length > 0

  // AND between axes, OR within an axis: mirrors the CLI's --facet/--component
  // AND while letting a multi-select widen each axis.
  const matches = (d: Decision): boolean => {
    const fOk = selFacets.size === 0 || (d.facets ?? []).some((f) => selFacets.has(f))
    const cOk = selComponents.size === 0 || (d.components ?? []).some((c) => selComponents.has(c))
    return fOk && cOk
  }
  const shown = decisions.filter(matches)

  const byState = new Map<string, Decision[]>()
  for (const d of shown) {
    const list = byState.get(d.state) ?? []
    list.push(d)
    byState.set(d.state, list)
  }

  return (
    <main className="page">
      <LoadNotice load={load} />
      <h1>{t.decisions.title}</h1>
      <p className="counts">
        {t.decisions.counts(shown.length)}{hasFilter && t.common.ofTotal(decisions.length)}
      </p>
      {hasOptions && (
        <div className="note-filter">
          {allFacets.length > 0 && (
            <div className="note-filter-group">
              <span className="note-filter-label">{t.common.facets}</span>
              {allFacets.map((f) => (
                <Tag
                  key={f.value}
                  axis="facet"
                  value={f.value}
                  count={f.count}
                  active={selFacets.has(f.value)}
                  onToggle={toggleFacet}
                />
              ))}
            </div>
          )}
          {allComponents.length > 0 && (
            <div className="note-filter-group">
              <span className="note-filter-label">{t.common.components}</span>
              {allComponents.map((c) => (
                <Tag
                  key={c.value}
                  axis="component"
                  value={c.value}
                  count={c.count}
                  active={selComponents.has(c.value)}
                  onToggle={toggleComponent}
                />
              ))}
            </div>
          )}
          {hasFilter && (
            <button type="button" className="note-filter-clear" onClick={clearFilters}>
              {t.common.clear}
            </button>
          )}
        </div>
      )}
      {decisions.length === 0 && <p className="muted">{t.decisions.none}</p>}
      {decisions.length > 0 && shown.length === 0 && (
        <p className="muted">{t.decisions.noneMatch}</p>
      )}
      {/* States outside ORDER render after it: a decision never disappears. */}
      {[...ORDER, ...[...byState.keys()].filter((s) => !ORDER.includes(s))].map((state) => {
        const list = byState.get(state) ?? []
        if (list.length === 0) return null
        return (
          <section key={state} className="entity-group">
            <h2>
              {(t.decisions.groupLabels as Record<string, string>)[state] ?? state}{' '}
              <span className="column-count">{list.length}</span>
            </h2>
            <ul className="entity-list">
              {list.map((d) => {
                const hasTags = (d.facets?.length ?? 0) > 0 || (d.components?.length ?? 0) > 0
                return (
                  <li key={d.id} className="note-row">
                    <a className="entity-row" href={`#/d/${encodeURIComponent(d.id)}`}>
                      <span className="card-id">{d.id}</span>
                      <span className="entity-title">{d.title}</span>
                      {d.superseded_by && (
                        <span className="card-superseded-by">→ {d.superseded_by}</span>
                      )}
                    </a>
                    {hasTags && (
                      <span className="note-tags">
                        {d.facets?.map((f) => (
                          <Tag
                            key={`f-${f}`}
                            axis="facet"
                            value={f}
                            active={selFacets.has(f)}
                            onToggle={toggleFacet}
                          />
                        ))}
                        {d.components?.map((c) => (
                          <Tag
                            key={`c-${c}`}
                            axis="component"
                            value={c}
                            active={selComponents.has(c)}
                            onToggle={toggleComponent}
                          />
                        ))}
                      </span>
                    )}
                  </li>
                )
              })}
            </ul>
          </section>
        )
      })}
    </main>
  )
}

export function DecisionDetail({ id }: { id: string }) {
  const load = useLiveLoad(() => fetchDecision(id), [id])
  const data = load.data
  const { t } = useT()

  if (!data) return <LoadPending load={load} message={t.decisions.loadOneError} />

  const d = data.decision
  const stateLabel = (t.decisions.stateLabels as Record<string, string>)[d.state] ?? d.state
  return (
    <main className="page">
      <LoadNotice load={load} />
      <a className="back" href="#/decisions">{t.decisions.back}</a>
      <header className="feature-header">
        <h1>
          <span className="feature-id">{d.id}</span> {d.title}
        </h1>
        <p className="feature-meta">
          <span className={`chip chip-${d.state}`}>{stateLabel}</span>
          {d.facets?.map((f) => (
            <Tag key={`f-${f}`} axis="facet" value={f} />
          ))}
          {d.components?.map((c) => (
            <Tag key={`c-${c}`} axis="component" value={c} />
          ))}
        </p>
        {d.superseded_by && <p className="feature-note">{t.decisions.supersededBy(d.superseded_by)}</p>}
        {d.reason && <p className="feature-note">{t.common.reasonLabel} {d.reason}</p>}
        <ReviewLine kind="decisions" id={d.id} review={d.review} active={d.state === 'active'} onKept={() => void load.reload()} />
        <DocAuthors writes={data.writes ?? []} inline />
        {data.informed_by.length > 0 && (
          <p className="feature-note">
            {t.common.sourcesLabel}{' '}
            {data.informed_by.map((r, i) => (
              <span key={r.id}>
                {i > 0 && ', '}
                <a href={`#/r/${encodeURIComponent(r.id)}`}>{r.id}</a>
                {r.external && <span className="badge badge-external"> {t.common.external}</span>}
              </span>
            ))}
          </p>
        )}
      </header>
      <ErrataSection content={data.errata} refs={data.base_refs} />
      <EnforcedBy id={id} on={data.enforced_by} />
      <Backlinks id={id} />
      <BaseRefsContext.Provider value={data.base_refs}>
        <article className="doc">
          {data.doc ? (
            d.state === 'active' ? (
              <AnswerableDoc
                id={d.id}
                docPath={`content/decisions/${d.id}.md`}
                content={data.doc}
                onSaved={() => void load.reload()}
              />
            ) : (
              <Markdown>{data.doc}</Markdown>
            )
          ) : (
            <p className="muted">{t.common.noDoc}</p>
          )}
        </article>
      </BaseRefsContext.Provider>
    </main>
  )
}
