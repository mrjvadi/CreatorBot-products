import { Plus } from 'lucide-react'
import { api, type Channel } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { n, useLoad } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { addToChannelURL } from '../../lib/channelState'
import { ChannelRow } from './ChannelRow'

export function ChannelsPage() {
  const { t } = useT()
  const me = useMe()
  const [list, reload, set] = useLoad(() => api.channels(), [])
  const add = addToChannelURL(me.bot_username)
  const channels = list.state === 'ok' ? list.data.items : []
  const replace = (c: Channel) => {
    if (list.state === 'ok') set({ ...list.data, items: channels.map((x) => (x.chat_id === c.chat_id ? c : x)) })
  }
  // Channels needing attention first, so the thing to fix is never below the fold.
  const sorted = [...channels].sort((a, b) => Number(a.state === 'ok') - Number(b.state === 'ok'))

  return (
    <div className="page-stack">
      <PageHead title={t('Channels')} sub={list.state === 'ok' ? t('{n} channels', { n: n(channels.length) }) : t('The channels this bot checks membership for.')}>
        <a className="btn" href={add} target="_blank" rel="noreferrer">
          <Plus aria-hidden /> {t('Add a channel')}
        </a>
      </PageHead>
      {list.state === 'loading' && <Skeleton rows={4} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {list.state === 'ok' && channels.length === 0 && (
        <Empty title={t('No channel yet')}>
          <p className="muted small">{t('Make the bot an admin of your channel. It then appears here by itself.')}</p>
          <a className="btn" href={add} target="_blank" rel="noreferrer">
            <Plus aria-hidden /> {t('Make the bot an admin of a channel')}
          </a>
        </Empty>
      )}
      {sorted.length > 0 && (
        <div className="mb-grid">
          {sorted.map((c) => (
            <ChannelRow key={c.chat_id} channel={c} canEdit={me.perms.channels} stats={list.state === 'ok' && !list.data.stats_off} onChange={replace} />
          ))}
        </div>
      )}
    </div>
  )
}
