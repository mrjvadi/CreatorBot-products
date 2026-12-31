import { Image, Plus, Send } from 'lucide-react'
import { bannerApi } from '../../bannerApi'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { Link, useLoad } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { BannerRow } from './BannerRow'
import { NewBannerGuide } from './NewBannerGuide'

export function BannersPage() {
  const { t } = useT()
  const me = useMe()
  const [data, reload, set] = useLoad(async () => {
    const [banners, campaigns] = await Promise.all([bannerApi.banners(), bannerApi.campaigns()])
    return { banners, campaigns }
  }, [])
  const items = data.state === 'ok' ? data.data.banners : []
  return (
    <div className="page-stack">
      <PageHead title={t('Banners')} sub={t('The posts that go to channels, each with its options, buttons and replies.')}>
        <a className="btn secondary" href={`https://t.me/${me.bot_username}`} target="_blank" rel="noreferrer">
          <Send aria-hidden /> {t('New banner in the bot')}
        </a>
        <Link to="/banners/new" className="btn">
          <Plus aria-hidden /> {t('Make a banner')}
        </Link>
      </PageHead>
      {data.state === 'loading' && <Skeleton rows={4} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {data.state === 'ok' && (
        <>
          <NewBannerGuide open={items.length === 0} />
          {items.length === 0 && <Empty title={t('No banner yet')} icon={Image}><p className="muted small">{t('Send a post to the bot and it appears here.')}</p></Empty>}
          {items.length > 0 && (
            <div className="pr-grid">
              {items.map((b) => (
                <BannerRow key={b.id} banner={b} usedBy={data.data.campaigns.filter((c) => c.banners.includes(b.id)).length} onDeleted={() => set({ ...data.data, banners: items.filter((x) => x.id !== b.id) })} />
              ))}
            </div>
          )}
        </>
      )}
    </div>
  )
}
