import { ArrowRightLeft, CalendarPlus, DatabaseZap, Link2, RefreshCw } from 'lucide-react'
import { date } from '@kit/miniapp/format'
import { useResource } from '@kit/miniapp/resource'
import { useRouter } from '@kit/miniapp/router'
import { Alert, Button, Card, Row } from '@kit/miniapp/ui'
import type { ServiceDetail } from '../api'
import { Loaded, Title } from '../components/Page'
import { StatusBadge, UsageRing } from '../components/ServiceCard'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'
import { useFormat } from '../lib/useFormat'
import { useOrdering } from '../lib/useOrdering'

export function ServiceScreen({ id }: { id: string }) {
  const { api } = useApp()
  const { t } = useT()
  const res = useResource(() => api.service(id), [id])
  return (
    <>
      <Title>{res.data?.title ?? t('service.title')}</Title>
      <Loaded res={res} skeleton={[230, 48, 160]}>
        {(s) => <Content s={s} />}
      </Loaded>
    </>
  )
}

function Content({ s }: { s: ServiceDetail }) {
  const { t } = useT()
  const { push } = useRouter()
  const has = (a: ServiceDetail['actions'][number]) => s.actions.includes(a)
  return (
    <div className="m-stack">
      <Summary s={s} />
      {has('connect') && <Button wide icon={Link2} onClick={() => push('connect', { id: String(s.id) })}>{t('service.connect')}</Button>}
      <Changes s={s} />
    </div>
  )
}

function Summary({ s }: { s: ServiceDetail }) {
  const { t, lang } = useT()
  const { size, daysLeft } = useFormat()
  const left = s.total_bytes === 0 ? t('usage.unlimited') : size(Math.max(0, s.total_bytes - s.used_bytes))
  const facts = [
    [t('service.used'), size(s.used_bytes)],
    [t('service.left'), left],
    [t('service.time'), daysLeft(s.days_left, s.status)],
    [t('service.ends'), s.expires_at ? date(s.expires_at, lang) : '—'],
  ]
  return (
    <Card className="summary">
      <div className="summary-top">
        <span className="m-hint">{s.location}{s.account && <> · <span className="m-ltr">{s.account}</span></>}</span>
        <StatusBadge status={s.status} />
      </div>
      <UsageRing service={s} size={148} />
      <dl className="facts">
        {facts.map(([k, v]) => (
          <div key={k}><dt>{k}</dt><dd>{v}</dd></div>
        ))}
      </dl>
    </Card>
  )
}

function Changes({ s }: { s: ServiceDetail }) {
  const { t } = useT()
  const { total, money } = useFormat()
  const { push } = useRouter()
  const order = useOrdering()
  const text = useErrorText()
  const extend = (kind: string) => push('extend', { id: String(s.id), kind })
  const rows = s.actions.filter((a) => a !== 'connect')
  if (rows.length === 0) return null
  return (
    <>
      <div className="m-card m-list">
        {s.actions.includes('renew') && s.renew && (
          <Row icon={RefreshCw} title={t('service.renew')} sub={order.pending ? t('please_wait') : total(s.renew)} onClick={() => void order.run({ kind: 'renew', service_id: s.id })} />
        )}
        {s.actions.includes('volume') && <Row icon={DatabaseZap} title={t('service.volume')} sub={t('service.volume_price', { price: money(s.extras.gb_price, s.extras.currency) })} onClick={() => extend('volume')} />}
        {s.actions.includes('days') && <Row icon={CalendarPlus} title={t('service.days')} sub={t('service.days_price', { price: money(s.extras.day_price, s.extras.currency) })} onClick={() => extend('days')} />}
        {s.actions.includes('move') && <Row icon={ArrowRightLeft} title={t('service.move')} sub={s.extras.move_fee ? money(s.extras.move_fee, s.extras.currency) : t('free')} onClick={() => extend('move')} />}
      </div>
      {order.error && <Alert>{text(order.error)}</Alert>}
    </>
  )
}
