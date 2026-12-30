import { useT } from '@kit/i18n'
import { Field } from '@kit/ui'
import { api } from '../../api'
import { digits, money } from '../../lib/fmt'
import { Card, Loading, SaveBar } from './parts'
import { useForm } from '@kit/referral'

type Values = { card_number: string; card_holder: string; min_topup: string; stars_rate: string }
const KEYS: (keyof Values)[] = ['card_number', 'card_holder', 'min_topup', 'stars_rate']

const load = async (): Promise<Values> => {
  const items = await api.settings()
  const value = (k: keyof Values) => items.find((s) => s.key === k)?.value ?? ''
  return { card_number: value('card_number'), card_holder: value('card_holder'), min_topup: value('min_topup'), stars_rate: value('stars_rate') }
}

export function PaymentTab() {
  const { t } = useT()
  const f = useForm<Values>(load, async (v) => {
    const items = await api.saveSettings(Object.fromEntries(KEYS.map((k) => [k, v[k]])))
    return { ...v, ...Object.fromEntries(items.filter((s) => (KEYS as string[]).includes(s.key)).map((s) => [s.key, s.value])) }
  })
  const d = f.draft
  if (!d) return <Loading state={f.data.state} error={f.data.state === 'error' ? f.data.error : ''} retry={f.reload} />
  const on = (ok: boolean) => <span className={'pill ' + (ok ? 'ok' : '')}>{ok ? t('Offered in the bot') : t('Off')}</span>
  return (
    <div className={'page-stack' + (f.dirty ? ' has-sticky' : '')}>
      <Card title={t('Card to card')} lead={t('The customer sends a photo of the receipt and an admin approves it.')} aside={on(!!f.stored?.card_number)}>
        <div className="two-fields">
          <Field label={t('Card number')} hint={t('Empty turns card payment off.')}>
            <input className="ltr" inputMode="numeric" value={d.card_number} onChange={(e) => f.patch({ card_number: digits(e.target.value).slice(0, 19) })} {...f.submit.bad('card_number')} />
          </Field>
          <Field label={t('Name on the card')}>
            <input value={d.card_holder} maxLength={200} onChange={(e) => f.patch({ card_holder: e.target.value })} {...f.submit.bad('card_holder')} />
          </Field>
        </div>
      </Card>
      <Card title={t('Telegram Stars')} lead={t('Paid inside Telegram, without a receipt.')} aside={on(Number(f.stored?.stars_rate || 0) > 0)}>
        <Field label={t('Price units per Star')} hint={Number(d.stars_rate) > 0 ? t('1 Star = {amount}', { amount: money(Number(d.stars_rate), 'IRT', t) }) : t('0 turns Stars off.')}>
          <input className="ltr" inputMode="numeric" value={d.stars_rate} placeholder="0" onChange={(e) => f.patch({ stars_rate: digits(e.target.value) })} {...f.submit.bad('stars_rate')} />
        </Field>
      </Card>
      <Card title={t('Wallet')} lead={t('Customers can also pay from their wallet balance.')}>
        <Field label={t('Smallest top-up')} hint={Number(d.min_topup) > 0 ? money(Number(d.min_topup), 'IRT', t) : t('0 means no minimum.')}>
          <input className="ltr" inputMode="numeric" value={d.min_topup} placeholder="0" onChange={(e) => f.patch({ min_topup: digits(e.target.value) })} {...f.submit.bad('min_topup')} />
        </Field>
      </Card>
      <SaveBar dirty={f.dirty} busy={f.submit.busy} onSave={() => void f.save()} onReset={f.reset} error={f.submit.error} />
    </div>
  )
}
