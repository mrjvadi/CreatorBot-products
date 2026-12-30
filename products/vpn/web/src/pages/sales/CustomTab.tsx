import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Switch } from '@kit/ui'
import { money } from '../../lib/fmt'
import { sales, type Active, type CustomPlan } from '../../salesApi'
import { Card, Loading, MoneyField, NumberField, OfferState, SaveBar } from './parts'
import { useForm } from '@kit/referral'

const EXAMPLE = { gb: 30, days: 30 }

export function CustomTab() {
  const { t } = useT()
  const f = useForm<Active<CustomPlan>>(sales.custom, ({ active: _, ...v }) => sales.saveCustom(v))
  const d = f.draft
  if (!d) return <Loading state={f.data.state} error={f.data.state === 'error' ? f.data.error : ''} retry={f.reload} />
  const price = d.gb_price_minor * EXAMPLE.gb + d.day_price_minor * EXAMPLE.days
  return (
    <div className={'page-stack' + (f.dirty ? ' has-sticky' : '')}>
      <Card title={t('Custom plan')} lead={t('The customer chooses the volume and the days; the price is worked out from these.')} aside={<OfferState active={!!f.stored?.active} enabled={!!f.stored?.enabled} />}>
        <Switch label={t('Sell a custom plan')} hint={t('Offered only when both prices are above zero.')} checked={d.enabled} onChange={(enabled) => f.patch({ enabled })} />
        <div className="two-fields">
          <MoneyField label={t('Price of each GB')} value={d.gb_price_minor} onChange={(v) => f.patch({ gb_price_minor: v })} invalid={f.submit.bad('custom_gb_price')} />
          <MoneyField label={t('Price of each day')} value={d.day_price_minor} onChange={(v) => f.patch({ day_price_minor: v })} invalid={f.submit.bad('custom_day_price')} />
        </div>
        <div className="two-fields">
          <NumberField label={t('Smallest volume (GB)')} value={d.gb_min} onChange={(v) => f.patch({ gb_min: v })} invalid={f.submit.bad('custom_gb_min')} />
          <NumberField label={t('Largest volume (GB)')} value={d.gb_max} onChange={(v) => f.patch({ gb_max: v })} invalid={f.submit.bad('custom_gb_max')} />
        </div>
        <div className="two-fields">
          <NumberField label={t('Shortest time (days)')} value={d.days_min} onChange={(v) => f.patch({ days_min: v })} invalid={f.submit.bad('custom_days_min')} />
          <NumberField label={t('Longest time (days)')} value={d.days_max} onChange={(v) => f.patch({ days_max: v })} invalid={f.submit.bad('custom_days_max')} />
        </div>
        {price > 0 && <p className="preview-line">{t('Example: {gb} GB for {days} days costs', { gb: n(EXAMPLE.gb), days: n(EXAMPLE.days) })} <b>{money(price, 'IRT', t)}</b></p>}
      </Card>
      <SaveBar dirty={f.dirty} busy={f.submit.busy} onSave={() => void f.save()} onReset={f.reset} error={f.submit.error} />
    </div>
  )
}
