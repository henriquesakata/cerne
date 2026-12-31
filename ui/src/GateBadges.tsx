import type { Feature } from './api'
import { useT } from './i18n'
import { KIND_NAMES } from './MirrorBadge'

// GateBadges (F-0515) mark a card that crossed the approve or the accept gate
// with no human act ([gates] approve/accept = "auto"), on the kanban card and
// the feature page. The acceptance on merge (F-0488) keeps its own label. A
// card the risk gate accepted (F-0516) shows its measurements on hover. The
// owner's accept mode (F-0518) shows too: passing alone is the warning. A card
// the risk gate holds (F-0521) says why: the reasons are in the title and the
// accessible name. A card the tracker approved (F-0567) names the issue, with
// the approval status on hover. A bug an independent check approved (F-0789)
// has its own badge, and so has one the spec review approved (F-0810), with the
// round's file on hover.
export default function GateBadges({ feature }: { feature: Pick<Feature, 'state' | 'approved_via' | 'approved_review' | 'approved_status' | 'mirror' | 'accepted_via' | 'accepted_risk' | 'accept_mode' | 'held_risk'> }) {
  const { t } = useT()
  return (
    <>
      {feature.accept_mode === 'human' && <span className="badge">{t.riskGate.modes.human}</span>}
      {feature.accept_mode === 'auto' && <span className="badge badge-auto">{t.riskGate.modes.auto}</span>}
      {feature.approved_via === 'auto' && <span className="badge badge-auto">{t.kanban.approvedAuto}</span>}
      {feature.approved_via === 'check' && <span className="badge">{t.kanban.approvedCheck}</span>}
      {feature.approved_via === 'review' && (
        <span className="badge" title={feature.approved_review}>
          {t.kanban.approvedReview}
        </span>
      )}
      {feature.approved_via === 'tracker' && feature.mirror && (
        <span className="badge" title={feature.approved_status}>
          {t.kanban.approvedTracker(KIND_NAMES[feature.mirror.kind] ?? feature.mirror.kind, feature.mirror.id)}
        </span>
      )}
      {feature.accepted_via === 'auto' && <span className="badge badge-auto">{t.kanban.acceptedAuto}</span>}
      {feature.accepted_via === 'risk' && (
        <span className="badge badge-risk" title={feature.accepted_risk}>
          {t.kanban.acceptedRisk}
        </span>
      )}
      {feature.state === 'implemented' && feature.held_risk && feature.held_risk.length > 0 && (
        <span
          className="badge badge-held"
          role="note"
          title={feature.held_risk.join('\n')}
          aria-label={`${t.kanban.heldRisk}: ${feature.held_risk.join('; ')}`}
        >
          {t.kanban.heldRisk}
        </span>
      )}
    </>
  )
}
