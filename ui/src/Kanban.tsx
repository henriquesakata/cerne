import {
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type DragEvent,
  type Dispatch,
  type MouseEvent as ReactMouseEvent,
  type SetStateAction,
} from 'react'
import {
  type CardHandoff,
  type HoldMark,
  type PersonTurn,
  type RunningCheck,
  fetchLint,
  fetchState,
  postTransition,
  transitionBody,
  type ActiveWorkItem,
  type Feature,
  type FeatureState,
  type HoldState,
} from './api'
import Tag, { tagCounts } from './Tag'
import MirrorBadge from './MirrorBadge'
import GateBadges from './GateBadges'
import { HoldBadge } from './Hold'
import PlannedMark from './PlannedMark'
import { sortByPriority } from './priority'
import { useLiveVersion } from './live'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { useT } from './i18n'
import ReasonField, { EMPTY_REASON, reasonOf } from './ReasonField'

// Rule name from the lint API contract (internal/lint: epic-behind-children):
// an epic still candidate/approved while a child is already in development.
// We read the finding, never recompute the predicate here — lint is the
// single source of truth.
const RULE_EPIC_BEHIND = 'epic-behind-children'

// Lifecycle flow left to right (F-0131): aprovada → em desenvolvimento →
// Ready (implemented, aguarda aceite humano) → Done. Candidatas (sem
// compromisso ainda) moraram aqui antes de F-0202 — agora vivem só no
// Backlog, para não passar impressão de esteira no que é só exploração.
const OPEN_COLUMNS: FeatureState[] = [
  'approved',
  'in_development',
  'implemented',
  'done',
]
const CLOSED_COLUMNS: FeatureState[] = ['superseded', 'rejected']

const isClosed = (s: FeatureState) => s === 'superseded' || s === 'rejected'

// Estados terminais: nada a fazer com eles, são registro. done passou pelo
// aceite humano (F-0131); superseded/rejected saíram do ciclo.
const isTerminal = (s: FeatureState) =>
  s === 'done' || s === 'superseded' || s === 'rejected'

// Quantos cards de histórico cada grupo mostra antes de virar link (F-0236).
export const HISTORY_CAP = 8

// Coluna viva ordena por prioridade (o que fazer primeiro); coluna terminal
// ordena por recência (o que foi entregue por último). Ordenar histórico por
// prioridade fazia o corte mostrar as 8 mais ANTIGAS — F-0001, F-0002… — que é
// o oposto do que a coluna deveria responder (F-0237).
export function sortByRecency(fs: Feature[]): Feature[] {
  return [...fs].sort((a, b) => (a.updated_at < b.updated_at ? 1 : a.updated_at > b.updated_at ? -1 : 0))
}

// rollUpEpicChildren: numa coluna terminal, uma filha cujo épico está na MESMA
// coluna não aparece — o épico já a representa, e listar as duas conta a mesma
// entrega duas vezes. Filha cujo épico está noutro estado continua visível:
// escondê-la a apagaria do board (F-0237).
export function rollUpEpicChildren(fs: Feature[]): {
  kept: Feature[]
  rolled: Map<string, number>
} {
  const here = new Set(fs.map((f) => f.id))
  const rolled = new Map<string, number>()
  const kept = fs.filter((f) => {
    if (f.parent && here.has(f.parent)) {
      rolled.set(f.parent, (rolled.get(f.parent) ?? 0) + 1)
      return false
    }
    return true
  })
  return { kept, rolled }
}

// capHistory limita SÓ o histórico de uma lista já ordenada. Trabalho vivo
// nunca é cortado: esconder um card que exige ação transformaria o corte num
// bug. Preserva a ordem recebida — não reordena para caber.
//
// Sem isto o board renderiza tudo: 518 cards na coluna Done (65.751px) e 427
// na faixa "sem épico" (16.206px), medidos contra o backend do hub.
export function capHistory(
  sorted: Feature[],
  cap = HISTORY_CAP,
): { shown: Feature[]; hidden: number } {
  const shown: Feature[] = []
  let kept = 0
  let hidden = 0
  for (const f of sorted) {
    if (!isTerminal(f.state)) {
      shown.push(f)
    } else if (kept < cap) {
      shown.push(f)
      kept++
    } else {
      hidden++
    }
  }
  return { shown, hidden }
}

type Wait = { mark?: HoldMark; handoff?: CardHandoff; running?: RunningCheck[]; turn?: PersonTurn }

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

export default function Kanban() {
  const load = useLiveLoad(fetchState)
  const state = load.data
  const [showClosed, setShowClosed] = useState(false)
  const [groupByEpic, setGroupByEpic] = useState(false)
  const [selFacets, setSelFacets] = useState<Set<string>>(() => new Set())
  const [selComponents, setSelComponents] = useState<Set<string>>(() => new Set())
  // Epics flagged epic-behind-children by lint (a child already in dev while
  // the epic itself is not started). Best-effort: lint is secondary, so a
  // failure leaves the set empty and never breaks the board.
  const [behind, setBehind] = useState<Set<string>>(() => new Set())
  const version = useLiveVersion()
  const { t } = useT()

  useEffect(() => {
    fetchLint()
      .then((findings) =>
        setBehind(
          new Set(
            findings
              .filter((f) => f.rule === RULE_EPIC_BEHIND)
              .map((f) => f.entity)
              .filter((e): e is string => !!e),
          ),
        ),
      )
      .catch(() => setBehind(new Set()))
  }, [version])

  // Filter options come from every loaded feature (not the filtered set), so the
  // available chips stay stable as the user narrows down. Computed before the
  // early returns so the hook order is stable.
  const allFacets = useMemo(
    () => tagCounts((state?.features ?? []).flatMap((f) => f.facets ?? [])),
    [state],
  )
  const allComponents = useMemo(
    () => tagCounts((state?.features ?? []).flatMap((f) => f.components ?? [])),
    [state],
  )

  if (!state) return <LoadPending load={load} message={t.kanban.loadError} />

  // Map each epic (parent ID) to its children; a feature referenced as a parent
  // is an epic (the role is inferred from the link).
  const childrenByParent = new Map<string, Feature[]>()
  for (const f of state.features) {
    if (!f.parent) continue
    const list = childrenByParent.get(f.parent) ?? []
    list.push(f)
    childrenByParent.set(f.parent, list)
  }
  const isEpic = (id: string) => childrenByParent.has(id)
  const isBehind = (id: string) => behind.has(id)
  // F-0195: contagem de [ESCLARECER] abertos, servida junto do state. Servidor
  // antigo não manda o campo — ausência é "sem pendência", nunca erro.
  const openClarifications = state.open_clarifications ?? {}
  const pendingClarify = (id: string) => openClarifications[id] ?? 0
  // F-0202: W-itens ativos por feature, servidos junto do state (mesmo padrão
  // de open_clarifications). Servidor antigo não manda o campo.
  const activeWork = state.active_work ?? {}
  const activeWorkFor = (id: string) => activeWork[id] ?? []
  // F-0811: the mark and the pending handoff each card waits for.
  const waitOf = (id: string): Wait => ({
    mark: state.hold_marks?.[id],
    handoff: state.pending_handoffs?.[id],
    running: state.running_checks?.[id],
    turn: state.person_turns?.[id],
  })
  // F-0318: aprovação vencida (spec mudou desde a aprovação), servida junto do
  // state. Servidor antigo não manda o campo — ausência é "nenhuma vencida".
  const staleApprovals = new Set(state.stale_approvals ?? [])
  const isStale = (id: string) => staleApprovals.has(id)

  const closed = state.features.filter((f) => isClosed(f.state)).length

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
  const matches = (f: Feature): boolean => {
    const fOk = selFacets.size === 0 || (f.facets ?? []).some((x) => selFacets.has(x))
    const cOk =
      selComponents.size === 0 || (f.components ?? []).some((x) => selComponents.has(x))
    return fOk && cOk
  }
  const shownCount = state.features.filter(matches).length

  return (
    <main className="kanban">
      <LoadNotice load={load} />
      <header className="kanban-header">
        <h1>{state.project.name}</h1>
        <p className="counts">
          {t.kanban.counts(state.features.length, state.features.length - closed, closed)}
          {hasFilter && t.kanban.inFilter(shownCount)}
        </p>
        <label className="toggle">
          <input
            type="checkbox"
            checked={groupByEpic}
            onChange={(e) => setGroupByEpic(e.target.checked)}
          />
          {t.kanban.groupByEpic}
        </label>
        <label className="toggle">
          <input
            type="checkbox"
            checked={showClosed}
            onChange={(e) => setShowClosed(e.target.checked)}
          />
          {t.kanban.showClosed}
        </label>
      </header>
      {hasOptions && (
        // <details> nativo: fechado por padrão devolve ~200px do primeiro
        // viewport (eram 89 chips de componente, 43 deles filtrando ≤2
        // features). Sem estado novo, e o teclado funciona de graça (F-0236).
        <details className="filter-disclosure">
          <summary>
            {t.common.filters}
            {hasFilter && (
              <span className="column-count">{selFacets.size + selComponents.size}</span>
            )}
          </summary>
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
        </details>
      )}
      {groupByEpic ? (
        <EpicBoard
          features={state.features}
          childrenByParent={childrenByParent}
          isEpic={isEpic}
          isBehind={isBehind}
          isStale={isStale}
          pendingClarify={pendingClarify}
          activeWorkFor={activeWorkFor}
          waitOf={waitOf}
          showClosed={showClosed}
          matches={matches}
        />
      ) : (
        <Columns
          features={state.features}
          isEpic={isEpic}
          isBehind={isBehind}
          isStale={isStale}
          pendingClarify={pendingClarify}
          activeWorkFor={activeWorkFor}
          onHold={state.on_hold ?? {}}
          waitOf={waitOf}
          showClosed={showClosed}
          matches={matches}
        />
      )}
    </main>
  )
}

// MoreInHistory fecha um grupo cortado. Manage é o destino certo: lista
// features por estado. History é log de eventos, não de features.
function MoreInHistory({ hidden }: { hidden: number }) {
  const { t } = useT()
  if (hidden === 0) return null
  return (
    <a className="column-more" href="#/manage">
      {t.kanban.moreInHistory(hidden)}
    </a>
  )
}

function Columns({
  features,
  isEpic,
  isBehind,
  isStale,
  pendingClarify,
  activeWorkFor,
  onHold,
  waitOf,
  showClosed,
  matches,
}: {
  waitOf: (id: string) => Wait
  features: Feature[]
  isEpic: (id: string) => boolean
  isBehind: (id: string) => boolean
  isStale: (id: string) => boolean
  pendingClarify: (id: string) => number
  activeWorkFor: (id: string) => ActiveWorkItem[]
  onHold: Record<string, HoldState>
  showClosed: boolean
  matches: (f: Feature) => boolean
}) {
  const { t } = useT()
  const columns = showClosed ? [...OPEN_COLUMNS, ...CLOSED_COLUMNS] : OPEN_COLUMNS
  // Arraste (F-0388): dragover não lê dataTransfer.getData (modo protegido do
  // browser), então o card em voo vive numa ref. Sem mudança otimista: o card
  // só muda de coluna quando o servidor muda o estado (useLiveLoad).
  const dragging = useRef<Feature | null>(null)
  // F-0415: o mesmo card também é estado, só para desenhar o destaque de destino.
  // A ref continua decidindo dragover e drop (N-0064).
  const [inFlight, setInFlight] = useState<Feature | null>(null)
  const [ghost, setGhost] = useState<string | null>(null)
  const [over, setOver] = useState<FeatureState | null>(null)
  const ghostTimer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const [notice, setNotice] = useState<{ id: string; text: string; refused: boolean; warnings?: string[] } | null>(null)
  // F-0420: destino cuja coluna está fora da vista, apontado pela faixa na borda.
  const boardRef = useRef<HTMLDivElement>(null)
  const [edge, setEdge] = useState<FeatureState | null>(null)
  const measureEdge = (f: Feature) => {
    const target = (Object.keys(DROPS) as FeatureState[]).find((s) => ruleFor(s, f.state))
    const board = boardRef.current
    const col = target && board?.querySelector(`:scope > section[data-state="${target}"]`)
    setEdge(col && offscreenRight(board!.getBoundingClientRect(), col.getBoundingClientRect()) ? target : null)
  }
  const endGesture = () => {
    dragging.current = null
    clearTimeout(ghostTimer.current)
    setInFlight(null)
    setGhost(null)
    setOver(null)
    setEdge(null)
  }
  // Um live reload que tira o card em voo do seu estado desmonta o <a> de origem:
  // o dragend dele nunca chega ao board, então o gesto termina aqui.
  // F-0713: o soltar de um revert espera o motivo. O card fica guardado como a
  // pessoa o viu, e um live reload não mexe no diálogo.
  const [asking, setAsking] = useState<{ f: Feature; target: FeatureState } | null>(null)
  const confirmed = useRef(false)
  const send = (f: Feature, action: DropRule['action'], reason?: string) => {
    // O estado que a pessoa viu vai junto (F-0617): o servidor recusa se o
    // card andou enquanto ela escrevia o motivo.
    void postTransition(f.id, transitionBody(action, undefined, reason, f.state))
      .then((res) =>
        setNotice(
          res.ok
            ? { id: f.id, text: `${t.state[res.data.from]} → ${t.state[res.data.to]}`, refused: false, warnings: res.data.warnings }
            : { id: f.id, text: res.error, refused: true },
        ),
      )
      .catch((err: unknown) =>
        setNotice({ id: f.id, text: err instanceof Error ? err.message : String(err), refused: true }),
      )
  }
  const inFlightGone = inFlight !== null && !features.some((f) => f.id === inFlight.id && f.state === inFlight.state)
  useEffect(() => {
    if (inFlightGone) endGesture()
  }, [inFlightGone])
  const beginGesture = (f: Feature) => {
    dragging.current = f
    setInFlight(f)
    measureEdge(f)
    // O browser captura a imagem de arraste depois do dragstart: esmaecer o card
    // dentro dele esmaeceria a imagem também.
    ghostTimer.current = setTimeout(() => setGhost(f.id), 0)
  }
  // Classe de arraste da coluna s durante o gesto: destino pronto/ativo/bloqueado,
  // coluna que não aceita esmaecida, origem intacta (a Backlog é a 'candidate').
  const dragClass = (s: FeatureState) => {
    if (!inFlight) return ''
    const rule = ruleFor(s, inFlight.state)
    if (rule) {
      if (rule.action === 'approve' && pendingClarify(inFlight.id) > 0) return 'drop-blocked'
      return over === s ? 'drop-active' : 'drop-ready'
    }
    return s === inFlight.state ? '' : 'drop-off'
  }
  const dropHint = (s: FeatureState) => {
    const rule = inFlight && ruleFor(s, inFlight.state)
    if (!inFlight || !rule) return null
    if (dragClass(s) === 'drop-blocked') return t.kanban.drag.pending(pendingClarify(inFlight.id))
    return { approve: t.kanban.drag.hintApprove, accept: t.kanban.drag.hintAccept, revert: t.kanban.drag.hintRevert }[rule.action]
  }
  const dropProps = (target: FeatureState) => {
    if (!DROPS[target]) {
      // Coluna sem gesto (fechadas): cursor "não permitido".
      return { onDragOver: (e: DragEvent) => void (e.dataTransfer.dropEffect = 'none') }
    }
    const okPair = () => ruleFor(target, dragging.current?.state) !== undefined
    return {
      onDragOver: (e: DragEvent) => {
        if (!okPair()) {
          e.dataTransfer.dropEffect = 'none'
          return
        }
        e.preventDefault() // sem isto o browser não dispara o drop
        e.dataTransfer.dropEffect = 'move'
        setOver(target)
      },
      onDragLeave: (e: DragEvent) => {
        // Entrar num filho dispara dragleave no pai; só limpa ao sair de verdade.
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(null)
      },
      onDrop: (e: DragEvent) => {
        e.preventDefault()
        const f = dragging.current
        // O payload do dragstart deste gesto tem de bater com o card em voo:
        // arraste externo ou resto de um gesto cancelado não aprova ninguém.
        let payload: { id?: string } = {}
        try {
          payload = JSON.parse(e.dataTransfer.getData('text/plain'))
        } catch {
          // payload ausente ou de outra origem
        }
        endGesture()
        const rule = ruleFor(target, f?.state)
        if (!f || !rule || payload.id !== f.id) return
        const n = pendingClarify(f.id)
        if (rule.action === 'approve' && n > 0) {
          setNotice({ id: f.id, text: t.kanban.drag.pending(n), refused: true })
          return
        }
        // Voltar um passo (F-0499) leva o porquê: o diálogo pergunta e envia.
        if (rule.action === 'revert') setAsking({ f, target })
        else send(f, rule.action)
      },
    }
  }
  const byState = new Map<FeatureState, Feature[]>()
  for (const f of features.filter(matches)) {
    const list = byState.get(f.state) ?? []
    list.push(f)
    byState.set(f.state, list)
  }
  return (
    <>
    {/* Uma região viva sempre montada: leitores de tela só anunciam o que muda dentro dela. */}
    <div className={`drag-notice${notice?.refused ? ' drag-notice-refused' : ''}`} aria-live="polite" aria-atomic="true">
      {notice && (
        <>
          <span>{notice.text}</span> <a href={`#/f/${notice.id}`}>{notice.id}</a>
          {notice.warnings?.map((w) => (
            <span key={w} className="drag-notice-warning">
              {t.common.warning} <code>{w}</code>
            </span>
          ))}
        </>
      )}
    </div>
    {asking && (
      <RevertDialog
        title={t.kanban.drag.dialogTitle(asking.f.id, t.state[asking.target])}
        // Só a volta ao Backlog tem opções prontas (F-0713).
        options={asking.target === 'candidate' ? t.reasonField.approved : []}
        onCancel={() => setAsking(null)}
        onConfirm={(reason) => {
          confirmed.current = true
          setAsking(null)
          send(asking.f, 'revert', reason)
        }}
        // Cancelado, o foco volta ao card solto. Confirmado, vai ao board: o card
        // troca de coluna no live reload e, remontado, perderia o foco.
        returnFocus={() => {
          const card = confirmed.current
            ? null
            : boardRef.current?.querySelector<HTMLElement>(`a.card[href="#/f/${asking.f.id}"]`)
          confirmed.current = false
          ;(card ?? boardRef.current)?.focus()
        }}
      />
    )}
    <div className="board-wrap">
    <div
      className="board"
      ref={boardRef}
      tabIndex={-1}
      // Todo dragstart (inclusive de card não arrastável, cujo <a> é arrastável
      // por padrão) zera o gesto anterior; o card arrastável o reabre logo depois.
      onDragStartCapture={() => {
        endGesture()
        setNotice(null)
      }}
      onDragEnd={endGesture}
      // A rolagem nativa na borda (ou a roda) pode trazer o destino para a vista.
      onScroll={() => dragging.current && measureEdge(dragging.current)}
    >
      <BacklogColumn
        onDragStart={beginGesture}
        dragClass={dragClass('candidate')}
        hint={dropHint('candidate')}
        dropProps={dropProps('candidate')}
        ghost={ghost}
        candidates={byState.get('candidate') ?? []}
        total={features.filter((f) => f.state === 'candidate').length}
        isEpic={isEpic}
        isStale={isStale}
        pendingClarify={pendingClarify}
        activeWorkFor={activeWorkFor}
        onHold={onHold}
        waitOf={waitOf}
      />
      {columns.map((s) => {
        const fs = byState.get(s) ?? []
        const hint = dropHint(s)
        return (
          <section
            key={s}
            data-state={s}
            className={`column ${dragClass(s)}`.trim()}
            {...dropProps(s)}
          >
            <h2>
              {t.kanban.columnLabels[s]} <span className="column-count">{fs.length}</span>
            </h2>
            {hint && <p className="drop-hint">{hint}</p>}
            {fs.length === 0 && <p className="column-empty">—</p>}
            {(() => {
              // Coluna terminal: filhas sobem para o épico e a ordem é por
              // recência. Coluna viva: tudo aparece, ordenado por prioridade.
              const terminal = isTerminal(s)
              const { kept, rolled } = terminal
                ? rollUpEpicChildren(fs)
                : { kept: fs, rolled: new Map<string, number>() }
              const { shown, hidden } = capHistory(
                terminal ? sortByRecency(kept) : sortByPriority(kept),
              )
              return (
                <>
                  {shown.map((f) => (
                    <Card
                      key={f.id}
                      feature={f}
                      isEpic={isEpic(f.id)}
                      isBehind={isBehind(f.id)}
                      stale={isStale(f.id)}
                      pending={pendingClarify(f.id)}
                      activeWork={activeWorkFor(f.id)}
                      wait={waitOf(f.id)}
                      rolledUp={rolled.get(f.id) ?? 0}
                      onDragStart={isDragSource(s) ? beginGesture : undefined}
                      ghost={ghost === f.id}
                    />
                  ))}
                  <MoreInHistory hidden={hidden} />
                </>
              )
            })()}
          </section>
        )
      })}
    </div>
    {/* F-0420: só visual, fora do contêiner que rola. Sem dropProps e com
        pointer-events: none, o soltar e a rolagem nativa vão à coluna de baixo:
        a faixa pode nascer sob o cursor, e soltar sem mover não aprova nada. */}
    {edge && (
      <div className={`drop-edge ${dragClass(edge)}`.trim()} aria-hidden="true">
        <div className="drop-edge-inner">
          <h2>{t.kanban.columnLabels[edge]} →</h2>
          <p className="drop-hint">{dropHint(edge)}</p>
        </div>
      </div>
    )}
    </div>
    </>
  )
}

// F-0713: o motivo de voltar um passo. O <dialog> nativo em modo modal prende o
// foco e fecha no Esc.
function RevertDialog({
  title,
  options,
  onCancel,
  onConfirm,
  returnFocus,
}: {
  title: string
  options: string[]
  onCancel: () => void
  onConfirm: (reason: string) => void
  returnFocus: () => void
}) {
  const { t } = useT()
  const titleId = useId()
  const ref = useRef<HTMLDialogElement>(null)
  const [value, setValue] = useState(EMPTY_REASON)
  const [tried, setTried] = useState(false)
  useLayoutEffect(() => {
    const d = ref.current!
    d.showModal()
    d.querySelector<HTMLElement>('input, textarea')?.focus()
    return () => {
      d.close()
      returnFocus()
    }
  }, [])
  return (
    <dialog
      ref={ref}
      className="reason-dialog"
      aria-labelledby={titleId}
      // Esc fecha o <dialog> sozinho. O `close` de um diálogo já reaberto (o
      // efeito roda duas vezes em StrictMode) não cancela nada.
      onClose={() => !ref.current?.open && onCancel()}
    >
      <h2 id={titleId}>{title}</h2>
      <form
        className="action-form"
        onSubmit={(e) => {
          e.preventDefault()
          const { reason } = reasonOf(options, value)
          if (reason) onConfirm(reason)
          else setTried(true)
        }}
      >
        <ReasonField options={options} value={value} onChange={setValue} showMissing={tried} />
        <div className="reason-dialog-buttons">
          <button type="button" className="queue-btn" onClick={onCancel}>
            {t.common.cancel}
          </button>
          <button type="submit" className="queue-btn-primary">
            {t.kanban.drag.confirm}
          </button>
        </div>
      </form>
    </dialog>
  )
}

// Destinos do arraste (F-0388): cada coluna aceita só os seus pares origem→ação.
// A ordem conta: a faixa fora da tela (F-0420) aponta o primeiro destino da
// origem, e o de uma Pronta é Concluída, à direita.
type DropRule = { from: FeatureState; action: 'approve' | 'accept' | 'revert' }
const DROPS: Partial<Record<FeatureState, DropRule[]>> = {
  // F-0713: a aprovação desfeita, de volta para o Backlog.
  candidate: [{ from: 'approved', action: 'revert' }],
  approved: [
    { from: 'candidate', action: 'approve' },
    // F-0617: o start desfeito, de volta para Aprovadas.
    { from: 'in_development', action: 'revert' },
  ],
  done: [{ from: 'implemented', action: 'accept' }],
  // F-0499: um passo para trás depois da entrega.
  implemented: [{ from: 'done', action: 'revert' }],
  in_development: [{ from: 'implemented', action: 'revert' }],
}

// O par que leva um card do estado from à coluna target, se houver.
const ruleFor = (target: FeatureState, from: FeatureState | undefined) => DROPS[target]?.find((r) => r.from === from)

// Coluna cujos cards se arrastam: a origem de algum par.
const isDragSource = (s: FeatureState) => Object.values(DROPS).some((rs) => rs.some((r) => r.from === s))

// F-0420: o destino está fora da vista, pela direita, quando passa da borda
// direita do board e menos da metade da largura dele cabe na área visível.
// Coluna não medida (largura 0) nunca conta.
export function offscreenRight(board: DOMRect, col: DOMRect): boolean {
  return (
    col.width > 0 &&
    col.right > board.right &&
    Math.min(col.right, board.right) - Math.max(col.left, board.left) < col.width / 2
  )
}

// F-0342: a escolha recolhida/expandida da coluna Backlog é preferência de quem
// olha, por navegador. Storage inacessível (modo privado, site data bloqueado)
// cai no padrão expandido e nunca quebra o board.
const BACKLOG_OPEN_KEY = 'cerne.kanban.backlogOpen'

function readBacklogOpen(): boolean {
  try {
    return localStorage.getItem(BACKLOG_OPEN_KEY) !== 'false'
  } catch {
    return true
  }
}

function writeBacklogOpen(open: boolean) {
  try {
    localStorage.setItem(BACKLOG_OPEN_KEY, String(open))
  } catch {
    // preferência não persistida; o toggle da sessão continua valendo
  }
}

// BacklogColumn (F-0342): candidatas à esquerda de "Aprovadas", fora de
// OPEN_COLUMNS — não é etapa do ciclo (F-0202), é uma vista recolhível. O
// <summary> controla o open via onClick (Enter/Espaço disparam click), então o
// React é a única fonte do estado; recolhida, nenhum card vai ao DOM.
function BacklogColumn({
  candidates,
  total,
  isEpic,
  isStale,
  pendingClarify,
  activeWorkFor,
  onDragStart,
  dragClass,
  hint,
  dropProps,
  ghost,
  onHold,
  waitOf,
}: {
  waitOf: (id: string) => Wait
  onHold: Record<string, HoldState>
  onDragStart: (f: Feature) => void
  dragClass: string
  hint: string | null
  dropProps: {
    onDragOver: (e: DragEvent) => void
    onDragLeave?: (e: DragEvent) => void
    onDrop?: (e: DragEvent) => void
  }
  ghost: string | null
  candidates: Feature[]
  total: number
  isEpic: (id: string) => boolean
  isStale: (id: string) => boolean
  pendingClarify: (id: string) => number
  activeWorkFor: (id: string) => ActiveWorkItem[]
}) {
  const { t } = useT()
  const [open, setOpen] = useState(readBacklogOpen)
  const toggle = (e: ReactMouseEvent) => {
    e.preventDefault()
    const next = !open
    setOpen(next)
    writeBacklogOpen(next)
  }
  return (
    <details
      className={`column backlog-column ${dragClass}`.trim()}
      open={open}
      {...dropProps}
    >
      <summary onClick={toggle}>
        <h2>
          {t.kanban.backlogColumn}{' '}
          <span className="column-count">{candidates.length}</span>
        </h2>
        {/* No <summary>: a tira recolhida também mostra a dica. */}
        {hint && <p className="drop-hint">{hint}</p>}
      </summary>
      {open && (
        <>
          {/* Sem candidata alguma, o link do estado vazio já leva ao Backlog —
              dois links iguais lado a lado só somariam uma parada de Tab. */}
          {total > 0 && (
            <a className="backlog-column-open" href="#/backlog">
              {t.kanban.backlogColumnOpen}
            </a>
          )}
          {total === 0 ? (
            <p className="column-empty">
              <a href="#/backlog">{t.kanban.backlogColumnEmpty}</a>
            </p>
          ) : candidates.length === 0 ? (
            // Há candidatas, o filtro é que as escondeu: dizer "nenhuma" aqui
            // convidaria a registrar duplicata.
            <p className="column-empty">{t.kanban.backlogColumnNoMatch}</p>
          ) : (
            sortByPriority(candidates).map((f) => (
              <Card
                key={f.id}
                feature={f}
                isEpic={isEpic(f.id)}
                stale={isStale(f.id)}
                pending={pendingClarify(f.id)}
                activeWork={activeWorkFor(f.id)}
                onDragStart={onDragStart}
                ghost={ghost === f.id}
                hold={onHold[f.id]}
                wait={waitOf(f.id)}
              />
            ))
          )}
        </>
      )}
    </details>
  )
}

// EpicBoard groups features by their epic: one lane per epic (with progress and
// its children), plus a "Sem épico" lane for parentless, non-epic features.
function EpicBoard({
  features,
  childrenByParent,
  isEpic,
  isBehind,
  isStale,
  pendingClarify,
  activeWorkFor,
  waitOf,
  showClosed,
  matches,
}: {
  waitOf: (id: string) => Wait
  features: Feature[]
  childrenByParent: Map<string, Feature[]>
  isEpic: (id: string) => boolean
  isBehind: (id: string) => boolean
  isStale: (id: string) => boolean
  pendingClarify: (id: string) => number
  activeWorkFor: (id: string) => ActiveWorkItem[]
  showClosed: boolean
  matches: (f: Feature) => boolean
}) {
  const { t } = useT()
  const byId = new Map(features.map((f) => [f.id, f]))
  const epicIds = [...childrenByParent.keys()].sort()
  const visible = (f: Feature) => showClosed || !isClosed(f.state)
  const standalone = features.filter(
    (f) => !f.parent && !isEpic(f.id) && visible(f) && matches(f),
  )

  return (
    <div className="epics-board">
      {epicIds.map((eid) => {
        const epic = byId.get(eid)
        const all = childrenByParent.get(eid) ?? []
        // Progress counts the full epic (structure is stable); the filter only
        // narrows which child cards are shown.
        const kids = all.filter((c) => visible(c) && matches(c))
        const done = all.filter((c) => c.state === 'implemented' || c.state === 'done').length
        return (
          <section key={eid} className="epic-lane">
            <h2>
              {epic ? (
                // Named by its own text and by the symbol's, which opens under the heading.
                <a id={`lane-${eid}`} aria-labelledby={`lane-${eid} lane-${eid}-wait`} href={`#/f/${encodeURIComponent(eid)}`}>
                  {eid} — {epic.title}
                </a>
              ) : (
                eid
              )}{' '}
              <span className="column-count">
                {done}/{all.length}
              </span>
              {isBehind(eid) && (
                <span
                  className="badge badge-behind"
                  title={t.kanban.childInDevTitle}
                >
                  {t.kanban.childInDev}
                </span>
              )}
              {epic && (
                <span id={`lane-${eid}-wait`}>
                  <CardMark feature={epic} wait={waitOf(eid)} activeWork={activeWorkFor(eid)} />
                </span>
              )}
            </h2>
            <div className="epic-lane-cards">
              {kids.length === 0 && <p className="column-empty">—</p>}
              {(() => {
                const { shown, hidden } = capHistory(sortByPriority(kids))
                return (
                  <>
                    {shown.map((f) => (
                      <Card
                        key={f.id}
                        feature={f}
                        isEpic={isEpic(f.id)}
                        isBehind={isBehind(f.id)}
                        stale={isStale(f.id)}
                        pending={pendingClarify(f.id)}
                        activeWork={activeWorkFor(f.id)}
                        wait={waitOf(f.id)}
                      />
                    ))}
                    <MoreInHistory hidden={hidden} />
                  </>
                )
              })()}
            </div>
          </section>
        )
      })}
      {standalone.length > 0 && (
        <section className="epic-lane">
          <h2>
            {t.kanban.noEpic} <span className="column-count">{standalone.length}</span>
          </h2>
          <div className="epic-lane-cards">
            {(() => {
              const { shown, hidden } = capHistory(sortByPriority(standalone))
              return (
                <>
                  {shown.map((f) => (
                    <Card
                      key={f.id}
                      feature={f}
                      isEpic={false}
                      stale={isStale(f.id)}
                      pending={pendingClarify(f.id)}
                      activeWork={activeWorkFor(f.id)}
                      wait={waitOf(f.id)}
                    />
                  ))}
                  <MoreInHistory hidden={hidden} />
                </>
              )
            })()}
          </div>
        </section>
      )}
    </div>
  )
}

// CardMark is the one symbol of a card: in its corner or, grouped by epic, on
// the heading of the lane a card with children becomes.
function CardMark({ feature, wait, activeWork }: { feature: Feature; wait: Wait; activeWork: ActiveWorkItem[] }) {
  const { mark, handoff, running, turn } = wait
  const works = feature.state === 'approved' ? activeWork : []
  if (!turn && !mark && !handoff && !running && works.length === 0) return null
  return <PlannedMark works={works} mark={mark} handoff={handoff} running={running} turn={turn} issue={feature.mirror?.id} />
}

function Card({
  feature,
  isEpic,
  isBehind = false,
  stale = false,
  pending = 0,
  activeWork = [],
  rolledUp = 0,
  onDragStart,
  ghost = false,
  hold,
  wait = {},
}: {
  wait?: Wait
  hold?: HoldState
  feature: Feature
  isEpic: boolean
  isBehind?: boolean
  stale?: boolean
  pending?: number
  activeWork?: ActiveWorkItem[]
  rolledUp?: number
  onDragStart?: (f: Feature) => void
  ghost?: boolean
}) {
  const { t } = useT()
  const { mark, handoff } = wait
  // Read-only chips: the whole card is an <a>, so a Tag button can't live here
  // (invalid nested interactive element). Filtering is driven by the top bar.
  const hasTags =
    (feature.facets?.length ?? 0) > 0 || (feature.components?.length ?? 0) > 0
  return (
    <a
      className={`card card-${feature.state}${onDragStart ? ' card-draggable' : ''}${ghost ? ' card-in-flight' : ''}`}
      href={`#/f/${feature.id}`}
      {...(onDragStart && {
        draggable: true,
        'aria-description': t.kanban.drag.cardHint,
        onDragStart: (e: DragEvent<HTMLAnchorElement>) => {
          e.dataTransfer.setData('text/plain', JSON.stringify({ id: feature.id, from: feature.state }))
          e.dataTransfer.effectAllowed = 'move'
          onDragStart(feature)
        },
      })}
    >
      <span className="card-meta">
        <span className="card-id">{feature.id}</span>
        {/* F-0811: the clock takes the place of the marked badge. */}
        <HoldBadge state={mark ? undefined : hold} />
        {/* F-0203: papel épico é estrutural (tem filhos) OU declarado (E-);
            papel task deriva só do prefixo T-. */}
        {(isEpic || feature.id.startsWith('E-')) && (
          <span className="badge badge-epic">{t.kanban.epicBadge}</span>
        )}
        {rolledUp > 0 && (
          <span className="badge badge-rolled" title={t.kanban.rolledUpTitle(rolledUp)}>
            {t.kanban.rolledUp(rolledUp)}
          </span>
        )}
        {feature.id.startsWith('T-') && (
          <span className="badge badge-task">{t.kanban.taskBadge}</span>
        )}
        {isBehind && (
          <span
            className="badge badge-behind"
            title={t.kanban.childInDevTitle}
          >
            {t.kanban.childInDev}
          </span>
        )}
        {stale && (
          <span className="badge badge-stale" title={t.kanban.staleApprovalTitle}>
            {t.kanban.staleApproval}
          </span>
        )}
        {pending > 0 && (
          <span
            className="badge badge-clarify"
            title={t.kanban.pendingClarifyTitle(pending)}
          >
            {t.kanban.pendingClarify(pending)}
          </span>
        )}
        <CardMark feature={feature} wait={wait} activeWork={activeWork} />
        {activeWork.length > 0 && feature.state !== 'approved' && !handoff && (
          <span
            className="badge badge-work"
            title={t.kanban.activeWorkTitle(activeWork.map((w) => w.actor))}
          >
            {t.kanban.activeWork(activeWork.length)}
          </span>
        )}
        {feature.module && <span className="badge">{feature.module}</span>}
        {feature.priority && <span className="badge badge-priority">{feature.priority}</span>}
        {feature.origin && (
          <span className="badge badge-origin" data-origin={feature.origin}>
            {t.kanban.originLabels[feature.origin]}
          </span>
        )}
        {feature.mirror && <MirrorBadge mirror={feature.mirror} />}
        <GateBadges feature={feature} />
      </span>
      <span className="card-title">{feature.title}</span>
      {feature.owner && <span className="card-owner">@{feature.owner}</span>}
      {hasTags && (
        <span className="note-tags">
          {feature.facets?.map((f) => (
            <Tag key={`f-${f}`} axis="facet" value={f} />
          ))}
          {feature.components?.map((c) => (
            <Tag key={`c-${c}`} axis="component" value={c} />
          ))}
        </span>
      )}
      {feature.parent && <span className="card-parent">↳ {feature.parent}</span>}
      {feature.state === 'superseded' && feature.superseded_by && (
        <span className="card-superseded-by">→ {feature.superseded_by}</span>
      )}
    </a>
  )
}
