import { useEffect, useState, type ReactNode } from 'react'
import { renderMermaid } from './mermaidRender'
import { useEffectiveTheme } from './theme'

// MermaidBlock draws a fenced mermaid block of a document (F-0761). Until there
// is a diagram it shows `code`, the block as any other.
export default function MermaidBlock({ source, code }: { source: string; code: ReactNode }) {
  const theme = useEffectiveTheme()
  const [svg, setSvg] = useState('')

  useEffect(() => {
    let stale = false
    renderMermaid(source, theme).then(
      (r) => !stale && setSvg(r.svg),
      () => {},
    )
    return () => {
      stale = true
    }
  }, [source, theme])

  if (!svg) return <>{code}</>
  return (
    <div className="mermaid-block">
      <div className="mermaid-view" dangerouslySetInnerHTML={{ __html: svg }} />
    </div>
  )
}
