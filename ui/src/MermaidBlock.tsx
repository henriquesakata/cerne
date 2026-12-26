import { useEffect, useState, type ReactNode } from 'react'
import CopyButton from './CopyButton'
import { useT } from './i18n'
import { renderMermaid } from './mermaidRender'
import { useEffectiveTheme } from './theme'

// How long the text must stay still before it is drawn: a preview or an answer
// still arriving is incomplete most of the time.
const PAUSE_MS = 400

// MermaidBlock draws a fenced mermaid block of a document (F-0761). Until there
// is a diagram it shows `code`, the block as any other.
export default function MermaidBlock({ source, code }: { source: string; code: ReactNode }) {
  const theme = useEffectiveTheme()
  const [svg, setSvg] = useState('')
  const [error, setError] = useState('')
  const [showCode, setShowCode] = useState(false)
  const { t } = useT()

  useEffect(() => {
    let stale = false // a slower, older render must not replace a newer one
    setError('')
    const pause = setTimeout(() => {
      renderMermaid(source, theme).then(
        (r) => !stale && setSvg(r.svg),
        (e: unknown) => !stale && setError(e instanceof Error ? e.message : String(e)),
      )
    }, PAUSE_MS)
    return () => {
      stale = true
      clearTimeout(pause)
    }
  }, [source, theme])

  if (error) {
    return (
      <div className="mermaid-block">
        <p className="form-error">{t.diagram.mermaidError(error)}</p>
        {code}
      </div>
    )
  }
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
