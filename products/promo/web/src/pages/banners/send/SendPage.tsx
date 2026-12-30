import { useState } from 'react'
import { Bot, Inbox, Megaphone, Users } from 'lucide-react'
import { fromEntities } from '@kit/bottext/rich/entities'
import { useT } from '@kit/i18n'
import { Link, useLoad } from '@kit/lib'
import { Notice, PageHead, Skeleton } from '@kit/ui'
import { bannerApi, type Banner } from '../../../bannerApi'
import { helperApi, type HelperPost, type HelperState } from '../../../helperApi'
import { ChatPreview } from '../compose/ChatPreview'
import '../compose/compose.css'
import { emojiNote } from './emojiNote'
import { HelperPosts } from './HelperPosts'
import { HelperPublish } from './HelperPublish'
import { SendToMe } from './SendToMe'
import './send.css'

type Way = 'own' | 'helper' | 'me'
const WAYS = [
  { way: 'own', icon: Bot, label: 'With my own bot', hint: 'Campaigns post it in the channels your bot is in' },
  { way: 'helper', icon: Users, label: 'With a platform helper', hint: 'A helper bot posts it where you add it' },
  { way: 'me', icon: Inbox, label: 'Send me the banner', hint: 'It arrives in your private chat, ready to forward' },
] as const

type Data = { banner: Banner; state: HelperState; posts: HelperPost[] }

function Ways({ data, reload }: { data: Data; reload: () => void }) {
  const { t } = useT()
  const [way, setWay] = useState<Way>('own')
  const { banner, state } = data
  const hasEmoji = !!banner.content?.entities.some((e) => e.type === 'custom_emoji')
  // With helpers switched off nothing of them is shown.
  const ways = state.available ? WAYS : WAYS.slice(0, 1)
  return (
    <>
      <section className="card snd">
        <div className="snd-ways" role="radiogroup" aria-label={t('How to send it')}>
          {ways.map(({ way: w, icon: Icon, label, hint }) => (
            <label key={w} className={'snd-way' + (way === w ? ' on' : '')}>
              <input type="radio" name="way" checked={way === w} onChange={() => setWay(w)} />
              <Icon aria-hidden />
              <span>
                <strong>{t(label)}</strong>
                <span className="hint">{t(hint)}</span>
              </span>
            </label>
          ))}
        </div>
        {way === 'own' && (
          <div className="snd-body">
            {hasEmoji && <p className="hint">{t(emojiNote('channel', state.own_capable ? 'unknown' : 'no'))}</p>}
            <Link to="/campaigns/new" className="btn">
              <Megaphone aria-hidden /> {t('Make a campaign')}
            </Link>
          </div>
        )}
        {way !== 'own' && !banner.content && <Notice kind="warn">{t('This banner has no saved post yet. Write its post here first.')}</Notice>}
        {way === 'helper' && banner.content && <HelperPublish banner={banner.id} state={state} hasEmoji={hasEmoji} onAgain={reload} onPosted={reload} />}
        {way === 'me' && banner.content && <SendToMe banner={banner.id} state={state} hasEmoji={hasEmoji} />}
      </section>
      {state.available && <HelperPosts posts={data.posts.filter((p) => p.banner_id === banner.id)} chats={state.chats} onDeleted={reload} />}
    </>
  )
}

export function SendPage({ id }: { id: number }) {
  const { t } = useT()
  const [data, reload] = useLoad(async (): Promise<Data> => {
    const [banner, state, posts] = await Promise.all([bannerApi.banner(id), helperApi.state(), helperApi.posts()])
    return { banner, state, posts }
  }, [id])
  return (
    <div className="page-stack">
      <PageHead title={t('Send the banner')} back={{ to: `/banners/${id}`, label: t('Banner') }} sub={data.state === 'ok' ? data.data.banner.name : undefined} />
      {data.state === 'loading' && <Skeleton rows={5} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {data.state === 'ok' && (
        <div className="cmp">
          <div className="page-stack">
            <Ways data={data.data} reload={reload} />
          </div>
          {data.data.banner.content && (
            <ChatPreview
              source={fromEntities(data.data.banner.content.text, data.data.banner.content.entities)}
              media={data.data.banner.content.media_kind ? { kind: data.data.banner.content.media_kind, url: `api/banners/${id}/file` } : null}
              buttons={data.data.banner.buttons}
            />
          )}
        </div>
      )}
    </div>
  )
}
