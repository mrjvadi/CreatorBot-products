import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Field, Switch } from '@kit/ui'
import { api } from '../../api'
import { sales, type Active, type Trial } from '../../salesApi'
import { Card, Loading, NumberField, OfferState, SaveBar } from './parts'
import { useForm } from '@kit/referral'

export function TrialTab() {
  const { t } = useT()
  const f = useForm<Active<Trial>>(sales.trial, ({ active: _, ...v }) => sales.saveTrial(v))
  const [locations] = useLoad(() => api.locations().catch(() => []), [])
  const d = f.draft
  if (!d) return <Loading state={f.data.state} error={f.data.state === 'error' ? f.data.error : ''} retry={f.reload} />
  return (
    <div className={'page-stack' + (f.dirty ? ' has-sticky' : '')}>
      <Card title={t('Free trial')} lead={t('A trial cannot be renewed and is removed a day after it ends. It is not counted in sales.')} aside={<OfferState active={!!f.stored?.active} enabled={!!f.stored?.enabled} />}>
        <Switch label={t('Offer a free trial')} hint={t('Needs a volume and a length above zero.')} checked={d.enabled} onChange={(enabled) => f.patch({ enabled })} />
        <div className="two-fields">
          <NumberField label={t('Volume (MB)')} hint={t('1024 MB is one GB.')} value={d.mb} onChange={(mb) => f.patch({ mb })} invalid={f.submit.bad('trial_mb')} />
          <NumberField label={t('Length (hours)')} value={d.hours} onChange={(hours) => f.patch({ hours })} invalid={f.submit.bad('trial_hours')} />
        </div>
        <div className="two-fields">
          <NumberField label={t('Trials per person')} value={d.per_user} onChange={(per_user) => f.patch({ per_user })} invalid={f.submit.bad('trial_per_user')} />
          <Field label={t('Location')}>
            <select value={d.location_id} onChange={(e) => f.patch({ location_id: Number(e.target.value) })}>
              <option value={0}>{t('First location that can be sold')}</option>
              {(locations.state === 'ok' ? locations.data : []).map((l) => <option key={l.id} value={l.id}>{l.label}</option>)}
            </select>
          </Field>
        </div>
      </Card>
      <SaveBar dirty={f.dirty} busy={f.submit.busy} onSave={() => void f.save()} onReset={f.reset} error={f.submit.error} />
    </div>
  )
}
