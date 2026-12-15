import { type DocWrite } from './api'
import { useT } from './i18n'

// DocAuthors (F-0375, F-0621): quem escreveu o documento primeiro e, quando a
// última escrita é de outro autor, a última alteração. Datas em UTC, as mesmas
// do `cerne show`. Sem escrita gravada (anterior ao carimbo), nada: nenhum
// autor é inventado. Usada nas páginas de feature, nota, runbook e decisão.
export default function DocAuthors({ writes }: { writes: DocWrite[] }) {
  const { t, lang } = useT()
  if (writes.length === 0) return null
  const who = (w: DocWrite) =>
    w.model && w.provider
      ? `${w.provider}/${w.model}`
      : w.model || w.provider || (w.source === 'human' ? t.feature.writerHuman : t.feature.writerUnknown)
  const when = (w: DocWrite) => new Date(w.at).toLocaleDateString(lang, { timeZone: 'UTC' })
  const first = writes[0]
  const last = writes[writes.length - 1]
  let line = t.feature.writtenBy(who(first), when(first))
  if (who(last) !== who(first)) line += ' · ' + t.feature.lastEdit(who(last), when(last))
  return <p className="doc-authors doc-updated muted">{line}</p>
}
