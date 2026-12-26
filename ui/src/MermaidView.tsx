import { useEffect, useState } from 'react'
import { fetchArtifactText } from './api'
import { useT } from './i18n'
import { renderMermaid } from './mermaidRender'
import { getTheme } from './theme'

// Este módulo é carregado via React.lazy em FeaturePage: o bundle do mermaid
// (pesado) só é baixado quando o usuário abre um diagrama .mmd.

type View =
  | { kind: 'loading' }
  | { kind: 'ok'; svg: string; source: string }
  | { kind: 'error'; message: string; source: string }

export default function MermaidView({
  featureId,
  name,
  onClose,
}: {
  featureId: string
  name: string
  onClose: () => void
}) {
  const [view, setView] = useState<View>({ kind: 'loading' })
  const { t } = useT()

  useEffect(() => {
    let cancelled = false
    void (async () => {
      let source = ''
      try {
        source = await fetchArtifactText(featureId, name)
        const { svg } = await renderMermaid(source, getTheme())
        if (!cancelled) setView({ kind: 'ok', svg, source })
      } catch (e: unknown) {
        if (!cancelled) {
          setView({
            kind: 'error',
            message: e instanceof Error ? e.message : String(e),
            source,
          })
        }
      }
    })()
    return () => {
      cancelled = true
    }
  }, [featureId, name])

  return (
    <section className="diagram-panel">
      <header className="diagram-toolbar">
        <h2>{name}</h2>
        <div className="diagram-controls">
          <button onClick={onClose}>{t.diagram.close}</button>
        </div>
      </header>
      {view.kind === 'loading' && (
        <p className="status">{t.diagram.rendering}</p>
      )}
      {view.kind === 'ok' && (
        <div
          className="mermaid-view"
          // O SVG vem do mermaid.render local (conteúdo gerado, não entrada
          // arbitrária de usuário externo).
          dangerouslySetInnerHTML={{ __html: view.svg }}
        />
      )}
      {view.kind === 'error' && (
        <div className="mermaid-error">
          <p className="form-error">
            {t.diagram.mermaidError(view.message)}
          </p>
          <pre>{view.source}</pre>
        </div>
      )}
    </section>
  )
}
