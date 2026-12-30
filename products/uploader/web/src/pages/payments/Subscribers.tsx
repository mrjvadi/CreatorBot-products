import { useState } from 'react'
import { Gift, UserMinus, Users } from 'lucide-react'
import { paymentsApi } from '../../api/payments'
import { useT } from '@kit/i18n'
import { describe, n, useLoad, when } from '@kit/lib'
import { Chip, Confirm, Empty, Field, Notice, Skeleton, useToast } from '@kit/ui'
import { PayDialog } from './Dialog'

// Subscribers, and giving a plan by hand (the bot's /grant and /revoke).
export function Subscribers({ onCount }: { onCount?: (n: number) => void }) {
  const { t } = useT()
  const toast = useToast()
  const [active, setActive] = useState(true)
  const [data, reload] = useLoad(async () => {
    const r = await paymentsApi.subscribers(active)
    if (active) onCount?.(r.subscribers.length)
    return r
  }, [active])
  const [plans] = useLoad(() => paymentsApi.plans(), [])
  const [granting, setGranting] = useState(false)
  const [user, setUser] = useState('')
  const [plan, setPlan] = useState('')
  const [busy, setBusy] = useState(false)
  const [revoking, setRevoking] = useState<{ u: number; p: number } | null>(null)

  async function grant() {
    setBusy(true)
    try {
      await paymentsApi.grant(Number(user), Number(plan))
      toast('ok', t('Plan given'))
      setGranting(false)
      setUser('')
      reload()
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }
  async function revoke() {
    const r = revoking
    setRevoking(null)
    if (!r) return
    try {
      await paymentsApi.revoke(r.u, r.p)
      toast('ok', t('Subscription ended'))
      reload()
    } catch (e) {
      toast('error', t(describe(e)))
    }
  }
  const rows = data.state === 'ok' ? data.data.subscribers : []
  const planList = plans.state === 'ok' ? plans.data.plans : []

  return (
    <div className="page-stack">
      <div className="toolbar">
        <div className="chips" role="group" aria-label={t('Filter')}>
          <Chip pressed={active} onClick={() => setActive(true)}>
            {t('Only active')}
          </Chip>
          <Chip pressed={!active} onClick={() => setActive(false)}>
            {t('All')}
          </Chip>
        </div>
        {data.state === 'ok' && <span className="total">{t('{n} people', { n: n(rows.length) })}</span>}
        <button type="button" onClick={() => { setPlan(String(planList[0]?.id ?? '')); setGranting(true) }} disabled={planList.length === 0}>
          <Gift /> {t('Give a plan')}
        </button>
      </div>
      {data.state === 'loading' && <Skeleton rows={4} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {data.state === 'ok' && rows.length === 0 && (
        <Empty title={t('No subscribers yet')} icon={Users}>
          <p className="muted small">{t('People appear here after a confirmed payment or when you give them a plan.')}</p>
        </Empty>
      )}
      {rows.length > 0 && (
        <section className="card pad-0">
          {rows.map((s) => (
            <div key={s.telegram_id + ':' + s.plan_id} className="sell-row sub">
              <span className={'row-ico ' + (s.active ? 'ok' : '')} aria-hidden>
                <Users />
              </span>
              <div className="sell-main">
                <div className="sell-row-title">
                  <code>{s.telegram_id}</code> · <bdi>{s.plan_title}</bdi>
                </div>
                <div className="sell-meta">
                  <span>
                    {s.lifetime ? t('Lifetime') : <>{t('Until')} {when(s.expires_at)}</>}
                  </span>
                </div>
              </div>
              <div className="sell-side">
                <span className={'pill ' + (s.active ? 'ok' : 'off')}>{s.active ? t('Active') : t('Expired')}</span>
              </div>
              <div className="sell-actions">
                <button type="button" className="ghost icon" onClick={() => setRevoking({ u: s.telegram_id, p: s.plan_id })} aria-label={t('End subscription') + ' ' + s.telegram_id} title={t('End subscription')}>
                  <UserMinus />
                </button>
              </div>
            </div>
          ))}
        </section>
      )}
      <PayDialog open={granting} title={t('Give a plan')} submitLabel={t('Give')} busy={busy} canSubmit={Number(user) > 0 && plan !== ''} onSubmit={grant} onClose={() => setGranting(false)}>
        <Field label={t('Telegram user id')}>
          <input value={user} inputMode="numeric" dir="ltr" onChange={(e) => setUser(e.target.value.replace(/\D/g, ''))} autoFocus />
        </Field>
        <Field label={t('Plan')}>
          <select value={plan} onChange={(e) => setPlan(e.target.value)}>
            {planList.map((p) => (
              <option key={p.id} value={p.id}>
                {p.title}
              </option>
            ))}
          </select>
        </Field>
      </PayDialog>
      <Confirm open={!!revoking} title={t('End this subscription?')} body={t('The user loses access to paid codes right away.')} confirmLabel={t('End subscription')} onConfirm={revoke} onClose={() => setRevoking(null)} />
    </div>
  )
}
