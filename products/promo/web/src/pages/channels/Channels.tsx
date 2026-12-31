import { useState } from 'react'
import { RadioTower, Search, UserPlus } from 'lucide-react'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Chip, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { addAsAdminLink } from '../../lib/channelState'
import { ChannelCard } from './ChannelCard'
import { useChannels } from './useChannels'

type Filter = 'all' | 'ok' | 'attention'

export function ChannelsPage() {
  const { t } = useT()
  const me = useMe()
  const { data, reload, put } = useChannels()
  const [filter, setFilter] = useState<Filter>('all')
  const [q, setQ] = useState('')
  const link = addAsAdminLink(me.bot_username)
  const chats = data.state === 'ok' ? data.data.chats : []
  const query = q.trim().toLowerCase()
  const shown = chats.filter((c) => (filter === 'all' || c.ok === (filter === 'ok')) && (query === '' || `${c.title} ${c.username}`.toLowerCase().includes(query)))

  return (
    <div className="page-stack">
      <PageHead title={t('Channels')} sub={t('The channels the bot is an admin of. Banners go only to channels where it holds every right.')}>
        <a className="btn" href={link} target="_blank" rel="noreferrer">
          <UserPlus aria-hidden /> {t('Add the bot to a channel')}
        </a>
      </PageHead>
      {data.state === 'loading' && <Skeleton rows={4} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {data.state === 'ok' && chats.length === 0 && (
        <Empty title={t('The bot is not an admin of any channel yet')} icon={RadioTower}>
          <p className="muted small">{t('Make the bot an admin of your channel with the right to post, edit and delete messages. It shows up here by itself.')}</p>
          <a className="btn" href={link} target="_blank" rel="noreferrer">
            <UserPlus aria-hidden /> {t('Add the bot to a channel')}
          </a>
        </Empty>
      )}
      {data.state === 'ok' && chats.length > 0 && (
        <>
          <div className="toolbar">
            <label className="search">
              <Search aria-hidden />
              <input type="search" value={q} placeholder={t('Search the channels')} aria-label={t('Search the channels')} onChange={(e) => setQ(e.target.value)} />
            </label>
            <div className="chips" role="group" aria-label={t('Show')}>
              <Chip pressed={filter === 'all'} count={n(chats.length)} onClick={() => setFilter('all')}>{t('All')}</Chip>
              <Chip pressed={filter === 'ok'} count={n(chats.filter((c) => c.ok).length)} onClick={() => setFilter('ok')}>{t('Working')}</Chip>
              <Chip pressed={filter === 'attention'} count={n(chats.filter((c) => !c.ok).length)} onClick={() => setFilter('attention')}>{t('Needs a look')}</Chip>
            </div>
          </div>
          {shown.length === 0 && <Empty title={t('No channel matches')} icon={Search} />}
          {shown.length > 0 && (
            <div className="pr-grid">
              {shown.map((c) => (
                <ChannelCard key={c.chat_id} chat={c} tags={data.data.tags} link={link} onChange={put} />
              ))}
            </div>
          )}
        </>
      )}
    </div>
  )
}
