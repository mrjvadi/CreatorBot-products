import { useT } from '@kit/i18n'
import { Field } from '@kit/ui'
import { digitsOnly, showDigits } from '../lib/digits'
import { FieldError } from '../pages/ads/FieldError'

type Props = { label: string; hint?: string; value: string; onChange: (v: string) => void; error?: string; unit?: string }

/** A whole number typed in any digits, shown in Persian ones, with its unit and its error under it. */
export function MinutesField({ label, hint, value, onChange, error, unit }: Props) {
  const { t } = useT()
  return (
    <div className="minutes-field">
      <Field label={label} hint={hint}>
        <span className="with-unit">
          <input className="ltr narrow" inputMode="numeric" value={showDigits(value)} aria-invalid={error !== undefined} onChange={(e) => onChange(digitsOnly(e.target.value))} />
          <span className="muted small">{unit ?? t('minutes')}</span>
        </span>
      </Field>
      <FieldError text={error} />
    </div>
  )
}
