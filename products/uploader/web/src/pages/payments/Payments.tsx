import { useState } from 'react'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { paymentsApi } from '../../api/payments'
import { Notice, PageHead, Tabs } from '@kit/ui'
import { PaymentSettings } from './Settings'
import { Plans } from './Plans'
import { Queue } from './Queue'
import { Subscribers } from './Subscribers'
import './payments.css'

type Tab = 'queue' | 'plans' | 'subscribers' | 'settings'

// Selling access with your own gateways. Every action here is also a bot
// command (/plan, /payset, /payments, /grant, /revoke, /refund).
export function PaymentsPage() {
  const { t } = useT()
  const me = useMe()
  const p = me.perms
  const canPlans = p.settings || p.codes || p.users
  const [tab, setTab] = useState<Tab | null>(null)
  // The counts on the tabs: the same two read endpoints the tabs themselves use.
  const [planList, setPlanCount] = useCount(canPlans ? () => paymentsApi.plans().then((r) => r.plans.length) : null)
  const [subList, setSubCount] = useCount(p.users ? () => paymentsApi.subscribers(true).then((r) => r.subscribers.length) : null)
  const tabs: { key: Tab; label: string; count?: number; ok: boolean }[] = [
    { key: 'queue', label: t('Payments'), ok: p.users },
    { key: 'plans', label: t('Plans'), count: planList ?? undefined, ok: canPlans },
    { key: 'subscribers', label: t('Subscribers'), count: subList ?? undefined, ok: p.users },
    { key: 'settings', label: t('Settings'), ok: p.settings },
  ]
  const shown = tabs.filter((x) => x.ok)
  const current = tab ?? shown[0]?.key

  return (
    <div className="page-stack">
      {current !== 'queue' && <PageHead title={t('Payments')} sub={t('Sell paid access to your own users with your own gateways. The money goes to you; the platform never touches it.')} />}
      {shown.length === 0 && <Notice kind="warn">{t('You do not have permission for this')}</Notice>}
      {shown.length > 0 && current && <Tabs tabs={shown.map(({ key, label, count }) => ({ key, label, count }))} value={current} onChange={setTab} label={t('Payments')} />}
      {current === 'queue' && <Queue />}
      {current === 'plans' && <Plans onCount={setPlanCount} />}
      {current === 'subscribers' && <Subscribers onCount={setSubCount} />}
      {current === 'settings' && <PaymentSettings />}
    </div>
  )
}

function useCount(load: (() => Promise<number>) | null): [number | null, (n: number) => void] {
  const [r] = useLoad(() => (load ? load() : Promise.resolve(-1)), [])
  const [v, setV] = useState<number | null>(null)
  const base = r.state === 'ok' && r.data >= 0 ? r.data : null
  return [v ?? base, setV]
}
