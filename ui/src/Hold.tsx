import type { HoldState } from './api'
import { useT } from './i18n'

// HoldBadge (F-0810) says why a candidate waits. The two states read
// differently: the words carry it, not the colour.
export function HoldBadge({ state }: { state: HoldState | undefined }) {
  const { t } = useT()
  if (!state) return null
  return (
    <span className="badge" title={t.hold.title[state]}>
      {t.hold.badge[state]}
    </span>
  )
}
