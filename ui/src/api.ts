// Tipos e chamadas da API local do cerne — espelham exatamente o JSON
// produzido por internal/server (Go).

export type FeatureState =
  | 'candidate'
  | 'approved'
  | 'in_development'
  | 'implemented'
  | 'done'
  | 'rejected'
  | 'superseded'

export type TransitionAction =
  | 'approve'
  | 'start'
  | 'complete'
  | 'accept'
  | 'reject'
  | 'supersede'
  | 'revert'

export type Feature = {
  id: string
  title: string
  module: string
  parent?: string // ID of the epic (parent feature) this one decomposes
  state: FeatureState
  superseded_by?: string
  reason?: string
  facets?: string[] // closed axis (D-0002): infra|code|data|process|auth
  components?: string[] // open, slugified subsystem/tool axis (D-0002)
  delivery_commit_url?: string // F-0179: resolved URL of the delivering commit
  delivery_mr_url?: string // F-0179: URL of the delivering MR/PR
  delivery_commit_urls?: string[] // F-0554: every delivering commit, in recording order; absent on a card recorded before the lists
  delivery_mr_urls?: string[] // F-0554: every delivering MR/PR, in recording order; idem
  accepted_via?: string // F-0488: "merge" when the human's merge of the PR was the acceptance; F-0515: "auto" when complete reached done by [gates] accept = "auto"; F-0516: "risk" when the risk gate accepted a low-risk delivery
  held_risk?: string[] // F-0521: the lines of what held the card at complete, as the CLI prints them
  accepted_risk?: string // F-0516: on accepted_via "risk", the three measurements in one line
  approved_via?: string // F-0515: "auto" when an agent approved under [gates] approve = "auto"; F-0567: "tracker" when the tracker approved; F-0789: "check" when an independent check did; F-0810: "review" when the spec review did
  hold?: { on: boolean; by?: string; at: string } // F-0810: absent says nothing
  approved_review?: string // F-0810: on approved_via "review", the file of the round that approved
  approved_status?: string // F-0567: the issue status that approved the card under [gates] approve = "tracker"
  accept_mode?: 'human' | 'auto' // F-0518: the owner's mark for the risk gate; absent = the gate decides
  // F-0449: the tracker issue a human published this card to; absent = never mirrored.
  mirror?: { tracker: string; kind: string; id: string; url: string; title?: string; summary?: string }
  capabilities?: string[] // F-0188: C- ids da taxonomia funcional
  owner?: string // F-0204: responsável (texto livre)
  origin?: 'human' | 'agent' // T-0005: quem pediu a demanda; ausente em cards antigos
  priority?: string // F-0204: p0..p3 (conjunto fechado)
  from_idea?: string // F-0312: a ideia (I-) de que a promoção a criou
  created_at: string
  updated_at: string
}

// Review is the last 'keep' of a note, runbook or decision (F-0578).
export type Review = { at: string; by: string; agent?: boolean; content_hash: string }

export type Decision = {
  id: string
  title: string
  state: string
  superseded_by?: string
  reason?: string
  facets?: string[] // closed axis (D-0002): infra|code|data|process|auth
  components?: string[] // open, slugified subsystem/tool axis (D-0002)
  review?: Review // F-0578
  created_at: string
  updated_at: string
}

export type Reference = {
  id: string
  title: string
  state: string
  url?: string // external source link
  external?: boolean // true for a registered external source
  informs?: string[] // F-/D- ids this source motivated
  facets?: string[] // closed axis (D-0002): infra|code|data|process|auth
  components?: string[] // open, slugified subsystem/tool axis (D-0002)
  created_at: string
  updated_at: string
}

export type Runbook = {
  id: string
  title: string
  state: string
  superseded_by?: string
  reason?: string
  facets?: string[] // closed axis (D-0002): infra|code|data|process|auth
  components?: string[] // open, slugified subsystem/tool axis (D-0002)
  review?: Review // F-0578
  created_at: string
  updated_at: string
}

export type Note = {
  id: string
  title: string
  state: string
  superseded_by?: string
  reason?: string
  // F-0767: on a base's note, where it came from; on a project's, the base's
  // note that now holds the rule.
  origin?: { backend: string; branch: string; id?: string }
  promoted_to?: { backend: string; branch: string; id?: string }
  informs?: string[] // F-/D- ids this knowledge informs
  facets?: string[] // closed axis (D-0002): infra|code|data|process|auth
  components?: string[] // open, slugified subsystem/tool axis (D-0002)
  forbid?: string[] // F-0550: words a glossary term replaces
  review?: Review // F-0578
  created_at: string
  updated_at: string
}

// Capability é um nó da taxonomia funcional do produto (F-0188): árvore
// própria (parent), com features penduradas via Feature.capabilities.
export type Capability = {
  id: string
  title: string
  parent?: string
  state: string // active | superseded
  reason?: string
  created_at: string
  updated_at: string
}

export type Project = {
  name: string
  modules: string[]
}

// HoldState (F-0810) is why a candidate waits: marked, or it never said either
// way. The server decides it; the screens only draw it.
export type HoldState = 'marked' | 'unsaid'

// HoldMark (F-0811) is what a marked card's mark says; until is YYYY-MM-DD.
export type HoldMark = { reason?: string; until?: string; by: string; for: 'person' | 'agent'; at: string }

// CardHandoff (F-0811) is the pending handoff a card waits for; queue (F-0827)
// says the card is approved and only waits its turn in it.
export type CardHandoff = { id: string; at: string; next?: string; queue?: boolean }

// RunningCheck (F-0821) is a bug check or a spec read announced and not
// answered, oldest first on a card; the screen counts its age.
export type RunningCheck = { kind: 'bug_check' | 'spec_review'; at: string }

export type StateResponse = {
  project: Project
  features: Feature[]
  decisions: Decision[]
  references: Reference[]
  runbooks: Runbook[]
  notes: Note[]
  // F-0572: how many times each note reached an agent and when it last did
  // (ausente em servidor antigo; uma nota nunca entregue não tem entrada).
  note_deliveries?: Record<string, { deliveries: number; last_delivery: string }>
  undelivered_notes?: string[]
  unreviewed_notes?: string[] // F-0622: active notes an agent wrote that no person kept
  // F-0767: by note id, the linked base an active note is marked for, and the
  // bases there are to promote to; only `cerne ui` acts on them.
  note_candidates?: Record<string, string>
  linked_bases?: string[]
  capabilities?: Capability[] // F-0188 (ausente em servidor antigo)
  // F-0195: marcadores [ESCLARECER] abertos por entidade viva, derivados dos
  // docs a cada request. Só entidades com pendência; ausente em servidor antigo.
  open_clarifications?: Record<string, number>
  // F-0202: W-itens ativos por entidade referenciada (--ref), para o badge de
  // colisão entre agentes. Ausente em servidor antigo.
  active_work?: Record<string, ActiveWorkItem[]>
  // F-0318: features aprovadas cuja spec difere da aprovada (aprovação
  // vencida), para o badge do card. Ausente em servidor antigo.
  stale_approvals?: string[]
  on_hold?: Record<string, HoldState> // F-0810 (ausente em servidor antigo)
  hold_marks?: Record<string, HoldMark> // F-0811 (ausente em servidor antigo)
  pending_handoffs?: Record<string, CardHandoff> // F-0811 (idem)
  running_checks?: Record<string, RunningCheck[]> // F-0821 (idem)
  person_turns?: Record<string, PersonTurn> // F-0831 (idem)
  gauntlet?: 'on' | 'off' // F-0364: 'off' = modo leve; ausente em servidor antigo
  // T-0011: first steps of a new project; empty after the first accept.
  first_steps?: { key: 'ask' | 'approve' | 'accept' | 'note' | 'reference'; done: boolean }[]
  // F-0529: project.knowledge mark; adds the fixed `cerne ask` line to the steps.
  knowledge?: boolean
  // F-0643: the backend folder when it is local with no remote; '' otherwise.
  local_backend?: string
  // F-0806: the queued writes the backend refused; absent with none.
  set_aside_writes?: QueuedWrite[]
}

export type QueuedWrite = {
  code: string
  kind?: 'worklog' | 'feedback' | 'skip' | 'feedback+skip'
  targets?: string[]
  text?: string
  helped?: string[]
  noise?: string[]
  // why a combined answer (feedback+skip) skips the learnings
  reason?: string
  set_aside?: string
}

export type FeatureDocs = {
  spec: string
  plan: string
  result: string
}

// docs_real diz, por doc, se há conteúdo real além do scaffold que o cerne
// escreve (frontmatter, títulos, comentários-guia). false ⇒ a UI mostra "Vazio"
// em vez de renderizar a orientação do template como se fosse conteúdo.
export type FeatureDocReal = {
  spec: boolean
  plan: boolean
  result: boolean
}

export type Artifact = {
  name: string
  path: string
}

// docs_updated traz a data (ISO) do último commit que tocou cada doc; null
// quando o documento ainda não tem histórico (nunca foi commitado).
export type FeatureDocTimes = {
  spec: string | null
  plan: string | null
  result: string | null
}

// docs_hash (F-0464): the sha256 of each doc as the backend stores it — the
// If-Match the vault editor sends back when it saves. Absent on an older server.
export type FeatureDocHashes = {
  spec: string
  plan: string
  result: string
}

// F-0202/F-0674: um W- ativo numa entidade; session (8 caracteres) e last_signal
// (RFC3339) só quando o W- gravou a sessão e esta máquina a viu.
export type ActiveWorkItem = {
  id: string
  actor: string
  session?: string
  last_signal?: string
  // B-0140: passagem pendente do W- (ninguém a tomou): o card espera um agente.
  handoff?: { id: string; at: string; next?: string }
  // B-0159: o card deste item não tem plano preenchido (está só na fila).
  no_plan?: boolean
}

// BaseRefs is the title and state of each linked-base id a document cites, by
// "base:ID" (F-0766); an id the local copy does not hold is absent.
export type BaseRefs = Record<string, { title: string; state?: string; in_force: boolean }>

export type FeatureDetail = {
  on_hold?: HoldState // F-0810: omitted when the card is not waiting
  hold_mark?: HoldMark // F-0811
  pending_handoff?: CardHandoff // F-0811
  running_checks?: RunningCheck[] // F-0821
  turn?: PersonTurn // F-0831: omitted when the card is not the person's turn
  base_refs?: BaseRefs
  feature: Feature
  active_work?: ActiveWorkItem[] // F-0674: os W- ativos deste card
  docs: FeatureDocs
  docs_real: FeatureDocReal
  level?: string // F-0812: nível do agente lido da spec (leve, padrão, avançado)
  plan_not_required?: boolean // F-0779: o start deste card não cobra plano
  docs_updated: FeatureDocTimes
  docs_hash?: FeatureDocHashes
  artifacts: Artifact[]
  informed_by: Reference[] // external sources that motivated this feature
  children: Feature[] // features that decompose this one (epic view)
  errata: string // correções aditivas (F-0163); "" quando não há
  // spec difere da versão aprovada (F-0262, por conteúdo desde a F-0318): a
  // aprovação venceu — o start fica bloqueado até reaprovar.
  spec_changed_after_approval: boolean
  // F-0318: o que a comparação leu, só quando vencida — corpo aprovado e corpo
  // atual já normalizados (sem frontmatter, CRLF, BOM nem espaço no fim); a
  // página diffa estes dois, nunca o docs.spec cru.
  approval_delta?: { approved: string; current: string; digest?: string }
  // F-0612: o cartão devolvido ao desenvolvimento (motivo e revisão da spec
  // entregue) e, de volta em Pronta, o delta da spec entre as duas entregas.
  sent_back?: { reason: string; rev?: number }
  delivery_delta?: { delivered: string; current: string; rev: number }
  // F-0318 crit. 14: aprovada antes da versão aprovada existir — nunca vence;
  // o approve grava a linha de base. Ausente em servidor antigo.
  approval_baseline_missing?: boolean
  // rodadas persistidas do roast adversarial da spec (F-0271/F-0277), mais
  // recente primeiro; o corpo de cada rodada é buscado sob demanda via
  // fetchArtifactText ao abrir o modal de leitura.
  roast_rounds: RoastRound[]
  // F-0308, só para candidatas e aprovações vencidas (o reaprovar, F-0318;
  // omitidos quando vazios): o que impede o approve e a linha da barra que o
  // approve aceita.
  approve_readiness?: ApproveImpediment[]
  // F-0785: whether a critic read this spec; absent where the line does not show.
  spec_review?: SpecReview
  // F-0802: onde o segundo voto deixou o bug candidato; ausente fora dos três casos.
  bug_vote?: 'second_vote' | 'reject' | 'person'
  bar?: string
  // F-0381: a pergunta ao juiz que o approve aceita junto da barra.
  judge_question?: string
  // F-0390: conselhos do approve --check (custo medido do Gauntlet, nível
  // leve com barra, padrão/avançado sem barra) — nunca impedem o approve.
  approve_advice?: ApproveAdvice[]
  // F-0375: as escritas gravadas dos documentos, da mais antiga à mais nova;
  // ausente em servidor antigo. Escrita anterior à F-0375 nunca aparece.
  writes?: DocWrite[]
  // F-0518: the risk gate's last decision on the card and the owner's answer;
  // absent when the gate never decided it.
  risk_decision?: RiskDecision
  dreamed?: DreamOrigin
}

// DreamOrigin (B-0171): the dreaming created the card; work is where its pass
// ran, absent when unknown.
export type DreamOrigin = { work?: string; work_title?: string }

// RiskAnswer (F-0518): the owner's answer that counts on a card.
export type RiskAnswer = {
  answer: 'should_have_asked' | 'not_needed'
  reason?: string
  at: string
  added_paths?: string[]
  added_facets?: string[]
}

// RiskDecision (F-0518): the risk gate's last decision on a card.
export type RiskDecision = {
  risk: 'low' | 'held'
  calibration?: boolean // held because the gate was calibrating
  calibrating?: boolean // the gate is still calibrating: the question is still open
  would?: 'low' | 'held' // in calibration, what the gate would have decided
  mode?: string
  files: string[]
  dirs: string[] // the folders the delivery touched, as globs
  facets: string[]
  at: string
  feedback?: RiskAnswer
}

// PersonTurn (F-0831): why a card waits for a person. The screen words the
// code; questions and why are an agent's text, shown as text.
export type PersonTurn = {
  case: 'approve' | 'answer'
  code:
    | 'question'
    | 'impact'
    | 'agent-origin'
    | 'many-requests'
    | 'verdicts-disagree'
    | 'ready'
    | 'tracker'
    | 'bug-disputed'
    | 'approval-undone'
  stale?: boolean
  questions?: string[]
  statuses?: string[] // tracker: the ones that approve the issue
  critic?: { reversible: CriticAnswer; structural: CriticAnswer; why?: string }
}

// CriticAnswer: '' when the round, a person's, does not answer the question.
export type CriticAnswer = 'yes' | 'no' | ''

// DocWrite (F-0375): uma escrita de spec, plano ou result — provedor e modelo
// (vazios para humano e desconhecido) e a origem do valor.
// F-0621: nota, runbook e decisão têm um corpo só (sem doc) e trazem a sessão.
export type DocWrite = {
  doc?: 'spec' | 'plan' | 'result'
  session?: string
  provider: string
  model: string
  effort?: string // F-0670: nível do esforço, só quando o transcript do Claude Code o deu
  source: 'transcript' | 'declared' | 'llm-config' | 'human' | 'unknown'
  at: string
}

// Impedimento ao approve (F-0308): duro = o núcleo recusa em qualquer
// superfície; não duro = só o CLI recusa (--force atravessa).
// O que só a revisão da spec cobra para aprovar (F-0810).
export type MissingCode = 'on-hold' | 'agent-origin' | 'many-requests' | 'verdicts-disagree' | 'changes-requested' | 'impact' | 'impact-unanswered' | 'incomplete-spec' | 'untagged' | 'capability-missing'

export type ApproveImpediment = {
  code: 'spec-missing' | 'bar-missing' | 'bar-malformed' | 'judge-question-missing' | 'judge-question-misplaced' | 'open-clarification' | 'level-missing' | 'spec-unreviewed' | MissingCode
  message: string
  hard: boolean
}

// Conselho do approve (F-0390): só informa, nunca recusa. A mensagem vem do
// servidor (em inglês, com os números medidos); o rótulo é da UI.
export type ApproveAdvice = {
  code: 'gauntlet-cost' | 'light-with-bar' | 'standard-without-bar' | 'clarify-without-options'
  message: string
}

// RoastRound (F-0277): uma rodada persistida do roast. `at` vem do carimbo do
// relatório (null num roast.md legado sem carimbo); `spec_changed` é calculado
// no servidor — a spec atual não é mais a que esta rodada julgou.
export type RoastRound = {
  name: string
  at: string | null
  spec_changed: boolean
  // F-0785: only an agent's round has one.
  verdict?: ReviewVerdict
}

// The review of a spec (F-0785): the latest round's date and verdict, and
// whether the spec still is the text it read.
export type ReviewVerdict = 'approve' | 'request-changes'
export type SpecReview = {
  state: 'none' | 'same' | 'changed' | 'unknown'
  at?: string
  verdict?: ReviewVerdict
  screen?: boolean
}

export type TransitionResult = {
  id: string
  from: FeatureState
  to: FeatureState
  // F-0318: approve numa aprovada — renovou a vencida ou gravou a linha de base.
  approval?: 'renewed' | 'baseline'
  // F-0449: avisos que não bloquearam a transição (o tracker do espelho falhou),
  // as mesmas linhas que o CLI imprime no stderr.
  warnings?: string[]
}

async function errorMessage(r: Response): Promise<string> {
  try {
    const body = (await r.json()) as { error?: string }
    if (body.error) return body.error
  } catch {
    // corpo não-JSON: cai no genérico abaixo
  }
  return `HTTP ${r.status}`
}

// ---- projeto ativo (case 0032) ----
// O painel serve N projetos sob /api/projects/{pid}/*. activePid é o projeto
// selecionado; o LiveProvider chama setApiProject antes de disparar os
// refetches, então toda chamada de dados abaixo usa base() com o pid corrente.
// graph/mindmap: settings graph.enabled (F-0315) e mindmap.enabled (F-0187/F-0314)
// efetivos do projeto; ausente (servidor antigo) = ligado.
export type ProjectInfo = { pid: string; name: string; graph?: boolean; mindmap?: boolean; features?: boolean; dream?: boolean; knowledge?: boolean }

let activePid = ''
export function setApiProject(pid: string): void {
  activePid = pid
}
export function getApiProject(): string {
  return activePid
}
function base(): string {
  return `/api/projects/${encodeURIComponent(activePid)}`
}

// PanelIdentity é a versão e a UI de um binário do cerne (F-0478); error diz
// por que o binário no disco não pôde ser lido, e changed que o arquivo no
// disco não é o que subiu o painel (um build local pode ter a mesma versão e UI).
export type PanelIdentity = { version: string; ui: string; error?: string; changed?: boolean }

// fetchProjects lista os projetos registrados (rota global, não escopada),
// com a identidade do binário que serve o painel e a do binário que o comando
// dele resolve hoje no disco (installed, F-0478; ausente num painel antigo).
export async function fetchProjects(): Promise<{
  projects: ProjectInfo[]
  default: string
  version?: string
  ui?: string
  installed?: PanelIdentity
}> {
  const r = await fetch('/api/projects')
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as {
    projects: ProjectInfo[]
    default: string
    version?: string
    ui?: string
    installed?: PanelIdentity
  }
}

// UpdateState é o GET /api/update (F-0480): a última release, se ela é mais
// nova que o binário instalado e se o painel pode trocá-lo por dentro; quando
// não pode, why e fix dizem por que e o comando a rodar. last é o fim da
// última troca (state: updated | up to date | not done).
export type UpdateOutcome = { state: string; detail?: string; fix?: string; restart_error?: string }
export type UpdateState = {
  current: string
  latest?: string
  newer: boolean
  swappable: boolean
  why?: string
  fix?: string
  running: boolean
  error?: string
  last?: UpdateOutcome
}

// fetchUpdate devolve null num painel que não confere versão (sem a rota).
export async function fetchUpdate(): Promise<UpdateState | null> {
  const r = await fetch('/api/update')
  if (r.status === 404) return null
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as UpdateState
}

// resolveQueued retries or discards a set aside write (F-0806).
export async function resolveQueued(code: string, action: 'retry' | 'drop'): Promise<{ already_written?: boolean }> {
  const r = await fetch(`${base()}/queue/${encodeURIComponent(code)}/${action}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return r.json()
}

// startUpdate pede a troca do binário (F-0480): 202 aceita; o andamento chega
// pelo evento SSE "update", e o fim pelo estado relido.
export async function startUpdate(): Promise<void> {
  const r = await fetch('/api/update', { method: 'POST' })
  if (!r.ok) throw new Error(await errorMessage(r))
}

// restartPanel pede ao painel que reinicie no binário do disco (F-0478):
// 202 aceito; 409/422 trazem o motivo.
export async function restartPanel(): Promise<void> {
  const r = await fetch('/api/restart', { method: 'POST' })
  if (!r.ok) throw new Error(await errorMessage(r))
}

// sameInstant answers with one request the callers that ask for the same address
// at once: the shell and the screen, as the page opens (F-0708). A call made any
// later is a new request, so nobody gets an answer older than their question.
const asked = new Map<string, Promise<unknown>>()
function sameInstant<T>(url: string, load: () => Promise<T>): Promise<T> {
  const running = asked.get(url)
  if (running) return running as Promise<T>
  const p = load()
  asked.set(url, p)
  setTimeout(() => asked.delete(url), 0)
  return p
}

export function fetchState(): Promise<StateResponse> {
  const url = `${base()}/state`
  return sameInstant(url, async () => {
    const r = await fetch(url)
    if (!r.ok) throw new Error(await errorMessage(r))
    return (await r.json()) as StateResponse
  })
}

// Métrica de redução do acervo (F-0127): acervo completo vs projeção
// corrente, por tipo e no total — espelho de materialize.Stats.
export type KindStats = {
  count: number
  bytes: number
  current_count: number
  current_bytes: number
}

export type Stats = {
  kinds: Record<string, KindStats>
  total_count: number
  current_count: number
  total_bytes: number
  current_bytes: number
  saved_bytes: number
  saved_pct: number
  total_tokens_est: number
  current_tokens_est: number
  saved_tokens_est: number
}

export async function fetchSavings(): Promise<Stats> {
  const r = await fetch(`${base()}/savings`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as Stats
}

// ---- uso dos agentes (F-0590): espelho de app.UsageReport e app.QueryRecord ----

export type QueryRecord = {
  ts: string
  cmd: 'search' | 'ask' | 'guide'
  channel: 'cli' | 'mcp' | 'ui'
  actor: 'agent' | 'human'
  query: string
  results: number
  top?: string[]
}
export type QueryCount = { query: string; count: number; last: string }
// UnreadCount (F-0602): uma busca que achou algo e não levou a leitura, com os
// ids que ela devolveu na última vez.
export type UnreadCount = QueryCount & { top: string[] }
// SynonymPair (F-0603): espelho de app.SynonymPair; command vazio quando a
// palavra sem resultado é curta demais para o glossário; queries são as buscas
// sem resultado de onde ele veio, como a lista sem resultado as mostra.
export type SynonymPair = { missed: string; found: string; count: number; last: string; read: string; command: string; queries: string[] }
export type UsageKind = 'note' | 'reference' | 'runbook' | 'decision' | 'research'
// Espelho de app.HookStats (F-0668): quanto texto cada hook do cerne pôs no
// prompt, por sessão. Bytes, nunca o texto.
export type HookStat = { name: string; sessions: number; median: number; max: number; total: number; no_session: number }
export type HookStats = {
  sessions: number
  median: number
  max: number
  total: number
  no_session: number
  hooks: HookStat[]
  parts: HookStat[]
  log_since: string | null
}
// F-0731: espelho de app.DreamReport e app.DreamResult. O que um evento antigo
// não tem vem como não medido, nunca 0.
export type DreamPass = {
  at: string
  type: string // sessions | notes
  version: string
  mode: string
  read: number
  received: number
  queued: number
  personal: number
  dropped: Record<string, number>
  accepted: number
  rejected: number
  open: number
  cost: { state: string; on?: string; reason?: string; model?: string; weighted: number; tokens: number; old_sum?: boolean }
}
export type DreamReport = {
  cost_old_sum?: boolean // F-0776: per_accepted adds an old-sum work
  models_without_weights?: string[]
  passes: DreamPass[]
  rates: { kind: string; accepted: number; rejected: number; open: number; rate: number | null }[]
  reasons: { n: number; kind: string; reason: string }[]
  per_accepted: number | null
  cost_left_out: number
}
export type DreamResult = {
  retired: number
  merged: number
  merged_into: number
  shortened: number
  errata: number
  new: number
  instructions: number
  chars_before: number
  chars_after: number
  unsized: number
  answered: boolean
  helped: number
  noise: number
  // as notas que mudaram de lugar (F-0732), e os cards antes e depois do aceite
  moved?: number
  moved_before_helped?: number
  moved_before_noise?: number
  moved_after_helped?: number
  moved_after_noise?: number
  moved_answered?: boolean
  // os runbooks criados (F-0734) e as execuções deles; ausente num servidor antigo
  runbooks?: number
  runs?: number
  runs_ok?: number
  runs_failed?: number
  // F-0735: as contradições que as passadas acharam e o que se fez com elas.
  conflicts?: number
  conflicts_resolved?: number
  conflicts_rejected?: number
  // F-0736
  checks?: number
  checks_done?: number
  retired_after_check?: number
}
// ModelAnswers is what one model answered to cerne ask in the period (F-0828);
// unmeasured answers reported no tokens, model '' is unknown.
export type ModelAnswers = { model: string; measured: number; unmeasured: number; input_tokens: number; output_tokens: number }

export type UsageReport = {
  answers?: ModelAnswers[] // absent on an older server
  dream?: DreamReport | null // nenhuma passada ainda (F-0731)
  days: number
  since: string
  knowledge: {
    created: Record<UsageKind, { agent: number; human: number }>
    superseded: number
    kept: number
    total: number
  }
  queries: {
    total: number
    no_result: number
    by_command: Record<string, number>
    by_channel: Record<string, number>
    by_actor: Record<string, number>
    top: QueryCount[]
    top_no_result: QueryCount[]
    log_since: string | null
    agent_last: string | null
    unread: number
    unread_outside: number
    top_unread: UnreadCount[]
    synonym_pairs: SynonymPair[]
    guide_no_section: QueryCount[]
    searches?: SearchOutcomes // F-0702; absent in an older cerne
  }
  notes: {
    top_delivered: { id: string; title: string; count: number; used?: number }[]
    undelivered: number
    // F-0692: when the use measure starts, and the period's totals from there; absent: not measured
    use_since?: string
    measured_deliveries?: number
    measured_used?: number
  }
  calls: CallStats
  hooks: HookStats
  skills: SkillStats
  tools: ToolStats
  call_times?: CallTimes // F-0805; an older cerne sends none
}

// Espelho de app.ToolStats (F-0684): as chamadas de ferramenta por agente no período.
export type ToolCount = { name: string; calls: number; failed: number }
export type AgentTools = {
  agent: string
  calls: number
  failed: number
  sessions: number
  tools: ToolCount[]
  other_tools: number
  other_calls: number
  other_failed: number
}
export type ToolStats = { agents: AgentTools[]; log_since: string | null }

// Espelho de app.SkillStats (F-0667): as skills listadas e chamadas no período.
// removed (F-0681): fora da listagem mais recente do período; ausente num cerne antigo.
export type SkillCount = { name: string; scope: string; id: string; sessions: number; calls: number; bytes: number; removed?: boolean }
export type SkillStats = {
  sessions: number
  skills: SkillCount[]
  unused: number
  unused_bytes: number
  log_since: string | null
  demote: boolean
}

// Espelho de app.CallStats (F-0591): o log de chamadas ao cerne no período.
export type CallClass = 'unknown-command' | 'unknown-flag' | 'bad-args' | 'human-gate' | 'gate-document' | 'findings' | 'duplicate' | 'conflict' | 'not-found' | 'stale-approval' | 'other'
export type CallError = { cmd: string; class: CallClass; word?: string; suggestion?: string; count: number; last: string }
export type AfterRefusal = { cmd: string; class: CallClass; next: string; count: number; last: string }
export type CallCount = { cmd: string; count: number }
export type CallSessions = {
  no_session: number
  repeated: CallError[]
  after_refusal: AfterRefusal[]
  sessions: number
  started_right: number
  other_starts: CallCount[]
}
// GuideMiss (F-0666): espelho de app.GuideMiss, uma pergunta ao guide seguida de
// uma falha de comando na mesma sessão; first vazio quando nenhuma seção voltou.
export type GuideMiss = { query: string; first: string; cmd: string; word?: string; class: CallClass; count: number; last: string }
// F-0702: an older cerne sends none of the three.
export type DayCalls = { day: string; calls: number; errors: number; measured: boolean }
export type CommandErrors = { cmd: string; count: number; last: string }
export type SearchOutcomes = { total: number; read: number; unread: number; no_result: number; no_session: number; pending: number }
export type CallStats = {
  daily?: DayCalls[]
  errors_by_command?: CommandErrors[]
  total: number
  by_command: Record<string, { agent: number; human: number }>
  by_actor: { agent: number; human: number }
  agent_errors: number
  agent_error_rate: number
  agent_findings: number
  top_agent_errors: CallError[]
  human_gate_hits: number
  human_gate: CallError[]
  log_since: string | null
  sessions: CallSessions
  guide_unhelpful: GuideMiss[]
}

// Espelho de app.CallTimes (F-0805): onde os agentes esperaram o cerne. Um
// tempo ausente é não medido, nunca zero.
export type CallRow = {
  name: string // '' num comando que o cerne não tem
  calls: number
  median_ms: number
  p90_ms: number
  sum_ms: number
  measured: number
  own_median_ms?: number
  git_ms?: number
  net_ms?: number
  lock_ms?: number
  index_ms?: number
  target: 'off' | 'ok' | 'few'
  judged?: number
  judged_own_ms?: number
  over?: number
  compare?: 'worse' | 'same' | 'few' // ausente num gancho
}
export type CallChange = {
  cmd: string
  before_version: string
  own_before_ms: number
  own_after_ms: number
  cpu_before_ms: number
  cpu_after_ms: number
  part: 'lock' | 'index' | 'other'
  part_before_ms: number
  part_after_ms: number
}
export type WeekWait = { week: string; wait_ms: number; cards: number; per_card_ms?: number; open?: boolean }
export type CallTimes = {
  version?: string
  commands: CallRow[]
  hooks: CallRow[]
  worse: CallChange[]
  no_effect: CallCount[]
  reads_in_a_row: number
  weeks: WeekWait[]
  unmeasured: number // chamadas de um cerne antigo: têm duração, não para onde ela foi
  log_since: string | null
  // F-0806: what the write queue did in the period; absent with nothing.
  queue?: { written: number; median_wait_ms: number; p90_wait_ms: number; retried: number; set_aside: number }
}

export async function fetchUsage(days: number): Promise<UsageReport> {
  const r = await fetch(`${base()}/usage?days=${days}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as UsageReport
}

export async function fetchRecentQueries(): Promise<QueryRecord[]> {
  const r = await fetch(`${base()}/usage/recent`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as QueryRecord[]
}

// Painel de desempenho do processo (F-0321) — espelho de stats.ProcessReport.
// Os vereditos são os literais da spec; a UI só os rotula.
export type ProcessVerdict = 'melhorou' | 'piorou' | 'inconclusivo'
export type ProcessGuard = 'ok' | 'melhorou' | 'piorou' | 'inconclusivo' | 'pending'

export type ProcessSide = {
  unattributed_old_sum?: boolean // unattributed median and coverage by the old weights (F-0776)
  from: string
  to: string
  cut_by?: string
  delivered: number
  excluded_no_cost: number
  excluded_epic: number
  excluded_no_gauntlet: number
  n: number
  median: number
  p25: number
  p75: number
  raw_median: { input: number; cache_creation: number; cache_read: number; output: number }
  unattributed_median: number
  coverage: number
  with_gauntlet: number
  returned_share: number
  escaped_share: number | null // null while the side's deliveries are under 28 days old
}

export type ProcessMarker = {
  id: string
  title: string
  at: string
  before: ProcessSide
  after: ProcessSide
  verdict: ProcessVerdict
  code:
    | 'small_sample'
    | 'window_cut'
    | 'within_noise'
    | 'cost'
    | 'quality_guard'
    | 'quality_worse_cost_flat'
    | 'quality_better_cost_flat'
    | 'cost_and_quality_worse'
  reason: string
  guarded: boolean
  old_sum?: boolean // both sides by the old weights (F-0776)
  cut_side?: 'before' | 'after'
  cost?: ProcessVerdict
  returned?: ProcessGuard
  escaped?: ProcessGuard
  cost_ratio_ci?: number[]
  returned_diff_ci?: number[]
  escaped_diff_ci?: number[]
}

// Retrabalho do ciclo por entrega (F-0690) — espelho de stats.ReworkReport.
export type ReworkCut = { key: string; n: number; median: number; share: number }
export type ReworkReport = {
  n: number
  excluded_no_cycle: number
  weeks: { week: string; start: string; n: number; median: number; share: number }[]
  levels: ReworkCut[]
  facets: ReworkCut[]
  top_weeks: number
  top: { id: string; total: number; amendments: Record<string, number>; reverts: number; renewed: number }[]
}

// F-0776: os pesos aplicados a um modelo; old = sem preço no catálogo, os pesos antigos.
export type ModelWeights = {
  model: string
  input: number
  cache_creation: number
  cache_creation_1h?: number
  cache_read: number
  output: number
  old?: boolean
}

export type ProcessReport = {
  model_weights?: ModelWeights[] | null // absent from an older server (F-0776)
  old_sum?: boolean // the weekly series is by the old weights
  reason?: string
  rework: ReworkReport
  weeks: { week: string; start: string; median: number; n: number; delivered: number }[]
  markers: ProcessMarker[]
  excluded_no_cost: number
  excluded_epic: number
  excluded_no_gauntlet: number
  min_sample: number
  guard_level: number
}

export async function fetchProcessPerf(): Promise<ProcessReport> {
  const r = await fetch(`${base()}/process-perf`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as ProcessReport
}

// Área Custos (F-0391) — espelho de app.CostsReport / app.CostDetail. Os
// números vêm das âncoras `## Custo`; a tela só filtra pelo servidor e desenha.
export type CostCounters = { input: number; cache_creation: number; cache_read: number; output: number }

// O tempo ativo do agente (F-0528), em segundos, da âncora; null: sem medida.
export type CostTiming = {
  active_seconds: number
  wall_seconds: number
  human_wait_seconds: number
  by_phase: Record<string, number>
  by_activity: Record<string, number>
  sidechain_time?: { active_seconds: number; by_activity: Record<string, number> }
}

// As chamadas de ferramenta da âncora (F-0685): papel → ferramenta → medida, e os
// subagentes por tipo. Ausente: sem medida, nunca zero.
export type CostToolStat = { calls: number; failed?: number; bytes?: number; images?: number }
export type CostToolUse = {
  by_role: Record<string, Record<string, CostToolStat>>
  subagents?: Record<string, { count: number; calls: number }>
}

// O atrito da sessão da âncora (F-0687): mensagens digitadas, interrupções, compactações
// e leituras. Ausente: sem medida, nunca zero. Os caminhos são relativos ao projeto.
export type CostFriction = {
  prompts: number
  interrupts: number
  compactions: number
  reads: number
  distinct_files: number
  rereads: number
  top_rereads?: { path: string; count: number }[]
}

// O atrito que o próprio cerne causou no card (F-0689): comandos que falharam e bytes de
// texto injetado pelos hooks, dos registros da máquina que carimbou. Ausente: sem medida,
// nunca zero. Só nomes, classes, contagens e tamanhos.
export type CostCerneUse = {
  calls: number
  failed: number
  failed_by_class?: Record<string, number>
  failed_by_command?: Record<string, number>
  hook_bytes?: Record<string, number>
  notes_delivered?: number // F-0692: absent is not measured
  notes_used?: number
  source: string
  sessions_without_log: number
  // F-0781: every command the card ran and what the measured calls took and
  // wrote; a command or total without ms is not measured, never zero.
  by_command?: Record<string, { calls: number; ms?: number; bytes?: number }>
  total?: { ms: number; bytes: number }
  unmeasured?: number
}

export type CostFeature = {
  id: string
  title: string
  level: string // leve | padrão | avançado; '' sem linha de nível
  state: FeatureState
  completed_at?: string // omitted with no feature.completed
  weighted: number
  tokens: CostCounters
  by_role: Record<string, CostCounters> | null
  by_model: Record<string, CostCounters> | null
  weighted_by_role: Record<string, number>
  weighted_by_model: Record<string, number>
  by_effort: Record<string, CostCounters> | null // medido nos transcripts (B-0024); vazio em âncoras antigas
  weighted_by_effort: Record<string, number>
  old_total?: boolean // the total, and everything under it, is by the old weights (F-0776)
  weighted_flat: number // the card by the old weights, for a comparison with one in them
  old_sum?: ('roles' | 'efforts' | 'unattributed')[] // parts by the old weights (F-0776)
  gauntlet_share: number | null // null sem divisão por papel
  has_gauntlet: boolean
  rounds: number
  defeats: number
  efforts: string[] // medidos, o mais pesado primeiro; sem medida, o declarado no result
  model_efforts: Record<string, string[]> | null // medido: modelo → os esforços em que rodou
  effort_source: 'measured' | 'declared' | 'unknown'
  vendors: string[]
  time: CostTiming | null
  cache_rate?: number | null // F-0686: cache_read over all input; null with no input; absent on an older server
  interventions?: number | null // typed messages + interruptions (F-0687); null: not measured; absent on an older server
  // F-0688: the critic's findings summed over the passes; null with no event (no record, never 0); absent on an older server
  critic?: { passes: number; majors: number; fixed: number; refuted: number; limits: number } | null
}

export type CostOption = { value: string; n: number }

export type CriticCut = { value: string; n: number; majors: number; median: number }

// F-0829: um papel, modelo e esforço que trabalhou num card; model '' = não medido.
export type CostCombo = { role: string; model: string; effort: string; weighted: number; share: number }

export type RolePart = { with: number; of: number }

// Os cards em que um modelo e esforço fez o papel; model e effort '' = misto.
export type RoleGroup = {
  model: string
  effort: string
  n: number
  small: boolean
  median: number
  sum: number
  time: { median: number; n: number } | null
  rework: RolePart | null
  critic: RolePart | null
  judge: RolePart | null
  cards: { id: string; title: string; weighted: number; agent_seconds: number | null; rework: number | null; pairs: CostCombo[] }[]
}

export type RoleComparison = {
  level: string // '' sem card medido
  entered: number
  excluded: { no_level: number; other_level: number; no_split: number; no_role: number }
  comparable: boolean
  groups: RoleGroup[]
}

export type CostsReport = {
  since: string
  until: string
  model_weights?: ModelWeights[] // F-0776; absent from an older server
  old_sum?: boolean // every total is by the old weights (F-0776)
  roles_old_sum?: boolean // every role part is by the old weights
  mean: number
  median: number
  features: CostFeature[]
  weeks: { week: string; start: string; median: number; mean: number; n: number }[]
  roles: Record<string, number>
  markers: ProcessMarker[]
  min_sample: number
  guard_level: number
  coverage: {
    delivered: number
    stamped: number
    epics: number
    level: number
    model: number
    effort: number
    vendor: number
    roles: number
    matched: number
  }
  options: { levels: CostOption[]; models: CostOption[]; vendors: CostOption[]; efforts: CostOption[] }
  // F-0685: as ferramentas mais chamadas dos cards do filtro; ausente num servidor mais antigo.
  tools?: { measured: number; not_measured: number; top: { name: string; calls: number; failed: number; bytes: number; images: number }[] }
  cache_rate_median?: number | null // F-0686: mediana das taxas dos cards do filtro que têm taxa
  // F-0688: mediana de graves por nível e por componente, só dos cards com registro; "unknown" = sem nível / sem componente
  critic_by_level?: CriticCut[]
  critic_by_component?: CriticCut[]
  // F-0703: the period's deliveries with no stamped cost; absent on an older server
  unstamped?: { id: string; title: string }[]
  role_models?: Record<string, RoleComparison> // F-0829; absent on an older server
  flow?: { cards: number; weighted: number; rows: CostFlowRow[] } // F-0836; absent on an older server
}

// CostFlowRow is what one model cost in one role on the cards of one level
// ("" with none), the costliest row first (F-0836).
export type CostFlowRow = { model: string; role: string; level: string; weighted: number; cards: number }

export type CostDetail = CostFeature & {
  // F-0705: the unattributed tokens, weighted; absent from an older server.
  weighted_unattributed?: number
  model_weights?: ModelWeights[] // F-0776; absent from an older server
  weighted_by_type?: CostCounters // F-0776; absent from an older server
  combos?: CostCombo[] // F-0829; absent from an older server
  report: {
    source?: string
    counters: CostCounters
    sidechain: CostCounters
    messages: number
    sessions: number
    first?: string
    last?: string
    unattributed: CostCounters
    tools?: CostToolUse
    friction?: CostFriction
    cerne?: CostCerneUse
  }
  round_list: { n: number; outcome: '' | 'win' | 'loss' | 'tie' }[] | null
  write_providers: string[] // who drafted the documents (F-0375), never a vendor of the cost
  cache_rate_by_model?: Record<string, number | null> // F-0686
  cache_rate_by_role?: Record<string, number | null>
  // F-0688: cada passada com os textos de cada disposição
  // F-0691: o retrabalho do ciclo; null = sem medida (sem feature.created)
  rework?: { amendments: Record<string, number>; reverts: number; renewed: number; total: number } | null
  critic_passes?: { n: number; majors: number; fixed: string[] | null; refuted: string[] | null; limits: string[] | null }[]
}

// fetchCosts recebe a query já montada (since, until e os filtros).
export async function fetchCosts(query: string): Promise<CostsReport> {
  const r = await fetch(`${base()}/costs${query ? `?${query}` : ''}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as CostsReport
}

// WorkCostsReport: a aba Trabalhos (F-0614) — os W- fechados no período com o custo gravado.
export type WorkCostRow = {
  id: string
  title: string
  actor: string
  started_at: string
  ended_at: string
  state: string // done | abandoned
  refs: string[]
  active_seconds: number | null
  weighted: number
  tokens: number
  unmeasured?: string
  weighted_by_model?: Record<string, number> | null // absent from an older server (F-0706)
  old_sum?: boolean // no split by model: the stored number, by the old weights (F-0776)
  // F-0731: os tipos de passada de dreaming que o trabalho carregou ("notes",
  // "sessions" ou os dois com vírgula); uma passada no modo de API vem sem id.
  dream?: string
  dream_shared?: boolean // o trabalho já estava aberto: não é só dreaming
  model?: string // passada no modo de API
}
export type WorkCostsReport = {
  since: string
  until: string
  works: WorkCostRow[]
  weighted: number
  tokens: number
  active_seconds: number
  closed: number
  measured: number
  models?: string[] // the project's, by first use; absent from an older server (F-0706)
  old_sum?: number // how many works have no split by model; with one, every number is in the old sum (F-0776)
  model_weights?: ModelWeights[] // F-0776
}

export async function fetchWorkCosts(query: string): Promise<WorkCostsReport> {
  const r = await fetch(`${base()}/costs/work${query ? `?${query}` : ''}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as WorkCostsReport
}

export async function fetchCostDetail(id: string): Promise<CostDetail> {
  const r = await fetch(`${base()}/costs/${encodeURIComponent(id)}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as CostDetail
}

// Experiências (F-0697): o que aconteceu em cada card entregue, lido do índice.
// Um número que o backend não mediu vem null, nunca 0.
export type ExperienceItem = {
  id: string
  title: string
  level?: string
  state: string
  components: string[]
  completed_at: string
  rework: number | null
  critic_majors: number | null
  rounds_lost: number | null
  last_loss?: string
}
// LessonsPage é a página de lições de um componente em vigor (F-0752).
export type LessonsPage = { component: string; text: string; written_at: string; cards: number }
export type ExperiencesReport = { items: ExperienceItem[]; total: number; lessons?: LessonsPage } // lessons: a do componente filtrado
export type ExperienceDetail = ExperienceItem & { text: string }

export async function fetchExperiences(q: string, component: string): Promise<ExperiencesReport> {
  const p = new URLSearchParams()
  if (q) p.set('q', q)
  if (component) p.set('component', component)
  const r = await fetch(`${base()}/experiences${p.size ? `?${p}` : ''}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as ExperiencesReport
}

export async function fetchExperience(id: string): Promise<ExperienceDetail> {
  const r = await fetch(`${base()}/experiences/${encodeURIComponent(id)}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as ExperienceDetail
}

// Atividade de agentes (F-0130): work-in-progress compartilhado no backend.
export type WorkState = 'active' | 'done' | 'abandoned'

export type Work = {
  id: string
  title: string
  goal?: string // what the person gets when it is done (F-0835)
  state: WorkState
  actor: string
  refs?: string[]
  note?: string
  created_at: string
  updated_at: string
}

// WorkActivity is where one active work stands (F-0835): the cards it drives
// (an epic gives way to its children), the newest sign of life on the server's
// machine, the last journal entry and the handoff someone may take.
export type WorkActivity = {
  cards: { id: string; title: string; state: FeatureState }[]
  last_signal?: string
  working: boolean
  last_entry?: { utc: string; text: string }
  handoff?: string
}

// activity is by work id, active works only; null from a server before it.
export type WorkReport = { works: Work[]; activity: Record<string, WorkActivity> | null }

export async function fetchWorkReport(): Promise<WorkReport> {
  const r = await fetch(`${base()}/work`)
  if (!r.ok) throw new Error(await errorMessage(r))
  const { works, activity } = (await r.json()) as Partial<WorkReport>
  return { works: works ?? [], activity: activity ?? null }
}

export async function fetchWork(): Promise<Work[]> {
  return (await fetchWorkReport()).works
}

// Passagens de bastão (F-0386): os HO- da F-0368, somente leitura. A lista já
// vem ordenada pelo servidor — pendentes primeiro (a mais antiga primeiro),
// depois as fechadas pelo momento do fechamento (a mais recente primeiro) — e
// cada linha traz o brief, como o detalhe (F-0421).
export type HandoffState = 'pending' | 'taken' | 'superseded' | 'cancelled'

export type Handoff = {
  id: string
  state: HandoffState
  from_work: string
  from_work_title: string
  refs?: string[]
  actor: string
  next: string
  contingencies?: string[]
  superseded_by?: string
  taken_by?: string
  taken_work?: string
  taken_note?: string
  taken_at?: string
  cancel_reason?: string
  brief: string
  created_at: string
  updated_at: string
  // Only on GET /api/handoffs/{id} (F-0679): the handoff's events in log order
  // and the content each amend replaced (revision N is revisions[N-1]).
  history?: HandoffEvent[]
  revisions?: string[]
}

export type HandoffEvent = {
  at: string
  type: string
  actor: string
  payload?: Record<string, string>
}

export async function fetchHandoffs(): Promise<Handoff[]> {
  const r = await fetch(`${base()}/handoffs`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as Handoff[] | null) ?? []
}

export async function fetchHandoff(id: string): Promise<Handoff> {
  const r = await fetch(`${base()}/handoffs/${encodeURIComponent(id)}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as Handoff
}

// Aba Espelho (F-0465): somente leitura. A conferência só lista as issues abertas
// em cada tracker; os commits vêm do git local do projeto.
export type MirrorIssue = { id: string; url: string }

export type MirrorCard = {
  id: string
  title: string
  state: FeatureState
  tracker: string
  ref: MirrorIssue
}

export type MirrorIdea = {
  id: string
  title: string
  state: Idea['state']
  tracker: string
  issueId: string
  url: string
}

export type MirrorTrackerRun = { name: string; synced: number; imported: number; errors: string[] }

export type MirrorOverview = {
  enabled: boolean
  trackers: { name: string; kind: string; url: string }[]
  cards: MirrorCard[]
  ideas: MirrorIdea[]
  lastSync: { at: string; trackers: MirrorTrackerRun[] } | null
}

export type MirrorReason =
  | 'tracker-failed'
  | 'tracker-unknown'
  | 'list-capped'
  | 'open-but-card-closed'
  | 'closed-but-card-open'

export type MirrorCheck = {
  id: string
  status: 'ok' | 'drift' | 'unchecked'
  reason?: MirrorReason
  detail?: string
}

export type MirrorCheckOutcome =
  | { kind: 'ok'; results: MirrorCheck[] }
  | { kind: 'off' }
  | { kind: 'error'; message: string }

export type MirrorCommits = {
  repo: boolean
  commits: { sha: string; subject: string; url?: string }[]
}

export async function fetchMirror(): Promise<MirrorOverview> {
  const r = await fetch(`${base()}/mirror`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as MirrorOverview
}

// postMirrorCheck never throws: 409 is the mirror being off, anything else a message.
export async function postMirrorCheck(): Promise<MirrorCheckOutcome> {
  try {
    const r = await fetch(`${base()}/mirror/check`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
    })
    if (r.status === 409) return { kind: 'off' }
    if (!r.ok) return { kind: 'error', message: await errorMessage(r) }
    return { kind: 'ok', results: ((await r.json()) as { results: MirrorCheck[] | null }).results ?? [] }
  } catch (e) {
    return { kind: 'error', message: e instanceof Error ? e.message : String(e) }
  }
}

// F-0487: the Sync button of the ideas screen. Never throws: 409 is the mirror
// being off or another sync running, told apart by the body's reason.
export type MirrorSyncOutcome =
  | { kind: 'ok'; ideas: string[] }
  | { kind: 'off' }
  | { kind: 'busy' }
  | { kind: 'error'; message: string }

export async function postMirrorSync(): Promise<MirrorSyncOutcome> {
  try {
    const r = await fetch(`${base()}/mirror/sync`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
    })
    if (r.status === 409) {
      const b = (await r.json().catch(() => ({}))) as { reason?: string }
      return b.reason === 'running' ? { kind: 'busy' } : { kind: 'off' }
    }
    if (!r.ok) return { kind: 'error', message: await errorMessage(r) }
    return { kind: 'ok', ideas: ((await r.json()) as { ideas: string[] | null }).ideas ?? [] }
  } catch (e) {
    return { kind: 'error', message: e instanceof Error ? e.message : String(e) }
  }
}

export async function fetchMirrorCommits(id: string): Promise<MirrorCommits> {
  const r = await fetch(`${base()}/mirror/commits/${encodeURIComponent(id)}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as MirrorCommits
}

// fetchVersion devolve a versão do binário que está servindo a UI (F-0129).
export async function fetchVersion(): Promise<string> {
  const r = await fetch(`${base()}/version`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { version: string }).version
}

export async function fetchFeature(id: string): Promise<FeatureDetail> {
  const r = await fetch(`${base()}/features/${encodeURIComponent(id)}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as FeatureDetail
}

// artifactUrl é o endereço do arquivo bruto de um artefato (download direto).
export function artifactUrl(featureId: string, name: string): string {
  return `${base()}/artifacts/${encodeURIComponent(featureId)}/${encodeURIComponent(name)}`
}

// assetUrl is the address of a project image (content/assets, F-0760).
export function assetUrl(name: string): string {
  return `${base()}/assets/${encodeURIComponent(name)}`
}

// uploadAsset stores a pasted or dropped image and returns its stored name.
export async function uploadAsset(file: File): Promise<string> {
  const r = await fetch(`${base()}/assets?name=${encodeURIComponent(file.name)}`, { method: 'POST', body: file })
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { name: string }).name
}

// fetchArtifactText devolve o conteúdo bruto (texto) de um artefato .mmd.
export async function fetchArtifactText(
  featureId: string,
  name: string,
): Promise<string> {
  const r = await fetch(artifactUrl(featureId, name))
  if (!r.ok) throw new Error(await errorMessage(r))
  return await r.text()
}

export type SaveOutcome = { ok: true } | { ok: false; error: string }

// GenerateDiagramResult: no sucesso traz o Mermaid gerado (a UI o abre renderizado); generated=false sinaliza modo delegação
// (sem provider para gerar) — a UI orienta a trocar o modo de IA.
export type GenerateDiagramResult =
  | { ok: false; error: string }
  | { ok: true; generated: false }
  | { ok: true; generated: true; name: string; mermaid: string }

// RoastResult (F-0271): sucesso traz o relatório markdown persistido (partial
// marca rodada com crítico falho); generated=false sinaliza modo delegação.
export type RoastResult =
  | { ok: false; error: string }
  | { ok: true; generated: false }
  | { ok: true; generated: true; partial: boolean; report: string }

// roastSpec dispara o roast adversarial da spec: 3 personas de contexto
// fresco em paralelo no servidor; o relatório é persistido junto à candidata.
export async function roastSpec(featureId: string): Promise<RoastResult> {
  return runRoast(featureId)
}

async function runRoast(featureId: string): Promise<RoastResult> {
  const r = await fetch(
    `${base()}/features/${encodeURIComponent(featureId)}/roast`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ doc: 'spec' }),
    },
  )
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  const data = (await r.json()) as {
    generated: boolean
    needs_provider?: boolean
    partial?: boolean
    report?: string
  }
  if (!data.generated) return { ok: true, generated: false }
  return { ok: true, generated: true, partial: !!data.partial, report: data.report ?? '' }
}

// generateDiagram pede à IA um diagrama de sequência (Mermaid) para a feature.
// O servidor salva o <name>.mmd (commit+push) e devolve o texto; em delegação
// devolve generated=false (nunca inventa um diagrama).
export async function generateDiagram(
  featureId: string,
  name?: string,
): Promise<GenerateDiagramResult> {
  const r = await fetch(
    `${base()}/features/${encodeURIComponent(featureId)}/diagram`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(name ? { name } : {}),
    },
  )
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  const data = (await r.json()) as {
    generated: boolean
    needs_provider?: boolean
    name?: string
    mermaid?: string
  }
  if (data.generated && data.name && data.mermaid) {
    return { ok: true, generated: true, name: data.name, mermaid: data.mermaid }
  }
  return { ok: true, generated: false }
}

export type TransitionOutcome =
  | { ok: true; data: TransitionResult }
  | { ok: false; error: string }

// transitionBody monta o corpo do POST de transição; a página da feature e o
// kanban (F-0388) passam por aqui para que os dois pedidos nunca divirjam.
// from (F-0617) is the state the person saw: the server refuses with 409 when
// the card moved since, instead of walking it back from somewhere else.
export function transitionBody(action: TransitionAction, by?: string, reason?: string, from?: FeatureState) {
  return { action, by, reason, from }
}

export async function postTransition(
  id: string,
  body: { action: TransitionAction; by?: string; reason?: string; from?: FeatureState; seen_spec?: string },
): Promise<TransitionOutcome> {
  const r = await fetch(`${base()}/features/${encodeURIComponent(id)}/transition`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true, data: (await r.json()) as TransitionResult }
}

// ---- páginas de leitura (case 0011) ----

export type DecisionDetail = {
  decision: Decision
  doc: string
  content_hash?: string // sha256 of doc (F-0464): the If-Match of a save; absent on an older server
  informed_by: Reference[]
  errata: string // correções aditivas (F-0163); "" quando não há
  writes?: DocWrite[] // F-0621: quem escreveu; ausente em servidor antigo
  enforced_by?: Enforcement[] // F-0754
  base_refs?: BaseRefs // F-0766
}
// Enforcement mirrors app.Enforcement (F-0754): a check in the code that
// confirms the rule. state and check are absent on a decision.
export type Enforcement = {
  file: string
  line: number
  ci?: boolean
  state?: 'unchecked' | 'checked' | 'passed' | 'changed'
  check?: {
    at: string
    by: string
    model?: string
    mark_author: 'other' | 'unknown'
    attempts: { tried: string; command: string; output: string; caught: boolean; bypass?: string; rare?: string }[]
  }
}
export type ReferenceDetail = { reference: Reference; doc: string; base_refs?: BaseRefs }
export type RunbookDetail = { runbook: Runbook; doc: string; content_hash?: string; errata: string; writes?: DocWrite[]; base_refs?: BaseRefs }
export type NoteDelivery = { ts: string; channel: string; target: string }
export type NoteDetail = {
  note: Note
  promoted_base?: string // F-0767: today's name of the base of note.promoted_to
  doc: string
  content_hash?: string
  errata: string
  by_channel?: Record<string, number> // F-0577
  recent_deliveries?: NoteDelivery[]
  writes?: DocWrite[] // F-0621
  unreviewed?: boolean // F-0622
  enforced_by?: Enforcement[] // F-0754
  base_refs?: BaseRefs // F-0766
}

export async function fetchDecision(id: string): Promise<DecisionDetail> {
  const r = await fetch(`${base()}/decisions/${encodeURIComponent(id)}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as DecisionDetail
}

export async function fetchReference(id: string): Promise<ReferenceDetail> {
  const r = await fetch(`${base()}/references/${encodeURIComponent(id)}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as ReferenceDetail
}

// --- Research (F-0549): mirrors store.Research and internal/server/research.go ---

export type ResearchLink = { id: string; relation: 'confirms' | 'complements' | 'contradicts' }

export type Research = {
  id: string
  title: string // the question
  follows?: ResearchLink[]
  informs?: string[]
  facets?: string[]
  components?: string[]
  created_at: string
  created_by?: string
}

export type ResearchItem = Research & { sources: number; followed_by: ResearchLink[] }

export type ResearchDetail = {
  research: Research
  doc: string
  errata?: string // F-0751; ausente em servidor antigo
  sources: Reference[]
  followed_by: ResearchLink[]
  writes?: DocWrite[] // F-0670: quem fez a pesquisa; ausente em servidor antigo
  base_refs?: BaseRefs // F-0766
}

export async function fetchResearchList(): Promise<ResearchItem[]> {
  const r = await fetch(`${base()}/research`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { research: ResearchItem[] }).research
}

export async function fetchResearch(id: string): Promise<ResearchDetail> {
  const r = await fetch(`${base()}/research/${encodeURIComponent(id)}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as ResearchDetail
}

export async function fetchRunbook(id: string): Promise<RunbookDetail> {
  const r = await fetch(`${base()}/runbooks/${encodeURIComponent(id)}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as RunbookDetail
}

export async function fetchNote(id: string): Promise<NoteDetail> {
  const r = await fetch(`${base()}/notes/${encodeURIComponent(id)}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as NoteDetail
}

// ApprovalOutcome (F-0556): where an answer left the approval of an approved
// feature's spec — absent for any other answer.
export type ApprovalOutcome = 'kept' | 'stale'

export type AnswerOutcome = { ok: true; approval?: ApprovalOutcome } | { ok: false; error: string }

// answerClarification resolve UM marcador aberto pelo endpoint genérico
// (F-0193) — o mesmo core do `cerne clarify answer`. O offset dos spans no
// browser é em code units UTF-16; o endpoint ancora em BYTES do arquivo, então
// a conversão acontece aqui, sobre o prefixo do conteúdo servido (que é o
// arquivo cru do backend).
// correctClarification anexa a resposta corrigida à trilha do marcador JÁ
// RESOLVIDO ancorado em (doc, offset, raw) — F-0197, a rota irmã da resposta.
export async function correctClarification(
  id: string,
  docPath: string,
  content: string,
  raw: string,
  offset: number,
  answer: string,
): Promise<AnswerOutcome> {
  const byteOffset = new TextEncoder().encode(content.slice(0, offset)).length
  const r = await fetch(`${base()}/clarify/${encodeURIComponent(id)}/correct`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ doc: docPath, offset: byteOffset, raw, answer }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return answered(r)
}

export async function answerClarification(
  id: string,
  docPath: string,
  content: string,
  raw: string,
  offset: number,
  answer: string,
): Promise<AnswerOutcome> {
  const byteOffset = new TextEncoder().encode(content.slice(0, offset)).length
  const r = await fetch(`${base()}/clarify/${encodeURIComponent(id)}/answer`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ doc: docPath, offset: byteOffset, raw, answer }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return answered(r)
}

// answered reads the approval outcome off a 200 answer; a body that is not
// JSON (an old server) is an answer with no outcome.
async function answered(r: Response): Promise<AnswerOutcome> {
  const body = (await r.json().catch(() => ({}))) as { approval?: ApprovalOutcome }
  return body.approval ? { ok: true, approval: body.approval } : { ok: true }
}

// SearchHit espelha o DTO snake_case de internal/server (projeção de index.Result).
export type SearchHit = {
  entity_id: string
  kind: string // feature | decision | reference
  doc: string // spec | plan | result | doc | ""
  state: string
  title: string
  snippet: string
  superseded_by?: string
}

// SearchSwap espelha app.Swap (F-0603): a palavra que uma nota do glossário
// proíbe, trocada pelo termo da nota, e a nota.
export type SearchSwap = { from: string; to: string; note: string }
// current é o grupo do que vale hoje (F-0720); um servidor anterior não o manda.
export type SearchResponse = {
  current?: SearchHit[]
  results: SearchHit[]
  swaps?: SearchSwap[]
  nothing_in_force?: boolean
  // F-0750: nenhum item de current cobre a maior parte da busca; results vem antes.
  weak_in_force?: boolean
  ideas?: IdeaNotice
}

// IdeaNotice (F-0809): ideias ativas sobre o assunto da consulta, só num projeto
// de conhecimento; ficam fora dos resultados e das fontes.
export type IdeaNotice = { ids: string[]; total: number; command: string }

export async function search(q: string, limit = 20): Promise<SearchResponse> {
  const r = await fetch(
    `${base()}/search?q=${encodeURIComponent(q)}&limit=${limit}`,
  )
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as SearchResponse
}

export type LintFinding = {
  rule: string
  entity?: string
  file?: string
  detail: string
  // Consultivo (F-0322, F-0316): aparece, mas nunca bloqueia nem conta como
  // dívida aberta.
  advisory?: boolean
  // F-0726: who can clear it and, for the person's, the answers, what each
  // acts on and whether it was deferred on this computer.
  owner?: 'agent' | 'person'
  answers?: LintAnswer[]
  targets?: { id: string; title?: string }[]
  deferred?: boolean
}

export type LintAnswer =
  | 'keep'
  | 'retire'
  | 'resolve'
  | 'drop'
  | 'ack'
  | 'accept'
  | 'send-back'
  | 'reapprove'
  | 'backlog'
  | 'answer'

// postLint runs one of the person's answers to a finding (F-0726): path is the
// route under the project, the same write the CLI makes.
export async function postLint(path: string, body: object): Promise<SaveOutcome> {
  const r = await fetch(`${base()}/${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true }
}

export async function fetchLint(): Promise<LintFinding[]> {
  const r = await fetch(`${base()}/lint`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { findings: LintFinding[] }).findings
}

// LifecycleEvent espelha domain.Event (nome evita o tipo global Event do DOM).
export type LifecycleEvent = {
  id: string
  at: string
  entity_id: string
  type: string
  payload?: Record<string, string>
  actor: string
}

export function fetchEvents(): Promise<LifecycleEvent[]> {
  const url = `${base()}/events`
  return sameInstant(url, async () => {
    const r = await fetch(url)
    if (!r.ok) throw new Error(await errorMessage(r))
    return ((await r.json()) as { events: LifecycleEvent[] }).events
  })
}

// fetchEventsFor lê o log de um projeto explícito (F-0161): a camada de
// notificações observa também projetos que não são o ativo.
export async function fetchEventsFor(pid: string): Promise<LifecycleEvent[]> {
  const r = await fetch(`/api/projects/${encodeURIComponent(pid)}/events`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { events: LifecycleEvent[] }).events
}

// ---- autoria e gestão de features (case 0012) ----

// DupMatch (F-0264): uma colisão apontada pelo guard de duplicidade (F-0147).
export type DupMatch = { id: string; state: string; title: string }

export type CreateOutcome =
  | { ok: true; feature: Feature }
  | { ok: false; error: string }

// createFeature cria uma feature candidata (POST /api/features); o servidor
// faz commit+push e atualiza o snapshot do docs.lock. parent (opcional) vincula
// a feature a um épico já na criação.
export async function createFeature(
  title: string,
  module: string,
  parent = '',
): Promise<CreateOutcome> {
  const r = await fetch(`${base()}/features`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ title, module, parent }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true, feature: ((await r.json()) as { feature: Feature }).feature }
}

// reportBug cria uma correção B- aprovada (T-0006): o relato de três campos vai
// no mesmo POST /api/features, com prefix "B"; quem preenche o formulário é o humano.
export async function reportBug(
  title: string,
  context: string,
  steps: string,
  expected: string,
  level: string,
): Promise<CreateOutcome> {
  const r = await fetch(`${base()}/features`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ prefix: 'B', title, context, steps, expected, level }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true, feature: ((await r.json()) as { feature: Feature }).feature }
}

// setFeatureParent move a feature para baixo de um épico (parent) ou a desvincula
// quando parent é vazio (PUT /api/features/{id}/parent).
export async function setFeatureParent(
  id: string,
  parent: string,
): Promise<SaveOutcome> {
  const r = await fetch(`${base()}/features/${encodeURIComponent(id)}/parent`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ parent }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true }
}

// saveNoteForbid substitui as palavras proibidas de uma nota glossary
// (PUT /api/notes/{id}/forbid, F-0550); o servidor valida e recusa com 400.
export async function saveNoteForbid(id: string, forbid: string[]): Promise<SaveOutcome> {
  const r = await fetch(`${base()}/notes/${encodeURIComponent(id)}/forbid`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ forbid }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true }
}

// keepEntity records a review of an active note, runbook or decision (F-0578):
// the same keep as the CLI. kind is the route segment.
export async function keepEntity(
  kind: 'notes' | 'runbooks' | 'decisions',
  id: string,
): Promise<SaveOutcome> {
  const r = await fetch(`${base()}/${kind}/${encodeURIComponent(id)}/keep`, { method: 'POST' })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true }
}

// HarvestItem é um item da memória local do agente (F-0576): GET
// /api/notes/harvest. verdict: propose | local | machine; state, quando há, diz
// o que já foi decidido (harvested | left | changed). Os campos de similar
// vêm sem tag json no servidor, daí as chaves em maiúscula.
export interface HarvestItem {
  file: string
  type: string
  title: string
  body: string
  verdict: 'propose' | 'local' | 'machine' | 'secret' | 'similar'
  reason?: string
  machine_line?: string
  secret_line?: string
  similar?: { ID: string; State: string; Title: string; Gist?: string }[]
  closest?: { ID: string; State: string; Title: string; Gist?: string }[]
  state?: 'harvested' | 'left' | 'changed'
  note?: string
}

export async function fetchHarvest(): Promise<{ dir: string; items: HarvestItem[] }> {
  const r = await fetch(`${base()}/notes/harvest`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as { dir: string; items: HarvestItem[] }
}

// harvestTake registra um item proposto como nota (POST /api/notes/harvest);
// a recusa (guarda de duplicidade, item não proposto) volta como erro.
export async function harvestTake(req: {
  file: string
  title: string
  facets: string[]
  components: string[]
  force?: boolean
}): Promise<{ ok: true; id: string; warning?: string } | { ok: false; error: string }> {
  const r = await fetch(`${base()}/notes/harvest`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  const body = (await r.json()) as { note: { id: string }; warning?: string }
  return { ok: true, id: body.note.id, warning: body.warning }
}

// harvestLeave grava a escolha de deixar o item local (POST /api/notes/harvest/leave).
export async function harvestLeave(file: string): Promise<SaveOutcome> {
  const r = await fetch(`${base()}/notes/harvest/leave`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ file }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true }
}

// The table of 'cerne note promote' (F-0767): what promoting would do.
export interface PromoteBaseNote {
  id: string
  title: string
}

// A refusal or a failure is a code and its values: the screen writes the
// sentence in the viewer's language; text is the command's.
export interface PromoteRefusal {
  code: string
  values?: Record<string, string>
  text: string
  force: boolean
}

export interface PromoteFailure {
  code?: string
  values?: Record<string, string>
  refusals?: PromoteRefusal[]
  text: string
}

export interface PromoteRow {
  id: string
  as?: string
  force?: boolean
  title: string
  action: 'create' | 'point' | 'finish' | 'done'
  target?: PromoteBaseNote
  similar?: PromoteBaseNote[]
  by_words?: PromoteBaseNote
  no_index?: boolean
  keeps?: string[]
  not_sent?: string[]
  origin_ids?: string[]
  only_here?: string[]
  refusals?: PromoteRefusal[]
  sum?: string
}

export interface PromoteTable {
  base: string
  copy_from?: string
  notice?: string
  rows: PromoteRow[]
}

export interface PromoteResult {
  id: string
  action: PromoteRow['action']
  target?: string
  kept: boolean
  failure?: PromoteFailure
}

// PromoteError is why a whole table was not answered.
export interface PromoteError {
  ok: false
  error: string
  code?: string
  values?: Record<string, string>
}

async function postPromote<T>(path: string, body: unknown): Promise<{ ok: true; body: T } | PromoteError> {
  const r = await fetch(`${base()}/notes/${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (r.ok) return { ok: true, body: (await r.json()) as T }
  const why = (await r.clone().json().catch(() => null)) as { code?: string; values?: Record<string, string> } | null
  return { ok: false, error: await errorMessage(r), code: why?.code, values: why?.values }
}

export async function promoteTable(
  to: string,
  notes: { id: string; as?: string; force?: boolean }[],
): Promise<{ ok: true; table: PromoteTable } | PromoteError> {
  const out = await postPromote<PromoteTable>('promote/table', { to, notes })
  return out.ok ? { ok: true, table: out.body } : out
}

// promoteNotes sends back the table the person saw, with the rows they forced:
// a row that changed is refused.
export async function promoteNotes(table: PromoteTable): Promise<{ ok: true; results: PromoteResult[] } | PromoteError> {
  const out = await postPromote<{ results: PromoteResult[] }>('promote', { table })
  return out.ok ? { ok: true, results: out.body.results } : out
}

// mergeNotes funde notas ativas numa nota nova (POST /api/notes/merge, F-0574):
// o corpo é o que a pessoa escreveu; uma recusa volta como erro, sem nada gravado.
export async function mergeNotes(
  ids: string[],
  title: string,
  body: string,
  reason: string,
): Promise<{ ok: true; note: Note } | { ok: false; error: string }> {
  const r = await fetch(`${base()}/notes/merge`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids, title, body, reason }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true, note: ((await r.json()) as { note: Note }).note }
}

// renameFeature altera o título de uma feature (PUT /api/features/{id}/title).
// Permitido só em estados vivos; o servidor recusa (422) em estados terminais.
export async function renameFeature(
  id: string,
  title: string,
): Promise<SaveOutcome> {
  const r = await fetch(`${base()}/features/${encodeURIComponent(id)}/title`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ title }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true }
}

// SaveContentOutcome (F-0464): a save refused by a stale If-Match (409) carries
// the backend's current content and its hash, so the editor shows the
// difference and can save over it without a second read.
export type SaveContentOutcome =
  | SaveOutcome
  | { ok: false; error: string; conflict: { content: string; hash: string } }

// saveEntityContent saves the content of a decision, note or runbook (F-0464).
export async function saveEntityContent(
  kind: 'decision' | 'note' | 'runbook',
  id: string,
  content: string,
  baseHash?: string,
): Promise<SaveContentOutcome> {
  return putContent(`${base()}/${kind}s/${encodeURIComponent(id)}/content`, content, baseHash)
}

// putContent PUTs raw markdown, with If-Match when there is a base hash: the
// server then refuses (409) a document that changed since it was loaded.
async function putContent(url: string, content: string, baseHash?: string, reason?: string): Promise<SaveContentOutcome> {
  const headers: Record<string, string> = { 'Content-Type': 'text/markdown' }
  if (baseHash) headers['If-Match'] = baseHash
  // F-0612: salvar a spec ou o plano de um cartão Pronto o devolve ao
  // desenvolvimento; o porquê vai no cabeçalho, codificado (cabeçalho é ASCII).
  if (reason) headers['X-Cerne-Reason'] = encodeURIComponent(reason)
  const r = await fetch(url, { method: 'PUT', headers, body: content })
  if (r.status === 409) {
    const b = (await r.json().catch(() => ({}))) as { error?: string; content?: unknown; content_hash?: unknown }
    const error = b.error ?? `HTTP ${r.status}`
    if (typeof b.content !== 'string' || typeof b.content_hash !== 'string') return { ok: false, error }
    return { ok: false, error, conflict: { content: b.content, hash: b.content_hash } }
  }
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true }
}

// saveFeatureDoc grava um doc de ciclo de vida (spec|plan|result) como
// markdown bruto; o servidor faz commit+push e atualiza o lock.
export async function saveFeatureDoc(
  id: string,
  doc: string,
  content: string,
  baseHash?: string,
  reason?: string,
): Promise<SaveContentOutcome> {
  return putContent(`${base()}/features/${encodeURIComponent(id)}/docs/${encodeURIComponent(doc)}`, content, baseHash, reason)
}

// ---- perguntar à wiki + navegar a síntese (case 0017) ----

// AskSource é uma fonte recuperada (sem o texto cru; a UI lincka pelo source).
export type AskSource = {
  source: string // ID da entidade, ou "wiki:<rel>" para uma página compilada
  kind: string // feature | decision | reference | wiki
  state: string // estado do ciclo de vida; "current" para wiki
}

// AskAnswer espelha o payload de POST /api/ask. answered é false no modo
// delegação (sem provider para responder ao humano): as fontes vêm mesmo assim,
// nunca uma resposta inventada.
export type AskAnswer = {
  answered: boolean
  needs_provider?: boolean
  answer?: string
  sources: AskSource[]
  ideas?: IdeaNotice
  // F-0828: which model answered; measured false: the provider sent no tokens.
  usage?: { model: string; measured: boolean; input_tokens: number; output_tokens: number }
}

// ask pergunta em linguagem natural sobre o estado vigente; a resposta vem do
// provider configurado no .cernerc (lido a cada request → hot-reload).
export async function ask(query: string, history: boolean): Promise<AskAnswer> {
  const r = await fetch(`${base()}/ask`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ query, history }),
  })
  if (!r.ok) {
    // F-0828: a failure with ask.model set also names the model it came from.
    const body = (await r.json().catch(() => ({}))) as { error?: string; ask_model?: string }
    throw Object.assign(new Error(body.error ?? `HTTP ${r.status}`), { askModel: body.ask_model })
  }
  return (await r.json()) as AskAnswer
}

// ---- chat de solicitação de features no Backlog (F-0210) ----

// ChatRun (F-0323) é uma execução do turno confirmado pelo canal de tools: o
// verbo, os argumentos e o resultado estruturado que o cerne devolveu — o id
// real ou o erro nomeado, nunca a prosa do agente.
export type ChatRunResult = { ok: boolean; id?: string; ids?: string[]; output: string; error?: { code: string; message: string } }
export type ChatRun = { tool: string; verb: string; args?: string[]; result: ChatRunResult }

// runs e noExec ficam na mensagem do agente (storage local) e nunca voltam ao
// servidor: o transcript enviado é só role/content.
// noRuns/truncated (F-0323 C5): o turno confirmado não executou nada, ou a
// saída do modelo foi cortada — nunca um sucesso silencioso.
export type ChatMsg = {
  role: 'user' | 'assistant'
  content: string
  // attachments (F-0520): os ids das imagens anexadas a esta mensagem, como o
  // servidor os devolveu no upload. Só os ids ficam no localStorage.
  attachments?: string[]
  runs?: ChatRun[]
  noExec?: boolean
  noRuns?: boolean
  truncated?: boolean
  // context (F-0436): as fontes injetadas no turno — só localStorage, nunca
  // reenviado ao servidor.
  context?: TurnSource[]
  // proposalIssues (F-0438): o que a conferência do servidor achou na proposta.
  proposalIssues?: ProposalIssue[]
  // answeredBy (F-0440): quem rodou o turno, como o servidor o devolveu — só
  // localStorage, nunca reenviado.
  answeredBy?: AnsweredBy
}

// ProposalIssue espelha doccheck.Issue: um achado da conferência da spec.
export type ProposalIssue = { code: string; severity: 'error' | 'warning'; detail: string; missing?: string[] }

export type AnsweredBy = { provider: string; model?: string; effort?: string }

// TurnSource: o que o servidor injetou no turno, sem o texto do trecho.
export type TurnSource = { id: string; title?: string; kind: 'decision' | 'convention' | 'retrieved'; state?: string }

// ChatAnswer espelha o payload de POST /api/chat. answered é false quando o
// projeto não tem um provider [llm] configurado (delegação): nenhuma
// resposta é inventada.
export type ChatAnswer = {
  answered: boolean
  needs_provider?: boolean
  reply?: string
  runs?: ChatRun[]
  // no_exec (F-0323): o modo não tem canal de execução — sem card de Executar.
  no_exec?: boolean
  no_runs?: boolean
  truncated?: boolean
  context?: TurnSource[]
  proposal_issues?: ProposalIssue[]
  answered_by?: AnsweredBy
}

// ChatRunsError (F-0323 C6) é a falha de um turno que já executou algo: o
// servidor devolve as execuções junto do erro, e elas têm de chegar ao humano —
// uma escrita feita antes da falha nunca some atrás de um "tente de novo".
export class ChatRunsError extends Error {
  runs: ChatRun[]
  constructor(message: string, runs: ChatRun[]) {
    super(message)
    this.runs = runs
  }
}

// ChatOverride (F-0218) carrega a escolha do seletor de modelo/esforço do
// composer — opcional; omitida, o provider usa o default do .cernerc.
// featureId (F-0256) marca o turno como refino de uma candidata já
// registrada: o servidor injeta a spec corrente dela no contexto do agente.
// confirm (F-0260) é a confirmação explícita do usuário sobre os comandos que o
// agente ecoou no turno anterior — só ela libera as ferramentas de escrita, e
// só naquele turno. Nasce do clique no card, nunca do texto da mensagem.
// conversationId e confirmTurn (F-0323) prendem a confirmação ao card: o id da
// conversa (proveniência das escritas) e o índice da mensagem do agente que o
// trazia — sem eles o servidor recusa o confirm com 422.
export type ChatOverride = {
  // provider (F-0440): o fornecedor escolhido no seletor — o servidor roda o
  // turno no CLI de assinatura dele, sem mexer no .cernerc.
  provider?: string
  model?: string
  effort?: string
  featureId?: string
  confirm?: boolean
  conversationId?: string
  confirmTurn?: number
}

// runsSummary (F-0323 C20) devolve ao transcript o que o turno confirmado de
// fato executou — verbo, ok e ids, ou o código do erro —, para que os turnos
// seguintes se ancorem nos ids reais e não na prosa da resposta.
function runsSummary(runs: ChatRun[] | undefined, noRuns: boolean | undefined): string {
  if (!runs?.length && !noRuns) return ''
  const lines = (runs ?? []).map((r) => {
    const ids = r.result.ids?.length ? r.result.ids : r.result.id ? [r.result.id] : []
    return r.result.ok
      ? `- ${r.verb}: ok${ids.length ? ' ' + ids.join(', ') : ''}`
      : `- ${r.verb}: erro ${r.result.error?.code ?? ''}`
  })
  return '\n\n[execuções deste turno]\n' + (lines.length ? lines.join('\n') : '- nenhuma')
}

export type ChatTitle = { generated: boolean; title?: string; needs_provider?: boolean }

// summarizeChatTitle (F-0310): resumo de uma linha do primeiro par pelo
// provider do projeto. Só role/content — as execuções não descrevem a tarefa.
export async function summarizeChatTitle(messages: ChatMsg[]): Promise<ChatTitle> {
  const r = await fetch(`${base()}/chat/title`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ messages: messages.map(({ role, content }) => ({ role, content })) }),
  })
  if (!r.ok) throw new Error(`HTTP ${r.status}`)
  return (await r.json()) as ChatTitle
}

// streamChat (F-0240) envia o transcript inteiro (o servidor é stateless —
// case 0210 decidiu reenviar em vez de manter sessão) e consome a resposta
// NDJSON: cada linha {"delta":...} vira onDelta; a última linha é o evento
// terminal — o mesmo payload de sempre, então o caminho sem streaming do
// servidor (uma única escrita) também é um stream válido de um evento só.
// Uma linha {"error":...} vira throw: o que onDelta já entregou permanece
// com o chamador (critério 8).
export async function streamChat(
  messages: ChatMsg[],
  override: ChatOverride | undefined,
  onDelta: (delta: string) => void,
): Promise<ChatAnswer> {
  const r = await fetch(`${base()}/chat`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      messages: messages.map(({ role, content, runs, noRuns, attachments }) => ({
        role,
        content: content + runsSummary(runs, noRuns),
        attachments: attachments?.length ? attachments : undefined,
      })),
      provider: override?.provider,
      model: override?.model,
      effort: override?.effort,
      feature_id: override?.featureId,
      confirm: override?.confirm,
      conversation_id: override?.conversationId,
      confirm_turn: override?.confirmTurn,
    }),
  })
  if (!r.ok) {
    const body = (await r.json().catch(() => ({}))) as { error?: string; runs?: ChatRun[] }
    const message = body.error || `HTTP ${r.status}`
    throw body.runs?.length ? new ChatRunsError(message, body.runs) : new Error(message)
  }
  if (!r.body) return (await r.json()) as ChatAnswer

  const parseLine = (line: string): ChatAnswer | null => {
    if (line.trim() === '') return null
    const ev = JSON.parse(line) as { delta?: string; error?: string } & ChatAnswer
    if (ev.error) throw new Error(ev.error)
    if (typeof ev.delta === 'string') {
      onDelta(ev.delta)
      return null
    }
    return ev
  }

  const reader = r.body.getReader()
  const decoder = new TextDecoder()
  let buf = ''
  let terminal: ChatAnswer | null = null
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    buf += decoder.decode(value, { stream: true })
    for (let nl = buf.indexOf('\n'); nl >= 0; nl = buf.indexOf('\n')) {
      terminal = parseLine(buf.slice(0, nl)) ?? terminal
      buf = buf.slice(nl + 1)
    }
  }
  buf += decoder.decode()
  terminal = parseLine(buf) ?? terminal
  if (!terminal) throw new Error('transmissão terminou sem o evento final')
  return terminal
}

// registerChatCandidate registra a candidata proposta pelo agente, só depois
// da confirmação explícita do usuário no chat — mesmo core do createFeature
// com spec (POST /api/chat/register → app.CreateFeatureWithSpec).
// F-0256: com featureId o mesmo endpoint vira atualização — grava a spec
// revisada naquela candidata em vez de registrar uma nova (o servidor ignora
// título e tags nesse modo: refinar edita o documento, nada mais).
export async function registerChatCandidate(
  title: string,
  specBody: string,
  facets: string[] = [],
  components: string[] = [],
  module = '',
  capability = '',
  parent = '',
  featureId = '',
  model = '',
  provider = '',
): Promise<CreateOutcome & { warning?: string; unchanged?: boolean; matches?: DupMatch[]; missing?: string[] }> {
  const r = await fetch(`${base()}/chat/register`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      title,
      spec_body: specBody,
      facets,
      components,
      module,
      capability,
      parent,
      feature_id: featureId,
      // F-0375: o modelo da conversa — quem escreveu a spec fica gravado.
      model,
      provider,
    }),
  })
  if (!r.ok) {
    // F-0264: o 409 do guard de duplicidade traz as colisões estruturadas — é
    // o id delas que permite à conversa órfã se vincular à candidata existente
    // em vez de ficar sem saída.
    const body = (await r.json().catch(() => ({}))) as { error?: string; matches?: DupMatch[]; missing?: string[] }
    return { ok: false, error: body.error ?? `HTTP ${r.status}`, matches: body.matches, missing: body.missing }
  }
  // F-0254: warning acompanha o 201 quando algo não-fatal foi descartado (um
  // parent inexistente ou fechado) — a candidata foi registrada mesmo assim.
  // F-0328: unchanged marca a atualização cuja spec já era a gravada — nada
  // foi escrito.
  const body = (await r.json()) as { feature: Feature; warning?: string; unchanged?: boolean }
  return { ok: true, feature: body.feature, warning: body.warning, unchanged: body.unchanged }
}

// registerChatNote (F-0249) grava a nota proposta pelo agente, só depois da
// confirmação explícita do usuário — mesma forma do registro de candidata
// (POST /api/chat/note → app.CreateNote, active + durable). O servidor recusa
// sem facet/component: nota sem tag nasce como débito de lint.
export async function registerChatNote(
  title: string,
  body: string,
  facets: string[],
  components: string[],
  informs: string[] = [],
): Promise<{ ok: true; note: Note } | { ok: false; error: string }> {
  const r = await fetch(`${base()}/chat/note`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ title, body, facets, components, informs }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true, note: ((await r.json()) as { note: Note }).note }
}

export type WikiPageRef = { name: string; rel: string }

// stale/needs_provider só vêm com a wiki desligada (F-0316): as páginas que
// envelheceram e se o navegador não tem provedor para recompilá-las.
export type WikiIndex = { pages: WikiPageRef[]; stale?: string[]; needs_provider?: boolean }

export async function fetchWikiIndex(): Promise<WikiIndex> {
  const r = await fetch(`${base()}/wiki`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as WikiIndex
}

export type WikiCompileResult = { compiled: boolean; needs_provider?: boolean; busy?: boolean }

// recompileWiki roda `cerne compile` no servidor até o fim (F-0316). 409 é
// outra compilação já em andamento: nada rodou, mas também nada falhou.
export async function recompileWiki(): Promise<WikiCompileResult> {
  const r = await fetch(`${base()}/wiki/compile`, { method: 'POST' })
  if (r.status === 409) return { compiled: false, busy: true }
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as WikiCompileResult
}

export type WikiPage = { rel: string; body: string }

export async function fetchWikiPage(rel: string): Promise<WikiPage> {
  // rel pode ter barra ("modules/<x>"): codifica cada segmento, mantém a barra
  // (a rota é /api/wiki/{rel...}, que casa múltiplos segmentos).
  const path = rel.split('/').map(encodeURIComponent).join('/')
  const r = await fetch(`${base()}/wiki/${path}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as WikiPage
}

// ---- modo de IA do projeto (case 0019) ----

export type LLMMode = 'delegation' | 'byo-key' | 'claude-cli' | 'codex-cli' | 'gemini-cli' | 'cursor-cli' | 'copilot-cli'

export async function fetchLLMMode(): Promise<LLMMode> {
  const r = await fetch(`${base()}/config/llm`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { mode: LLMMode }).mode
}

// ModelEntry (F-0311) é uma entrada do catálogo global de modelos: o seletor
// do chat só filtra e reconcilia o que o servidor serve — nunca lista modelo
// próprio. efforts é a matriz: só esses níveis valem para o modelo.
export type ModelVisibility = 'current' | 'legacy' | 'delisted'
export type ModelEntry = {
  id: string
  label: string
  provider: string
  efforts?: string[]
  default_effort?: string
  visibility: ModelVisibility
}

// LLMOptions (F-0218/F-0311) é o payload de GET /api/config/llm: modo, o
// catálogo resolvido com seu default e os provedores já configurados no
// projeto, mais o preferido (global, persistido).
export type LLMOptions = {
  mode: LLMMode
  models: ModelEntry[]
  defaultModel: string
  providers: string[]
  preferredProvider: string
  // imageProviders (F-0520): os provedores cujo turno do chat recebe imagem.
  imageProviders: string[]
}

// Anexos de imagem do chat do Backlog (F-0520): ficam no cache local do
// projeto, por conversa; a mensagem leva só o id que o upload devolve.
export const CHAT_IMAGE_TYPES = ['image/png', 'image/jpeg', 'image/webp', 'image/gif']
export const CHAT_IMAGES_PER_MESSAGE = 5

export async function uploadChatAttachment(conversationId: string, file: Blob): Promise<string> {
  const r = await fetch(`${base()}/chat/attachments?conversation_id=${encodeURIComponent(conversationId)}`, {
    method: 'POST',
    headers: { 'Content-Type': file.type || 'application/octet-stream' },
    body: file,
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { id: string }).id
}

export const chatAttachmentUrl = (conversationId: string, id: string) =>
  `${base()}/chat/attachments/${encodeURIComponent(conversationId)}/${encodeURIComponent(id)}`

export async function deleteChatAttachments(conversationId: string): Promise<void> {
  await fetch(`${base()}/chat/attachments/${encodeURIComponent(conversationId)}`, { method: 'DELETE' })
}

export async function fetchLLMOptions(): Promise<LLMOptions> {
  const r = await fetch(`${base()}/config/llm`)
  if (!r.ok) throw new Error(await errorMessage(r))
  const j = (await r.json()) as {
    mode: LLMMode
    models?: ModelEntry[]
    default_model?: string
    providers?: string[]
    preferred_provider?: string
    image_providers?: string[]
  }
  return {
    mode: j.mode,
    models: j.models ?? [],
    defaultModel: j.default_model ?? '',
    providers: j.providers ?? [],
    preferredProvider: j.preferred_provider ?? '',
    imageProviders: j.image_providers ?? [],
  }
}

// LLMConfig (F-0414) é o payload completo de GET /api/config/llm que o painel
// de IA e a linha do Ask leem: modo resolvido e de onde veio, as três CLIs de
// assinatura, provedor/modelo/URL base e o estado da chave (nunca o valor).
export type LLMKeyStatus = { env: string; set: boolean; source?: 'env' | 'file'; last4?: string; problem?: string }
export type LLMConfig = {
  mode: LLMMode
  source: 'configured' | 'detected' | 'default'
  // clis, key and keys describe the serving machine: the remote server omits them.
  clis?: { name: string; mode: LLMMode; found: boolean }[]
  provider: string
  model: string
  // F-0828: the model of ask.model, the one `ask` alone requests.
  ask_model?: string
  base_url: string
  key?: LLMKeyStatus
  keys?: Record<string, LLMKeyStatus>
  models?: ModelEntry[]
  default_model?: string
}

export async function fetchLLMConfig(): Promise<LLMConfig> {
  const r = await fetch(`${base()}/config/llm`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as LLMConfig
}

// testLLM faz uma chamada mínima no modo pedido (ou no resolvido); uma falha
// de conexão é a resposta ({ok:false,error}), não uma exceção.
// O corpo pode levar o formulário não salvo (provider, model, base_url e a chave
// digitada, usada só nessa chamada, em memória no servidor).
export type LLMTestBody = { mode?: LLMMode; provider?: string; model?: string; base_url?: string; key?: string }
export async function testLLM(body: LLMTestBody = {}): Promise<{ ok: boolean; error?: string; note?: string }> {
  const r = await fetch(`${base()}/config/llm/test`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as { ok: boolean; error?: string; note?: string }
}

// putLLMKey / deleteLLMKey gravam e removem a chave do provedor no arquivo de
// credenciais do host; a resposta é o estado da chave, nunca o valor.
export async function putLLMKey(provider: string, value: string): Promise<LLMKeyStatus> {
  const r = await fetch(`${base()}/config/llm/key`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ provider, value }),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as LLMKeyStatus
}

export async function deleteLLMKey(provider: string): Promise<LLMKeyStatus> {
  const r = await fetch(`${base()}/config/llm/key`, {
    method: 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ provider }),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as LLMKeyStatus
}

// setPreferredProvider (F-0311 critério 16) grava a escolha no catálogo global:
// sobrevive a reinício e vale para todos os projetos. Só aceita provedor que o
// projeto já alcança — cadastrar provedor não é desta superfície.
export async function setPreferredProvider(provider: string): Promise<void> {
  const r = await fetch(`${base()}/config/models/provider`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ provider }),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
}

// ---- settings (F-0314/F-0315) ----
// Espelho de internal/project/settings.go: o registro resolvido para o projeto
// ativo. value/default seguem o type da chave; stored guarda o valor válido de
// cada escopo que define a chave, mesmo o que outro escopo sobrescreve.

export type SettingScope = 'project' | 'host'

export type SettingProblem = { scope: SettingScope; file: string; raw?: string; error: string }

// Subject groups, in display order (F-0413); mirrors settingGroups in Go.
export const SETTING_GROUPS = ['general', 'process', 'interface', 'integrations', 'ai', 'knowledge'] as const
export type SettingGroup = (typeof SETTING_GROUPS)[number]

export type ResolvedSetting = {
  id: string
  title: string
  type: string
  default: unknown
  scopes: SettingScope[]
  description: string
  // Absent or unknown (an older payload): the screen files it under general.
  group?: SettingGroup
  // Only a human writes this key (the CLI refuses an agent): the screen guards it.
  human_only?: boolean
  // Values a string key may hold (F-0353); absent = free text.
  enum?: string[]
  // The longest string the key takes (F-0449); absent = 64.
  max_len?: number
  // An int key that takes 0 too (F-0518: zero turns a count off).
  allow_zero?: boolean
  // A records key's columns (F-0449), each a declared string setting; the
  // first one is the record key.
  fields?: { id: string; title: string; type: string; default: unknown; scopes: SettingScope[]; description: string; enum?: string[]; max_len?: number }[]
  value: unknown
  origin: SettingScope | 'default'
  stored?: Partial<Record<SettingScope, unknown>>
  invalid?: SettingProblem[]
  // Other worktrees keeping another value, newest first (F-0728).
  elsewhere?: { value: unknown; dir: string; branch?: string }[]
}

// What the Gauntlet cost in the project (F-0772): share and tokens only with
// `needed` measured features or more, and no `features` at all when the server
// could not read the backend.
export type GauntletSample = { features?: number; needed: number; share?: number; tokens?: number; old_sum?: boolean }
export type GauntletCost = GauntletSample & { critic_only: GauntletSample }

export type SettingsView = {
  // Absent from an older server.
  gauntlet_cost?: GauntletCost
  settings: ResolvedSetting[]
  files: Partial<Record<SettingScope, string>>
  errors?: SettingProblem[]
}

// HTTPError carries the status of a refused settings write, so the screen can
// tell a refusal retrying cannot fix (400, 422) from a busy or broken server.
export class HTTPError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

export async function fetchSettings(): Promise<SettingsView> {
  const r = await fetch(`${base()}/settings`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as SettingsView
}

// putSetting grava value (JSON tipado: booleano para chave bool) no escopo e
// devolve a view nova que o servidor responde — a tela a aplica sem reler.
export async function putSetting(id: string, scope: SettingScope, value: unknown): Promise<SettingsView> {
  const r = await fetch(`${base()}/settings/${encodeURIComponent(id)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ scope, value }),
  })
  if (!r.ok) throw new HTTPError(await errorMessage(r), r.status)
  return (await r.json()) as SettingsView
}

// unsetSetting remove a chave do escopo (idempotente no servidor) e devolve a view nova.
export async function unsetSetting(id: string, scope: SettingScope): Promise<SettingsView> {
  const r = await fetch(`${base()}/settings/${encodeURIComponent(id)}?scope=${scope}`, { method: 'DELETE' })
  if (!r.ok) throw new HTTPError(await errorMessage(r), r.status)
  return (await r.json()) as SettingsView
}

// ---- linked bases (F-0768) ----

export type LinkedBaseView = {
  name: string
  // The address without password or user.
  address: string
  branch: string
  components?: string[]
  synced_at?: string
  counts?: Record<string, number>
  state?: 'no_copy' | 'other_version' | 'update_failed'
  reason?: string
  // When the update that gave reason was tried.
  failed_at?: string
  available?: { name: string; count: number }[]
}

export type BasesView = { bases: LinkedBaseView[]; invalid?: string; writable: boolean }

// BaseError is a refused write of a base: its code and the field to correct.
export class BaseError extends Error {
  code: string
  field: string
  constructor(message: string, code = '', field = '') {
    super(message)
    this.code = code
    this.field = field
  }
}

export async function fetchBases(): Promise<BasesView> {
  const r = await fetch(`${base()}/bases`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as BasesView
}

async function writeBases(method: string, path: string, body: unknown = {}): Promise<void> {
  const r = await fetch(`${base()}/bases${path}`, { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
  if (r.ok) return
  const e = (await r.json().catch(() => ({}))) as { error?: string; code?: string; field?: string }
  throw new BaseError(e.error ?? `HTTP ${r.status}`, e.code, e.field)
}

export const refreshBase = (name: string) => writeBases('POST', `/${encodeURIComponent(name)}/refresh`)
// linkBase stays open while the server makes the first copy.
export const linkBase = (name: string, url: string, branch: string) => writeBases('POST', '', { name, url, branch })
export const unlinkBase = (name: string) => writeBases('DELETE', `/${encodeURIComponent(name)}`)
export const orderBases = (names: string[]) => writeBases('PUT', '/order', { names })
export const setBaseComponents = (name: string, components: string[]) => writeBases('PUT', `/${encodeURIComponent(name)}/components`, { components })

export async function fetchBaseCitations(name: string): Promise<string[]> {
  const r = await fetch(`${base()}/bases/${encodeURIComponent(name)}/citations`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { documents: string[] }).documents
}

// renameProject renames the active project in its backend (F-0331) and
// returns the name as stored (trimmed by the server).
export async function renameProject(name: string): Promise<string> {
  const r = await fetch(`${base()}/project/name`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name }),
  })
  if (!r.ok) throw new HTTPError(await errorMessage(r), r.status)
  return ((await r.json()) as { name: string }).name
}

// ---- referências externas (case 0020) ----

export type CreateReferenceOutcome =
  | { ok: true; reference: Reference }
  | { ok: false; error: string }

// createReference registra uma fonte externa (artigo/doc): o servidor cunha
// R-NNNN, grava o conteúdo (indexado), faz commit+push e atualiza o lock.
export async function createReference(
  title: string,
  url: string,
  content: string,
  informs: string[],
  facets: string[] = [],
  components: string[] = [],
): Promise<CreateReferenceOutcome> {
  const r = await fetch(`${base()}/references`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ title, url, content, informs, facets, components }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  return { ok: true, reference: ((await r.json()) as { reference: Reference }).reference }
}

// ---- grafo de entidades (case 0021) ----

export type GraphKind =
  | 'feature'
  | 'decision'
  | 'reference'
  | 'historical'
  | 'note'
  | 'runbook'
export type GraphEdgeType = 'superseded_by' | 'informs' | 'links' | 'part_of'

// Espelha app.Node / app.Edge (internal/app/graph.go). reason só vem nas
// arestas superseded_by (o motivo persistido — a carga explicativa).
export type GraphNode = {
  id: string
  kind: GraphKind
  title: string
  state: string
}

export type GraphEdge = {
  from: string
  to: string
  type: GraphEdgeType
  reason?: string
}

export type Graph = { nodes: GraphNode[]; edges: GraphEdge[] }

export async function fetchGraph(): Promise<Graph> {
  const r = await fetch(`${base()}/graph`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as Graph
}

// ---- atualização ao vivo (casos 0031/0032) ----

// subscribeLive abre o canal SSE multiplexado (/api/stream): onChange recebe o
// pid do projeto que avançou (a página re-busca o ativo e marca os demais);
// onProjects dispara quando o conjunto de projetos muda. Devolve um disposer
// que fecha o canal; o EventSource reconecta sozinho.
// ModelsChange (F-0311) é o evento "models" do SSE: um refresh do catálogo
// global de modelos que mudou algo — já aplicado, só avisado (D-0005).
export type ModelsChange = { at: string; added: string[]; delisted: string[]; relisted?: string[] }

type LiveEvent = { type: 'models' | 'change' | 'projects' | 'update' | 'queries'; data: string }
const LIVE_EVENTS: LiveEvent['type'][] = ['models', 'change', 'projects', 'update', 'queries']

// openStream abre o EventSource e entrega cada evento a onEvent.
function openStream(onEvent: (ev: LiveEvent) => void): () => void {
  let es: EventSource
  let retry: ReturnType<typeof setTimeout> | undefined
  const connect = () => {
    es = new EventSource('/api/stream')
    for (const type of LIVE_EVENTS) {
      es.addEventListener(type, (e) => onEvent({ type, data: String((e as MessageEvent).data ?? '') }))
    }
    // Uma resposta que não é stream (um erro no meio de uma troca do binário)
    // fecha o EventSource de vez. Este stream serve todas as abas: tenta de novo.
    es.onerror = () => {
      if (es.readyState === EventSource.CLOSED) retry = setTimeout(connect, 3000)
    }
  }
  connect()
  return () => {
    clearTimeout(retry)
    es.close()
  }
}

// Uma conexão de /api/stream por navegador, não por aba (B-0068): o navegador
// abre no máximo 6 conexões HTTP/1.1 por host e cada EventSource segura uma,
// então com 6 abas do painel nenhum fetch saía. A aba que ganha a trava (Web
// Locks) abre o stream e repassa cada evento às outras por BroadcastChannel;
// quando ela fecha, a trava passa para a próxima, cujo stream novo começa com
// o "projects" de ressincronia. Sem Web Locks ou BroadcastChannel, cada aba
// abre o próprio stream, como antes.
export function subscribeLive(handlers: {
  onChange: (pid: string) => void
  onProjects: () => void
  onModels?: (change: ModelsChange) => void
  // Uma linha do andamento da troca do binário pelo painel (F-0480).
  onUpdate?: (line: string) => void
  // O log de consultas do projeto cresceu (F-0590): só a lista das últimas ouve.
  onQueries?: (pid: string) => void
}): () => void {
  // O servidor repete o último "models" a cada conexão, e a dona do stream o
  // repete a cada aba nova ("hello"): um anúncio já entregue a esta aba não
  // vira segundo aviso no sino.
  let lastModels: LiveEvent | null = null
  const dispatch = (ev: LiveEvent) => {
    const { type, data } = ev
    if (type === 'models') {
      if (lastModels?.data === data) return
      lastModels = ev
    }
    switch (type) {
      case 'models':
        try {
          const c = JSON.parse(data) as Partial<ModelsChange>
          handlers.onModels?.({
            at: c.at ?? '',
            added: c.added ?? [],
            delisted: c.delisted ?? [],
            relisted: c.relisted ?? [],
          })
        } catch {
          // evento ilegível: o sino só fica quieto
        }
        break
      case 'change': {
        const pid = data.trim().split(' ')[0]
        if (pid) handlers.onChange(pid)
        break
      }
      case 'projects':
        handlers.onProjects()
        break
      case 'update':
        handlers.onUpdate?.(data)
        break
      case 'queries':
        if (data.trim()) handlers.onQueries?.(data.trim())
        break
    }
  }
  const locks = typeof navigator === 'undefined' ? undefined : navigator.locks
  if (!locks || typeof BroadcastChannel === 'undefined') return openStream(dispatch)

  const channel = new BroadcastChannel('cerne-live')
  const done = new AbortController()
  // O servidor só repete o último "models" a quem conecta; a aba que abre
  // depois pede ("hello") e a dona do stream repete o que guardou.
  let leader = false
  channel.onmessage = (e: MessageEvent<LiveEvent | { type: 'hello' }>) => {
    const ev = e.data
    if (!ev) return
    if (ev.type !== 'hello') dispatch(ev)
    else if (leader && lastModels) channel.postMessage(lastModels)
  }
  locks
    .request('cerne-live', { signal: done.signal }, () => {
      if (done.signal.aborted) return Promise.resolve()
      leader = true
      const close = openStream((ev) => {
        channel.postMessage(ev)
        dispatch(ev)
      })
      return new Promise<void>((release) =>
        done.signal.addEventListener('abort', () => {
          close()
          release()
        }),
      )
    })
    .catch(() => {}) // a aba fechou antes de chegar a vez dela (AbortError)
  channel.postMessage({ type: 'hello' })
  return () => {
    done.abort()
    channel.close()
  }
}

// ---- lint stale-while-revalidate (F-0155) ----

export type LintResult = { findings: LintFinding[]; stale: boolean }

// fetchLintStatus devolve findings + o marcador stale: true = servido do cache
// enquanto a revalidação roda em background (o SSE anuncia o fresh).
export async function fetchLintStatus(): Promise<LintResult> {
  const r = await fetch(`${base()}/lint`)
  if (!r.ok) throw new Error(await errorMessage(r))
  const body = (await r.json()) as { findings: LintFinding[] | null; stale?: boolean }
  return { findings: body.findings ?? [], stale: body.stale ?? false }
}

// ---- war room (T-0001/T-0003): salas de chat locais, operacionais ----

// listening/last_seen_at: live presence (T-0021), served on active_participants
// only. listening = a session read is waiting for events in an open room.
export type RoomParticipant = { nick: string; bio?: string; joined_at: string; listening?: boolean; last_seen_at?: string }

// Minutes é a ata estruturada exigida do facilitador para fechar a sala
// (F-0228 critério 6): conclusion/rationale são obrigatórios, as listas
// podem vir vazias.
export type Minutes = {
  conclusion: string
  rationale: string
  discarded_options: string[]
  owners: string[]
  next_steps: string[]
  open_items?: string[]
}

export type Room = {
  id: string
  topic: string
  opened_at: string
  closed_at?: string
  participants: RoomParticipant[]
  // active_participants: who holds a valid session now (F-0511); participants
  // stays the historical roster the minutes read.
  active_participants?: RoomParticipant[] | null
  minutes?: Minutes
  // minutes_note é o id (N-NNNN) da nota governada em que a ata da sala foi
  // registrada via 'cerne room minutes register' (F-0238); vazio até então.
  minutes_note?: string
}

// RoomMessage espelha room.Message: um evento do transcript — abertura,
// entrada, fala, fechamento ou facilitação — todos no mesmo log ordenado
// por seq.
export type RoomMessage = {
  seq: number
  type: 'open' | 'join' | 'leave' | 'message' | 'close' | 'proposal' | 'decision_request' | 'resolution' | 'minutes_draft'
  nick?: string
  bio?: string
  body?: string
  topic?: string
  title?: string
  item_id?: string
  minutes?: Minutes
  time: string
}

// FacilitationItem é uma proposta ou pedido de decisão levantado por um
// participante autenticado, triado pelo facilitador (F-0228 critérios 2-4).
export type FacilitationItem = {
  id: string
  kind: 'proposal' | 'decision_request'
  author: string
  title: string
  body: string
  source_seq: number
  status: 'open' | 'resolved'
  result?: string
  resolution_seq?: number
}

export async function fetchRooms(): Promise<Room[]> {
  const r = await fetch(`${base()}/rooms`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { rooms: Room[] }).rooms
}

// postRoomOpen abre a sala e devolve, junto do snapshot público, a
// capability privada de facilitador (F-0228 critério 1) — nunca reexibida.
export async function postRoomOpen(topic: string): Promise<{ room: Room; facilitator_id: string }> {
  const r = await fetch(`${base()}/rooms`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ topic }),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as { room: Room; facilitator_id: string }
}

// postRoomFacilitatorHandoff roda a capability de facilitador (F-0228
// critério 1): a atual é invalidada no mesmo passo em que a nova é emitida.
export async function postRoomFacilitatorHandoff(id: string, facilitatorId: string): Promise<string> {
  const r = await fetch(`${base()}/rooms/${encodeURIComponent(id)}/facilitator/handoff`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ facilitator_id: facilitatorId }),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { facilitator_id: string }).facilitator_id
}

// postRoomItem levanta uma proposta ou pedido de decisão em nome do
// participante autenticado (F-0228 critério 2).
export async function postRoomItem(
  id: string,
  sessionID: string,
  kind: FacilitationItem['kind'],
  title: string,
  body: string,
): Promise<FacilitationItem> {
  const r = await fetch(`${base()}/rooms/${encodeURIComponent(id)}/items`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ session_id: sessionID, kind, title, body }),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as FacilitationItem
}

// fetchRoomPending lista os itens de facilitação ainda abertos — a fila de
// triagem do facilitador, sem síntese por IA (F-0228 critério 3).
export async function fetchRoomPending(id: string, facilitatorId: string): Promise<FacilitationItem[]> {
  const r = await fetch(`${base()}/rooms/${encodeURIComponent(id)}/items/pending`, {
    headers: { 'X-Room-Facilitator': facilitatorId },
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { items: FacilitationItem[] }).items
}

// postRoomResolveItem resolve um item aberto; só o facilitador pode
// (F-0228 critério 4).
export async function postRoomResolveItem(
  id: string,
  facilitatorId: string,
  itemId: string,
  result: string,
): Promise<FacilitationItem> {
  const r = await fetch(`${base()}/rooms/${encodeURIComponent(id)}/items/${encodeURIComponent(itemId)}/resolve`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ facilitator_id: facilitatorId, result }),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as FacilitationItem
}

// DraftChangedError: a close with the draft refused because another draft
// replaced the one the facilitator read (T-0022, 409 draft_changed).
export class DraftChangedError extends Error {}

// postRoomClose fecha a sala com a ata estruturada; por padrão recusa com
// itens abertos (F-0228 critério 5) — allowOpenItems força e registra a
// exceção na própria ata. A string no lugar da ata fecha com o rascunho
// salvo na sala, o atualizado nesse instante (T-0022, use_draft +
// draft_updated_at): outro rascunho salvo depois vira DraftChangedError.
export async function postRoomClose(
  id: string,
  facilitatorId: string,
  minutes: Minutes | string,
  allowOpenItems = false,
): Promise<Room> {
  const payload = typeof minutes === 'string' ? { use_draft: true, draft_updated_at: minutes } : { minutes }
  const r = await fetch(`${base()}/rooms/${encodeURIComponent(id)}/close`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ facilitator_id: facilitatorId, ...payload, allow_open_items: allowOpenItems }),
  })
  if (!r.ok) {
    const body = (await r.json().catch(() => ({}))) as { error?: string; draft_changed?: boolean }
    const message = body.error ?? `HTTP ${r.status}`
    throw body.draft_changed ? new DraftChangedError(message) : new Error(message)
  }
  return (await r.json()) as Room
}

// RoomSession é a capability privada emitida no join (F-0226): quem
// apresenta o session_id fala como o nick — o nick nunca é autoridade.
export type RoomSession = {
  session_id: string
  room_id: string
  nick: string
  bio?: string
  joined_at: string
  last_seq: number
}

export async function joinRoom(
  id: string,
  nick: string,
  bio: string,
): Promise<{ room: Room; session: RoomSession }> {
  const r = await fetch(`${base()}/rooms/${encodeURIComponent(id)}/join`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ nick, bio }),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as { room: Room; session: RoomSession }
}

// resumeRoomSession valida uma capability existente sem gerar novo evento de
// join — é o caminho do reload (F-0226 critério 9).
export async function resumeRoomSession(id: string, sessionID: string): Promise<RoomSession> {
  const r = await fetch(`${base()}/rooms/${encodeURIComponent(id)}/sessions/resume`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ session_id: sessionID }),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as RoomSession
}

// leaveRoom revokes the capability on the server (F-0511) and returns the room
// without the nick among the active participants. A 401 (the capability was
// already revoked) comes as an HTTPError, so the screen can tell it from a
// failure worth retrying.
export async function leaveRoom(id: string, sessionID: string): Promise<Room> {
  const r = await fetch(`${base()}/rooms/${encodeURIComponent(id)}/sessions/leave`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ session_id: sessionID }),
  })
  if (!r.ok) throw new HTTPError(await errorMessage(r), r.status)
  return (await r.json()) as Room
}

export async function sayRoom(id: string, sessionID: string, body: string): Promise<RoomMessage> {
  const r = await fetch(`${base()}/rooms/${encodeURIComponent(id)}/messages`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ session_id: sessionID, body }),
  })
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as RoomMessage
}

// readRoomMessages busca eventos com seq > since; follow=true faz long-poll
// (o servidor segura a resposta até uma novidade ou ~25s de timeout) — é o
// mesmo endpoint usado pelo CLI (`cerne room read --follow`), critério 4.
export async function readRoomMessages(
  id: string,
  since: number,
  follow: boolean,
  signal?: AbortSignal,
  sessionID?: string,
): Promise<RoomMessage[]> {
  const params = new URLSearchParams({ since: String(since) })
  if (follow) params.set('follow', '1')
  // T-0021: read as the session, so its participant shows as listening; a
  // revoked one answers 401 (HTTPError.status).
  const headers: Record<string, string> = sessionID ? { 'X-Room-Session': sessionID } : {}
  const r = await fetch(`${base()}/rooms/${encodeURIComponent(id)}/messages?${params}`, { signal, headers })
  if (!r.ok) throw new HTTPError(await errorMessage(r), r.status)
  return ((await r.json()) as { messages: RoomMessage[] }).messages
}

// ---- agentes de um card (F-0486) ----

// AgentRole is one thing a session — or its subagent — did on the card:
// opened, spec, plan, result, implemented, critic, judge, builder, other,
// worked, or work (a W- that refs it).
export type AgentRole = { kind: string; work?: string; work_title?: string; agent?: string; agent_type?: string; at: string }

// AgentSession is a session of this machine that worked on the card, with
// where it is, read from its transcript (found=false: no transcript here).
export type AgentSession = {
  session: string
  harness: string
  roles: AgentRole[]
  info: { title?: string; cwd?: string; branch?: string; pr?: string; last?: string; found: boolean }
}

// unavailable: the route is missing — `cerne serve` never serves it.
export type FeatureAgents = { sessions: AgentSession[] } | { unavailable: true }

export async function fetchFeatureAgents(id: string): Promise<FeatureAgents> {
  const r = await fetch(`${base()}/features/${encodeURIComponent(id)}/agents`)
  if (r.status === 404) return { unavailable: true }
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as { sessions: AgentSession[] }
}

// --- Ideias (F-0312) ---

// Idea espelha store.Idea: matéria-prima fora do funil — texto e tags
// opcionais, sem spec nem gates.
// F-0419: a ideia tem título (uma linha) e corpo opcional em markdown, como a
// pendência; o servidor normaliza o formato legado (só `text`) ao ler.
export type Idea = {
  id: string
  title: string
  body?: string
  state: 'active' | 'resolved' | 'dropped' | 'promoted'
  facets?: string[]
  components?: string[]
  created_at: string
  updated_at: string
  closed_at?: string
  reason?: string
  promoted_to?: string
  // F-0389: fontes externas que informam a ideia (GET /api/ideas).
  informed_by?: { id: string; title: string; url?: string; state?: string }[]
  // F-0718: pesquisas que informam a ideia, da mais nova para a mais antiga.
  research?: Pick<Research, 'id' | 'title' | 'created_at'>[]
  // F-0449: the outside issue `cerne mirror sync` imported this idea from.
  mirror?: { tracker: string; kind: string; id: string; url: string }
}

// fetchIdeas lista as ideias ativas, mais novas primeiro; 'all' (F-0416)
// traz também as promovidas e descartadas, como `cerne idea list --all`.
// F-0620: search é o `idea list --search` (todas as palavras, sem acento nem caixa).
export async function fetchIdeas(state?: 'all', search?: string): Promise<Idea[]> {
  const q = new URLSearchParams()
  if (state) q.set('state', state)
  if (search) q.set('search', search)
  const qs = q.toString()
  const r = await fetch(`${base()}/ideas${qs ? '?' + qs : ''}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { ideas: Idea[] }).ideas
}

// --- Pendências (F-0334) ---

export type PendingState = 'open' | 'resolved' | 'dropped' | 'promoted'

// Pending espelha store.Pending: um débito conhecido que uma entrega deixou,
// com origem obrigatória (F-0322).
export type Pending = {
  id: string
  title: string
  body?: string
  from: string
  state: PendingState
  facets?: string[]
  components?: string[]
  created_at: string
  updated_at: string
  closed_at?: string
  reason?: string
  promoted_to?: string
}

// fetchPendings é a mesma seleção do `cerne pending list` (abertas por
// padrão; state=all traz todas); um filtro vazio não vira parâmetro.
export async function fetchPendings(f: { state?: string; from?: string; component?: string } = {}): Promise<Pending[]> {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(f)) if (v) q.set(k, v)
  const qs = q.toString()
  const r = await fetch(`${base()}/pendings${qs ? '?' + qs : ''}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { pendings: Pending[] }).pendings
}

// SimilarExists é uma promoção barrada pela guarda de duplicidade (F-0147,
// 409): as parecidas vão junto, para o painel mostrá-las e oferecer forçar.
export class SimilarExists extends Error {
  matches: DupMatch[]
  constructor(message: string, matches: DupMatch[]) {
    super(message)
    this.matches = matches
  }
}

// StaleIdea é uma edição barrada porque a ideia mudou depois da leitura
// (F-0620, 409): idea é a versão atual, para a tela oferecer recarregar.
export class StaleIdea extends Error {
  idea: Idea | undefined
  constructor(message: string, idea?: Idea) {
    super(message)
    this.idea = idea
  }
}

async function postIdea<T>(path: string, body: unknown): Promise<T> {
  const r = await fetch(`${base()}/ideas${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (r.status === 409) {
    const b = (await r.json().catch(() => ({}))) as { error?: string; matches?: DupMatch[]; idea?: Idea }
    if (b.idea) throw new StaleIdea(b.error ?? `HTTP ${r.status}`, b.idea)
    throw new SimilarExists(b.error ?? `HTTP ${r.status}`, b.matches ?? [])
  }
  if (!r.ok) throw new HTTPError(await errorMessage(r), r.status)
  return (await r.json()) as T
}

// createIdea tem o contrato do `cerne idea new`: só o título é exigido, o corpo
// é opcional (F-0419). token identifica o envio (C2): o "Tentar de novo"
// reenvia o mesmo, e o servidor devolve a ideia já capturada em vez de duplicá-la.
export async function createIdea(title: string, body: string, facets: string[], components: string[], token: string): Promise<Idea> {
  return (await postIdea<{ idea: Idea }>('', { title, body, facets, components, token })).idea
}

// dropIdea descarta sem apagar; reason (opcional) aparece no `--all`.
export async function dropIdea(id: string, reason: string): Promise<Idea> {
  return (await postIdea<{ idea: Idea }>(`/${encodeURIComponent(id)}/drop`, { reason })).idea
}

// editIdea troca título e/ou corpo da ideia ativa; updatedAt é a versão que a
// tela leu, e uma ideia mais nova vira StaleIdea (F-0620).
export async function editIdea(id: string, edit: { title: string; body: string }, updatedAt: string): Promise<Idea> {
  return (await postIdea<{ idea: Idea }>(`/${encodeURIComponent(id)}/edit`, { ...edit, updated_at: updatedAt })).idea
}

// restoreIdea traz de volta a ideia descartada (F-0620).
export async function restoreIdea(id: string): Promise<Idea> {
  return (await postIdea<{ idea: Idea }>(`/${encodeURIComponent(id)}/restore`, {})).idea
}

// promoteIdea cria a candidata; module só é exigido com 2+ módulos; force
// passa pela guarda de duplicidade (SimilarExists).
export async function promoteIdea(id: string, module: string, force = false): Promise<{ idea: Idea; feature: Feature }> {
  return postIdea(`/${encodeURIComponent(id)}/promote`, { module, force })
}

// ideaToNote vira a ideia ativa em nota ativa num ato só (F-0571): título,
// corpo e tags herdados, a ideia fecha como resolvida apontando para a nota.
export async function ideaToNote(id: string): Promise<{ idea: Idea; note: Note }> {
  return postIdea(`/${encodeURIComponent(id)}/note`, {})
}

// unpromoteIdea desfaz a promoção (B-0076): a candidata criada é rejeitada e a
// ideia volta a ativa, com o link do issue quando veio do espelho.
export async function unpromoteIdea(id: string): Promise<{ idea: Idea; feature: Feature }> {
  return postIdea(`/${encodeURIComponent(id)}/unpromote`, {})
}

// --- Harness (F-0251) ---

// HarnessItem é uma linha do inventário do harness efetivo: nome, camada de
// origem, estado e comando de correção quando o cerne gerencia o artefato.
export type HarnessItem = {
  class: string
  name: string
  path: string
  origin: string
  state: string
  detail?: string
  fix?: string
  outsideRepo: boolean
  consumers?: string[] | null
}

export type HarnessClass = { name: string; items: HarnessItem[] | null }

export type HarnessLayer = { path: string; readable: boolean; error?: string }

// HarnessGap é um artefato/capacidade que um fornecedor não recebe (F-0259):
// degraded = a superfície não hospeda; missing = instalável, com o fix.
export type HarnessGap = {
  name: string
  class: string
  kind: string
  detail?: string
  fix?: string
}

// HarnessStep é uma instrução da sequência de configuração (F-0662): um
// comando do cerne (run) ou o que só a pessoa faz; command é o que copiar.
export type HarnessStep = { kind: string; text: string; command?: string }

export type HarnessProviderCoverage = {
  provider: string
  detected: boolean
  total: number
  gaps: HarnessGap[] | null
  // state: not_detected, incomplete ou configured; detectedBy: os caminhos
  // procurados no projeto. As três contagens nunca são somadas.
  state: string
  detectedBy: string[]
  counts: { installable: number; unsupported: number; otherSurfaces: number }
  assets: HarnessItem[] | null
  steps: HarnessStep[] | null
}

export type HarnessInventory = {
  version: string
  classes: HarnessClass[]
  layers: HarnessLayer[]
  coverage?: HarnessProviderCoverage[] | null
}

// fetchHarness lê o inventário read-only do harness do projeto ativo.
export async function fetchHarness(): Promise<HarnessInventory> {
  const r = await fetch(`${base()}/harness`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as HarnessInventory
}

// The risk gate's learning (F-0518): the owner's writes, local ui only.

// postRiskFeedback records the owner's answer on a card the risk gate decided;
// with should_have_asked, addPaths and addFacets enter the lists at once.
export async function postRiskFeedback(
  id: string,
  answer: RiskAnswer['answer'],
  reason: string,
  addPaths: string[] = [],
  addFacets: string[] = [],
): Promise<RiskDecision> {
  const r = await fetch(`${base()}/features/${encodeURIComponent(id)}/risk-feedback`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ answer, reason, add_paths: addPaths, add_facets: addFacets }),
  })
  if (!r.ok) throw new HTTPError(await errorMessage(r), r.status)
  return (await r.json()) as RiskDecision
}

// putAcceptMode stores the owner's mark on a card not yet concluded: human,
// auto, or gate (the gate decides).
export async function putAcceptMode(id: string, mode: 'human' | 'auto' | 'gate'): Promise<Feature> {
  const r = await fetch(`${base()}/features/${encodeURIComponent(id)}/accept-mode`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ mode }),
  })
  if (!r.ok) throw new HTTPError(await errorMessage(r), r.status)
  return ((await r.json()) as { feature: Feature }).feature
}

// HoldOutcome (F-0810) is what a hold or a release did: approved by the spec
// review, or what still keeps it from that.
export type HoldOutcome = { approved: boolean; missing?: ApproveImpediment[] }

// HoldFields (F-0811) is the mark's reason and date: a field left out keeps its
// value, '' clears it.
export type HoldFields = { reason?: string; until?: string }

// putHold puts a card on hold or releases it.
export async function putHold(id: string, on: boolean, fields?: HoldFields): Promise<HoldOutcome> {
  const r = await fetch(`${base()}/features/${encodeURIComponent(id)}/hold`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ on, ...fields }),
  })
  if (!r.ok) throw new HTTPError(await errorMessage(r), r.status)
  return (await r.json()) as HoldOutcome
}

export type GateProposal = {
  id: string
  kind: 'relax' | 'tighten'
  setting: string
  add?: string[]
  remove?: string[]
  after: string[]
  cards: string[]
  signals: string[]
  command: string
}

export type RiskGroup = { cards: number; feedback: number; fixed: number; reverted: number }

export type RiskGateView = {
  calibration: { target: number; answers: number; remaining: number; answered: number; matched: number; missed: number }
  questions: string[]
  proposals: GateProposal[]
  stats: { accepted: RiskGroup; held: RiskGroup }
}

// fetchRiskGate reads what the risk gate learned, counting the last days.
export async function fetchRiskGate(days: number): Promise<RiskGateView> {
  const r = await fetch(`${base()}/gate/risk?days=${days}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as RiskGateView
}

// decideGateProposal applies (accepted) or dismisses an open proposal and
// answers with the gate's new view, counting the last days.
export async function decideGateProposal(id: string, decision: 'accepted' | 'dismissed', days: number): Promise<RiskGateView> {
  const r = await fetch(`${base()}/gate/proposals?days=${days}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id, decision }),
  })
  if (!r.ok) throw new HTTPError(await errorMessage(r), r.status)
  return (await r.json()) as RiskGateView
}

// DreamProposal é uma proposta da passada pelas sessões (F-0618): GET
// /api/dream/proposals. current é o que ela mudaria (o corpo da nota ou a linha
// do arquivo de instrução); vazio para uma nota nova. scope personal vive só no
// cache desta máquina.
export interface DreamProposal {
  n: number
  kind: 'new' | 'errata' | 'supersede' | 'merge' | 'retire' | 'instruction' | 'trigger' | 'runbook' | 'conflict' | 'check' | 'lessons'
  scope: 'project' | 'personal'
  title?: string
  target?: string
  target_title?: string // the target note's title, the first of a merge (F-0723)
  line?: string
  text: string
  reason: string
  count: number
  sessions: string[]
  excerpts: { session: string; text: string; url?: string; machine?: string }[] // url: the review comment's link, on a PR ("pr:<n>") (F-0632)
  current: string
  // The pass over the notes (F-0724); absent on a proposal of the sessions.
  from?: 'notes'
  why?: 'in-code' | 'outdated' | 'duplicate' | 'procedure' | 'mixed'
  proof?: { file?: string; entity?: string; note?: string; text?: string }[] // one of the three places
  removed?: string[]
  gist?: string
  source_note?: string // errata de um runbook: a nota de onde veio
  keeps?: string // kind 'runbook' (F-0734): o que fica como nota, quando ela mistura
  note_triggers?: string[] // runbook de uma nota que sai: os gatilhos que deixam de avisar
  // kind 'trigger' (F-0732): a lista nova inteira, ausente quando não muda, e a
  // que a passada leu
  new_when?: string[]
  new_components?: string[]
  // F-0748: os cards que precisaram da nota e não a receberam, os que a
  // aprenderam de novo, e onde a condição nova teria disparado
  missed?: string[]
  relearned?: string[]
  fired?: { cards: number; matched: number; no_record: number }
  when_before?: string[]
  components_before?: string[]
  lost?: { when?: string[]; components?: string[]; links?: string[] } // what the note that stays does not have
  // kind 'conflict' (F-0735): a pergunta e os dois lados; other é o que o OUTRO
  // lado passa a dizer se este valer. sides_seen acompanha sides, um a um.
  question?: string
  settle?: string
  // own e when (F-0740): o texto do próprio lado com o caso em que vale, e a
  // condição; os dois lados têm own, ou nenhum
  sides?: { id: string; quote: string; other: string; stake?: string; gist?: string; removed?: string[]; own?: { text: string; gist?: string; removed?: string[] } }[]
  when?: string
  sides_seen?: { title?: string; current?: string; line?: number }[]
  // kind 'check' (F-0736): a verificação que o card vai pedir
  check?: { rule: string; how: 'test' | 'lint' | 'hook'; where: string; warns?: boolean; message: string; passes: string; fails: string }
  modules?: string[] // B-0169: aceitar esta verificação pede o módulo do card, um destes
  capabilities?: { id: string; path: string }[] // B-0170: o mesmo para a capacidade, com os títulos desde a raiz
  stale_note?: string
  stale_why?: 'inactive' | 'changed' | 'helped' | 'check-open' | 'flow-off' // set: it cannot be accepted now: a note changed, a card of a check holds it, or the feature flow is off
  // helped, noise and feedback are what the cards answered about the note (F-0730), in cards;
  // the two lists name them
  notes?: { id: string; chars: number; deliveries: number; uses: number; helped: number; helped_cards?: string[]; noise: number; noise_cards?: string[]; starred?: number; feedback?: { context: string; helped: number; noise: number; starred?: number }[] }[]
  chars_before?: number // the text of the notes it changes (F-0739); absent when none changes or opens
  unmeasured?: boolean // this machine recorded no delivery, so the zeros say nothing
  cited_files?: string[]
  cited_docs?: string[]
  cites_unread?: boolean
  feedback_unread?: boolean // the event log did not open, so the notes' answers say nothing
  // The decision, on a decided one (F-0738), with what its accept recorded: the
  // entity it made or changed, the note a runbook left, the side that held.
  status?: 'open' | 'accepted' | 'rejected'
  decided_at?: string
  decided_by?: string
  reject_reason?: string
  result?: string
  result_note?: string
  kept?: string
  // kind 'lessons' (F-0752): os cards lidos, e o que a versão nova muda na atual
  lessons?: { cards: string[]; until: string }
  lessons_diff?: { added: string[]; removed: string[]; changed: { before: string; after: string }[] }
  result_also?: string // a segunda nota de "cada um no seu caso" (F-0740)
}

// DreamQueue é a resposta de GET /api/dream/proposals: as abertas, e quantas já
// foram decididas (F-0738). Um servidor antigo não manda os dois números.
export interface DreamQueue {
  proposals: DreamProposal[]
  accepted: number
  rejected: number
  lessons_due?: { component: string; cards: number }[] // páginas de lições que já dá para refazer (F-0752)
}

export async function fetchDreamProposals(): Promise<DreamQueue> {
  const r = await fetch(`${base()}/dream/proposals`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return { accepted: 0, rejected: 0, ...((await r.json()) as Pick<DreamQueue, 'proposals'> & Partial<DreamQueue>) }
}

// fetchDreamDecided lê as aceitas e as rejeitadas, da decisão mais recente para
// a mais antiga (F-0738): só a tela Dreaming pede, e só quando a pessoa abre o
// histórico.
export async function fetchDreamDecided(): Promise<DreamProposal[]> {
  const r = await fetch(`${base()}/dream/decided`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as Pick<DreamQueue, 'proposals'>).proposals
}

// fetchDreamDue lê quantas notas esperam a passada curta (F-0801): só a tela
// Dreaming pede.
export async function fetchDreamDue(): Promise<number> {
  const r = await fetch(`${base()}/dream/due`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return ((await r.json()) as { waiting: number }).waiting
}

// DreamDecision é o que aceitar devolve: o id da nota feita ou mudada, o diff de
// uma instrução e a pasta da memória do agente numa proposta pessoal.
export interface DreamDecision {
  id: string
  diff: string
  memory_dir: string
  also?: string // a segunda nota de "cada um no seu caso" (F-0740)
  record?: string[] // e os comandos que registram a decisão nova
}

// dreamRef é a referência de uma proposta: 4 na fila do projeto, p4 na pessoal
// (as duas numeram à parte).
export const dreamRef = (p: Pick<DreamProposal, 'n' | 'scope'>) => (p.scope === 'personal' ? `p${p.n}` : `${p.n}`)

// DreamCard é o que a pessoa responde sobre o card de uma verificação, quando
// nada o diz: o módulo (B-0169) e a capacidade (B-0170).
export type DreamCard = { module?: string; capability?: string }

// decideDream aceita ou rejeita a proposta ref (POST /api/dream/proposals/{n}/…);
// a recusa (linha sumida, já decidida) volta como erro, sem nada gravado.
export async function decideDream(
  ref: string,
  action: 'accept' | 'reject',
  reason = '',
  keep?: string, // só numa contradição: o lado que vale (F-0735), ou "both" (F-0740)
  card: DreamCard = {}, // só numa verificação
): Promise<({ ok: true } & DreamDecision) | { ok: false; error: string }> {
  const r = await fetch(`${base()}/dream/proposals/${ref}/${action}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ reason, keep, ...card }),
  })
  if (!r.ok) return { ok: false, error: await errorMessage(r) }
  const body = (await r.json()) as Partial<DreamDecision>
  return { ok: true, id: body.id ?? '', diff: body.diff ?? '', memory_dir: body.memory_dir ?? '', also: body.also ?? '', record: body.record ?? undefined }
}

// DashboardReport: GET /api/dashboard (F-0708) — espelho de app.DashboardReport.
// cards com o fluxo de features ligado, base com ele desligado.
export type DashboardIndicator = { value: number | null; previous: number | null; n: number; previous_n: number | null }
export type DashboardColumn = { start: string; total: number; parts: Record<string, number> }
export type DashboardChange = {
  id: string
  title: string
  at: string
  verdict: ProcessVerdict
  guarded: boolean // both quality guards were measured
  code: ProcessMarker['code']
  before: number | null
  after: number | null
  old_sum?: boolean // the medians are by the flat weights (F-0776)
}
export type DashboardItem = { id: string; title: string; weighted: number }
export type DashboardCards = {
  delivered: DashboardColumn[]
  spend: DashboardColumn[]
  spend_old_sum?: boolean // F-0776
  old_sum?: boolean // the totals or the weekly medians are by the old weights
  unpriced?: boolean // a model of these cards has no weights (F-0776)
  cost_weeks: ProcessReport['weeks']
  rework_weeks: ReworkReport['weeks']
  changes: DashboardChange[]
  models: { model: string; weighted: number }[]
  top_cards: DashboardItem[]
}
export type DashboardBase = {
  live_total: number
  created: DashboardColumn[]
  closed_works: DashboardColumn[]
  themes: { component: string; n: number; new: number }[]
  kinds: { kind: string; n: number }[]
  searches: { total: number; read: number; unread: number; no_result: number; no_session: number; pending: number } | null
  notes: { id: string; title: string; count: number; used: number }[]
  use_since: string | null
  work_spend: DashboardColumn[]
  old_sum_works?: number // F-0776
  unpriced?: boolean // a model of these works has no weights (F-0776)
  top_works: DashboardItem[]
  changes: { id: string; title: string; at: string }[]
  agents: { agent: string; calls: number; failed: number }[]
  skills: { name: string; calls: number }[]
  runbooks: { id: string; title: string; runs: number; deviated: number }[]
  gaps: { query: string; count: number }[]
  attention: { unreviewed_notes: number; stalled_runs: string[]; unanswered: number; rarely_queried: boolean }
}
// F-0737: espelho de app.NotesHistory. chars null: um texto não abriu;
// answers null: nenhum card respondeu na semana.
export type NotesMark = { at: string; kind: 'sessions' | 'notes'; pass: boolean; accepted: number }
export type NotesWeek = {
  start: string
  active: number
  in: number
  out: number
  chars: number | null
  marks: NotesMark[]
  // helped_notes and noise_notes are absent on a server before F-0817
  answers: { cards: number; helped: number; noise: number; helped_notes?: number; noise_notes?: number } | null
}
export type NoteRank = { id: string; title: string; helped: number; noise: number; starred?: number }
// the two lists are absent on a server before F-0817
export type NotesHistory = { weeks: NotesWeek[]; answers_since: string; top_helped?: NoteRank[]; top_noise?: NoteRank[] }
export type DashboardReport = {
  days: number
  since: string
  until: string
  previous_since: string
  previous_until: string
  min_sample: number
  bucket: 'week' | 'day'
  indicators: Record<string, DashboardIndicator>
  cards: DashboardCards | null
  base: DashboardBase | null
  dream?: DreamResult | null // sem aceite no período; ausente num servidor antigo (F-0731)
  notes_history?: NotesHistory | null // menos de 2 semanas de notas; ausente num servidor antigo (F-0737)
}

export async function fetchDashboard(days: number): Promise<DashboardReport> {
  const r = await fetch(`${base()}/dashboard?days=${days}`)
  if (!r.ok) throw new Error(await errorMessage(r))
  return (await r.json()) as DashboardReport
}
