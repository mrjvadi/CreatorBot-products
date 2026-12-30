import { useState } from 'react'
import { CheckCircle2, ChevronDown, Loader2, MousePointerClick, RefreshCw, TriangleAlert, Users } from 'lucide-react'
import { bannerApi, type Chat, type ChatTag } from '../../bannerApi'
import { useRun } from '../../hooks/useRun'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Notice } from '@kit/ui'
import { TagPick } from '../../components/TagPick'
import { standingOf } from '../../lib/channelState'
import { PostButtonsEditor } from './PostButtonsEditor'

type Props = { chat: Chat; tags: ChatTag[]; link: string; onChange: (c: Chat) => void }

/** One channel: its standing in words, tags (saved at once) and the buttons under its posts. */
export function ChannelCard({ chat: c, tags, link, onChange }: Props) {
  const { t } = useT()
  const [open, setOpen] = useState(false)
  const check = useRun()
  const tagRun = useRun()
  const s = standingOf(c)
  const toggleTag = (id: number) =>
    void tagRun.run('tags', async () => onChange(await bannerApi.setChatTags(c.chat_id, c.tags.includes(id) ? c.tags.filter((x) => x !== id) : [...c.tags, id])))

  return (
    <section className="card chan">
      <header className="chan-head">
        <div className="grow">
          <h2 className="chan-title">{c.title}</h2>
          <div className="meta">
            {c.username && <bdi dir="ltr">@{c.username}</bdi>}
            <span className="with-ico">
              <Users aria-hidden /> {c.member_count > 0 ? t('{n} members', { n: n(c.member_count) }) : t('Members not counted yet')}
            </span>
          </div>
        </div>
        <span className={'pill ' + (s.ok ? 'ok' : 'warn')}>
          {s.ok ? <CheckCircle2 aria-hidden /> : <TriangleAlert aria-hidden />} {s.ok ? t('Working') : t('Needs a look')}
        </span>
        <button type="button" className="secondary sm" disabled={check.busy !== null} onClick={() => void check.run('check', async () => onChange(await bannerApi.recheck(c.chat_id)))}>
          {check.busy ? <Loader2 className="spin" /> : <RefreshCw aria-hidden />} {t('Check again')}
        </button>
      </header>
      {check.error && <Notice kind="error">{t(check.error)}</Notice>}
      {!s.ok && (
        <Notice kind="warn">
          <b>{t(s.title)}.</b> {t('Make the bot an admin with the right to post, edit and delete messages.')}
          {s.fixes.length > 0 && <> {t('Missing now: {list}.', { list: s.fixes.map((f) => t(f)).join(t(', ')) })}</>}{' '}
          <a href={link} target="_blank" rel="noreferrer">{t('Open the admin sheet in Telegram')}</a>
        </Notice>
      )}
      <div className="chan-tags">
        <h3 className="mini">{t('Tags')}</h3>
        <TagPick tags={tags} chosen={c.tags} label={t('Tags of {name}', { name: c.title })} disabled={tagRun.busy !== null} onToggle={toggleTag} />
        {tagRun.error && <Notice kind="error">{t(tagRun.error)}</Notice>}
      </div>
      <button type="button" className="ghost chan-toggle" aria-expanded={open} onClick={() => setOpen(!open)}>
        <MousePointerClick aria-hidden /> {t('Buttons under the posts')}
        <span className={'pill ' + (c.post_buttons.enabled ? 'ok' : '')}>{c.post_buttons.enabled ? t('On') : t('Off')}</span>
        <ChevronDown className={'chev' + (open ? ' open' : '')} aria-hidden />
      </button>
      {open && <PostButtonsEditor chat={c} onSaved={onChange} />}
    </section>
  )
}
