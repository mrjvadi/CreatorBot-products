import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react'
import type { Banner } from '../../bannerApi'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { move } from '../../lib/buttonRows'
import { replyMinutesTotal } from '../../lib/bannerForm'
import type { CampaignForm } from '../../lib/campaignForm'
import { FieldError, type SectionProps } from '../ads/FieldError'

/** The campaign's banners in the order they are used, and the ones that could be added. */
export function BannersPick({ f, set, errors, banners }: SectionProps<CampaignForm> & { banners: Banner[] }) {
  const { t } = useT()
  const byId = new Map(banners.map((b) => [b.id, b]))
  const rest = banners.filter((b) => !f.banners.includes(b.id))
  return (
    <section className="card" aria-labelledby="c-banners">
      <div className="card-head">
        <div>
          <h2 id="c-banners">{t('Banners')}</h2>
          <p className="lead">{t('They are used in this order, or at random, as the order below says.')}</p>
        </div>
      </div>
      {f.banners.length > 0 && (
        <ol className="replies">
          {f.banners.map((id, i) => (
            <li key={id} className="reply">
              <span className="reply-n" aria-hidden>{n(i + 1)}</span>
              <span className="grow">
                <b>{byId.get(id)?.name ?? t('A deleted banner')}</b>
                <small className="muted">{byId.has(id) ? factOf(byId.get(id), t) : t('It is skipped')}</small>
              </span>
              <span className="btn-row reply-acts">
                <button type="button" className="ghost icon" disabled={i === 0} title={t('Move up')} aria-label={t('Move banner {n} up', { n: n(i + 1) })} onClick={() => set({ banners: move(f.banners, i, -1) })}><ArrowUp /></button>
                <button type="button" className="ghost icon" disabled={i === f.banners.length - 1} title={t('Move down')} aria-label={t('Move banner {n} down', { n: n(i + 1) })} onClick={() => set({ banners: move(f.banners, i, 1) })}><ArrowDown /></button>
                <button type="button" className="danger icon" title={t('Take it out')} aria-label={t('Take banner {n} out', { n: n(i + 1) })} onClick={() => set({ banners: f.banners.filter((x) => x !== id) })}><X /></button>
              </span>
            </li>
          ))}
        </ol>
      )}
      <FieldError text={errors.banners} />
      {banners.length === 0 && <p className="muted small">{t('There is no banner yet. Send a post to the bot to make one.')}</p>}
      {rest.length > 0 && (
        <div className="chips" role="group" aria-label={t('Add a banner')}>
          {rest.map((b) => (
            <button key={b.id} type="button" className="chip" onClick={() => set({ banners: [...f.banners, b.id] })}><Plus aria-hidden /> {b.name}</button>
          ))}
        </div>
      )}
    </section>
  )
}

/** The banner's replies as one line; a repeating banner has no total time, and its own stay is shown. */
function factOf(b: Banner | undefined, t: (k: string, p?: Record<string, string | number>) => string): string {
  if (!b) return ''
  const stay = b.stay_full_cycle ? '' : `${t(', ')}${t('stays {n} minutes', { n: n(b.lifetime_minutes) })}`
  if (b.reply_mode === 'repeat') return t('{n} replies, every {m} minutes', { n: n(b.replies.length), m: n(b.repeat_every_minutes) }) + stay
  return t('{n} replies, {m} minutes', { n: n(b.replies.length), m: n(replyMinutesTotal(b.replies)) }) + stay
}
