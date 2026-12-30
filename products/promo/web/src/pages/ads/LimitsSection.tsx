import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Field } from '@kit/ui'
import { digitsOnly, showDigits } from '../../lib/digits'
import { MAX_PRIORITY, type Form } from '../../lib/adForm'
import { FieldError, type SectionProps } from './FieldError'

/** Priority and the two limits. */
export function LimitsSection({ f, set, errors }: SectionProps<Form>) {
  const { t } = useT()
  return (
    <section className="card" aria-labelledby="ad-limits">
      <div className="card-head">
        <h2 id="ad-limits">{t('Order and limit')}</h2>
      </div>
      <div className="field-row">
        <Field label={t('Priority')} hint={t('0 to {max}. A bigger number is shown first when a bot has more buttons than it may show.', { max: n(MAX_PRIORITY) })}>
          <input className="ltr" inputMode="numeric" value={showDigits(f.priority)} aria-invalid={!!errors.priority} onChange={(e) => set({ priority: digitsOnly(e.target.value) })} />
          <FieldError text={errors.priority} />
        </Field>
        <Field label={t('Stop after this many joins')} hint={t('Empty means no limit. The button ends by itself when the number is reached.')}>
          <input className="ltr" inputMode="numeric" placeholder={t('No limit')} value={showDigits(f.stopAfter)} aria-invalid={!!errors.stopAfter} onChange={(e) => set({ stopAfter: digitsOnly(e.target.value) })} />
          <FieldError text={errors.stopAfter} />
        </Field>
        <Field label={t('Stop after this many people saw it')} hint={t('Empty means no limit. Only the bots that report who saw a button are counted.')}>
          <input className="ltr" inputMode="numeric" placeholder={t('No limit')} value={showDigits(f.stopViews)} aria-invalid={!!errors.stopViews} onChange={(e) => set({ stopViews: digitsOnly(e.target.value) })} />
          <FieldError text={errors.stopViews} />
        </Field>
      </div>
    </section>
  )
}
