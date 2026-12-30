import type { ReactNode } from 'react'
import { ArrowDown, ArrowUp, Trash2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { digitsOnly, showDigits } from '../../lib/digits'
import { move } from '../../lib/buttonRows'
import { replyMinutesTotal, type ReplyDraft } from '../../lib/bannerForm'
import { FieldError } from '../ads/FieldError'

type Props = { replies: ReplyDraft[]; onChange: (r: ReplyDraft[]) => void; error: string | undefined; repeat: boolean; mode: ReactNode }

/** The replies under the main post, one after another. They can be reordered (buttons, not only dragging), retimed and dropped; new ones come from the bot. */
export function RepliesEditor({ replies, onChange, error, repeat, mode }: Props) {
  const { t } = useT()
  const patch = (i: number, minutes: string) => onChange(replies.map((r, j) => (j === i ? { ...r, minutes } : r)))
  return (
    <section className="card" aria-labelledby="b-rep">
      <div className="card-head">
        <div>
          <h2 id="b-rep">{t('Replies')}</h2>
          <p className="lead">{t('Each reply sits under the post for its minutes, then the next one comes. To add a reply, send it to the bot as a reply to this banner.')}</p>
        </div>
        {replies.length > 0 && !repeat && <span className="pill info">{t('One send lasts {n} minutes', { n: n(replyMinutesTotal(replies)) })}</span>}
      </div>
      {mode}
      {replies.length === 0 && <p className="muted small">{t('This banner has no reply; the post stays as it is.')}</p>}
      <ol className="replies">
        {replies.map((r, i) => (
          <li key={r.message_id} className="reply">
            <span className="reply-n" aria-hidden>{n(i + 1)}</span>
            <span className="grow">
              <b>{t('Reply {n}', { n: n(i + 1) })}</b>
              <small className="muted">{t('Message {id}', { id: n(r.message_id, { useGrouping: false }) })}</small>
            </span>
            {!repeat && (<label className="reply-min">
              <input className="ltr narrow" inputMode="numeric" value={showDigits(r.minutes)} aria-label={t('Minutes of reply {n}', { n: n(i + 1) })} onChange={(e) => patch(i, digitsOnly(e.target.value))} />
              <span>{t('minutes')}</span>
            </label>)}
            <span className="btn-row reply-acts">
              <button type="button" className="ghost icon" disabled={i === 0} title={t('Move up')} aria-label={t('Move reply {n} up', { n: n(i + 1) })} onClick={() => onChange(move(replies, i, -1))}><ArrowUp /></button>
              <button type="button" className="ghost icon" disabled={i === replies.length - 1} title={t('Move down')} aria-label={t('Move reply {n} down', { n: n(i + 1) })} onClick={() => onChange(move(replies, i, 1))}><ArrowDown /></button>
              <button type="button" className="danger icon" title={t('Drop this reply')} aria-label={t('Drop reply {n}', { n: n(i + 1) })} onClick={() => onChange(replies.filter((_, j) => j !== i))}><Trash2 /></button>
            </span>
          </li>
        ))}
      </ol>
      <FieldError text={error} />
    </section>
  )
}
