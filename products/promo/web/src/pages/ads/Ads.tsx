import { useState } from 'react'
import { Link2, Plus } from 'lucide-react'
import { api, type Ad } from '../../api'
import { useT } from '@kit/i18n'
import { Link, n, useLoad } from '@kit/lib'
import { Chip, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { matches, type StateFilter } from '../../lib/adState'
import { AdRow } from './AdRow'

const FILTERS: { key: StateFilter; label: string }[] = [
  { key: 'all', label: 'All' },
  { key: 'active', label: 'Running' },
  { key: 'waiting', label: 'Waiting' },
  { key: 'ended', label: 'Ended' },
]

export function AdsPage() {
  const { t } = useT()
  const [list, reload, set] = useLoad(() => api.ads(), [])
  const [filter, setFilter] = useState<StateFilter>('all')
  const items = list.state === 'ok' ? list.data : []
  const shown = items.filter((a) => matches(a, filter))
  const replace = (id: number, next: Ad | null) => set(next ? items.map((a) => (a.id === id ? next : a)) : items.filter((a) => a.id !== id))

  return (
    <div className="page-stack">
      <PageHead title={t('Buttons')} sub={t('A change reaches the bots within a minute.')}>
        <Link to="/ads/new" className="btn">
          <Plus aria-hidden /> {t('New button')}
        </Link>
      </PageHead>
      {list.state === 'ok' && items.length > 0 && (
        <div className="chips" role="group" aria-label={t('Show')}>
          {FILTERS.map((f) => (
            <Chip key={f.key} pressed={filter === f.key} onClick={() => setFilter(f.key)} count={n(items.filter((a) => matches(a, f.key)).length)}>
              {t(f.label)}
            </Chip>
          ))}
        </div>
      )}
      {list.state === 'loading' && <Skeleton rows={4} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {list.state === 'ok' && items.length === 0 && (
        <Empty title={t('No button yet')} icon={Link2}>
          <p className="muted small">{t('A button asks people to join a channel. Make one, choose the bots and the hours.')}</p>
          <Link to="/ads/new" className="btn">
            <Plus aria-hidden /> {t('New button')}
          </Link>
        </Empty>
      )}
      {list.state === 'ok' && items.length > 0 && shown.length === 0 && <Empty title={t('No button in this group')} />}
      {shown.length > 0 && (
        <div className="pr-grid">
          {shown.map((a) => (
            <AdRow key={a.id} ad={a} onChanged={(next) => replace(a.id, next)} />
          ))}
        </div>
      )}
    </div>
  )
}
