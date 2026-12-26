import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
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
  // The layer is open when this holds the height of the figure it took the drawing from.
  const [zoom, setZoom] = useState<number | null>(null)
  const figure = useRef<HTMLDivElement>(null)
  const enlarge = useRef<HTMLButtonElement>(null)

  // Both follow the drawing only: a new object would rewrite innerHTML on every
  // rerender, dropping the selected text and rebuilding each diagram.
  const { drawing, title } = useMemo(
    () => ({
      drawing: { __html: svg },
      // mermaid writes accTitle as the <title> of the <svg>.
      title: new DOMParser().parseFromString(svg, 'text/html').querySelector('svg > title')?.textContent,
    }),
    [svg],
  )

  useEffect(() => {
    let stale = false // a slower, older render must not replace a newer one
    setError('')
    const pause = setTimeout(() => {
      renderMermaid(source, theme).then(
        (r) => !stale && setSvg(r.svg),
        (e: unknown) => {
          if (stale) return
          setError(e instanceof Error ? e.message : String(e))
          setZoom(null)
        },
      )
    }, PAUSE_MS)
    return () => {
      stale = true
      clearTimeout(pause)
    }
  }, [source, theme])

  if (error) {
    // A parse error is the reason, the excerpt with a caret under it, and the
    // list of the parser's own token names, which tells a reader nothing.
    const [reason, ...where] = error.replace(/\nExpecting [\s\S]*$/, '').split('\n')
    return (
      <div className="mermaid-block">
        <p className="form-error">{t.diagram.mermaidError(reason)}</p>
        {where.length > 0 && <pre className="mermaid-where">{where.join('\n')}</pre>}
        {code}
      </div>
    )
  }
  if (!svg) return <>{code}</>
  const name = title || t.diagram.label
  return (
    <div className="mermaid-block">
      <div className="mermaid-actions">
        <button type="button" className="code-copy" onClick={() => setShowCode(!showCode)}>
          {showCode ? t.diagram.showDiagram : t.diagram.showCode}
        </button>
        {!showCode && (
          <>
            <CopyButton text={() => source} />
            <button type="button" className="code-copy" ref={enlarge} onClick={() => setZoom(figure.current!.offsetHeight)}>
              {t.diagram.enlarge}
            </button>
          </>
        )}
      </div>
      {showCode ? (
        code
      ) : zoom === null ? (
        <div ref={figure} className="mermaid-view" role="figure" aria-label={name} dangerouslySetInnerHTML={drawing} />
      ) : (
        <>
          {/* keeps the page still while the drawing is in the layer */}
          <div style={{ height: zoom }} />
          <Zoom
            name={name}
            drawing={drawing}
            onClose={() => {
              setZoom(null)
              enlarge.current?.focus()
            }}
          />
        </>
      )}
    </div>
  )
}

// Zoom is the enlarged layer: a native modal <dialog> traps the focus and closes
// on Esc. It takes the drawing instead of copying it, because the ids inside an
// SVG must not repeat in the page.
function Zoom({ name, drawing, onClose }: { name: string; drawing: { __html: string }; onClose: () => void }) {
  const { t } = useT()
  const ref = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    if (!ref.current!.open) ref.current!.showModal()
    // mermaid fits the column; here the drawing takes its natural size and scrolls.
    const svg = ref.current!.querySelector('svg')
    const width = svg?.getAttribute('viewBox')?.split(/[\s,]+/)[2]
    if (svg && width) Object.assign(svg.style, { width: `${width}px`, maxWidth: 'none' })
  })
  return (
    <dialog
      ref={ref}
      className="mermaid-zoom"
      aria-label={name}
      onClose={onClose}
      // Esc closes this layer only, not also what is under it.
      onKeyDown={(e) => e.key === 'Escape' && e.stopPropagation()}
    >
      <button type="button" className="code-copy" onClick={() => ref.current!.close()}>
        {t.diagram.close}
      </button>
      <div className="mermaid-zoom-scroll" tabIndex={0} dangerouslySetInnerHTML={drawing} />
    </dialog>
  )
}
