import { AlertCircle } from 'lucide-react'
import { useT } from '@kit/i18n'

/** The sentence for one field, right under it; nothing when the field is fine. */
export function FieldError({ text }: { text: string | undefined }) {
  const { t } = useT()
  if (!text) return null
  return (
    <p className="field-error" role="alert">
      <AlertCircle aria-hidden /> {t(text)}
    </p>
  )
}

export type SectionProps<F> = {
  f: F
  set: (patch: Partial<F>) => void
  errors: Partial<Record<string, string>>
  disabled: boolean
}
