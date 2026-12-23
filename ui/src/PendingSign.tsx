import { useT } from './i18n'

// PendingSign (F-0723) is the triangle with an exclamation mark that says
// something waits for a person's decision. It is only drawn: whoever shows it
// says the count in text beside it.
export default function PendingSign() {
  return (
    <svg className="pending-sign" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false">
      <path className="pending-sign-shape" d="M8 1.9 14.6 13.4a.7.7 0 0 1-.6 1H2a.7.7 0 0 1-.6-1Z" />
      <path className="pending-sign-mark" d="M8 6v3.8M8 12.1v.1" />
    </svg>
  )
}

// Waiting is the sign with how many dream proposals wait: the count for the eye
// where there is room for it, the sentence always for a screen reader.
export function Waiting({ n, count = true }: { n: number; count?: boolean }) {
  const { t } = useT()
  return (
    <span className="waiting">
      <PendingSign />
      {count && <span aria-hidden="true">{n}</span>}
      <span className="sr-only">, {t.dream.waiting(n)}</span>
    </span>
  )
}
