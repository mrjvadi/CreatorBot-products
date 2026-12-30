// A service in three sizes: the ring with its figures, a list row, the status.

import { Infinity as InfinityIcon } from 'lucide-react'
import { num } from '@kit/miniapp/format'
import { Badge, Ring, Row, type Tone } from '@kit/miniapp/ui'
import type { Service, ServiceStatus } from '../api'
import { useT } from '../i18n'
import { toneOf } from '../lib/service'
import { useFormat } from '../lib/useFormat'

const STATUS_TONE: Record<ServiceStatus, Tone> = { active: 'ok', on_hold: 'info', disabled: 'muted', expired: 'danger', limited: 'danger' }

export function StatusBadge({ status }: { status: ServiceStatus }) {
  const { t } = useT()
  return <Badge tone={STATUS_TONE[status]}>{t(`status.${status}`)}</Badge>
}

export function UsageRing({ service, size }: { service: Service; size: number }) {
  const { t } = useT()
  const { size: bytes } = useFormat()
  const pct = service.percent
  const small = size < 80
  return (
    <Ring percent={pct} tone={toneOf(service)} size={size} label={pct === null ? t('usage.unlimited') : t('usage.percent', { n: num(pct) })}>
      {pct === null ? <InfinityIcon className="ring-inf" aria-hidden /> : <strong className={small ? 'ring-small' : 'ring-big'}>{num(pct)}%</strong>}
      {!small && <span className="m-hint">{pct === null ? bytes(service.used_bytes) : t('usage.used')}</span>}
    </Ring>
  )
}

/** "12 GB of 30 GB", or what was used when there is no limit. */
export function useUsageText() {
  const { t } = useT()
  const { size } = useFormat()
  return (s: Service) => (s.total_bytes === 0 ? t('usage.used_unlimited', { used: size(s.used_bytes) }) : t('usage.of', { used: size(s.used_bytes), total: size(s.total_bytes) }))
}

export function ServiceRow({ service, onClick }: { service: Service; onClick: () => void }) {
  const { daysLeft } = useFormat()
  const usage = useUsageText()
  return (
    <Row
      lead={<UsageRing service={service} size={48} />}
      title={service.title}
      sub={`\u2068${service.location}\u2069 · ${usage(service)} · ${daysLeft(service.days_left, service.status)}`}
      extra={<StatusBadge status={service.status} />}
      onClick={onClick}
    />
  )
}
