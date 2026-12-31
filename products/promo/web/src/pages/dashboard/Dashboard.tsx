import { useEffect } from 'react'
import { CalendarClock, CircleCheck, Hourglass, LogIn, Plug, Plus, Power, PowerOff, Radio } from 'lucide-react'
import { api, type Dashboard, type NextChange } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { Link, n, useLoad } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton, StatTile } from '@kit/ui'
import { tehranStamp } from '../../lib/format'
import { DayPlan } from './DayPlan'

export function DashboardPage() {
  const { t, suggestLang } = useT()
  const me = useMe()
  useEffect(() => suggestLang(me.bot_lang), [me.bot_lang, suggestLang])
  const [d, reload] = useLoad(() => (me.perms.stats ? api.dashboard() : Promise.resolve(null)), [me.perms.stats])
  return (
    <div className="page-stack">
      <PageHead title={t('Dashboard')} sub={<bdi dir="ltr">@{me.bot_username}</bdi>}>
        {me.perms.ads && (
          <Link to="/ads/new" className="btn">
            <Plus aria-hidden /> {t('New button')}
          </Link>
        )}
      </PageHead>
      {!me.perms.stats && <Notice kind="warn">{t('You do not have permission to see the numbers.')}</Notice>}
      {d.state === 'loading' && <Skeleton rows={5} />}
      {d.state === 'error' && <Notice kind="error" retry={reload}>{t(d.error)}</Notice>}
      {d.state === 'ok' && d.data && <Body d={d.data} canSeeAds={me.perms.ads} />}
    </div>
  )
}

function Body({ d, canSeeAds }: { d: Dashboard; canSeeAds: boolean }) {
  const { t } = useT()
  return (
    <>
      {!d.bus && <Notice kind="warn">{t('The bot is not connected to the message bus right now, so connected bots get no answer until it is back.')}</Notice>}
      <div className="tiles tiles-six">
        <StatTile icon={Radio} tone="teal" label={t('Running')} value={n(d.running)} note={t('Buttons that are on')} to="/ads" />
        <StatTile icon={CircleCheck} tone="blue" label={t('Showing now')} value={n(d.shown_now)} note={t('Inside their hours')} to="/ads" />
        <StatTile icon={Hourglass} tone="amber" label={t('Waiting')} value={n(d.waiting)} note={t('Paused or draft')} to="/ads" />
        <StatTile icon={Plug} tone="violet" label={t('Connected bots')} value={n(d.bots)} to="/bots" />
        <StatTile icon={LogIn} tone="teal" label={t('Joins today')} value={n(d.joins_today)} />
        <StatTile icon={LogIn} tone="blue" label={t('Joins in 7 days')} value={n(d.joins_7d)} />
      </div>
      <div className={canSeeAds ? 'pr-grid wide' : ''}>
        {canSeeAds && <DayPlan />}
        <NextChanges items={d.next_changes} />
      </div>
    </>
  )
}

function NextChanges({ items }: { items: NextChange[] }) {
  const { t } = useT()
  return (
    <section className="card">
      <div className="card-head">
        <h2>{t('Next changes')}</h2>
        <span className="muted small">{t('In Tehran time')}</span>
      </div>
      {items.length === 0 ? (
        <Empty title={t('No change is coming')} icon={CalendarClock}>
          <p className="muted small">{t('Buttons that run all day, and ones with no end date, never change by themselves.')}</p>
        </Empty>
      ) : (
        <div className="rows pr-rows">
          {items.map((c) => (
            <Link key={`${c.ad_id}-${c.at}`} to={`/ads/${c.ad_id}`} className="row-item next-change">
              <span className={'row-ico ' + (c.on ? 'ok' : 'warn')} aria-hidden>
                {c.on ? <Power /> : <PowerOff />}
              </span>
              <span className="text">
                <b>{c.title}</b>
                <small>{c.on ? t('Turns on') : t('Turns off')}</small>
              </span>
              <time className="muted small">{tehranStamp(c.at)}</time>
            </Link>
          ))}
        </div>
      )}
    </section>
  )
}
