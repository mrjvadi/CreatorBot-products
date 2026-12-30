import { useCallback } from 'react'
import { Gift, Link2, Plus, ShoppingBag, Sparkles } from 'lucide-react'
import { useAction, useResource } from '@kit/miniapp/resource'
import { useRouter } from '@kit/miniapp/router'
import { haptic } from '@kit/miniapp/telegram'
import { Alert, Button, Card, Message, Row } from '@kit/miniapp/ui'
import { date } from '@kit/miniapp/format'
import type { Home as HomeData, Service } from '../api'
import { OrderRow } from '../components/OrderRow'
import { Loaded, Title } from '../components/Page'
import { StatusBadge, UsageRing, useUsageText } from '../components/ServiceCard'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'
import { useFormat } from '../lib/useFormat'

export function Home() {
  const { api, me } = useApp()
  const { t } = useT()
  const res = useResource(api.home, [])
  return (
    <>
      <Title>{t('home.hello', { name: me.me.first_name })}</Title>
      <Loaded res={res} skeleton={[76, 190, 56]}>
        {(home) => <Content home={home} reload={res.reload} />}
      </Loaded>
    </>
  )
}

function Content({ home, reload }: { home: HomeData; reload: () => void }) {
  const { t } = useT()
  const { push, tab } = useRouter()
  const [nearest] = home.services
  return (
    <div className="m-stack">
      {home.announcement && <Alert tone="info">{home.announcement}</Alert>}
      <Balance home={home} />
      {nearest ? <Nearest service={nearest} /> : (
        <Card>
          <Message icon={ShoppingBag} title={t('home.none')}>
            <p>{t('home.none_text')}</p>
            <Button icon={Plus} onClick={() => tab('buy')}>{t('home.buy')}</Button>
          </Message>
        </Card>
      )}
      {home.trial && <Trial reload={reload} />}
      {home.orders.length > 0 && (
        <Card title={t('home.waiting')} className="m-list">
          {home.orders.map((o) => <OrderRow key={o.id} order={o} />)}
        </Card>
      )}
      <div className="m-card m-list">
        {home.services.length > 1 && <Row icon={Link2} title={t('home.all_services')} onClick={() => tab('services')} />}
        <Row icon={Sparkles} title={t('orders.title')} onClick={() => push('orders')} />
      </div>
    </div>
  )
}

function Balance({ home }: { home: HomeData }) {
  const { t } = useT()
  const { total } = useFormat()
  const { push } = useRouter()
  return (
    <Card className="balance">
      <div>
        <span className="m-hint">{t('wallet.balance')}</span>
        {home.balances.map((b) => <strong key={b.currency} className="amount">{total(b)}</strong>)}
      </div>
      <Button variant="secondary" icon={Plus} onClick={() => push('topup')}>{t('wallet.topup')}</Button>
    </Card>
  )
}

function Nearest({ service }: { service: Service }) {
  const { t, lang } = useT()
  const { daysLeft } = useFormat()
  const usage = useUsageText()
  const { push } = useRouter()
  return (
    <Card>
      <button type="button" className="hero" onClick={() => push('service', { id: String(service.id) })}>
        <UsageRing service={service} size={104} />
        <span className="hero-main">
          <StatusBadge status={service.status} />
          <strong>{service.title}</strong>
          <span className="m-hint"><bdi>{service.location}</bdi> · {usage(service)}</span>
          <span className="m-hint">{daysLeft(service.days_left, service.status)}{service.expires_at && ` · ${date(service.expires_at, lang)}`}</span>
        </span>
      </button>
      <Button wide icon={Link2} onClick={() => push('connect', { id: String(service.id) })}>{t('service.connect')}</Button>
    </Card>
  )
}

function Trial({ reload }: { reload: () => void }) {
  const { api } = useApp()
  const { t } = useT()
  const { push } = useRouter()
  const text = useErrorText()
  const take = useAction(useCallback(async () => {
    const { service } = await api.trial()
    haptic('success')
    reload()
    push('connect', { id: String(service.id) })
  }, [api, push, reload]))
  return (
    <Card>
      <div className="trial">
        <span className="m-row-icon ok"><Gift aria-hidden /></span>
        <span className="m-row-main"><strong>{t('trial.title')}</strong><span className="m-hint">{t('trial.text')}</span></span>
        <Button variant="secondary" busy={take.pending} onClick={() => void take.run()}>{t('trial.take')}</Button>
      </div>
      {take.error && <Alert>{text(take.error)}</Alert>}
    </Card>
  )
}
