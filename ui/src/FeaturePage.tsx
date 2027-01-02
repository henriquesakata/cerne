import { Fragment, Suspense, lazy, useEffect, useState, type MouseEvent, type ReactNode } from 'react'
import Markdown, { BaseRefsContext } from './Markdown'
import { lineDiff } from './lineDiff'
import ApprovalDiff from './ApprovalDiff'
import { countOpen } from './clarify'
import { appendAssistantToFeatureChat } from './useBacklogChats'
import ErrataSection from './ErrataSection'
import Backlinks from './Backlinks'
import { DeliveryPendings } from './Pendings'
import FeatureAgents from './FeatureAgents'
import QuoteComment from './QuoteComment'
import Tag from './Tag'
import DocAuthors from './DocAuthors'
import GateBadges from './GateBadges'
import { HoldBadge, HoldControl, useHold } from './Hold'
import PlannedMark, { RunningNote, TurnNote, useRunning, WaitNote } from './PlannedMark'
import { AcceptModeControl, RiskFeedback } from './RiskFeedback'
import {
  type RunningCheck,
  type SpecReview,
  answerClarification,
  correctClarification,
  fetchArtifactText,
  fetchFeature,
  fetchLLMMode,
  fetchState,
  artifactUrl,
  generateDiagram,
  postTransition,
  transitionBody,
  renameFeature,
  roastSpec,
  saveFeatureDoc,
  setFeatureParent,
  unpromoteIdea,
  type ApprovalOutcome,
  type ApproveAdvice,
  type ApproveImpediment,
  type Feature,
  type FeatureDetail,
  type FeatureState,
  type LLMMode,
  type RoastRound,
  type TransitionAction,
  type TransitionResult,
} from './api'
import { LoadNotice, LoadPending, useLiveLoad } from './liveLoad'
import { useInstant, useT, type Lang } from './i18n'
import ReasonField, { reasonOf } from './ReasonField'
import { withCode } from './withCode'
import { pageName } from './Nav'

// Carregados sob demanda: o bundle do mermaid só chega ao
// navegador quando o usuário abre um diagrama (cada um no seu chunk lazy).
const MermaidView = lazy(() => import('./MermaidView'))

// titleEditable espelha domain.TitleEditable: o título é dado mutável só
// enquanto a feature está viva; estados terminais congelam (história imutável).
function titleEditable(state: FeatureState): boolean {
  return (
    state !== 'implemented' &&
    state !== 'done' &&
    state !== 'rejected' &&
    state !== 'superseded'
  )
}

// stageTab (F-0498) is the document a person judges at this point, the same
// rule as `cerne show`: the spec before the work, the plan during it, the
// result once implemented. A stage doc not written yet falls back to the spec.
function stageTab(state: FeatureState, real: Record<DocTab, boolean>): DocTab {
  const stage: DocTab =
    state === 'in_development' ? 'plan' : state === 'implemented' || state === 'done' ? 'result' : 'spec'
  return real[stage] ? stage : 'spec'
}

// Draft (F-0498) is an edit in progress on one tab: the text and the version
// of the document it started from, so a change underneath is noticed.
type Draft = { text: string; base: string }

// TitleEditor renderiza o título da feature com edição inline. O controle de
// edição só aparece em estados vivos (titleEditable); em estados terminais o
// título é somente-leitura.
function TitleEditor({
  feature,
  onSaved,
}: {
  feature: Feature
  onSaved: () => void
}) {
  const { t } = useT()
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState(feature.title)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const start = () => {
    setDraft(feature.title)
    setError(null)
    setEditing(true)
  }

  const save = () => {
    setBusy(true)
    setError(null)
    void renameFeature(feature.id, draft).then((res) => {
      setBusy(false)
      if (res.ok) {
        setEditing(false)
        onSaved()
      } else {
        setError(res.error)
      }
    })
  }

  if (editing) {
    return (
      <div className="title-edit">
        <input
          className="title-input"
          value={draft}
          autoFocus
          disabled={busy}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') save()
            if (e.key === 'Escape') setEditing(false)
          }}
        />
        <button onClick={save} disabled={busy || draft.trim() === ''}>
          {t.common.save}
        </button>
        <button onClick={() => setEditing(false)} disabled={busy}>
          {t.common.cancel}
        </button>
        {error && <span className="status error">{error}</span>}
      </div>
    )
  }

  return (
    <h1>
      <span className="feature-id">{feature.id}</span> {feature.title}
      {titleEditable(feature.state) && (
        <button
          className="title-edit-btn"
          onClick={start}
          title={t.feature.editTitle}
          aria-label={t.feature.editTitle}
        >
          {/* B-0064: ícone desenhado, não o glifo ✎ da fonte do sistema. */}
          <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
            <path
              d="M11.5 2.5l2 2L5 13H3v-2l8.5-8.5z"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.5"
              strokeLinejoin="round"
            />
          </svg>
        </button>
      )}
    </h1>
  )
}

type DocTab = 'spec' | 'plan' | 'result'

// formatUpdatedAt devolve um rótulo relativo ("há 3 dias", "ontem") a
// partir de um instante ISO, escolhendo a maior unidade que couber.
function formatUpdatedAt(iso: string, lang: Lang): string {
  const sec = Math.round((new Date(iso).getTime() - Date.now()) / 1000)
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' })
  const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ['year', 31536000],
    ['month', 2592000],
    ['week', 604800],
    ['day', 86400],
    ['hour', 3600],
    ['minute', 60],
  ]
  for (const [unit, secs] of units) {
    if (Math.abs(sec) >= secs) return rtf.format(Math.round(sec / secs), unit)
  }
  return rtf.format(sec, 'second')
}

// OpenDiagram é o diagrama .mmd aberto em tela cheia (só leitura).
type OpenDiagram = { name: string }

// DeliveryLinks (F-0179): clickable commit/MR links of the delivery, shown in
// the feature header; hidden when the feature carries none. Every commit and
// PR recorded is a link (F-0554); a card recorded before the lists carries only
// the single fields. A card accepted on the merge of its PRs says so (F-0488).
// Exported for the component test.
export function DeliveryLinks({ feature }: { feature: Feature }) {
  const { t } = useT()
  const list = (many?: string[], one?: string) => (many?.length ? many : one ? [one] : [])
  const commits = list(feature.delivery_commit_urls, feature.delivery_commit_url)
  const mrs = list(feature.delivery_mr_urls, feature.delivery_mr_url)
  const links = [
    ...commits.map((u) => ({ u, label: commits.length > 1 ? `commit ${u.split('/').pop()?.slice(0, 7)}` : 'commit' })),
    ...mrs.map((u) => ({ u, label: mrs.length > 1 ? `MR #${prNumber(u)}` : 'MR' })),
  ]
  if (links.length === 0) return null
  return (
    <p className="feature-note feature-delivery">
      {t.feature.deliveryLabel}{' '}
      {links.map(({ u, label }, i) => (
        <span key={u}>
          {i > 0 && ' · '}
          <a href={u} target="_blank" rel="noreferrer">
            {label}
          </a>
        </span>
      ))}
      {feature.accepted_via === 'merge' && mrs.length > 0 && (
        <>
          {' · '}
          <span className="feature-accepted-merge">
            {t.feature.acceptedOnMerge(mrs.map(prNumber).join(', #'))}
          </span>
        </>
      )}
    </p>
  )
}

// prNumber is the trailing number of a PR/MR URL (F-0488), or the URL itself.
function prNumber(url: string): string {
  return url.match(/(\d+)\/?$/)?.[1] ?? url
}

// F-0498: one instance per feature, so a tab choice, a draft or a notice
// never carries over to the next feature, not even for one render.
export default function FeaturePage({ id }: { id: string }) {
  return <FeatureView key={id} id={id} />
}

// UndoPromotion (B-0076): a candidate born from an idea undoes its promotion —
// the card is rejected, the idea goes back to Ideas, where the person lands.
function UndoPromotion({ ideaId }: { ideaId: string }) {
  const { t } = useT()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const undo = () => {
    setBusy(true)
    setError(null)
    unpromoteIdea(ideaId)
      .then(() => {
        window.location.hash = '#/ideas'
      })
      .catch((e: unknown) => setError(e instanceof Error ? e.message : String(e)))
      .finally(() => setBusy(false))
  }
  return (
    <>
      {' '}
      <button type="button" className="title-edit-btn" disabled={busy} onClick={undo}>
        {t.feature.undoPromotion}
      </button>
      {error && (
        <span className="status error" role="alert">
          {error}
        </span>
      )}
    </>
  )
}

// BackLink (B-0104) returns to the page the person came from, by name, the
// way the browser's Back does. A page opened directly has none before it in
// the app: it falls back to the card's home, Brainstorming for a candidate
// (F-0221), the Kanban for the rest.
function BackLink({ state }: { state: FeatureState }) {
  const { t } = useT()
  const from: unknown = history.state?.from
  if (typeof from !== 'string') {
    return state === 'candidate' ? (
      <a className="back" href="#/backlog">{t.feature.backToBacklog}</a>
    ) : (
      <a className="back" href="#/kanban">{t.feature.backToKanban}</a>
    )
  }
  const back = (e: MouseEvent) => {
    // a modified click opens the origin in a new tab, through the href
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    history.back()
  }
  return (
    <a className="back" href={from || '#/'} onClick={back}>
      ← {pageName(from, t.nav)}
    </a>
  )
}

function FeatureView({ id }: { id: string }) {
  // Carga compartilhada (F-0300): falha com a página já na tela vira aviso, não
  // troca a página; o sujeito é o id, então outra feature nunca aparece sob este.
  const live = useLiveLoad(() => fetchFeature(id), [id])
  const detail = live.data
  // F-0498: null until the person picks a tab; until then the stage decides.
  const [picked, setPicked] = useState<DocTab | null>(null)
  const [drafts, setDrafts] = useState<Partial<Record<DocTab, Draft>>>({})
  const [notice, setNotice] = useState<string | null>(null)
  // F-0449: what did not block the last transition (the mirror's tracker round).
  const [warnings, setWarnings] = useState<string[]>([])
  const [diagram, setDiagram] = useState<OpenDiagram | null>(null)
  // Modo de IA do projeto (case 0019): habilita/desabilita "Gerar com IA".
  const [llmMode, setLlmMode] = useState<LLMMode | null>(null)
  const { t } = useT()

  // Re-busca depois de uma edição (título, doc, transição, épico, diagrama).
  const load = () => {
    void live.reload()
  }
  const holding = useHold(load) // F-0810

  // F-0495: the sticky rail sits below the nav, whose height changes as it
  // wraps (width, language, a new item). The page watches it from outside:
  // the nav itself never measures (F-0332 crit. 8).
  useEffect(() => {
    const nav = document.querySelector<HTMLElement>('.nav')
    if (!nav) return
    const root = document.documentElement
    const publish = () => root.style.setProperty('--nav-h', `${nav.offsetHeight}px`)
    publish()
    const ro = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(publish)
    ro?.observe(nav)
    window.addEventListener('resize', publish)
    return () => {
      ro?.disconnect()
      window.removeEventListener('resize', publish)
      root.style.removeProperty('--nav-h')
    }
  }, [])

  // Lê o modo de IA uma vez (para o gating do botão "Gerar com IA").
  useEffect(() => {
    fetchLLMMode()
      .then(setLlmMode)
      .catch(() => setLlmMode(null))
  }, [])

  if (!detail) return <LoadPending load={live} message={t.feature.loadError} />

  const f = detail.feature
  const bugChecks = detail.artifacts.filter((a) => BUG_CHECK.test(a.name))
  const diagrams = detail.artifacts.filter((a) => !BUG_CHECK.test(a.name))
  // F-0803: the plan tab of a card that needs none and has none is off; the
  // page leaves it for the spec, and an open draft keeps it on.
  const planOff = !!detail.plan_not_required && !detail.docs_real.plan && !drafts.plan
  if (planOff && picked === 'plan') setPicked('spec')
  const tab = picked ?? stageTab(f.state, detail.docs_real)

  return (
    <main className="feature">
      <LoadNotice load={live} />
      <BackLink state={f.state} />
      <header className="feature-header">
        <TitleEditor feature={f} onSaved={load} />
        <p className="feature-meta">
          <span className={`chip chip-${f.state} feature-state`}>{t.state[f.state]}</span>
          {/* F-0812: o nível do agente da spec, em qualquer aba. */}
          {detail.level && (
            <span className="badge">{t.costs.filterNames.level}: {t.costs.levels[detail.level]}</span>
          )}
          {/* F-0203: chip de papel — épico estrutural (filhos) ou declarado (E-);
              task pelo prefixo T-. */}
          {(detail.children.length > 0 || f.id.startsWith('E-')) && (
            <span className="badge badge-epic">{t.kanban.epicBadge}</span>
          )}
          {f.id.startsWith('T-') && (
            <span className="badge badge-task">{t.kanban.taskBadge}</span>
          )}
          {f.module && <span className="badge">{f.module}</span>}
          {f.facets?.map((x) => (
            <Tag key={`f-${x}`} axis="facet" value={x} />
          ))}
          {f.components?.map((x) => (
            <Tag key={`c-${x}`} axis="component" value={x} />
          ))}
          <HoldBadge state={detail.hold_mark ? undefined : detail.on_hold} />
          <GateBadges feature={f} />
          {/* F-0674: card aprovado que um agente segura para implementar. */}
          {f.state === 'approved' && (detail.active_work?.length ?? 0) > 0 && (
            <PlannedMark works={detail.active_work ?? []} handoff={detail.pending_handoff} detailed />
          )}
        </p>
        <RunningNote running={detail.running_checks} />
        <WaitNote mark={detail.hold_mark} handoff={detail.pending_handoff} works={detail.active_work ?? []} />
        {/* What the risk gate measured to accept it (F-0516), in the open. */}
        {f.accepted_via === 'risk' && f.accepted_risk && <p className="feature-note feature-accepted-risk">{t.feature.acceptedRisk(f.accepted_risk)}</p>}
        {/* Why the risk gate held the card (F-0521): the lines complete printed. */}
        {(f.state === 'implemented' || f.state === 'done') && f.held_risk && f.held_risk.length > 0 && (
          <div className="feature-note feature-held-risk">
            <p>{f.state === 'done' ? t.feature.heldRiskDone : t.feature.heldRiskReady}</p>
            <ul>
              {f.held_risk.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
          </div>
        )}
        {/* The owner answers the risk gate (F-0518) and marks a live card. */}
        {detail.risk_decision && <RiskFeedback feature={f} decision={detail.risk_decision} onAnswered={load} />}
        {(f.state === 'candidate' || f.state === 'approved' || f.state === 'in_development') && <AcceptModeControl feature={f} onChanged={load} />}
        {f.parent && (
          <p className="feature-note">
            {t.feature.epicLabel}{' '}
            <a href={`#/f/${encodeURIComponent(f.parent)}`}>{f.parent}</a>
          </p>
        )}
        {f.from_idea && (
          <p className="feature-note">
            {t.feature.fromIdea(f.from_idea)}
            {f.state === 'candidate' && <UndoPromotion ideaId={f.from_idea} />}
          </p>
        )}
        {f.superseded_by && (
          <p className="feature-note">{t.feature.supersededBy(f.superseded_by)}</p>
        )}
        <DeliveryLinks feature={f} />
        {/* F-0449: apart from the delivery, which a mirrored card may not have yet. */}
        {f.mirror && (
          <p className="feature-note feature-delivery">
            {t.feature.issueLabel}{' '}
            <a href={f.mirror.url} target="_blank" rel="noreferrer">
              {f.mirror.tracker} <code>{/^\d+$/.test(f.mirror.id) ? `#${f.mirror.id}` : f.mirror.id}</code>
            </a>
          </p>
        )}
        {f.reason && <p className="feature-note">{t.common.reasonLabel} {f.reason}</p>}
        {detail.informed_by.length > 0 && (
          <p className="feature-note">
            {t.common.sourcesLabel}{' '}
            {detail.informed_by.map((r, i) => (
              <span key={r.id}>
                {i > 0 && ', '}
                <a href={`#/r/${encodeURIComponent(r.id)}`}>{r.id}</a>
                {r.external && <span className="badge badge-external"> {t.common.external}</span>}
              </span>
            ))}
          </p>
        )}
      </header>
      <ErrataSection content={detail.errata} refs={detail.base_refs} />
      {/* F-0497: the reference panels share one row while collapsed; an open
          one takes the whole width below the others. */}
      <div className="feature-refs">
        <Backlinks id={id} exclude={detail.informed_by.map((r) => r.id)} />
        <DeliveryPendings id={id} />
        <FeatureAgents id={id} dreamed={detail.dreamed} />
      </div>
      {diagram ? (
        <Suspense fallback={<p className="status">{t.common.loading}</p>}>
          <MermaidView
            featureId={f.id}
            name={diagram.name}
            onClose={() => setDiagram(null)}
          />
        </Suspense>
      ) : (
        <div className="feature-body">
          <section className="docs">
            <nav className="tabs">
              {(['spec', 'plan', 'result'] as DocTab[]).map((d) => {
                const open = countOpen(detail.docs[d])
                const off = d === 'plan' && planOff
                return (
                  <Fragment key={d}>
                    <button
                      className={d === tab ? 'tab active' : 'tab'}
                      // Not 'disabled': the tab keeps focus, and with it the reason.
                      aria-disabled={off || undefined}
                      aria-describedby={off ? 'plan-off-reason' : undefined}
                      onClick={() => !off && setPicked(d)}
                      onKeyDown={(e) => off && e.key === 'Escape' && e.currentTarget.blur()}
                    >
                      {t.feature.tabs[d]}
                      {open > 0 && (
                        <span className="clarify-count" title={t.clarify.openCount(open)}>
                          {open}
                        </span>
                      )}
                    </button>
                    {off && (
                      <span id="plan-off-reason" role="tooltip" className="tab-reason">
                        {isFrozen(f.state) ? t.feature.neededNoPlan : <>{t.feature.noPlanRequired} <code>cerne plan draft {f.id}</code></>}
                      </span>
                    )}
                  </Fragment>
                )
              })}
            </nav>
            <BaseRefsContext.Provider value={detail.base_refs}>
              <DocEditor
                featureId={f.id}
                state={f.state}
                title={f.title}
                doc={tab}
                content={detail.docs[tab]}
                hasRealContent={detail.docs_real[tab]}
                updatedAt={detail.docs_updated[tab]}
                draft={drafts[tab]}
                onDraft={(d) => {
                  // An open draft pins its tab: a live state change must not
                  // move the page away from what the person is writing.
                  if (d) setPicked(tab)
                  setDrafts((all) => ({ ...all, [tab]: d }))
                }}
                onSaved={load}
              />
            </BaseRefsContext.Provider>
            <DocAuthors writes={(detail.writes ?? []).filter((w) => w.doc === tab)} />
          </section>
          <aside className="side">
            <ActionsPanel
              id={f.id}
              state={f.state}
              staleApproval={detail.spec_changed_after_approval}
              baselineMissing={detail.approval_baseline_missing === true}
              readiness={detail.approve_readiness}
              notice={notice}
              warnings={warnings}
              hold={
                (f.state === 'candidate' || f.state === 'approved' || f.state === 'in_development') && (
                  // A new card starts with empty fields, never the last one's.
                  <HoldControl key={f.id} id={f.id} waiting={detail.on_hold} mark={detail.hold_mark} holding={holding} />
                )
              }
              holdNotice={holding.notice}
              turnNote={detail.turn && <TurnNote turn={detail.turn} issue={f.mirror?.id} />}
              onRefresh={load}
              onDone={(r: TransitionResult) => {
                // F-0318: approve numa aprovada diz o que fez — "Aprovada →
                // Aprovada" não diz nada.
                setNotice(
                  r.approval === 'baseline'
                    ? t.feature.baselineRecorded
                    : r.approval === 'renewed'
                      ? t.feature.approvalRenewed
                      : `${t.state[r.from]} → ${t.state[r.to]}`,
                )
                setWarnings(r.warnings ?? [])
                load()
              }}
            />
            <SentBackPanel id={f.id} sentBack={detail.sent_back} delta={detail.delivery_delta} />
            <ApprovalPanel
              id={f.id}
              specReview={detail.spec_review}
              running={detail.running_checks}
              state={f.state}
              staleApproval={detail.spec_changed_after_approval}
              approvalDelta={detail.approval_delta}
              readiness={detail.approve_readiness}
              bar={detail.bar}
              judgeQuestion={detail.judge_question}
              advice={detail.approve_advice}
            />
            {!(isFrozen(f.state) && !f.parent && detail.children.length === 0) && (
              <EpicPanel
                feature={f}
                childFeatures={detail.children}
                frozen={isFrozen(f.state)}
                onChanged={load}
              />
            )}
            <BugCheckSection featureId={f.id} reports={bugChecks} vote={detail.bug_vote} />
            {!(isFrozen(f.state) && diagrams.length === 0) && (
              <DiagramsSection
                featureId={f.id}
                artifacts={diagrams}
                llmMode={llmMode}
                frozen={isFrozen(f.state)}
                onOpen={(d) => setDiagram(d)}
                onRefresh={load}
              />
            )}
            {/* F-0495: the roast reviews a spec or a plan before the work starts. */}
            {(f.state === 'candidate' || f.state === 'approved') && (
              <RoastSection
                featureId={f.id}
                rounds={detail.roast_rounds}
                llmMode={llmMode}
                onRefresh={load}
              />
            )}
          </aside>
        </div>
      )}
    </main>
  )
}

// DocEditor mostra um doc de ciclo de vida (spec/plan/result) e permite
// editá-lo inline: "Editar" troca para um textarea; "Salvar" grava via
// saveFeatureDoc (o servidor commita+empurra) e recarrega a feature.
// Marcadores [ESCLARECER] do doc viram chips respondíveis (F-0175): a
// resposta reescreve só aquele marcador e salva pelo mesmo caminho.
// stripRepeatedTitle (F-0497) drops a leading level-1 heading that repeats the
// feature's title (ignoring case and spacing): the page's own h1 already says
// it. cut is how many characters went, so a clarification marker's offset in
// the rendered text maps back to the stored document.
function stripRepeatedTitle(content: string, title: string): { body: string; cut: number } {
  // A stored doc opens with its cerne_id frontmatter; the heading follows it.
  const fm = /^---\r?\n[\s\S]*?\r?\n---[ \t]*\r?\n/.exec(content)?.[0] ?? ''
  const m = /^\s*#[ \t]+(.+?)[ \t]*(?:\r?\n|$)/.exec(content.slice(fm.length))
  const norm = (x: string) => x.toLowerCase().replace(/\s+/g, ' ').trim()
  if (!m || norm(m[1]) !== norm(title)) return { body: content, cut: 0 }
  // Markers never sit in the frontmatter, so every offset shifts by the cut.
  return { body: fm + content.slice(fm.length + m[0].length), cut: m[0].length }
}

function DocEditor({
  featureId,
  state,
  title,
  doc,
  content,
  hasRealContent,
  updatedAt,
  draft,
  onDraft,
  onSaved,
}: {
  featureId: string
  state: FeatureState
  title: string
  doc: DocTab
  content: string
  hasRealContent: boolean
  updatedAt: string | null
  // F-0498: the edit in progress lives in the page, one per tab, so a tab
  // switch or a live reload never drops it; undefined means not editing.
  draft: Draft | undefined
  onDraft: (d: Draft | undefined) => void
  onSaved: () => void
}) {
  const { t, lang } = useT()
  const instant = useInstant()
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  // F-0556: what the last answer did to the approval, shown by its chip.
  const [outcome, setOutcome] = useState<{ offset: number; approval: ApprovalOutcome } | null>(null)

  useEffect(() => {
    setError(null)
    setOutcome(null)
  }, [doc])

  if (draft) {
    // The document moved under the edit (an agent pushed it): keep the draft
    // and say so; the person chooses to keep writing or take the new version.
    const changed = draft.base !== content
    return (
      <div className="doc-edit">
        {changed && (
          <p className="notice notice-warning" role="status">
            {t.feature.docChanged}{' '}
            <button type="button" onClick={() => onDraft(undefined)}>
              {t.feature.discardDraft}
            </button>
          </p>
        )}
        <textarea
          className="doc-textarea"
          value={draft.text}
          onChange={(e) => onDraft({ ...draft, text: e.target.value })}
          rows={22}
        />
        <div className="doc-edit-actions">
          <button
            disabled={saving}
            onClick={() => {
              setSaving(true)
              setError(null)
              // F-0612: a Ready card's spec or plan sends it back to development;
              // the save asks first, and cancelling writes nothing.
              let reason: string | undefined
              if (state === 'implemented' && doc !== 'result') {
                const asked = window.prompt(t.feature.sendBackPrompt(featureId))
                if (asked === null) {
                  setSaving(false)
                  return
                }
                reason = asked.trim() || t.feature.sendBackDefault
              }
              void saveFeatureDoc(featureId, doc, draft.text, undefined, reason).then((res) => {
                setSaving(false)
                if (res.ok) {
                  onDraft(undefined)
                  onSaved()
                } else {
                  setError(res.error)
                }
              })
            }}
          >
            {t.common.save}
          </button>
          <button disabled={saving} onClick={() => onDraft(undefined)}>
            {t.common.cancel}
          </button>
          {error && <span className="form-error">{error}</span>}
        </div>
      </div>
    )
  }

  // Resposta de um chip [ESCLARECER] (F-0556): vai pelo endpoint de
  // esclarecimento, o mesmo núcleo do `cerne clarify answer` — o que mantém a
  // aprovação quando a resposta é uma opção listada e diz onde ela ficou. O
  // offset é o do chip no texto mostrado; o do doc guardado soma o título
  // cortado. Corrigir (F-0197) é o mesmo fluxo pela rota irmã.
  const shown = stripRepeatedTitle(content, title)
  const send =
    (call: typeof answerClarification) =>
    (raw: string, off: number, answer: string) => {
      setSaving(true)
      setError(null)
      setOutcome(null)
      void call(featureId, `content/features/${featureId}/${doc}.md`, content, raw, off + shown.cut, answer).then(
        (res) => {
          setSaving(false)
          if (!res.ok) {
            setError(res.error)
            return
          }
          if (res.approval) setOutcome({ offset: off, approval: res.approval })
          onSaved()
        },
      )
    }

  // A change request on an excerpt (F-0613) is copied for the person to paste
  // into the agent. The framing is English (an agent reads it) and labels each
  // part. The outcome resolves as text: the box shows it where the person is.
  const request = (_quote: string, excerpt: string, ask: string) => {
    const message = `Change request on ${featureId} (${doc})\nExcerpt: "${excerpt}"\nRequest: ${ask}`
    return Promise.resolve()
      .then(() => navigator.clipboard.writeText(message))
      .then(() => t.feature.requestCopied)
  }
  const article = (
    <article className="doc">
      {/* Another document starts over: no diagram or choice of the last one (F-0761). */}
      <Markdown
        key={`${featureId}/${doc}`}
        onAnswer={saving ? undefined : send(answerClarification)}
        onCorrect={saving ? undefined : send(correctClarification)}
        chipNote={
          outcome
            ? {
                offset: outcome.offset,
                text: outcome.approval === 'kept' ? t.clarify.approvalKept : t.clarify.approvalStale,
              }
            : undefined
        }
      >
        {shown.body}
      </Markdown>
    </article>
  )

  return (
    <div className="doc-view">
      {!isFrozen(state) && (
        <button className="doc-edit-toggle" onClick={() => onDraft({ text: content, base: content })}>
          {t.feature.edit}
        </button>
      )}
      {updatedAt && (
        <p className="doc-updated muted" title={instant(updatedAt, 'full')}>
          {t.feature.updatedAgo(formatUpdatedAt(updatedAt, lang))}
        </p>
      )}
      {error && <p className="form-error">{error}</p>}
      {!hasRealContent ? (
        // Stub: só scaffold (títulos + comentários-guia do template) ou vazio.
        // Não renderiza a orientação do template como se fosse conteúdo; o
        // scaffold continua no textarea ao clicar em Editar (guia de autoria).
        <p className="muted">
          {t.feature.emptyDoc}
        </p>
      ) : isFrozen(state) ? (
        // A concluded card's documents are history: a change goes by errata.
        article
      ) : (
        // key: a box opened on one tab never sends under another tab's name.
        <QuoteComment
          key={doc}
          onQuote={request}
          note={t.feature.requestNote}
          confirmLabel={t.feature.requestCopy}
          fromFields={false}
        >
          {article}
        </QuoteComment>
      )}
    </div>
  )
}

// BUG_CHECK matches the report 'cerne bug verify' leaves with the card's
// artifacts, stamped with its time (F-0789).
const BUG_CHECK = /^bug-check-(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)([\d.]+Z)\.md$/

// BugCheckSection lists the independent checks of a bug, newest first; each
// opens to read.
function BugCheckSection({
  featureId,
  reports,
  vote,
}: {
  featureId: string
  reports: FeatureDetail['artifacts']
  vote: FeatureDetail['bug_vote']
}) {
  const { t } = useT()
  const instant = useInstant()
  const [open, setOpen] = useState<string | null>(null)
  if (reports.length === 0) return null
  return (
    <section className="artifacts">
      <h2>{t.feature.bugCheck}</h2>
      {vote && <p className="bug-vote">{t.feature.bugVote[vote]}</p>}
      <ul>
        {[...reports].reverse().map((a) => (
          <li key={a.path}>
            <button className="diagram-link" title={a.name} onClick={() => setOpen(a.name)}>
              {instant(a.name.replace(BUG_CHECK, '$1-$2-$3T$4:$5:$6'), 'datetime') || a.name}
            </button>
          </li>
        ))}
      </ul>
      {open && <RoastModal featureId={featureId} name={open} onClose={() => setOpen(null)} />}
    </section>
  )
}

function DiagramsSection({
  featureId,
  artifacts,
  llmMode,
  frozen,
  onOpen,
  onRefresh,
}: {
  featureId: string
  artifacts: FeatureDetail['artifacts']
  llmMode: LLMMode | null
  frozen: boolean
  onOpen: (d: OpenDiagram) => void
  onRefresh: () => void
}) {
  const { t } = useT()
  // Geração por IA em andamento / falha (ou dica de modo em delegação).
  const [generating, setGenerating] = useState(false)
  const [genError, setGenError] = useState<string | null>(null)

  // generate pede o diagrama à IA; o servidor já salvou o .mmd, então basta
  // atualizar a lista e abri-lo renderizado.
  const generate = () => {
    setGenerating(true)
    setGenError(null)
    generateDiagram(featureId)
      .then((res) => {
        if (!res.ok) {
          setGenError(res.error)
          return
        }
        if (!res.generated) {
          setGenError(t.feature.generateNeedsMode)
          return
        }
        onRefresh()
        onOpen({ name: res.name })
      })
      .catch((e: unknown) =>
        setGenError(e instanceof Error ? e.message : String(e)),
      )
      .finally(() => setGenerating(false))
  }

  const delegated = llmMode === 'delegation'

  return (
    <section className="artifacts">
      <h2>{t.feature.diagrams}</h2>
      {artifacts.length > 0 && (
        <ul>
          {artifacts.map((a) =>
            a.name.endsWith('.mmd') ? (
              <li key={a.path}>
                <button
                  className="diagram-link"
                  onClick={() => onOpen({ name: a.name })}
                >
                  {a.name}
                </button>
                <span className="diagram-tag diagram-tag-mermaid">mermaid</span>
              </li>
            ) : (
              <li key={a.path}>
                <a
                  className="diagram-link"
                  href={artifactUrl(featureId, a.name)}
                  download={a.name}
                >
                  {a.name}
                </a>
                <span className="muted"> {t.feature.noEditorNotice}</span>
              </li>
            ),
          )}
        </ul>
      )}
      {genError && <p className="form-error">{genError}</p>}
      {!frozen && (
        <div className="diagram-actions">
          <button
            onClick={generate}
            disabled={generating || delegated}
            title={delegated ? t.feature.generateDisabledTitle : undefined}
          >
            {generating ? t.feature.generating : t.feature.generateWithAI}
          </button>
        </div>
      )}
    </section>
  )
}

// RoastSection (F-0271/F-0277): dispara o roast adversarial da spec (3
// críticos de contexto fresco no servidor) e lista as rodadas persistidas —
// nunca o relatório inteiro na lateral estreita. Cada rodada abre num modal
// de leitura; a badge marca rodadas cuja spec mudou depois (calculado no
// servidor). O roast nunca aprova nem reprova — os achados alimentam o gate
// humano de aprovação.
function RoastSection({
  featureId,
  rounds,
  llmMode,
  onRefresh,
}: {
  featureId: string
  rounds: RoastRound[]
  llmMode: LLMMode | null
  onRefresh: () => void
}) {
  const { t } = useT()
  const instant = useInstant()
  const [running, setRunning] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [partial, setPartial] = useState(false)
  const [open, setOpen] = useState<string | null>(null)
  const run = () => {
    setRunning(true)
    setError(null)
    setPartial(false)
    roastSpec(featureId)
      .then((res) => {
        if (!res.ok) {
          setError(res.error)
          return
        }
        if (!res.generated) {
          setError(t.feature.generateNeedsMode)
          return
        }
        setPartial(res.partial)
        // F-0271 critério 2: o relatório também chega como mensagem na
        // conversa vinculada à candidata (no-op quando não há conversa).
        appendAssistantToFeatureChat(featureId, res.report)
        onRefresh()
      })
      .catch((e: unknown) =>
        setError(e instanceof Error ? e.message : String(e)),
      )
      .finally(() => setRunning(false))
  }

  const delegated = llmMode === 'delegation'
  return (
    <section className="artifacts">
      <h2>{t.feature.roast}</h2>
      {error && <p className="form-error">{error}</p>}
      {partial && <p className="muted">{t.feature.roastPartial}</p>}
      {rounds.length > 0 ? (
        <ul>
          {rounds.map((r) => (
            <li key={r.name}>
              <button
                className="diagram-link"
                title={r.name}
                onClick={() => setOpen(r.name)}
              >
                {(r.at && instant(r.at, 'datetime')) || r.name}
              </button>
              <span className="muted"> {t.feature.roastVerdict(r.verdict)}</span>
              {r.spec_changed && (
                <span className="roast-stale">{t.feature.roastSpecChanged}</span>
              )}
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">{t.feature.roastEmpty}</p>
      )}
      <button
        onClick={run}
        disabled={running || delegated}
        title={delegated ? t.feature.generateDisabledTitle : undefined}
      >
        {running ? t.feature.roastRunning : t.feature.roastRun}
      </button>
      {open && (
        <RoastModal
          featureId={featureId}
          name={open}
          onClose={() => setOpen(null)}
        />
      )}
    </section>
  )
}

// RoastModal (F-0277): overlay de leitura de uma rodada — o corpo é buscado
// sob demanda (a lateral só carrega a lista) e renderizado como markdown em
// largura de leitura. Fecha por botão, Esc ou clique no backdrop.
function RoastModal({
  featureId,
  name,
  onClose,
}: {
  featureId: string
  name: string
  onClose: () => void
}) {
  const { t } = useT()
  const [content, setContent] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  // A bug check keeps its verdict and source in the frontmatter, which the
  // reading view drops.
  const check = BUG_CHECK.test(name) ? /^---\n[^]*?^verdict: (.*)\nsource: (.*)$/m.exec(content ?? '') : null

  useEffect(() => {
    setContent(null)
    setError(null)
    fetchArtifactText(featureId, name)
      .then(setContent)
      .catch((e: unknown) =>
        setError(e instanceof Error ? e.message : String(e)),
      )
  }, [featureId, name])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  return (
    // mousedown, não click: soltar uma seleção de texto sobre o backdrop
    // dispararia click no ancestral e fecharia o modal no meio da leitura.
    <div className="roast-overlay" onMouseDown={onClose}>
      <div
        className="roast-modal"
        role="dialog"
        aria-modal="true"
        aria-label={name}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <header className="roast-modal-head">
          <h3>{name}</h3>
          <button autoFocus onClick={onClose}>
            {t.feature.roastClose}
          </button>
        </header>
        {error ? (
          <p className="form-error">{error}</p>
        ) : content === null ? (
          <p className="muted">{t.feature.roastLoading}</p>
        ) : (
          <article className="doc">
            {check && <p>{t.feature.bugCheckVerdict(check[1], check[2])}</p>}
            <Markdown>{content}</Markdown>
          </article>
        )}
      </div>
    </div>
  )
}

// As formas literais da barra (F-0308), o mesmo texto que o
// 'cerne feature approve --check' imprime: são texto de spec, por isso ficam em
// pt-BR nos dois idiomas da UI.
const JUDGE_FORMS = `Pergunta ao juiz: <a pergunta que o juiz cego responde>
Question for the judge: <the question the blind judge answers>`
const BAR_FORMS = `Barra: <referência nomeada + acesso (URL, comando ou arquivo que um crítico abre)>
Barra: não aplicável (<justificativa de 1 linha>) — padrão alternativo: <teste/benchmark/invariante>
Barra: dispensada por decisão humana (<citação curta da fala que dispensou>)
Barra: só o crítico (<motivo>)`

type ActionSpec = {
  action: TransitionAction
  form: 'none' | 'reason' | 'supersede' | 'confirm'
}

// Espelha exatamente a máquina de estados de internal/domain/feature.go.
// Labels vêm do dicionário (t.feature.actionLabels).
const ACTIONS_BY_STATE: Record<FeatureState, ActionSpec[]> = {
  candidate: [
    { action: 'approve', form: 'none' },
    { action: 'reject', form: 'reason' },
    { action: 'supersede', form: 'supersede' },
  ],
  approved: [
    // Reaprovar (F-0318): só aparece com a aprovação vencida.
    { action: 'approve', form: 'none' },
    { action: 'start', form: 'none' },
    // Revert é o desfazer deliberado da aprovação (F-0169): devolve ao Backlog
    // com razão registrada.
    { action: 'revert', form: 'reason' },
    // F-0711: encerrar cabe em qualquer estado antes de Concluída.
    { action: 'reject', form: 'reason' },
    { action: 'supersede', form: 'supersede' },
  ],
  in_development: [
    // F-0498: leaving development cannot be walked back from here: confirm.
    { action: 'complete', form: 'confirm' },
    // F-0617: desfazer o start devolve a Aprovada, com razão registrada.
    { action: 'revert', form: 'reason' },
    { action: 'reject', form: 'reason' },
    { action: 'supersede', form: 'supersede' },
  ],
  implemented: [
    // Accept é o gate humano (F-0131): valida o implementado → done.
    { action: 'accept', form: 'confirm' },
    // F-0499: entrega reprovada ou com bug volta ao desenvolvimento.
    { action: 'revert', form: 'reason' },
    { action: 'reject', form: 'reason' },
    { action: 'supersede', form: 'supersede' },
  ],
  // F-0499: desfazer o aceite devolve a Pronta.
  done: [{ action: 'revert', form: 'reason' }],
  rejected: [],
  superseded: [],
}

const FORWARD = new Set<TransitionAction>(['approve', 'start', 'complete', 'accept'])

// F-0495: a closed record is history. It keeps what it holds (diagrams, the
// epic's children) to read, and drops every control that would change it.
function isFrozen(state: FeatureState): boolean {
  return state === 'done' || state === 'rejected' || state === 'superseded'
}

// SentBackPanel (F-0612): num cartão devolvido ao desenvolvimento, o pedido que o
// devolveu e onde ler a spec entregue; de volta em Pronta, o delta da spec entre
// as duas entregas, para o humano revisar o que o agente mudou na spec.
function SentBackPanel({
  id,
  sentBack,
  delta,
}: {
  id: string
  sentBack?: { reason: string; rev?: number }
  delta?: { delivered: string; current: string; rev: number }
}) {
  const { t } = useT()
  if (!sentBack && !delta) return null
  return (
    <section className="sent-back">
      {sentBack && (
        <>
          <p className="notice notice-warning" role="status">
            {t.feature.sentBackBand(sentBack.reason)}
          </p>
          {sentBack.rev ? (
            <p className="muted">
              {t.feature.sentBackSpec(`cerne show ${id} --doc spec --rev ${sentBack.rev}`)}
            </p>
          ) : null}
        </>
      )}
      {delta && (
        <div className="approval-delta">
          <p>{t.feature.deliveryDelta(delta.rev)}</p>
          <pre className="proposal-draft-diff">
            {lineDiff(delta.delivered, delta.current)
              .filter((l) => l.kind !== 'same')
              .map((l, i) => (
                <span key={i} className={`diff-${l.kind}`}>
                  {(l.kind === 'add' ? '+ ' : '- ') + l.text}
                </span>
              ))}
          </pre>
        </div>
      )}
    </section>
  )
}

// ApprovalPanel diz se a feature pode ser aprovada, num card logo depois do
// card Ações (F-0481): o delta da aprovação vencida (F-0318), a barra que o
// approve aceita e a pergunta ao juiz (F-0308/F-0381), os conselhos (F-0390) e
// os impedimentos. Sem nada disso, não há card.
function ApprovalPanel({
  id,
  specReview: recorded,
  running,
  state,
  staleApproval,
  approvalDelta,
  readiness = [],
  bar,
  judgeQuestion,
  advice = [],
}: {
  id: string
  specReview?: SpecReview
  running?: RunningCheck[]
  state: FeatureState
  staleApproval: boolean
  approvalDelta?: { approved: string; current: string }
  readiness?: ApproveImpediment[]
  bar?: string
  judgeQuestion?: string
  advice?: ApproveAdvice[]
}) {
  const { t } = useT()
  const instant = useInstant()
  // F-0821: with a critic reading, the page does not ask to run one.
  const reading = useRunning(running).some((r) => r.kind === 'spec_review' && !r.lost)
  const specReview = reading && recorded?.state === 'none' ? undefined : recorded
  const showReadiness = (state === 'candidate' || staleApproval) && (!!bar || readiness.length > 0 || !!specReview)
  if (!staleApproval && !showReadiness) return null
  const blocked = readiness.some((r) => r.hard)

  return (
    <section className="approval">
      <h2>{t.feature.approval}</h2>
      {/* F-0318 critério 9: o aviso da F-0262 vira o título do delta. */}
      {staleApproval && <ApprovalDiff delta={approvalDelta} />}
      {showReadiness && (
        <div className="approve-readiness">
          {bar && (
            <p className="approve-bar">
              {t.feature.approveBar} <code>{bar}</code>
            </p>
          )}
          {bar && judgeQuestion && (
            <p className="approve-bar">
              {t.feature.approveJudgeQuestion} <code>{judgeQuestion}</code>
            </p>
          )}
          {specReview && (
            <p className="approve-bar spec-review">
              {withCode(
                t.feature.specReview(
                  id,
                  specReview,
                  (specReview.at && instant(specReview.at, 'datetime')) || '',
                  t.feature.roastVerdict(specReview.verdict),
                ),
              )}
            </p>
          )}
          {bar && advice.length > 0 && (
            <div className="approve-advice">
              <p className="approve-readiness-title">{t.approve.advice.title}</p>
              <ul>
                {advice.map((a, i) => (
                  <li key={i}>
                    <strong>{t.approve.advice.label(a.code)}</strong>
                    <span className="muted"> — {a.message}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {readiness.length > 0 && (
            <>
              <p className="approve-readiness-title">
                {blocked ? t.feature.approveImpediments : t.feature.approvePending}
              </p>
              <ul>
                {readiness.map((r, i) => (
                  <li key={i} className={r.hard ? 'impediment-hard' : 'impediment-soft'}>
                    {t.feature.impediment(r.code, r.message)}
                  </li>
                ))}
              </ul>
              {/* Gabarito de consulta: só quem vai editar a linha precisa abrir. */}
              {readiness.some((r) => r.code === 'bar-missing' || r.code === 'bar-malformed') && (
                <details className="literal-forms">
                  <summary>{t.feature.barFormsIntro}</summary>
                  <pre className="bar-forms">{BAR_FORMS}</pre>
                </details>
              )}
              {readiness.some((r) => r.code === 'judge-question-missing' || r.code === 'judge-question-misplaced') && (
                <details className="literal-forms">
                  <summary>{t.feature.judgeFormsIntro}</summary>
                  <pre className="bar-forms">{JUDGE_FORMS}</pre>
                </details>
              )}
            </>
          )}
        </div>
      )}
    </section>
  )
}

function ActionsPanel({
  id,
  state,
  staleApproval,
  baselineMissing = false,
  readiness = [],
  notice = null,
  warnings = [],
  hold,
  holdNotice,
  turnNote,
  onDone,
  onRefresh,
}: {
  id: string
  state: FeatureState
  staleApproval: boolean
  baselineMissing?: boolean
  readiness?: ApproveImpediment[]
  notice?: string | null
  warnings?: string[]
  hold?: ReactNode // F-0810, F-0811: the hold control; its notice outlives it
  holdNotice?: ReactNode
  turnNote?: ReactNode // F-0831: why the approval is a person's
  onDone: (r: TransitionResult) => void
  onRefresh: () => void
}) {
  const { t } = useT()
  // F-0308: impedimento duro não se resolve clicando — o Aprovar fica
  // desabilitado e a lista diz o porquê, antes de qualquer tentativa.
  const blocked = readiness.some((r) => r.hard)
  const [refused, setRefused] = useState<TransitionAction | null>(null)
  const [openForm, setOpenForm] = useState<TransitionAction | null>(null)
  const [by, setBy] = useState('')
  const [reason, setReason] = useState('')
  // F-0713: a opção marcada e a falta já cobrada no Reverter de approved.
  const [pick, setPick] = useState<number | null>(null)
  const [tried, setTried] = useState(false)
  const [formError, setFormError] = useState<string | null>(null)
  const [busy, setBusy] = useState<TransitionAction | null>(null)
  // A form opened for another state (complete open when the card moved on)
  // closes with it. Reset during render, not in an effect (B-0128): a pending
  // effect would also run on mount and undo a click that lands before it.
  const [formState, setFormState] = useState(state)
  if (formState !== state) {
    setFormState(state)
    setOpenForm(null)
    setPick(null)
    setTried(false)
  }

  // F-0318: em approved, o approve é o Reaprovar (aprovação vencida) ou o
  // Gravar linha de base (aprovação anterior à versão aprovada, crit. 14).
  const actions = ACTIONS_BY_STATE[state].filter(
    (a) => !(state === 'approved' && a.action === 'approve' && !staleApproval && !baselineMissing),
  )
  // F-0498: the result of the last transition is said here, next to the
  // button that caused it, and announced.
  // The region stays mounted, empty, so a screen reader announces what
  // arrives in it.
  const status = (
    <div role="status" className="actions-status">
      {notice && <p className="notice">{notice}</p>}
      {warnings.map((w) => (
        <p key={w} className="notice notice-warning">
          {t.common.warning} <code>{w}</code>
        </p>
      ))}
    </div>
  )
  if (actions.length === 0) {
    return (
      <section className="actions">
        <h2>{t.feature.actions}</h2>
        <p className="muted">{t.feature.closed}</p>
        {status}
      </section>
    )
  }

  const submit = (action: TransitionAction, by?: string, reason?: string) => {
    setBusy(action)
    setFormError(null)
    // from guards the acts with a typed reason: the card may move meanwhile
    // (F-0617, F-0711). A bare click keeps the server's own answer (F-0506).
    void postTransition(id, transitionBody(action, by, reason, reason === undefined ? undefined : state)).then((res) => {
      setBusy(null)
      if (res.ok) {
        setOpenForm(null)
        setBy('')
        setReason('')
        setPick(null)
        setTried(false)
        setRefused(null)
        onDone(res.data)
      } else {
        setFormError(res.error)
        setRefused(action)
        // A refused final gate asks both clicks again.
        if (ACTIONS_BY_STATE[state].find((a) => a.action === action)?.form === 'confirm') setOpenForm(null)
        // Recusa do approve: recarrega para a lista de impedimentos falar no
        // lugar do texto cru do erro.
        if (action === 'approve') onRefresh()
      }
    })
  }

  const toggleForm = (action: TransitionAction) => {
    setFormError(null)
    setRefused(null)
    // F-0711: a reason typed for one action never arms another's confirm.
    setBy('')
    setReason('')
    setPick(null)
    setTried(false)
    setOpenForm((cur) => (cur === action ? null : action))
  }

  const spec = actions.find((a) => a.action === openForm)
  // F-0713: desfazer a aprovação tem as opções prontas do arraste ao Backlog.
  const readyReasons = state === 'approved' && spec?.action === 'revert' ? t.reasonField.approved : null
  // F-0495: the first action that moves the cycle forward is the page's one
  // primary control; going sideways or back (supersede, revert, reject) stays
  // in the outline style.
  const primary = actions.find((a) => FORWARD.has(a.action))?.action

  return (
    <section className="actions">
      <h2>{t.feature.actions}</h2>
      {turnNote}
      <div className="action-buttons">
        {actions.map((a) => (
          <button
            key={a.action}
            // While its confirmation is open, the confirm button is the one
            // filled control; the opener steps back to the outline.
            className={a.action === primary && openForm !== a.action ? 'queue-btn-primary' : undefined}
            disabled={
              busy !== null || (a.action === 'approve' && blocked) || (a.action === 'start' && staleApproval)
            }
            title={
              a.action === 'approve' && blocked
                ? t.feature.approveBlocked
                : a.action === 'start' && staleApproval
                  ? t.kanban.staleApprovalTitle
                  : state === 'approved' && a.action === 'approve' && baselineMissing
                    ? t.feature.recordBaselineTitle
                    : undefined
            }
            aria-expanded={a.form === 'none' ? undefined : openForm === a.action}
            aria-describedby={turnNote && a.action === 'approve' ? 'turn-note' : undefined}
            onClick={() =>
              a.form === 'none' ? submit(a.action) : toggleForm(a.action)
            }
          >
            {busy === a.action && a.form === 'none'
              ? t.feature.busyLabels[a.action]
              : state === 'approved' && a.action === 'approve'
                ? baselineMissing
                  ? t.feature.recordBaseline
                  : t.feature.reapprove
                : t.feature.actionLabels[a.action]}
          </button>
        ))}
      </div>
      {spec && spec.form === 'confirm' && (
        <div className="action-form">
          <button
            type="button"
            className="queue-btn-primary"
            disabled={busy !== null}
            onClick={() => submit(spec.action)}
          >
            {busy === spec.action
              ? t.feature.busyLabels[spec.action]
              : t.feature.confirmFinal[spec.action as 'complete' | 'accept']}
          </button>
          <button type="button" disabled={busy !== null} onClick={() => toggleForm(spec.action)}>
            {t.common.cancel}
          </button>
        </div>
      )}
      {spec && spec.form !== 'none' && spec.form !== 'confirm' && (
        <form
          key={spec.action} // each action's form mounts anew, so the focus lands in it
          className="action-form"
          onSubmit={(e) => {
            e.preventDefault()
            const ready = readyReasons && reasonOf(readyReasons, { pick, text: reason })
            if (ready?.missing) {
              setTried(true)
              return
            }
            submit(
              spec.action,
              spec.form === 'supersede' ? by : undefined,
              ready ? ready.reason : reason,
            )
          }}
        >
          {spec.form === 'supersede' && (
            <label>
              {t.feature.supersededByField}
              <input
                value={by}
                onChange={(e) => setBy(e.target.value)}
                placeholder="F-0002"
                autoFocus
              />
            </label>
          )}
          {/* F-0711: o único ato daqui sem volta diz isso antes da razão. */}
          {spec.action === 'reject' && (
            <p id="reject-note" className="action-note">
              {t.feature.rejectNote(state !== 'candidate')}
            </p>
          )}
          {readyReasons ? (
            <ReasonField
              options={readyReasons}
              value={{ pick, text: reason }}
              onChange={(v) => {
                setPick(v.pick)
                setReason(v.text)
              }}
              showMissing={tried}
              autoFocus
            />
          ) : (
            <label>
              {t.feature.reasonRequired}
              <textarea
                aria-describedby={spec.action === 'reject' ? 'reject-note' : undefined}
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                rows={3}
                autoFocus={spec.form !== 'supersede'}
              />
            </label>
          )}
          {/* Razão é obrigatória no backend (422); bloquear aqui evita a ida perdida.
              Com opções, o clique é que diz o que falta. */}
          <button
            type="submit"
            className={spec.action === 'reject' ? 'queue-btn-danger' : undefined}
            disabled={busy !== null || (!readyReasons && reason.trim() === '')}
          >
            {busy === spec.action
              ? t.feature.busyLabels[spec.action]
              : spec.action === 'reject'
                ? t.feature.confirmReject
                : t.feature.confirmAction(t.feature.actionLabels[spec.action])}
          </button>
          <button type="button" disabled={busy !== null} onClick={() => toggleForm(spec.action)}>
            {t.common.cancel}
          </button>
        </form>
      )}
      {formError && !(refused === 'approve' && blocked) && (
        <p className="form-error">{formError}</p>
      )}
      {hold}
      {status}
      {holdNotice}
    </section>
  )
}

// EpicPanel mostra a posição da feature na hierarquia de épicos: os filhos que a
// decompõem (com progresso) e um controle para definir/trocar/remover o épico
// (pai). A lista de pais elegíveis vem de /api/state sob demanda (ao editar).
function EpicPanel({
  feature,
  childFeatures,
  frozen,
  onChanged,
}: {
  feature: Feature
  childFeatures: Feature[]
  frozen: boolean
  onChanged: () => void
}) {
  const { t } = useT()
  const [editing, setEditing] = useState(false)
  const [features, setFeatures] = useState<Feature[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (editing && features === null) {
      fetchState()
        .then((s) => setFeatures(s.features))
        .catch(() => setFeatures([]))
    }
  }, [editing, features])

  const done = childFeatures.filter(
    (c) => c.state === 'implemented' || c.state === 'done',
  ).length
  const eligible = (features ?? []).filter(
    (f) =>
      f.id !== feature.id &&
      f.state !== 'superseded' &&
      f.state !== 'rejected',
  )

  const change = (parent: string) => {
    setBusy(true)
    setError(null)
    void setFeatureParent(feature.id, parent).then((res) => {
      setBusy(false)
      if (res.ok) {
        setEditing(false)
        onChanged()
      } else {
        setError(res.error)
      }
    })
  }

  return (
    <section className="epic">
      <h2>{t.feature.epic}</h2>

      {childFeatures.length > 0 ? (
        <div className="epic-children">
          <p className="epic-progress">
            {t.feature.childrenProgress(done, childFeatures.length)}
          </p>
          <ul>
            {childFeatures.map((c) => (
              <li key={c.id}>
                <a href={`#/f/${encodeURIComponent(c.id)}`}>{c.id}</a>{' '}
                <span className={`chip chip-${c.state}`}>
                  {t.state[c.state]}
                </span>{' '}
                {c.title}
              </li>
            ))}
          </ul>
        </div>
      ) : (
        !frozen && <p className="muted">{t.feature.noChildren}</p>
      )}

      {frozen ? null : editing ? (
        <div className="epic-edit">
          {features === null ? (
            <p className="muted">{t.common.loading}</p>
          ) : (
            <select
              disabled={busy}
              defaultValue={feature.parent ?? ''}
              onChange={(e) => change(e.target.value)}
            >
              <option value="">{t.feature.noEpicOption}</option>
              {eligible.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.id} — {f.title}
                </option>
              ))}
            </select>
          )}
          <button disabled={busy} onClick={() => setEditing(false)}>
            {t.common.cancel}
          </button>
          {error && <p className="form-error">{error}</p>}
        </div>
      ) : (
        <button onClick={() => setEditing(true)}>
          {feature.parent ? t.feature.changeEpic : t.feature.setEpic}
        </button>
      )}
    </section>
  )
}
