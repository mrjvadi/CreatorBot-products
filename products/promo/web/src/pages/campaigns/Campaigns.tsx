import { useState } from 'react'
import { Megaphone, Plus } from 'lucide-react'
import { bannerApi, type Campaign } from '../../bannerApi'
import { useT } from '@kit/i18n'
import { Link, n, useLoad } from '@kit/lib'
import { Chip, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { CAMPAIGN_FILTERS, type CampaignFilter } from '../../lib/campaignState'
import { CampaignRow } from './CampaignRow'

export function CampaignsPage() {
  const { t } = useT()
  const [data, reload, set] = useLoad(async () => {
    const [campaigns, banners] = await Promise.all([bannerApi.campaigns(), bannerApi.banners()])
    return { campaigns, names: new Map(banners.map((b) => [b.id, b.name])) }
  }, [])
  const [filter, setFilter] = useState<CampaignFilter>('all')
  const list = data.state === 'ok' ? data.data.campaigns : []
  const shown = list.filter((c) => filter === 'all' || c.state === filter)
  const replace = (id: number, next: Campaign | null) => data.state === 'ok' && set({ ...data.data, campaigns: next ? list.map((c) => (c.id === id ? next : c)) : list.filter((c) => c.id !== id) })

  return (
    <div className="page-stack">
      <PageHead title={t('Campaigns')} sub={t('A campaign says which banners go to which channels, and when. A change reaches the sends within a minute.')}>
        <Link to="/campaigns/new" className="btn"><Plus aria-hidden /> {t('New campaign')}</Link>
      </PageHead>
      {data.state === 'loading' && <Skeleton rows={4} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {data.state === 'ok' && list.length > 0 && (
        <div className="chips" role="group" aria-label={t('Show')}>
          {CAMPAIGN_FILTERS.map((f) => (
            <Chip key={f.key} pressed={filter === f.key} count={n(f.key === 'all' ? list.length : list.filter((c) => c.state === f.key).length)} onClick={() => setFilter(f.key)}>{t(f.label)}</Chip>
          ))}
        </div>
      )}
      {data.state === 'ok' && list.length === 0 && (
        <Empty title={t('No campaign yet')} icon={Megaphone}>
          <p className="muted small">{t('Pick banners and channels, set the hours, and the bot does the rest.')}</p>
          <Link to="/campaigns/new" className="btn"><Plus aria-hidden /> {t('New campaign')}</Link>
        </Empty>
      )}
      {data.state === 'ok' && list.length > 0 && shown.length === 0 && <Empty title={t('No campaign in this state')} icon={Megaphone} />}
      {data.state === 'ok' && shown.length > 0 && (
        <div className="pr-grid">
          {shown.map((c) => <CampaignRow key={c.id} campaign={c} names={data.data.names} onChanged={(next) => replace(c.id, next)} />)}
        </div>
      )}
    </div>
  )
}
