import { useState } from 'react'
import { LogIn, LogOut, UserPlus } from 'lucide-react'
import { api, type Channel, type Stats } from '../../api'
import { useMe } from '../../App'
import { AreaChart } from '@kit/chart'
import { useT } from '@kit/i18n'
import { n, useLoad } from '@kit/lib'
import { StatsOff } from '../../lib/StatsOff'
import { Empty, Field, Notice, PageHead, Skeleton, StatTile } from '@kit/ui'
import { points, type Metric } from '../../lib/days'

const RANGES = [7, 30, 90]
const METRICS: { key: Metric; label: string }[] = [
  { key: 'joined', label: 'Joined' },
  { key: 'left', label: 'Left' },
  { key: 'requested', label: 'Requests' },
]

export function StatsPage() {
  const { t } = useT()
  const me = useMe()
  const [days, setDays] = useState(30)
  const [chat, setChat] = useState<number | null>(null)
  const [channels] = useLoad(() => api.channels(), [])
  const [stats, reload] = useLoad(() => api.stats(days, chat), [days, chat])
  const list = channels.state === 'ok' ? channels.data.items : []
  const off = stats.state === 'ok' && stats.data.off === true

  return (
    <div className="page-stack">
      <PageHead title={t('Statistics')} sub={<bdi dir="ltr">@{me.bot_username}</bdi>}>
        <div className="seg" role="group" aria-label={t('Days')} hidden={off}>
          {RANGES.map((r) => (
            <button key={r} type="button" aria-pressed={days === r} onClick={() => setDays(r)}>
              {t('{n} days', { n: n(r) })}
            </button>
          ))}
        </div>
      </PageHead>
      {!off && list.length > 1 && (
        <div className="filter-row">
          <Field label={t('Channel')}>
            <select value={chat ?? ''} onChange={(e) => setChat(e.target.value === '' ? null : Number(e.target.value))}>
              <option value="">{t('All channels')}</option>
              {list.map((c) => (
                <option key={c.chat_id} value={c.chat_id}>
                  {c.title || c.chat_id}
                </option>
              ))}
            </select>
          </Field>
        </div>
      )}
      {stats.state === 'loading' && <Skeleton rows={5} />}
      {stats.state === 'error' && <Notice kind="error" retry={reload}>{t(stats.error)}</Notice>}
      {off && <StatsOff />}
      {stats.state === 'ok' && !off && <Body s={stats.data} days={days} channels={list} />}
    </div>
  )
}

function Body({ s, days, channels }: { s: Stats; days: number; channels: Channel[] }) {
  const { t } = useT()
  const [metric, setMetric] = useState<Metric>('joined')
  const label = METRICS.find((m) => m.key === metric)?.label ?? 'Joined'
  const title = (id: number) => channels.find((c) => c.chat_id === id)?.title || String(id)
  const links = [...s.links].sort((a, b) => b.joined - a.joined)
  return (
    <>
      <div className="tiles three">
        <StatTile icon={LogIn} tone="teal" label={t('Joined')} value={n(s.totals.joined)} note={t('last {n} days', { n: n(days) })} />
        <StatTile icon={LogOut} tone="amber" label={t('Left')} value={n(s.totals.left)} note={t('last {n} days', { n: n(days) })} />
        <StatTile icon={UserPlus} tone="blue" label={t('Requests')} value={n(s.totals.requested)} note={t('last {n} days', { n: n(days) })} />
      </div>
      <section className="card">
        <div className="card-head">
          <h2>{t('Day by day')}</h2>
          <div className="seg" role="group" aria-label={t('Series')}>
            {METRICS.map((m) => (
              <button key={m.key} type="button" aria-pressed={metric === m.key} onClick={() => setMetric(m.key)}>
                {t(m.label)}
              </button>
            ))}
          </div>
        </div>
        <AreaChart points={points(s.days, metric)} format={(v) => n(Math.round(v))} ariaLabel={t(label) + ' · ' + t('last {n} days', { n: n(days) })} emptyText={t('No data yet')} />
      </section>
      <section className="card">
        <div className="card-head">
          <div>
            <h2>{t('Joins by invite link')}</h2>
            <p className="lead">{t('Each invite link the bot made has a name, so you can see where people came from.')}</p>
          </div>
        </div>
        {links.length === 0 ? (
          <Empty title={t('No joins through a named link in this period')} />
        ) : (
          <div className="mb-grid">
            {links.map((l) => (
              <section key={l.chat_id + ':' + l.name} className="card">
                <div className="mb-title">{l.name || t('Unnamed link')}</div>
                <dl className="mb-facts">
                  <div><dt>{t('Channel')}</dt><dd>{title(l.chat_id)}</dd></div>
                  <div><dt>{t('Joined')}</dt><dd>{n(l.joined)}</dd></div>
                </dl>
              </section>
            ))}
          </div>
        )}
      </section>
    </>
  )
}
