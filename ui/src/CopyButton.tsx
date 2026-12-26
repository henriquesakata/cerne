import { useState } from 'react'
import { useT } from './i18n'

// The copy button of a code block (F-0247), shared with a diagram's (F-0761).
export default function CopyButton({ text }: { text: () => string }) {
  const [copied, setCopied] = useState(false)
  const { t } = useT()

  // O `?.` curto-circuita a cadeia inteira, então clipboard ausente (contexto
  // inseguro) não lança; o catch cobre permissão negada. Em nenhum dos dois
  // casos o estado de confirmação liga (critério 6).
  const copy = () => {
    navigator.clipboard
      ?.writeText(text())
      .then(() => {
        setCopied(true)
        setTimeout(() => setCopied(false), 2000)
      })
      .catch(() => {})
  }

  return (
    <button type="button" className="code-copy" aria-label={t.common.copyBlock} onClick={copy}>
      {copied ? t.common.copied : t.common.copy}
    </button>
  )
}
