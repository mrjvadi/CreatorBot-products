import { useEffect } from 'react'
import { AlertTriangle, Bot, CheckCircle2, ChevronLeft, LogIn, LogOut, Megaphone, UserPlus, Unplug, WifiOff } from 'lucide-react'
import { api, type Attention, type Dashboard } from '../../api'
import { useMe } from '../../App'
import { AreaChart } from '@kit/chart'
import { useT } from '@kit/i18n'
import { Link, n, useLoad } from '@kit/lib'
import { Notice, PageHead, Skeleton, StatTile } from '@kit/ui'
import { lostReason } from '../../lib/channelState'
import { points, sum } from '../../lib/days'
import { linkProblem } from '@kit/pairing'
import { StatsOff } from '../../lib/StatsOff'

export function DashboardPage() {
  const { t, suggestLang } = useT()
  const me = useMe()
  useEffect(() => suggestLang(me.bot_lang), [me.bot_lang, suggestLang])
  const [d, reload] = useLoad(() => (me.perms.stats ? api.dashboard() : Promise.resolve(null)), [me.perms.stats])
  return (
    <div className="page-stack">
      <PageHead title={t('Dashboard')} sub={<bdi dir="ltr">@{me.bot_username}</bdi>} />
      {!me.perms.stats && <Notice kind="warn">{t('You do not have permission to see the numbers.')}</Notice>}
      {d.state === 'loading' && <Skeleton rows={5} />}
      {d.state === 'error' && <Notice kind="error" retry={reload}>{t(d.error)}</Notice>}
      {d.state === 'ok' && d.data && <Body d={d.data} />}
    </div>
  )
}

function Body({ d }: { d: Dashboard }) {
  const { t } = useT()
  return (
    <>
      {!d.bus && (
        <Notice kind="warn">{t('The bot is not connected to the message bus right now, so connected bots get no answer until it is back.')}</Notice>
      )}
      <Tiles d={d} />
      {d.stats_off ? (
        <StatsOff />
      ) : (
        <div className="cols">
          <Trend title="Joined" metric="joined" d={d} />
          <Trend title="Left" metric="left" d={d} />
        </div>
      )}
      <Attentions items={d.attention} />
    </>
  )
}

function Tiles({ d }: { d: Dashboard }) {
  const { t } = useT()
  const none = d.channels.total === 0
  return (
    <div className="tiles tiles-six">
      <StatTile icon={Megaphone} tone="blue" label={t('Working channels')} value={n(d.channels.ok)} note={none ? t('No channel yet') : t('of {n}', { n: n(d.channels.total) })} to="/channels" />
      <StatTile icon={AlertTriangle} tone={d.channels.lost > 0 ? 'danger' : 'teal'} label={t('Channels needing attention')} value={n(d.channels.lost)} note={d.channels.lost > 0 ? t('Open the list to fix them') : t('Nothing to fix')} to="/channels" />
      <StatTile icon={Bot} tone="violet" label={t('Connected bots')} value={n(d.bots_connected)} to="/bots" />
      {!d.stats_off && (
        <>
          <StatTile icon={LogIn} tone="teal" label={t('Joined today')} value={n(d.today.joined)} />
          <StatTile icon={LogOut} tone="amber" label={t('Left today')} value={n(d.today.left)} />
          <StatTile icon={UserPlus} tone="blue" label={t('Join requests today')} value={n(d.today.requested)} />
        </>
      )}
    </div>
  )
}

function Trend({ title, metric, d }: { title: 'Joined' | 'Left'; metric: 'joined' | 'left'; d: Dashboard }) {
  const { t } = useT()
  return (
    <section className="card">
      <div className="card-head">
        <h2>{t(title)}</h2>
        <span className="muted small">{t('Last 30 days: {n}', { n: n(sum(d.days, metric)) })}</span>
      </div>
      <AreaChart points={points(d.days, metric)} format={(v) => n(Math.round(v))} height={170} color={metric === 'joined' ? 'var(--c1)' : 'var(--c-hot)'} ariaLabel={t(title) + ' · ' + t('Last 30 days: {n}', { n: n(sum(d.days, metric)) })} emptyText={t('No data yet')} />
    </section>
  )
}

function Attentions({ items }: { items: Attention[] }) {
  const { t } = useT()
  return (
    <section className="card">
      <div className="card-head">
        <h2>{t('Needs attention')}</h2>
      </div>
      {items.length === 0 ? (
        <p className="ok-line">
          <CheckCircle2 aria-hidden /> {t('Nothing needs your attention')}
        </p>
      ) : (
        <div className="attn">
          {items.map((a, i) => (
            <Row key={i} a={a} />
          ))}
        </div>
      )}
    </section>
  )
}

function Row({ a }: { a: Attention }) {
  const { t } = useT()
  const lost = a.kind === 'channel_lost'
  const Icon = lost ? WifiOff : Unplug
  return (
    <Link to={lost ? '/channels' : '/bots'} className="alert-row">
      <span className="alert-ico warn">
        <Icon />
      </span>
      <span className="alert-text">
        {lost ? (
          <>
            <strong>{a.title || a.chat_id}</strong> · {t(lostReason(a.reason))}
          </>
        ) : (
          <>
            <strong dir="ltr">@{a.username}</strong> · {t(linkProblem(a.code ?? ''))}
          </>
        )}
      </span>
      <ChevronLeft className="flip-ltr muted" size={16} aria-hidden />
    </Link>
  )
}
