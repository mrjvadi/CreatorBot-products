// What is this bot's own about paying: the free deliveries before the paywall
// and the account balance. The ways of paying are on «Payment methods».
import { useState } from 'react'
import { CreditCard, Save } from 'lucide-react'
import { paymentsApi } from '../../api/payments'
import { useT } from '@kit/i18n'
import { describe, navigate, useLoad } from '@kit/lib'
import { Notice, Skeleton, useToast } from '@kit/ui'
import { WalletSettingsCard } from './WalletSettings'

export function PaymentSettings() {
  const { t } = useT()
  return (
    <div className="page-stack">
      <section className="card">
        <div className="card-head">
          <div>
            <h2>{t('Payment methods')}</h2>
            <p className="lead">{t('Cards, gateways and the other ways your users pay are set up on their own page.')}</p>
          </div>
          <button type="button" className="secondary" onClick={() => navigate('/payment-methods')}>
            <CreditCard aria-hidden /> {t('Payment methods')}
          </button>
        </div>
      </section>
      <FreeQuota />
      <WalletSettingsCard />
    </div>
  )
}

function FreeQuota() {
  const { t } = useT()
  const toast = useToast()
  const [data, reload, setData] = useLoad(() => paymentsApi.freeQuota(), [])
  const [draft, setDraft] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)

  if (data.state === 'loading') return <Skeleton rows={2} />
  if (data.state === 'error') return <Notice kind="error" retry={reload}>{t(data.error)}</Notice>
  const value = draft ?? data.data.free_quota

  async function save() {
    setBusy(true)
    try {
      setData(await paymentsApi.saveFreeQuota(value))
      setDraft(null)
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="card">
      <div className="card-head">
        <div>
          <h2>{t('Free deliveries before the paywall')}</h2>
          <p className="lead">{t('0 means none. Counts every file a user received.')}</p>
        </div>
        <input aria-label={t('Free deliveries before the paywall')} type="number" min={0} className="sell-quota" value={value} onChange={(e) => setDraft(Number(e.target.value))} />
      </div>
      {draft !== null && draft !== data.data.free_quota && (
        <div className="btn-row">
          <button type="button" className="secondary" disabled={busy} onClick={() => setDraft(null)}>
            {t('Discard')}
          </button>
          <button type="button" disabled={busy} onClick={() => void save()}>
            <Save aria-hidden /> {t('Save')}
          </button>
        </div>
      )}
    </section>
  )
}
