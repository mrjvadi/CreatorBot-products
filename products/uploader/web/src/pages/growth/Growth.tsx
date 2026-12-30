import type { ReactNode } from 'react'
import { DiscountsPanel } from '@kit/discount'
import { useT } from '@kit/i18n'
import { navigate } from '@kit/lib'
import { ReferralPanel } from '@kit/referral'
import { PageHead, Tabs } from '@kit/ui'
import { useMe } from '../../App'
import { call } from '../../api/core'
import type { Perms } from '../../api'
import { saleMoney } from './money'

function Discounts() {
  return <DiscountsPanel call={call} money={saleMoney} canSwitch emptyHint="Buyers type a code when they buy a plan, a series or an episode." />
}

function Invitations() {
  const me = useMe()
  return (
    <ReferralPanel call={call} money={saleMoney} totals={me.perms.users} userPath={(id) => `/wallet/${id}`}
      lead="A user shares their link; they get a share of what the invited person buys, into their wallet." />
  )
}

const TABS: { key: string; label: string; perm: keyof Perms; render: () => ReactNode }[] = [
  { key: 'discounts', label: 'Discount codes', perm: 'settings', render: () => <Discounts /> },
  { key: 'referral', label: 'Referral', perm: 'settings', render: () => <Invitations /> },
]

export function GrowthPage({ tab }: { tab: string }) {
  const { t } = useT()
  const me = useMe()
  const tabs = TABS.filter((x) => me.perms[x.perm])
  const current = tabs.find((x) => x.key === tab) ?? tabs[0]
  return (
    <div className="page-stack">
      <PageHead title={t('Discounts and invitations')} />
      <Tabs label={t('Discounts and invitations')} tabs={tabs.map((x) => ({ key: x.key, label: t(x.label) }))} value={current?.key ?? ''} onChange={(k) => navigate(`/growth/${k}`)} />
      {current?.render()}
    </div>
  )
}
