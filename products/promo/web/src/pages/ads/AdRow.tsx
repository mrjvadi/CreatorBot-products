import { useState } from 'react'
import { Loader2, Pause, Pencil, Play, Square, Trash2 } from 'lucide-react'
import type { Ad } from '../../api'
import { useT } from '@kit/i18n'
import { Link, n } from '@kit/lib'
import { Confirm, Notice } from '@kit/ui'
import { standingOf } from '../../lib/adState'
import { whenText } from '../../lib/schedule'
import { useAdActions } from './useAdActions'

type Props = { ad: Ad; onChanged: (a: Ad | null) => void }

/** One ad: its state, where it runs now, and the actions its state allows. */
export function AdRow({ ad, onChanged }: Props) {
  const { t } = useT()
  const { busy, error, change, remove } = useAdActions(ad, onChanged)
  const [asking, setAsking] = useState<'end' | 'delete' | null>(null)
  const s = standingOf(ad)
  const live = ad.state === 'active' && ad.shown_now
  const off = busy !== null

  return (
    <section className="card ad-row">
      <header className="ad-head">
        <div className="ad-top">
          <Link to={`/ads/${ad.id}`} className="title">
            {ad.title}
          </Link>
          <span className={'pill ' + s.tone}>{t(s.label)}</span>
        </div>
        <div className="meta">
          <span className={'tg-chip ' + ad.style}>{ad.label}</span>
          <span>{ad.mandatory ? t('Mandatory') : t('Optional')}</span>
          {ad.chat_id === 0 && <span>{t('Plain link')}</span>}
        </div>
      </header>
      <dl className="ad-facts">
        <div>
          <dt>{t('On the bots')}</dt>
          <dd>{live ? t('Now on {n} bots', { n: n(ad.reach) }) : t('Reaches {n} bots', { n: n(ad.reach) })}</dd>
        </div>
        <div>
          <dt>{t('When')}</dt>
          <dd>{whenText(ad.windows, t)}</dd>
        </div>
        <div>
          <dt>{t('Joins')}</dt>
          <dd>{ad.stop_after_joins > 0 ? t('{a} of {b}', { a: n(ad.joins), b: n(ad.stop_after_joins) }) : n(ad.joins)}</dd>
        </div>
        {ad.stop_after_views > 0 && (
          <div>
            <dt>{t('Viewers limit')}</dt>
            <dd>{n(ad.stop_after_views)}</dd>
          </div>
        )}
      </dl>
      {error && <Notice kind="error">{t(error)}</Notice>}
      <div className="btn-row">
        {(ad.state === 'draft' || ad.state === 'paused') && (
          <button type="button" className="sm" disabled={off} onClick={() => change('resume')}>
            {busy === 'resume' ? <Loader2 className="spin" /> : <Play />} {t(ad.state === 'draft' ? 'Start' : 'Resume')}
          </button>
        )}
        {ad.state === 'active' && (
          <button type="button" className="secondary sm" disabled={off} onClick={() => change('pause')}>
            {busy === 'pause' ? <Loader2 className="spin" /> : <Pause />} {t('Pause')}
          </button>
        )}
        {ad.state !== 'ended' && (
          <Link to={`/ads/${ad.id}`} className="btn secondary sm">
            <Pencil aria-hidden /> {t('Edit')}
          </Link>
        )}
        {ad.state !== 'ended' && (
          <button type="button" className="danger sm" disabled={off} onClick={() => setAsking('end')}>
            {busy === 'end' ? <Loader2 className="spin" /> : <Square />} {t('End')}
          </button>
        )}
        {(ad.state === 'ended' || ad.state === 'draft') && (
          <button type="button" className="danger icon" title={t('Delete')} aria-label={t('Delete')} disabled={off} onClick={() => setAsking('delete')}>
            {busy === 'delete' ? <Loader2 className="spin" /> : <Trash2 />}
          </button>
        )}
      </div>
      <Confirm
        open={asking !== null}
        title={asking === 'end' ? t('End “{name}”?', { name: ad.title }) : t('Delete “{name}”?', { name: ad.title })}
        body={asking === 'end' ? t('It leaves the bots within a minute and cannot be started again. Its joins stay in the statistics.') : t('The button and its numbers are removed for good.')}
        confirmLabel={asking === 'end' ? t('End') : t('Delete')}
        onClose={() => setAsking(null)}
        onConfirm={() => {
          const what = asking
          setAsking(null)
          void (what === 'end' ? change('end') : remove())
        }}
      />
    </section>
  )
}
