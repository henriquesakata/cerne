import { Fragment, type ReactNode } from 'react'

// withCode renders `text` with the backticked spans as <code>.
export function withCode(text: string): ReactNode {
  return text.split('`').map((part, i) => (i % 2 === 1 ? <code key={i}>{part}</code> : <Fragment key={i}>{part}</Fragment>))
}
