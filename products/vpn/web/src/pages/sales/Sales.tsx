import type { ReactNode } from 'react'
import { DiscountsPanel } from '@kit/discount'
import { useT } from '@kit/i18n'
import { navigate } from '@kit/lib'
import { ReferralPanel } from '@kit/referral'
import { PageHead, Tabs } from '@kit/ui'
import { useMe } from '../../App'
import { call, type Perms } from '../../api'
import { ProductsPage } from '../products/Products'
import { CustomTab } from './CustomTab'
import { saleMoney } from './money'
import { PaymentTab } from './PaymentTab'
import { TrialTab } from './TrialTab'

function Discounts() {
  const me = useMe()
  return <DiscountsPanel call={call} money={saleMoney} canSwitch={me.perms.settings} emptyHint="Customers type a code on the payment screen of a new service or a renewal." />
}

function Invitations() {
  const me = useMe()
  return <ReferralPanel call={call} money={saleMoney} totals={me.perms.payments} userPath={(id) => `/users/${id}`}
    lead="A customer shares their link; they get a share of what the invited person pays, into their wallet." />
}

const TABS: { key: string; label: string; perm: keyof Perms; render: () => ReactNode }[] = [
  { key: 'plans', label: 'Plans', perm: 'catalog', render: () => <ProductsPage /> },
  { key: 'custom', label: 'Custom plan', perm: 'settings', render: () => <CustomTab /> },
  { key: 'discounts', label: 'Discount codes', perm: 'catalog', render: () => <Discounts /> },
  { key: 'trial', label: 'Free trial', perm: 'settings', render: () => <TrialTab /> },
  { key: 'referral', label: 'Referral', perm: 'settings', render: () => <Invitations /> },
  { key: 'payment', label: 'Payment methods', perm: 'settings', render: () => <PaymentTab /> },
]

export function SalesPage({ tab }: { tab: string }) {
  const { t } = useT()
  const me = useMe()
  const tabs = TABS.filter((x) => me.perms[x.perm])
  const current = tabs.find((x) => x.key === tab) ?? tabs[0]
  return (
    <div className="page-stack sales-page">
      <PageHead title={t('Plans and sales')} />
      <Tabs sticky label={t('Plans and sales')} tabs={tabs.map((x) => ({ key: x.key, label: t(x.label) }))} value={current?.key ?? ''} onChange={(k) => navigate(`/sales/${k}`)} />
      {current?.render()}
    </div>
  )
}
