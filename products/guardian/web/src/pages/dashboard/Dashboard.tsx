import { useEffect, useState } from 'react'
import { AlertTriangle, Bot, ChevronLeft, LogIn, Plus, Send, ServerCrash, ShieldX, Unplug } from 'lucide-react'
import { api } from '../../api'
import { useMe } from '../../App'
import { Progress } from '@kit/chart'
import { DayChart } from '@kit/dayChart'
import { useT } from '@kit/i18n'
import { Link, n, useLoad } from '@kit/lib'
import { Notice, PageHead, Skeleton, StatTile } from '@kit/ui'

type Series = 'entered' | 'sent' | 'refused'
const REASONS = ['join', 'robot', 'banned', 'rate', 'unverifiable', 'target_off', 'unknown', 'internal']

export function DashboardPage() {
  const { t, suggestLang } = useT()
  const me = useMe()
  // The panel starts in the bot's language until the admin picks one.
  useEffect(() => suggestLang(me.bot_lang), [me.bot_lang, suggestLang])
  const [stats] = useLoad(() => (me.perms.stats ? api.stats(14) : Promise.resolve(null)), [me.perms.stats])
  const [targets] = useLoad(() => api.targets(), [])
  const [status] = useLoad(() => (me.perms.stats ? api.status() : Promise.resolve(null)), [me.perms.stats])
  const [series, setSeries] = useState<Series>('entered')

  const off = targets.state === 'ok' ? targets.data.filter((x) => x.kind === 'uploader' && !x.connected) : []
  const noTargets = targets.state === 'ok' && targets.data.length === 0

  const attention: { id: string; tone: 'warn' | 'danger'; icon: typeof Unplug; text: string; to: string }[] = []
  if (status.state === 'ok' && status.data?.snapshot && !status.data.snapshot.signal) attention.push({ id: 'sig', tone: 'danger', icon: ServerCrash, text: t('The bot is not responding.'), to: '/settings' })
  if (status.state === 'ok' && status.data?.snapshot?.rate_limited) attention.push({ id: 'rate', tone: 'warn', icon: AlertTriangle, text: t('Telegram is slowing the bot down right now.'), to: '/settings' })
  if (noTargets) attention.push({ id: 'none', tone: 'warn', icon: Bot, text: t('No bot is connected yet.'), to: '/bots' })
  if (off.length > 0) attention.push({ id: 'off', tone: 'warn', icon: Unplug, text: t('{n} bot is not connected yet: people cannot pass through it.', { n: n(off.length) }), to: '/bots' })

  return (
    <div className="page-stack">
      <PageHead title={t('Dashboard')} sub={t('Who entered through the guardian, and why some were refused.')}>
        {me.perms.targets && (
          <Link to="/codes/new" className="btn">
            <Plus aria-hidden /> {t('New link')}
          </Link>
        )}
      </PageHead>
      {attention.length > 0 && (
        <section className="card">
          <div className="card-head">
            <h2>{t('Needs attention')}</h2>
          </div>
          <div className="attn">
            {attention.map((a) => (
              <Link key={a.id} to={a.to} className="alert-row">
                <span className={'alert-ico ' + a.tone}>
                  <a.icon />
                </span>
                <span className="alert-text">{a.text}</span>
                <ChevronLeft className="flip-ltr muted" size={16} aria-hidden />
              </Link>
            ))}
          </div>
        </section>
      )}

      {!me.perms.stats ? (
        <Notice kind="warn">{t('You do not have permission to see the numbers.')}</Notice>
      ) : stats.state === 'loading' ? (
        <Skeleton rows={4} />
      ) : stats.state === 'error' ? (
        <Notice kind="error">{t(stats.error)}</Notice>
      ) : stats.data ? (
        <>
          {stats.data.off && (
            <Notice kind="warn">
              {t('Statistics are switched off: nothing new is counted. These numbers are from before.')} <Link to="/features">{t('Features')}</Link>
            </Notice>
          )}
          <div className="tiles three">
            <StatTile icon={LogIn} tone="blue" label={t('Entered')} value={n(stats.data.last7.entered)} note={t('last 7 days · 14 days: {n}', { n: n(stats.data.last14.entered) })} />
            <StatTile icon={Send} tone="teal" label={t('Sent on')} value={n(stats.data.last7.sent)} note={t('last 7 days · 14 days: {n}', { n: n(stats.data.last14.sent) })} />
            <StatTile icon={ShieldX} tone="danger" label={t('Refused')} value={n(stats.data.last7.refused)} note={t('last 7 days · 14 days: {n}', { n: n(stats.data.last14.refused) })} />
          </div>
          <div className="cols two-one">
            <section className="card">
              <div className="card-head">
                <h2>{t('Last 14 days')}</h2>
                <div className="seg" role="group" aria-label={t('Series')}>
                  {(['entered', 'sent', 'refused'] as Series[]).map((s) => (
                    <button key={s} type="button" aria-pressed={series === s} onClick={() => setSeries(s)}>
                      {t(s === 'entered' ? 'Entered' : s === 'sent' ? 'Sent on' : 'Refused')}
                    </button>
                  ))}
                </div>
              </div>
              <DayChart days={stats.data.days.map((d) => ({ day: d.day, count: d[series] }))} unitKey="{n} people" label={t(series === 'entered' ? 'Entered' : series === 'sent' ? 'Sent on' : 'Refused')} />
            </section>
            <section className="card">
              <div className="card-head">
                <h2>{t('Why people were refused (14 days)')}</h2>
              </div>
              <Reasons reasons={stats.data.last14.reasons} total={stats.data.last14.refused} />
            </section>
          </div>
          <section className="card">
            <div className="card-head">
              <h2>{t('Users')}</h2>
              <Link to="/users" className="small">
                {t('Manage')}
              </Link>
            </div>
            <div className="tiles three" style={{ gap: 12 }}>
              {[
                [t('All'), stats.data.users.total],
                [t('Active this week'), stats.data.users.active7],
                [t('Banned'), stats.data.users.banned],
              ].map(([label, v]) => (
                <div key={label as string} className="kv">
                  <span className="muted small">{label}</span>
                  <b className="num">{n(v as number)}</b>
                </div>
              ))}
            </div>
          </section>
        </>
      ) : null}
    </div>
  )
}

function Reasons({ reasons, total }: { reasons: Record<string, number>; total: number }) {
  const { t } = useT()
  const list = REASONS.filter((r) => (reasons[r] ?? 0) > 0).map((r) => [r, reasons[r] ?? 0] as const)
  if (total === 0 || list.length === 0)
    return (
      <p className="muted" style={{ margin: 0 }}>
        {t('Nobody was refused.')}
      </p>
    )
  const max = Math.max(1, ...list.map(([, v]) => v))
  return (
    <ul className="rank-list">
      {list.map(([r, v]) => (
        <li key={r}>
          <div className="rankrow two">
            <span className="name">
              {r === 'unverifiable' && <AlertTriangle size={13} style={{ verticalAlign: '-2px' }} />} {t('reason.' + r)}
            </span>
            <span className="val">
              {n(v)} <span className="muted small">· {n(Math.round((100 * v) / total))}٪</span>
            </span>
            <Progress value={v} max={max} tone="danger" ariaLabel={t('reason.' + r) + ': ' + n(v)} size="sm" />
          </div>
        </li>
      ))}
    </ul>
  )
}
