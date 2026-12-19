import { type DocWrite } from './api'
import { useT } from './i18n'

// DocAuthors (F-0375, F-0621): quem escreveu o documento primeiro e, quando a
// última escrita é de outro autor, a última alteração. Datas em UTC, as mesmas
// do `cerne show`. Sem escrita gravada (anterior ao carimbo), nada: nenhum
// autor é inventado. Usada nas páginas de feature, nota, runbook, decisão e
// pesquisa; o esforço (F-0670) vem depois do modelo.
// No cabeçalho de nota, runbook e decisão (inline), a linha é mais uma das
// linhas de proveniência ao lado da conferência e das fontes: mesmo corpo e
// mesmo ritmo delas (.feature-note), não o rodapé do documento da feature.
export default function DocAuthors({ writes, inline = false }: { writes: DocWrite[]; inline?: boolean }) {
  const { t, lang } = useT()
  if (writes.length === 0) return null
  const name = (w: DocWrite) =>
    w.model && w.provider
      ? `${w.provider}/${w.model}`
      : w.model || w.provider || (w.source === 'human' ? t.feature.writerHuman : t.feature.writerUnknown)
  // F-0670: o esforço acompanha o modelo, como no `cerne show`.
  const who = (w: DocWrite) => (w.model && w.effort ? t.feature.withEffort(name(w), w.effort) : name(w))
  const when = (w: DocWrite) => new Date(w.at).toLocaleDateString(lang, { timeZone: 'UTC' })
  const first = writes[0]
  const last = writes[writes.length - 1]
  let line = t.feature.writtenBy(who(first), when(first))
  if (who(last) !== who(first)) line += ' · ' + t.feature.lastEdit(who(last), when(last))
  return <p className={inline ? 'doc-authors feature-note' : 'doc-authors doc-updated muted'}>{line}</p>
}
