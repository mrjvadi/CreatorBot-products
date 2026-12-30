import { useMe } from '../../App'
import { Send } from 'lucide-react'
import { useT } from '@kit/i18n'

/** The panel cannot upload a channel post, so a new banner is made by sending it to the bot. */
export function NewBannerGuide({ open }: { open: boolean }) {
  const { t } = useT()
  const me = useMe()
  return (
    <details className="card guide" open={open}>
      <summary>{t('How do I make a new banner?')}</summary>
      <ol className="guide-steps">
        <li>{t('Open the bot and send it the post you want as the banner: text, photo or video, as you would post it in a channel.')}</li>
        <li>{t('Send the replies, if you want some, as replies to that post.')}</li>
        <li>{t('Come back here: the banner is in the list, and you set its buttons, options and reply minutes.')}</li>
      </ol>
      <p className="muted small">{t('The panel cannot upload a channel post itself, which is why it starts in the bot.')}</p>
      <a className="btn" href={`https://t.me/${me.bot_username}`} target="_blank" rel="noreferrer">
        <Send aria-hidden /> {t('Open the bot')}
      </a>
    </details>
  )
}
