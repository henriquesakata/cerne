import type { ResolvedSetting } from './api'
import { useT } from './i18n'

// The values other worktrees keep for a key (F-0728): up to 3, the rest
// counted. name is the key, where no row names it (the AI panel).
export default function Elsewhere({ items = [], fmt, name }: { items: ResolvedSetting['elsewhere']; fmt?: (v: unknown) => string; name?: string }) {
  const { t } = useT()
  const ts = t.settings
  if (items.length === 0) return null
  const show = fmt ?? ((v: unknown) => (v === '' ? ts.empty : String(v)))
  return (
    <div className="settings-elsewhere">
      {name && <code>{name}</code>}
      {name && ' — '}
      {ts.elsewhere(items.length)}
      <ul>
        {items.slice(0, 3).map((e) => (
          <li key={e.dir}>{ts.elsewhereAt(show(e.value), e.dir, e.branch)}</li>
        ))}
        {items.length > 3 && <li>{ts.elsewhereMore(items.length - 3)}</li>}
      </ul>
    </div>
  )
}
