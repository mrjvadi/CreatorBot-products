import { RadioTower } from 'lucide-react'
import type { Chat, ChatTag } from '../../bannerApi'
import { useT } from '@kit/i18n'
import { Link, n } from '@kit/lib'
import { Field } from '@kit/ui'
import { TagPick } from '../../components/TagPick'
import type { CampaignForm } from '../../lib/campaignForm'
import { reachedChats } from '../../lib/reach'
import { digitsOnly, showDigits } from '../../lib/digits'
import { FieldError, type SectionProps } from '../ads/FieldError'

const toggle = <T,>(list: T[], v: T) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v])

type Props = SectionProps<CampaignForm> & { chats: Chat[]; tags: ChatTag[]; canChannels: boolean }

/** Which channels get the banners: by tag (a tag reaches its sub-tags too), by name, with a minimum of members for the tags. */
export function WhereSection({ f, set, errors, chats, tags, canChannels }: Props) {
  const { t } = useT()
  const reach = reachedChats(chats, tags, { tags: f.tags, chats: f.chats, minMembers: Number(f.minMembers) || 0 }).length
  return (
    <section className="card" aria-labelledby="c-where">
      <div className="card-head">
        <h2 id="c-where">{t('Which channels')}</h2>
        {canChannels && <span className="pill accent">{t('Reaches {n} channels', { n: n(reach) })}</span>}
      </div>
      {!canChannels && <p className="muted small">{t('Choosing channels or tags needs the “Channels” permission. Ask the owner.')}</p>}
      {canChannels && (
        <>
          <h3 className="mini">{t('Channels under these tags')}</h3>
          <TagPick tags={tags} chosen={f.tags} label={t('Tags')} onToggle={(id) => set({ tags: toggle(f.tags, id) })} />
          {tags.length === 0 && <p className="muted small"><Link to="/chat-tags">{t('Make channel tags')}</Link></p>}
          <Field label={t('At least this many members')} hint={t('Only for channels reached by a tag. A channel you pick by name below is used whatever its size.')}>
            <input className="ltr narrow" inputMode="numeric" value={showDigits(f.minMembers)} onChange={(e) => set({ minMembers: digitsOnly(e.target.value) })} />
          </Field>
          <FieldError text={errors.min_member_count} />
          <h3 className="mini">{t('Or these channels')}</h3>
          {chats.length === 0 && <p className="muted small">{t('The bot is not an admin of any channel yet.')}</p>}
          <div className="pick-list">
            {chats.map((c) => (
              <label key={c.chat_id} className={'pick' + (f.chats.includes(c.chat_id) ? ' on' : '')}>
                <input type="checkbox" checked={f.chats.includes(c.chat_id)} onChange={() => set({ chats: toggle(f.chats, c.chat_id) })} />
                <RadioTower aria-hidden />
                <span className="grow">
                  <b>{c.title}</b>
                  <small>{c.username && <bdi dir="ltr">@{c.username}</bdi>}<span>{t('{n} members', { n: n(c.member_count) })}</span></small>
                </span>
                {!c.ok && <span className="pill warn">{t('Needs a look')}</span>}
              </label>
            ))}
          </div>
        </>
      )}
      <FieldError text={errors.target} />
    </section>
  )
}
