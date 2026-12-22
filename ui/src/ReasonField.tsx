import { useId } from 'react'
import { useT } from './i18n'

// F-0713: o motivo de voltar um passo, com opções prontas quando a volta as tem.
// pick igual a options.length é "Outro".
export type ReasonValue = { pick: number | null; text: string }

export const EMPTY_REASON: ReasonValue = { pick: null, text: '' }

// A razão a gravar, ou o que falta para haver uma.
export function reasonOf(options: string[], { pick, text }: ReasonValue): { reason?: string; missing?: 'option' | 'text' } {
  const detail = text.trim()
  if (options.length > 0 && pick === null) return { missing: 'option' }
  if (pick !== null && pick < options.length) return { reason: detail ? `${options[pick]}: ${detail}` : options[pick] }
  return detail ? { reason: detail } : { missing: 'text' }
}

export default function ReasonField({
  options,
  value,
  onChange,
  showMissing = false,
  autoFocus = false,
}: {
  options: string[]
  value: ReasonValue
  onChange: (v: ReasonValue) => void
  showMissing?: boolean
  autoFocus?: boolean
}) {
  const { t } = useT()
  const id = useId()
  const missing = showMissing ? reasonOf(options, value).missing : undefined
  const required = options.length === 0 || value.pick === options.length
  return (
    <>
      {options.length > 0 && (
        <fieldset className="reason-options" aria-describedby={missing === 'option' ? id : undefined}>
          <legend>{t.reasonField.legend}</legend>
          {[...options, t.reasonField.other].map((label, i) => (
            <label key={label}>
              <input
                type="radio"
                name={id}
                checked={value.pick === i}
                onChange={() => onChange({ ...value, pick: i })}
                autoFocus={autoFocus && i === 0}
              />
              {label}
            </label>
          ))}
        </fieldset>
      )}
      <label>
        {required ? t.feature.reasonRequired : t.reasonField.detail}
        <textarea
          rows={3}
          value={value.text}
          onChange={(e) => onChange({ ...value, text: e.target.value })}
          aria-required={required}
          aria-invalid={missing === 'text' || undefined}
          aria-describedby={missing === 'text' ? id : undefined}
          autoFocus={autoFocus && options.length === 0}
        />
      </label>
      {missing && (
        <p id={id} className="form-error" role="alert">
          {missing === 'option' ? t.reasonField.needOption : t.reasonField.needText}
        </p>
      )}
    </>
  )
}
