import type { ReactNode } from 'react'

// A block of #/usage folded under the charts (F-0702): closed, its title and
// how many items it holds. The content stays mounted, so a live list keeps
// loading and a sort keeps its column.
export default function Detail({ id, title, count, children }: { id?: string; title: string; count?: number; children: ReactNode }) {
  return (
    <section className="usage-block">
      <details className="filter-disclosure">
        <summary>
          <h2 id={id}>{title}</h2>
          {count !== undefined && <span className="column-count">{count}</span>}
        </summary>
        {children}
      </details>
    </section>
  )
}
