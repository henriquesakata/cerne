import { lazy, Suspense, useEffect, useState } from 'react'
import Kanban from './Kanban'
import Backlog from './Backlog'
import FeaturePage from './FeaturePage'
import Nav, { flowHides } from './Nav'
import Decisions, { DecisionDetail } from './Decisions'
import References, { ReferenceDetail } from './References'
import Research, { ResearchDetail } from './Research'
import Runbooks, { RunbookDetail } from './Runbooks'
import Notes, { NoteDetail } from './Notes'
import Dreaming, { isDreaming } from './Dreaming'
import { DreamQueueProvider } from './dreamQueue'
import Conventions from './Conventions'
import Experiences from './Experiences'
import Search from './Search'
import Palette from './Palette'
import Ask from './Ask'
import Wiki, { WikiPageView } from './Wiki'
import Lint from './Lint'
import Harness from './Harness'
import History from './History'
import Manage from './Manage'
import NewFeature from './NewFeature'
import ReportBug from './ReportBug'
import StatsPage from './Stats'
import Usage from './Usage'
import Activity from './Activity'
import Handoffs, { HandoffPage } from './Handoffs'
import Mirror from './Mirror'
import Costs from './Costs'
import { CostDetailPage } from './CostDetail'
import Dashboard from './Dashboard'
import WarRoom, { WarRoomDetail } from './WarRoom'
import Settings, { groupFromHash } from './Settings'
import Pendings from './Pendings'
import IdeasPanel from './IdeasPanel'
import { fetchState, unpromoteIdea } from './api'
import { LoadPending, useLiveLoad } from './liveLoad'
import { LiveProvider, useProjects } from './live'
import { NotificationsProvider } from './notifications'
import { useT } from './i18n'
import { navAllowed } from './navGuard'
import './app.css'

// Grafo e Mindmap carregam React Flow (pesado) sob demanda.
const Graph = lazy(() => import('./Graph'))
const Mindmap = lazy(() => import('./Mindmap'))
const Vault = lazy(() => import('./Vault'))

// Roteamento mínimo por hash: lista de seções + rotas de detalhe
// (#/f/<id>, #/d/<id>, #/r/<id>). Rota desconhecida cai no kanban.
// A guard that refuses (an unsaved vault draft, F-0464) puts the URL back:
// hashchange cannot be cancelled, so the router is the one place to hold it.
// Each history entry also remembers the page it was opened from, in
// history.state.from (B-0104), for a "back" link to name and return to: null
// on the entry the app was loaded on, which has no page of the app before it.
// An entry revisited by Back or Forward keeps the origin it already had.
function rememberFrom(from: string | null) {
  if (!(history.state && 'from' in history.state)) history.replaceState({ ...history.state, from }, '')
}

function useHash(): string {
  const [hash, setHash] = useState(window.location.hash)
  useEffect(() => {
    rememberFrom(null)
    const onChange = (e: HashChangeEvent) => {
      if (!navAllowed()) {
        history.replaceState(null, '', e.oldURL)
        return
      }
      rememberFrom(new URL(e.oldURL, location.href).hash)
      setHash(window.location.hash)
    }
    window.addEventListener('hashchange', onChange)
    return () => window.removeEventListener('hashchange', onChange)
  }, [])
  return hash
}

export default function App() {
  const hash = useHash()
  return (
    <LiveProvider>
      <NotificationsProvider>
        <DreamQueueProvider>
          <Nav hash={hash} />
          {/* Global por design (F-0196): a palette vale em qualquer rota, e não
              pode depender de qual tela está montada. */}
          <Palette />
          <Routed hash={hash} />
        </DreamQueueProvider>
      </NotificationsProvider>
    </LiveProvider>
  )
}

// decodeOr decodes a hash segment; a malformed %-escape stays raw, for the
// server to 404, instead of throwing URIError out of the render (F-0386).
function decodeOr(raw: string): string {
  try {
    return decodeURIComponent(raw)
  } catch {
    return raw
  }
}

function Routed({ hash }: { hash: string }) {
  const { t } = useT()
  const { projects, activePid } = useProjects()
  // graph.enabled / mindmap.enabled = false: a rota também morre — cai no
  // dashboard (F-0315, F-0187).
  const info = projects.find((p) => p.pid === activePid)
  // Tab title follows the active project's name (F-0387); route-independent.
  const name = info?.name?.trim()
  useEffect(() => {
    document.title = name ? `cerne - ${name}` : 'cerne'
  }, [name])
  const graphOn = info?.graph !== false
  const mindmapOn = info?.mindmap !== false
  // A deep link to a tab turned off lands on the dashboard: the hash says so
  // too, so the nav marks Dashboard and Back skips the dead route (F-0315, C15).
  const gated = (hash === '#/graph' && !graphOn) || (hash === '#/mindmap' && !mindmapOn) || flowHides(info, hash)
  useEffect(() => {
    if (gated) window.location.replace('#/')
  }, [gated])
  // dream.enabled off: the Dreaming screen goes, back to the notes it is part of
  // (F-0723).
  const dreamOff = isDreaming(hash) && !!info && !info.dream
  useEffect(() => {
    if (dreamOff) window.location.replace('#/notes')
  }, [dreamOff])
  // The address of the removed pinned chat (F-0769): an old link lands on the
  // room list, replacing its history entry so Back does not bounce.
  const oldChannel = hash === '#/rooms/channel'
  useEffect(() => {
    if (oldChannel) window.location.replace('#/rooms')
  }, [oldChannel])
  const feature = /^#\/f\/(.+)$/.exec(hash)
  if (feature) return <FeaturePage key={feature[1]} id={decodeURIComponent(feature[1])} />
  const decision = /^#\/d\/(.+)$/.exec(hash)
  if (decision) return <DecisionDetail key={decision[1]} id={decodeURIComponent(decision[1])} />
  const reference = /^#\/r\/(.+)$/.exec(hash)
  if (reference) return <ReferenceDetail key={reference[1]} id={decodeURIComponent(reference[1])} />
  const research = /^#\/q\/(.+)$/.exec(hash)
  if (research) return <ResearchDetail key={research[1]} id={decodeURIComponent(research[1])} />
  const runbook = /^#\/rb\/(.+)$/.exec(hash)
  if (runbook) return <RunbookDetail key={runbook[1]} id={decodeURIComponent(runbook[1])} />
  const note = /^#\/n\/(.+)$/.exec(hash)
  if (note) return <NoteDetail key={note[1]} id={decodeURIComponent(note[1])} />
  const room = /^#\/rooms\/(.+)$/.exec(hash)
  if (room && !oldChannel) return <WarRoomDetail key={room[1]} id={decodeURIComponent(room[1])} />
  const handoff = /^#\/handoffs\/(.+)$/.exec(hash)
  if (handoff) return <HandoffPage key={handoff[1]} id={decodeOr(handoff[1])} />
  const costDetail = /^#\/costs\/(.+)$/.exec(hash)
  if (costDetail) return <CostDetailPage key={costDetail[1]} id={decodeOr(costDetail[1])} />
  const wikiPage = /^#\/wiki\/(.+)$/.exec(hash)
  if (wikiPage) return <WikiPageView key={wikiPage[1]} rel={decodeURIComponent(wikiPage[1])} />
  if (hash === '#/vault' || hash.startsWith('#/vault/'))
    return (
      <Suspense fallback={<p className="status">{t.vault.loadingChunk}</p>}>
        {/* keyed by project: another project's vault starts clean, never with
            this one's draft or base (F-0464, audit A2) */}
        <Vault key={activePid} hash={hash} />
      </Suspense>
    )
  if (hash === '#/decisions') return <Decisions />
  if (hash === '#/references') return <References />
  if (hash === '#/research') return <Research />
  if (hash === '#/runbooks') return <Runbooks />
  // Keyed by project, never by proposal: a remount would lose the result of the
  // decision just made (F-0723).
  if (isDreaming(hash)) return <Dreaming key={activePid} hash={hash} />
  // #/notes?undelivered abre o filtro das notas que não chegam (F-0590).
  if (hash === '#/notes' || hash === '#/notes?undelivered')
    return <Notes key={hash} undelivered={hash === '#/notes?undelivered'} />
  if (hash === '#/experiences') return <Experiences />
  if (hash === '#/conventions') return <Conventions />
  if (hash === '#/wiki') return <Wiki />
  if (hash === '#/graph' && graphOn)
    return (
      <Suspense fallback={<p className="status">{t.graph.loadingChunk}</p>}>
        <Graph />
      </Suspense>
    )
  if (hash === '#/mindmap' && mindmapOn)
    return (
      <Suspense fallback={<p className="status">{t.mindmap.loadingChunk}</p>}>
        <Mindmap />
      </Suspense>
    )
  if (hash === '#/ask') return <Ask />
  // Avaliada antes da rota exata: #/search/<termo> vem da palette, com o termo
  // já aplicado (F-0196); #/search puro segue inerte até o submit.
  const searchQuery = /^#\/search\/(.+)$/.exec(hash)
  if (searchQuery) return <Search key={searchQuery[1]} initialQuery={decodeURIComponent(searchQuery[1])} />
  if (hash === '#/search') return <Search />
  if (hash === '#/lint') return <Lint />
  if (hash === '#/harness') return <Harness />
  if (hash === '#/history') return <History />
  if (hash === '#/stats') return <StatsPage />
  if (hash === '#/usage') return <Usage />
  if (hash === '#/activity') return <Activity />
  if (hash === '#/handoffs' || hash.startsWith('#/handoffs?')) return <Handoffs hash={hash} />
  if (hash === '#/costs' || hash.startsWith('#/costs?')) return <Costs hash={hash} features={info ? info.features !== false : null} />
  if (hash === '#/manage') return <Manage />
  if (hash === '#/settings' || hash.startsWith('#/settings/')) return <Settings group={groupFromHash(hash)} />
  if (hash === '#/new') return <NewFeature />
  if (hash === '#/bug') return <ReportBug />
  if (hash === '#/pendings' || hash.startsWith('#/pendings?')) return <Pendings hash={hash} />
  if (hash === '#/ideas' || hash.startsWith('#/ideas?')) return <IdeasPage hash={hash} />
  if (hash === '#/mirror' || hash.startsWith('#/mirror?')) return <Mirror />
  if (hash === '#/kanban') return <Kanban />
  if (hash === '#/backlog') return <Backlog />
  if (hash === '#/rooms') return <WarRoom />
  // Tela inicial (F-0132): o dashboard responde "como está o projeto?".
  return <Dashboard />
}

// IdeasPage (F-0334 crit. 5): a segunda porta do painel de ideias da F-0312,
// com os módulos do projeto para o Promover.
// O painel só monta com os módulos na mão: sem eles, o Promover num projeto de
// 2+ módulos sairia sem --module e seria recusado (crítica C16).
function IdeasPage({ hash }: { hash: string }) {
  const { t } = useT()
  const { projects, activePid } = useProjects()
  const noFlow = projects.find((p) => p.pid === activePid)?.features === false
  const load = useLiveLoad(fetchState)
  // Here no candidate list sits beside the panel, so the promotion is said in a
  // live region, with the way to the new candidate (crítica C5) and the undo
  // for a promotion made by mistake (B-0076). The list follows the backend.
  const [promoted, setPromoted] = useState<string | null>(null)
  const [undone, setUndone] = useState(false)
  const [undoing, setUndoing] = useState(false)
  const [undoError, setUndoError] = useState<string | null>(null)
  const onPromoted = (id: string) => {
    setPromoted(id)
    setUndone(false)
    setUndoError(null)
  }
  const undo = (id: string) => {
    setUndoing(true)
    setUndoError(null)
    unpromoteIdea(id)
      .then(() => {
        setPromoted(null)
        setUndone(true)
      })
      .catch((e: unknown) => setUndoError(e instanceof Error ? e.message : String(e)))
      .finally(() => setUndoing(false))
  }
  return (
    <main className="page">
      {load.data === null ? (
        <LoadPending load={load} message={t.kanban.loadError} />
      ) : (
        <>
          <p className="ideas-promoted" role="status">
            {promoted && (
              <>
                {t.ideas.promotedNotice} <a href="#/backlog">{t.ideas.openBacklog}</a>{' '}
                <button
                  type="button"
                  className="queue-btn"
                  disabled={undoing}
                  aria-label={t.ideas.undoPromotionOf(promoted)}
                  onClick={() => undo(promoted)}
                >
                  {t.ideas.undoPromotion}
                </button>
              </>
            )}
            {undone && t.ideas.promotionUndone}
          </p>
          {undoError && (
            <p className="form-error" role="alert">
              {undoError}
            </p>
          )}
          <IdeasPanel modules={load.data.project.modules ?? []} onPromoted={onPromoted} hash={hash} noFlow={noFlow} />
        </>
      )}
    </main>
  )
}
