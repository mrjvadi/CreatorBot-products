import { useState } from 'react'
import { Loader2, MessageSquareReply, MousePointerClick, Pencil, Pin, Repeat2, Trash2, ArrowDownToLine, Timer, RefreshCw, Gem, Send } from 'lucide-react'
import { bannerApi, type Banner } from '../../bannerApi'
import { useRun } from '../../hooks/useRun'
import { useT } from '@kit/i18n'
import { Link, n } from '@kit/lib'
import { Confirm, Notice } from '@kit/ui'
import { replyMinutesTotal } from '../../lib/bannerForm'

/** What the banner's replies are, as one line: a repeat has no total time. */
function repliesFact(b: Banner, t: (k: string, p?: Record<string, string | number>) => string): string {
  if (b.replies.length === 0) return t('No replies')
  if (b.reply_mode === 'repeat') return t('{n} replies', { n: n(b.replies.length) })
  return t('{n} replies, {m} minutes', { n: n(b.replies.length), m: n(replyMinutesTotal(b.replies)) })
}

type Props = { banner: Banner; usedBy: number; onDeleted: () => void }

/** One banner: its options as words, what it holds and where it is used. */
export function BannerRow({ banner: b, usedBy, onDeleted }: Props) {
  const { t } = useT()
  const w = useRun()
  const [asking, setAsking] = useState(false)
  const buttons = b.buttons.reduce((a, r) => a + r.length, 0)
  return (
    <section className="card ad-row">
      <header className="ad-top">
        <Link to={`/banners/${b.id}`} className="title">{b.name}</Link>
        <span className={'pill ' + (usedBy > 0 ? 'ok' : '')}>{usedBy > 0 ? t('In {n} campaigns', { n: n(usedBy) }) : t('Not in any campaign')}</span>
      </header>
      <ul className="facts">
        <li><MessageSquareReply aria-hidden /> {repliesFact(b, t)}</li>
        {b.reply_mode === 'repeat' && b.replies.length > 0 && <li><RefreshCw aria-hidden /> {t('Replies repeat every {n} minutes', { n: n(b.repeat_every_minutes) })}</li>}
        {!b.stay_full_cycle && <li><Timer aria-hidden /> {t('Deleted after {n} minutes', { n: n(b.lifetime_minutes) })}</li>}
        {b.premium && <li><Gem aria-hidden /> {t('Premium text')}</li>}
        <li><MousePointerClick aria-hidden /> {buttons > 0 ? t('{n} buttons', { n: n(buttons) }) : t('No buttons')}</li>
        {b.keep_as_last && <li><ArrowDownToLine aria-hidden /> {t('Stays last')}</li>}
        {b.pin && <li><Pin aria-hidden /> {t('Pinned')}</li>}
        {b.delete_previous && <li><Repeat2 aria-hidden /> {t('Replaces the previous send')}</li>}
      </ul>
      {w.error && <Notice kind="error">{t(w.error)}</Notice>}
      <div className="btn-row">
        <Link to={`/banners/${b.id}/send`} className="btn sm"><Send aria-hidden /> {t('Send')}</Link>
        <Link to={`/banners/${b.id}`} className="btn secondary sm"><Pencil aria-hidden /> {t('Edit')}</Link>
        <button type="button" className="danger icon" disabled={w.busy !== null} title={t('Delete')} aria-label={t('Delete {name}', { name: b.name })} onClick={() => setAsking(true)}>
          {w.busy ? <Loader2 className="spin" /> : <Trash2 />}
        </button>
      </div>
      <Confirm
        open={asking}
        title={t('Delete “{name}”?', { name: b.name })}
        body={usedBy > 0 ? t('It is in {n} campaigns; they skip it from now on.', { n: n(usedBy) }) : t('The banner and its replies are removed for good.')}
        confirmLabel={t('Delete')}
        onClose={() => setAsking(false)}
        onConfirm={() => {
          setAsking(false)
          void w.run('delete', async () => { await bannerApi.deleteBanner(b.id); onDeleted() })
        }}
      />
    </section>
  )
}
