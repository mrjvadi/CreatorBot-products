import { useState } from 'react'
import { Clock } from 'lucide-react'
import type { Banner } from '../../bannerApi'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Chip } from '@kit/ui'
import { stayMinutes } from '../../lib/bannerForm'
import { timingOf, type CampaignForm } from '../../lib/campaignForm'
import { tehranClock, clock, DAY_NAME, WEEK } from '../../lib/schedule'
import { previewDay } from '../../lib/slotPreview'

/** One day of the chosen settings, worked out here for a first look. The day plan of the server is the truth. */
export function SlotPreview({ f, banners }: { f: CampaignForm; banners: Banner[] }) {
  const { t } = useT()
  const [weekday, setWeekday] = useState(() => tehranClock(Date.now()).weekday)
  const byId = new Map(banners.map((b) => [b.id, b]))
  const picked = f.banners.map((id) => byId.get(id)).filter((b): b is Banner => b !== undefined)
  const timing = timingOf(f)
  const slots = previewDay({
    windows: timing.windows, weekday, intervalMinutes: timing.interval_minutes, order: timing.order, rotationMinutes: timing.rotation_minutes,
    deleteAfterMinutes: timing.delete_after_minutes, bannerMinutes: picked.map(stayMinutes), endMinute: null,
  })
  return (
    <aside className="ad-preview" aria-label={t('Preview')}>
      <section className="card">
        <div className="card-head">
          <h2><Clock aria-hidden /> {t('Preview of one day')}</h2>
          <span className="pill info">{t('Preview')}</span>
        </div>
        <p className="muted small">{t('A rough picture from the settings above, for one channel. The real plan is in the day plan page.')}</p>
        <div className="chips" role="group" aria-label={t('Day of the week')}>
          {WEEK.map((d) => <Chip key={d} pressed={weekday === d} onClick={() => setWeekday(d)}>{t(DAY_NAME[d] ?? '')}</Chip>)}
        </div>
        {picked.length === 0 && <p className="muted small">{t('Choose a banner to see the sends.')}</p>}
        {picked.length > 0 && slots.length === 0 && <p className="muted small">{t('Nothing is sent on this day.')}</p>}
        {slots.length > 0 && (
          <>
            <p className="small"><b>{t('{n} sends', { n: n(slots.length) })}</b></p>
            <ol className="slots">
              {slots.map((s) => (
                <li key={s.start}>
                  <b className="ltr-num">{clock(s.start)}</b>
                  <span>{s.index === null ? t('A random banner') : (picked[s.index]?.name ?? '')}</span>
                  <small className="muted ltr-num">{t('until {a}', { a: clock(s.end) })}{s.cut ? ` · ${t('cut at the end of the hours')}` : ''}{repeatNote(picked[s.index ?? -1], s.end - s.start, t)}</small>
                </li>
              ))}
            </ol>
          </>
        )}
      </section>
    </aside>
  )
}

/** " · replies 12 times" for a banner that repeats its replies: how many repeats fit in the send. */
function repeatNote(b: Banner | undefined, minutes: number, t: (k: string, p?: Record<string, string | number>) => string): string {
  if (!b || b.reply_mode !== 'repeat' || b.replies.length === 0 || b.repeat_every_minutes < 1 || minutes <= 0) return ''
  return ` · ${t('replies {n} times', { n: n(Math.ceil(minutes / b.repeat_every_minutes)) })}`
}
