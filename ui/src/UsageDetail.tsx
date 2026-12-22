import { useLayoutEffect, useRef, type ReactNode } from 'react'

// A block of #/usage folded under the charts (F-0702): closed, its title and
// how many items it holds. The content stays mounted, so a live list keeps
// loading and a sort keeps its column. openOn opens it whenever it changes to
// a truthy value and never closes it (F-0703).
export default function Detail({ id, title, count, openOn, onOpen, children }: { id?: string; title: string; count?: ReactNode; openOn?: unknown; onOpen?: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDetailsElement>(null)
  useLayoutEffect(() => {
    if (openOn) ref.current!.open = true
  }, [openOn])
  return (
    <section className="usage-block">
      <details className="filter-disclosure" ref={ref} onToggle={(e) => e.currentTarget.open && onOpen?.()}>
        <summary>
          <h2 id={id}>{title}</h2>
          {count !== undefined && <span className="column-count">{count}</span>}
        </summary>
        {children}
      </details>
    </section>
  )
}
