import { useState } from 'react'
import { Megaphone, Unplug } from 'lucide-react'
import type { MemberChannel, MemberChannels } from '../../api'
import { useT } from '@kit/i18n'
import { Link, type Loaded } from '@kit/lib'
import { Empty, Field, Notice, Skeleton } from '@kit/ui'
import { linkOfChannel, MAX_TITLE, type Form } from '../../lib/adForm'
import { FieldError, type SectionProps } from './FieldError'

type Props = SectionProps<Form> & { channels: Loaded<MemberChannels>; onReload: () => void }

/** Which channel the button leads to: one of the ممبر's, or a link typed by hand. */
export function ChannelSection({ f, set, errors, channels, onReload }: Props) {
  const { t } = useT()
  const list = channels.state === 'ok' ? channels.data : null
  const picked = f.chatId !== 0
  const [manual, setManual] = useState(!picked && f.url !== '')
  const useManual = manual || (list !== null && list.channels.length === 0)

  function choose(c: MemberChannel) {
    const wasOther = picked && f.title !== '' && f.title !== channelTitle(list, f.chatId)
    set({ chatId: c.chat_id, title: wasOther ? f.title : c.title || String(c.chat_id), url: linkOfChannel(c) })
  }
  return (
    <section className="card" aria-labelledby="ad-channel">
      <div className="card-head">
        <h2 id="ad-channel">{t('The channel')}</h2>
        {list !== null && list.channels.length > 0 && (
          <div className="seg" role="group" aria-label={t('How to give the channel')}>
            <button type="button" aria-pressed={!useManual} onClick={() => setManual(false)}>
              {t('From the member bot')}
            </button>
            <button type="button" aria-pressed={useManual} onClick={() => { setManual(true); set({ chatId: 0, mandatory: false }) }}>
              {t('A link by hand')}
            </button>
          </div>
        )}
      </div>
      {channels.state === 'loading' && <Skeleton rows={2} />}
      {channels.state === 'error' && <Notice kind="error" retry={onReload}>{t(channels.error)}</Notice>}
      {list !== null && list.unreachable.length > 0 && <Notice kind="warn">{t('Some member bots did not answer, so their channels may be missing.')}</Notice>}
      {list !== null && list.channels.length === 0 && <NoMember enabled={list.enabled} />}
      {list !== null && !useManual && <Picker channels={list.channels} chatId={f.chatId} onPick={choose} />}
      {list !== null && (
        <div className="field-row">
          <Field label={t('Channel name')} hint={t('Shown in your lists, and as the default button text.')}>
            <input value={f.title} maxLength={MAX_TITLE} aria-invalid={!!errors.title} onChange={(e) => set({ title: e.target.value })} />
            <FieldError text={errors.title} />
          </Field>
          <Field label={t('Channel link')} hint={t('Where the button opens.')}>
            <input className="ltr" inputMode="url" placeholder="https://t.me/…" value={f.url} readOnly={!useManual && picked && f.url !== ''} aria-invalid={!!errors.url} onChange={(e) => set({ url: e.target.value })} />
            <FieldError text={errors.url} />
          </Field>
        </div>
      )}
    </section>
  )
}

const channelTitle = (l: MemberChannels | null, id: number) => l?.channels.find((c) => c.chat_id === id)?.title ?? ''

function Picker({ channels, chatId, onPick }: { channels: MemberChannel[]; chatId: number; onPick: (c: MemberChannel) => void }) {
  const { t } = useT()
  return (
    <div className="pick-list" role="radiogroup" aria-label={t('The channel')}>
      {channels.map((c) => (
        <label key={c.chat_id} className={'pick' + (chatId === c.chat_id ? ' on' : '')}>
          <input type="radio" name="channel" checked={chatId === c.chat_id} onChange={() => onPick(c)} />
          <Megaphone aria-hidden />
          <span className="grow">
            <b>{c.title || c.chat_id}</b>
            <small>
              {c.username && <bdi dir="ltr">@{c.username}</bdi>}
              {c.member && <span>{t('Checked by')} <bdi dir="ltr">@{c.member}</bdi></span>}
            </small>
          </span>
          {!c.ok && <span className="pill warn">{t('The member bot lost its rights here')}</span>}
        </label>
      ))}
    </div>
  )
}

function NoMember({ enabled }: { enabled: boolean }) {
  const { t } = useT()
  return (
    <Empty title={enabled ? t('No member bot is connected') : t('The bot has no connection to other bots')} icon={Unplug}>
      <p className="muted small">{t('Without a member bot this button still works, but joins cannot be counted per bot and a mandatory button cannot check who joined. Connect one from the member bot’s own panel, then come back.')}</p>
      <Link to="/bots" className="btn secondary">
        {t('Connected bots')}
      </Link>
    </Empty>
  )
}
