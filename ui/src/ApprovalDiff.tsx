import { useT } from './i18n'
import { lineDiff } from './lineDiff'

// ApprovalDiff is what changed in the spec since its approval (F-0318): only
// the changed lines. The card page and the Lint screen (F-0726) share it.
export default function ApprovalDiff({ delta }: { delta?: { approved: string; current: string } }) {
  const { t } = useT()
  return (
    <div className="approval-delta">
      <p className="form-error">{t.feature.staleApproval}</p>
      <pre className="proposal-draft-diff">
        {lineDiff(delta?.approved ?? '', delta?.current ?? '')
          .filter((l) => l.kind !== 'same')
          .map((l, i) => (
            <span key={i} className={`diff-${l.kind}`}>
              {(l.kind === 'add' ? '+ ' : '- ') + l.text}
            </span>
          ))}
      </pre>
    </div>
  )
}
