import { useEffect, useState, type ReactNode } from 'react'
import CopyButton from './CopyButton'
import { useT } from './i18n'
import { renderMermaid } from './mermaidRender'
import { useEffectiveTheme } from './theme'

// MermaidBlock draws a fenced mermaid block of a document (F-0761). Until there
// is a diagram it shows `code`, the block as any other.
export default function MermaidBlock({ source, code }: { source: string; code: ReactNode }) {
  const theme = useEffectiveTheme()
  const [svg, setSvg] = useState('')
  const [showCode, setShowCode] = useState(false)
  const { t } = useT()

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
      <div className="mermaid-actions">
        <button type="button" className="code-copy" onClick={() => setShowCode(!showCode)}>
          {showCode ? t.diagram.showDiagram : t.diagram.showCode}
        </button>
        {!showCode && <CopyButton text={() => source} />}
      </div>
      {showCode ? code : <div className="mermaid-view" dangerouslySetInnerHTML={{ __html: svg }} />}
    </div>
  )
}
