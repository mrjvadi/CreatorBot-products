import { Progress } from '@kit/chart'
import { useT } from '@kit/i18n'
import { n, when } from '@kit/lib'
import type { Service } from '../../api'
import { StatusPill } from '../../components/bits'
import { daysLeft, gb, handle } from '../../lib/fmt'
import { Dot } from './parts'

/**
 * Services as rows (cards on a phone): account, product, used of total, days
 * left and when it was last seen. With `selected` each row gets a checkbox.
 */
export function ServiceRows({ items, showUser, selected, onToggle }: { items: Service[]; showUser: boolean; selected?: Set<number>; onToggle?: (id: number) => void }) {
  const { t } = useT()
  return (
    <div className="list">
      {items.map((s) => {
        const left = daysLeft(s.expires_at)
        return (
          <div key={s.id} className={'list-item service-row' + (selected?.has(s.id) ? ' picked' : '')}>
            {selected && onToggle && (
              <label className="pick" aria-label={t('Select {name}', { name: s.username })}>
                <input type="checkbox" checked={selected.has(s.id)} onChange={() => onToggle(s.id)} />
              </label>
            )}
            <div className="grow">
              <div className="title">
                <a href={'#/services/' + s.id} className="plain">{s.product_title}</a>{' '}
                {s.trial && <span className="pill violet">{t('Trial')}</span>}{' '}
                <bdi dir="ltr" className="muted small">{s.username}</bdi>
                {s.note && <span className="note-mark" title={s.note}> · {s.note}</span>}
              </div>
              <div className="meta">
                {showUser && <a href={'#/users/' + s.user_id}>{handle(s.user_name || s.user_id)}</a>}
                <span>{s.location}</span>
                <span>{left === null ? t('No expiry') : left < 0 ? t('Ended {n} days ago', { n: n(-left) }) : t('{n} days left', { n: n(left) })}</span>
                {s.expires_at && <span className="desktop-inline">{when(s.expires_at)}</span>}
                <span>{s.online ? <Dot on label={t('Online now')} /> : s.online_at ? t('Last seen {when}', { when: when(s.online_at) }) : t('Never connected')}</span>
              </div>
              <div className="usage">
                <Progress value={s.used_bytes} max={s.volume_bytes || s.used_bytes || 1} auto={s.volume_bytes > 0} ariaLabel={t('Used volume')} size="sm" />
                <span className="small num">{gb(s.used_bytes, t)} / {gb(s.volume_bytes, t, true)}</span>
              </div>
            </div>
            <StatusPill status={s.status} />
          </div>
        )
      })}
    </div>
  )
}
