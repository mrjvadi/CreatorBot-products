import { useEffect } from 'react'
import { CreditCard, Server, ShoppingCart, TrendingUp, Users, Wallet } from 'lucide-react'
import { api, type Panel, type Summary } from '../../api'
import { useMe } from '../../App'
import { Progress } from '@kit/chart'
import { useT } from '@kit/i18n'
import { Link, n, useLoad, when } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton, StatTile } from '@kit/ui'
import { MoneyLines, StatusPill } from '../../components/bits'
import { KIND } from '../../lib/kinds'
import { SetupCard } from './SetupCard'

const STATUSES = ['active', 'limited', 'expired', 'disabled', 'on_hold']

export function DashboardPage() {
  const { t, suggestLang } = useT()
  const me = useMe()
  useEffect(() => suggestLang(me.bot_lang), [me.bot_lang, suggestLang])
  const [s, reload] = useLoad(() => (me.perms.stats ? api.summary() : Promise.resolve(null)), [me.perms.stats])
  const [p] = useLoad(() => (me.perms.panels ? api.panels() : Promise.resolve([] as Panel[])), [me.perms.panels])
  return (
    <div className="page-stack">
      <PageHead title={t('Dashboard')} sub={<bdi dir="ltr">@{me.bot_username}</bdi>} />
      {!me.perms.stats && <Notice kind="warn">{t('You do not have permission to see the numbers.')}</Notice>}
      {me.perms.read_only && <Notice kind="info">{t('Your access is view only.')}</Notice>}
      {me.perms.stats && <SetupCard />}
      {s.state === 'loading' && <Skeleton rows={5} />}
      {s.state === 'error' && <Notice kind="error" retry={reload}>{t(s.error)}</Notice>}
      {s.state === 'ok' && s.data && <Tiles s={s.data} panels={p.state === 'ok' ? p.data : null} />}
      <div className="cols">
        {s.state === 'ok' && s.data && <ServiceMix counts={s.data.services} />}
        {p.state === 'ok' && me.perms.panels && <PanelHealth panels={p.data} />}
      </div>
    </div>
  )
}

function Tiles({ s, panels }: { s: Summary; panels: Panel[] | null }) {
  const { t } = useT()
  const active = s.services.active ?? 0
  const live = Object.entries(s.services).filter(([k]) => k !== 'removed').reduce((a, [, v]) => a + v, 0)
  const sellable = panels?.filter((x) => x.enabled) ?? []
  const down = sellable.filter((x) => x.kind !== 'manual' && x.health === 'unhealthy').length
  return (
    <div className="tiles tiles-six">
      <StatTile icon={ShoppingCart} tone="blue" label={t('Sales today')} value={<MoneyLines m={s.sales_today} />} />
      <StatTile icon={TrendingUp} tone="teal" label={t('Sales, last 7 days')} value={<MoneyLines m={s.sales_7d} />} />
      <StatTile icon={Users} tone="violet" label={t('Active services')} value={n(active)} note={t('of {n}', { n: n(live) })} to="/services" />
      <StatTile icon={Wallet} tone="amber" label={t('Money in customer wallets')} value={<MoneyLines m={s.wallet_held} />} />
      <StatTile icon={CreditCard} tone={s.waiting_receipts > 0 ? 'danger' : 'teal'} label={t('Receipts waiting')} value={n(s.waiting_receipts)} note={s.waiting_receipts > 0 ? t('Open the queue to decide') : t('Nothing waiting')} to="/payments" />
      {panels && <StatTile icon={Server} tone={down > 0 ? 'danger' : 'blue'} label={t('Panels answering')} value={n(sellable.length - down)} note={t('of {n}', { n: n(sellable.length) })} to="/panels" />}
    </div>
  )
}

function ServiceMix({ counts }: { counts: Record<string, number> }) {
  const { t } = useT()
  const total = Object.entries(counts).filter(([k]) => k !== 'removed').reduce((a, [, v]) => a + v, 0)
  return (
    <section className="card">
      <div className="card-head">
        <h2>{t('Services by state')}</h2>
        <Link to="/services" className="small">{t('All services')}</Link>
      </div>
      {total === 0 ? (
        <p className="muted">{t('No service has been sold yet.')}</p>
      ) : (
        <ul className="rank-list">
          {STATUSES.filter((k) => (counts[k] ?? 0) > 0).map((k) => (
            <li key={k} className="rankrow two">
              <span className="name"><StatusPill status={k} /></span>
              <span className="val">{n(counts[k] ?? 0)}</span>
              <Progress value={counts[k] ?? 0} max={total} tone={k === 'active' ? 'ok' : k === 'expired' || k === 'disabled' ? 'danger' : 'warn'} ariaLabel={k} />
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function PanelHealth({ panels }: { panels: Panel[] }) {
  const { t } = useT()
  return (
    <section className="card">
      <div className="card-head">
        <h2>{t('Panel health')}</h2>
        <Link to="/panels" className="small">{t('Manage panels')}</Link>
      </div>
      {panels.length === 0 ? (
        <Empty title={t('No panel yet')}><Link to="/panels">{t('Add the first panel')}</Link></Empty>
      ) : (
        <div className="list flush">
          {panels.map((p) => (
            <div key={p.id} className="list-item">
              <div className="grow">
                <div className="title">{p.name}</div>
                <div className="meta"><span>{t(KIND[p.kind] ?? p.kind)}</span><span>{p.health_checked_at ? when(p.health_checked_at) : t('Not checked yet')}</span></div>
              </div>
              {!p.enabled ? <span className="pill">{t('Off')}</span> : <StatusPill status={p.kind === 'manual' ? (p.stock && p.stock.free > 0 ? 'healthy' : 'unhealthy') : p.health} />}
            </div>
          ))}
        </div>
      )}
    </section>
  )
}
