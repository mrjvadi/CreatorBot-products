import { useT } from '@kit/i18n'
import { NumberField } from '@kit/discount'
import { money } from '../../lib/fmt'

export { NumberField }
export { Card, Loading, OfferState, SaveBar } from '@kit/referral'

/** An amount of money with its reading in words underneath. */
export function MoneyField({ label, value, onChange, currency = 'IRT', invalid }: { label: string; value: number; onChange: (v: number) => void; currency?: string; invalid?: { 'aria-invalid'?: true } }) {
  const { t } = useT()
  return <NumberField label={label} value={value} onChange={onChange} invalid={invalid} hint={value > 0 ? money(value, currency, t) : undefined} />
}
