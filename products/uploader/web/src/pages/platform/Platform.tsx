// PlatformSeats lists the membership buttons the platform may use on this
// bot. They are shown wherever the renter edits their own locks or slots, as
// locked rows: no inputs, no delete. Two kinds: seats creator owns on a free
// bot (the price of the plan; the first is the main sponsor) and seats the
// renter granted in settings (their choice, their income). Each row also
// says how the lock performed.

import { Lock, Star, UserCheck } from 'lucide-react'
import type { LockStats, PlatformSeat } from '../../api'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'

export function LockNumbers({ stats }: { stats?: LockStats }) {
  const { t } = useT()
  if (!stats) return null
  return (
    <span className="lock-stats muted small" title={t('Sent {sent} · joined {joined} · inside now {inside} · left {left}', { sent: n(stats.sent), joined: n(stats.joined), inside: n(stats.inside), left: n(stats.left) })}>
      <UserCheck size={12} aria-hidden /> {t('{joined} joined · {inside} inside', { joined: n(stats.joined), inside: n(stats.inside) })}
      {stats.left > 0 && <span> · {t('{left} left', { left: n(stats.left) })}</span>}
    </span>
  )
}

export function PlatformSeats({ seats }: { seats: PlatformSeat[] }) {
  const { t } = useT()
  if (!seats || seats.length === 0) return null
  const owned = seats.filter((s) => !s.offered).length
  const granted = seats.length - owned
  return (
    <>
      <p className="muted small">
        {owned > 0 && t('The platform rents {n} button(s) on this bot; they are always shown to users and cannot be removed here.', { n: n(owned) })}
        {owned > 0 && granted > 0 && ' '}
        {granted > 0 && t('You granted the platform {n} button(s) in settings; change the number there.', { n: n(granted) })}
      </p>
      {seats.map((s, i) => {
        const Icon = s.main ? Star : Lock
        return (
          <div className="lock platform" key={i}>
            <div className="seat">
              <Icon size={16} aria-hidden />
              <span className="grow" style={{ minWidth: 0 }}>
                {s.reserved ? <span className="muted">{s.offered ? t('Waiting for a sponsor') : t('Reserved for the platform')}</span> : s.title || <span className="muted">{t('no title')}</span>}
                {s.url && (
                  <a className="ltr muted small" href={s.url} target="_blank" rel="noreferrer" style={{ display: 'block', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {s.url}
                  </a>
                )}
                {!s.reserved && <LockNumbers stats={s.stats} />}
              </span>
              <span className={'pill' + (s.main ? ' ok' : '')}>{s.main ? t('Main sponsor') : s.offered ? t('Granted by you') : t('Platform button')}</span>
            </div>
          </div>
        )
      })}
    </>
  )
}
