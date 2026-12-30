// What the button looks like in Telegram: a message from the bot with the ad
// under it, painted in the chosen style.
import { Send } from 'lucide-react'
import { useT } from '@kit/i18n'
import type { Style } from '../api'

type Props = { label: string; style: Style }

export function KeyboardPreview({ label, style }: Props) {
  const { t } = useT()
  return (
    <div className="tg" role="img" aria-label={t('How the button looks in the bot')}>
      <div className="tg-msg">
        <b>{t('A message from your bot')}</b>
        <span>{t('The bot’s own text and buttons come first; the ad button is added under them.')}</span>
      </div>
      <div className="tg-kb">
        <span className="tg-btn own">{t('A button of the bot')}</span>
        <span className={'tg-btn ' + style}>
          <Send aria-hidden /> {label || t('Join the channel')}
        </span>
      </div>
    </div>
  )
}
