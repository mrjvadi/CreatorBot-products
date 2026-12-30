import { api } from '../../api'
import { useMe } from '../../App'
import { bannerApi } from '../../bannerApi'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Notice, PageHead, Skeleton } from '@kit/ui'
import { formatTime } from '../../lib/schedule'
import type { WindowDraft } from '../../lib/adForm'
import { CampaignForm } from './CampaignForm'

// What the server uses when the settings were never changed (internal/settings).
const FROM = 8 * 60
const TO = 23 * 60

async function defaultWindow(allowed: boolean): Promise<WindowDraft> {
  const items = allowed ? await api.settings().catch(() => []) : []
  const minutes = (key: string, fallback: number) => {
    const s = items.find((x) => x.key === key)
    return Number(s?.value || s?.default || fallback)
  }
  return { days: 127, from: formatTime(minutes('banners.default_from', FROM)), to: formatTime(minutes('banners.default_to', TO)) }
}

/** Loads the campaign and everything its form picks from, then hands them to the form (keyed on the version). */
export function CampaignEditPage({ id }: { id: number | null }) {
  const { t } = useT()
  const me = useMe()
  const [data, reload] = useLoad(async () => {
    const [campaign, banners, chats, tags, firstWindow] = await Promise.all([
      id === null ? Promise.resolve(null) : bannerApi.campaign(id),
      bannerApi.banners(),
      me.perms.channels ? bannerApi.chats() : Promise.resolve([]),
      me.perms.channels ? bannerApi.chatTags() : Promise.resolve([]),
      defaultWindow(me.perms.settings),
    ])
    return { campaign, banners, chats, tags, firstWindow }
  }, [id])
  return (
    <div className="page-stack">
      <PageHead title={id === null ? t('New campaign') : t('Edit the campaign')} back={{ to: '/campaigns', label: t('Campaigns') }} sub={t('Hours are in Tehran time.')} />
      {data.state === 'loading' && <Skeleton rows={5} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {data.state === 'ok' && <CampaignForm key={data.data.campaign?.version ?? 'new'} {...data.data} canChannels={me.perms.channels} reload={reload} />}
    </div>
  )
}
