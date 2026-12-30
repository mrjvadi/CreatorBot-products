import { useState } from 'react'
import { CreditCard } from 'lucide-react'
import { paymentsApi } from '../../../api/payments'
import { useT } from '@kit/i18n'
import { describe, Link, useLoad } from '@kit/lib'
import { InstantTag, Notice, useToast } from '@kit/ui'
import type { SlotContribution } from '../../../slots'
import type { CodeSlotContext } from '../slots'

// On a code: who may open it. Free, any active subscription, or one plan.
// Same as the bot's /paywall. The server refuses an unknown plan.
function PaywallCard({ code, canEdit, onChanged }: CodeSlotContext) {
  const { t } = useT()
  const toast = useToast()
  const [plans] = useLoad(() => paymentsApi.plans(), [])
  const [busy, setBusy] = useState(false)
  if (plans.state === 'error') return null // no right to see plans (or payments are not available)
  const list = plans.state === 'ok' ? plans.data.plans : []
  const current = code.entitlement || ''
  const known = current === '' || current === 'any' || list.some((p) => 'plan:' + p.id === current)

  async function change(v: string) {
    setBusy(true)
    try {
      onChanged(await paymentsApi.setPaywall(code.slug, v))
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card span-6 sell-paywall">
      <h2>
        <CreditCard /> {t('Paid access')} <InstantTag />
      </h2>
      <p className="lead">{t('Who can open this code.')}</p>
      <label className="field">
        <span className="field-label">{t('Access')}</span>
        <select value={known ? current : 'other'} disabled={!canEdit || busy || plans.state !== 'ok'} onChange={(e) => change(e.target.value)}>
          <option value="">{t('Free for everyone')}</option>
          <option value="any">{t('Any active subscription')}</option>
          {list.map((p) => (
            <option key={p.id} value={'plan:' + p.id}>
              {t('Only plan')}: {p.title}
            </option>
          ))}
          {!known && <option value="other">{current}</option>}
        </select>
      </label>
      {current !== '' && list.length === 0 && plans.state === 'ok' && (
        <Notice kind="warn">
          {t('No plan is on sale, so nobody can buy access.')} <Link to="/payments">{t('Open payments')}</Link>
        </Notice>
      )}
      {current === '' && (
        <p className="muted small">
          {t('Create plans and switch on a payment method first.')} <Link to="/payments">{t('Open payments')}</Link>
        </p>
      )}
    </section>
  )
}

const c: SlotContribution<CodeSlotContext> = { slot: 'cards', section: 'access', order: 40, render: (ctx) => <PaywallCard {...ctx} /> }
export default c
