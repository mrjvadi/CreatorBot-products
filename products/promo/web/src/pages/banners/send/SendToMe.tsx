import { useState } from 'react'
import { ExternalLink, Inbox } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Notice } from '@kit/ui'
import { helperApi, type HelperState, type Sent } from '../../../helperApi'
import { emojiNote } from './emojiNote'
import { PressButton } from './PressButton'
import { useCountdown, usePress } from './usePress'

const clock = (s: number) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`

/** The banner to the person's own private chat, or a start link that does it. */
export function SendToMe({ banner, state, hasEmoji }: { banner: number; state: HelperState; hasEmoji: boolean }) {
  const { t } = useT()
  const press = usePress()
  const [sent, setSent] = useState<Sent>()
  const left = useCountdown(sent?.start_url && sent.expires_at ? Date.parse(sent.expires_at) : 0)
  const waiting = sent && !sent.sent && sent.start_url
  return (
    <div className="snd-body">
      {hasEmoji && !sent?.sent && <p className="hint">{t(emojiNote('private', state.group_helpers[0]?.capability))}</p>}
      {sent?.sent && (
        <Notice kind="ok">
          {t('Sent to your private chat by @{name}', { name: sent.helper })}
          {sent.emoji === 'dropped' && ' · ' + t('Premium emoji show as plain emoji')}
        </Notice>
      )}
      {waiting && left > 0 && (
        <div className="snd-start">
          <p>{t('Open @{name} and press start; the banner arrives there.', { name: sent.helper })}</p>
          <a className="btn" href={sent.start_url} target="_blank" rel="noreferrer">
            <ExternalLink aria-hidden /> {t('Open and press start')}
          </a>
          <p className="hint" role="timer">{t('The link works for {time}', { time: clock(left) })}</p>
        </div>
      )}
      {waiting && left === 0 && <Notice kind="warn">{t('The link has expired. Make a new one.')}</Notice>}
      {!(waiting && left > 0) && (
        <PressButton press={press} icon={Inbox} label={t('Send me the banner')} onPress={() => void press.run(async (request) => setSent(await helperApi.sendMe(banner, request)))} />
      )}
    </div>
  )
}
