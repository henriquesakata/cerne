import { useMemo, useState } from 'react'
import Markdown, { BaseRefsContext } from './Markdown'
import Backlinks from './Backlinks'
import ErrataSection from './ErrataSection'
import DocAuthors from './DocAuthors'
import Tag, { tagCounts } from './Tag'
import { fetchResearch, fetchResearchList, type ResearchLink } from './api'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { entityHref } from './entityRoute'
import { useInstant, useT } from './i18n'

// The screen is read-only (F-0549): research is written by an agent through
// the CLI or MCP, never by hand here.

// Relation renders one link of the chain: the relation chip (contradicts has
// its own alert colour, so a later contradiction stands out) and the other
// research as a link, followed by its question when the caller knows it.
function Relation({ link, title }: { link: ResearchLink; title?: string }) {
  const { t } = useT()
  const label = (t.research.relations as Record<string, string>)[link.relation] ?? link.relation
  return (
    <span className="research-relation">
      <span className={`chip chip-relation-${link.relation}`}>{label}</span>{' '}
      <a href={entityHref(link.id) ?? undefined}>{link.id}</a>
      {title && <span className="research-relation-title">{title}</span>}
    </span>
  )
}

function Chain({ follows, followedBy }: { follows?: ResearchLink[]; followedBy: ResearchLink[] }) {
  const { t } = useT()
  const block = (title: string, links: ResearchLink[]) =>
    links.length > 0 && (
      <span className="research-chain-block">
        <span className="research-chain-title">{title}</span>{' '}
        {links.map((l) => (
          <Relation key={`${l.id}-${l.relation}`} link={l} />
        ))}
      </span>
    )
  const a = block(t.research.follows, follows ?? [])
  const b = block(t.research.followedBy, followedBy)
  if (!a && !b) return null
  return (
    <span className="research-chain">
      {a}
      {b}
    </span>
  )
}

export default function Research() {
  const [selComponents, setSelComponents] = useState<Set<string>>(() => new Set())
  const [text, setText] = useState('')
  const { t } = useT()
  const instant = useInstant()
  const load = useLiveLoad(fetchResearchList)
  const all = load.data

  const components = useMemo(() => tagCounts((all ?? []).flatMap((r) => r.components ?? [])), [all])

  if (!all) return <LoadPending load={load} message={t.research.loadError} />

  const toggle = (v: string) =>
    setSelComponents((prev) => {
      const next = new Set(prev)
      if (next.has(v)) next.delete(v)
      else next.add(v)
      return next
    })
  const q = text.trim().toLowerCase()
  const hasFilter = selComponents.size > 0 || q !== ''
  const shown = all.filter(
    (r) =>
      (selComponents.size === 0 || (r.components ?? []).some((c) => selComponents.has(c))) &&
      (q === '' || r.title.toLowerCase().includes(q)),
  )

  return (
    <main className="page research-page">
      <LoadNotice load={load} />
      <h1>{t.research.title}</h1>
      <p className="counts">
        {t.research.counts(shown.length)}
        {hasFilter && t.common.ofTotal(all.length)}
      </p>
      {all.length === 0 && (
        <div className="research-empty">
          <p className="muted">{t.research.emptyTitle}</p>
          <p className="muted">{t.research.emptyBody}</p>
          <p>
            <code>{t.research.emptyHow}</code> · <code>{t.research.emptyGuide}</code>
          </p>
        </div>
      )}
      {all.length > 0 && (
        <div className="note-filter">
          <input
            className="research-filter-text"
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={t.research.filterText}
            aria-label={t.research.filterText}
          />
          {components.length > 0 && (
            <div className="note-filter-group">
              <span className="note-filter-label">{t.common.components}</span>
              {components.map((c) => (
                <Tag
                  key={c.value}
                  axis="component"
                  value={c.value}
                  count={c.count}
                  active={selComponents.has(c.value)}
                  onToggle={toggle}
                />
              ))}
            </div>
          )}
          {hasFilter && (
            <button
              type="button"
              className="note-filter-clear"
              onClick={() => {
                setSelComponents(new Set())
                setText('')
              }}
            >
              {t.common.clear}
            </button>
          )}
        </div>
      )}
      {all.length > 0 && shown.length === 0 && <p className="muted">{t.research.noneMatch}</p>}
      {shown.length > 0 && (
        <ul className="entity-list">
          {shown.map((r) => (
            <li key={r.id} className="research-row">
              <a className="entity-row" href={entityHref(r.id) ?? undefined}>
                <span className="card-id">{r.id}</span>
                <time className="research-date" dateTime={r.created_at}>
                  {instant(r.created_at, 'datetime')}
                </time>
                <span className="entity-title">{r.title}</span>
                <span className="badge">{t.research.sourceCount(r.sources)}</span>
              </a>
              <Chain follows={r.follows} followedBy={r.followed_by} />
            </li>
          ))}
        </ul>
      )}
    </main>
  )
}

export function ResearchDetail({ id }: { id: string }) {
  const load = useLiveLoad(() => fetchResearch(id), [id])
  // Best effort: the list gives each linked research its question, so the
  // chain reads without a click. Without it the links still show their ids.
  const list = useLiveLoad(fetchResearchList)
  const { t } = useT()
  const instant = useInstant()
  const data = load.data

  if (!data) return <LoadPending load={load} message={t.research.loadOneError} />

  const r = data.research
  const follows = r.follows ?? []
  const titles = new Map((list.data ?? []).map((x) => [x.id, x.title]))
  // A later research that contradicts this one is the one thing a reader must
  // not miss: its block takes the warning edge.
  const section = (title: string, links: ResearchLink[], warnContradiction = false) =>
    links.length > 0 && (
      <section
        className={`research-chain-section${
          warnContradiction && links.some((l) => l.relation === 'contradicts') ? ' research-chain-alert' : ''
        }`}
      >
        <h2>{title}</h2>
        <ul className="research-chain-list">
          {links.map((l) => (
            <li key={`${l.id}-${l.relation}`}>
              <Relation link={l} title={titles.get(l.id)} />
            </li>
          ))}
        </ul>
      </section>
    )
  return (
    <main className="page research-page">
      <LoadNotice load={load} />
      <a className="back" href="#/research">
        {t.research.back}
      </a>
      <header className="feature-header">
        <h1>
          <span className="feature-id">{r.id}</span> {r.title}
        </h1>
        <p className="feature-meta">
          <time className="research-date" dateTime={r.created_at}>
            {instant(r.created_at, 'datetime')}
          </time>
          {r.created_by && (
            <span>
              {t.research.actor} <span className="research-actor">{r.created_by}</span>
            </span>
          )}
          {r.facets?.map((f) => <Tag key={`f-${f}`} axis="facet" value={f} />)}
          {r.components?.map((c) => <Tag key={`c-${c}`} axis="component" value={c} />)}
        </p>
        <DocAuthors writes={data.writes ?? []} inline />
        {data.errata && (
          <button
            type="button"
            className="research-corrected"
            onClick={() => document.querySelector('.errata-section')?.scrollIntoView({ block: 'start' })}
          >
            {t.research.corrected}
          </button>
        )}
        {section(t.research.follows, follows)}
        {section(t.research.followedBy, data.followed_by, true)}
      </header>
      <BaseRefsContext.Provider value={data.base_refs}>
        <article className="doc">
          {data.doc ? <Markdown>{data.doc}</Markdown> : <p className="muted">{t.common.noDoc}</p>}
        </article>
      </BaseRefsContext.Provider>
      <ErrataSection content={data.errata} refs={data.base_refs} />
      <section className="research-sources">
        <h2>{t.research.sources}</h2>
        {data.sources.length === 0 ? (
          <p className="muted">{t.research.noSources}</p>
        ) : (
          <ul className="entity-list">
            {data.sources.map((s) => (
              <li key={s.id}>
                <a className="entity-row" href={entityHref(s.id) ?? undefined}>
                  <span className="card-id">{s.id}</span>
                  <span className="entity-title">{s.title}</span>
                  {s.state === 'obsolete' && <span className="badge">{t.research.retired}</span>}
                </a>
              </li>
            ))}
          </ul>
        )}
      </section>
      {r.informs && r.informs.length > 0 && (
        <p className="feature-note">
          {t.research.informs}:{' '}
          {r.informs.map((iid, i) => {
            const href = entityHref(iid)
            return (
              <span key={iid}>
                {i > 0 && ', '}
                {href ? <a href={href}>{iid}</a> : iid}
              </span>
            )
          })}
        </p>
      )}
      <Backlinks id={id} />
    </main>
  )
}
