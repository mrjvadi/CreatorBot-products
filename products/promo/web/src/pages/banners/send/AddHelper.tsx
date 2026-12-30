import { ExternalLink, RefreshCw } from 'lucide-react'
import { useT } from '@kit/i18n'
import type { Helper } from '../../../helperApi'
import { emojiNote } from './emojiNote'

/** The least busy helper for a kind of chat, and the way to add it. */
export function AddHelper({ to, helper, onAgain }: { to: 'channel' | 'group'; helper: Helper | undefined; onAgain: () => void }) {
  const { t } = useT()
  return (
    <div className="snd-add">
      <strong>{t(to === 'channel' ? 'For a channel' : 'For a group')}</strong>
      {helper ? (
        <>
          <bdi dir="ltr">@{helper.username}</bdi>
          <span className="hint">{t(emojiNote(to, helper.capability))}</span>
          <a className="btn secondary sm" href={helper.add_url} target="_blank" rel="noreferrer">
            <ExternalLink aria-hidden /> {t('Add it in Telegram')}
          </a>
        </>
      ) : (
        <span className="hint">{t('No helper is free right now. Try again later.')}</span>
      )}
      <button type="button" className="ghost sm" onClick={onAgain}>
        <RefreshCw aria-hidden /> {t('Check again')}
      </button>
    </div>
  )
}
