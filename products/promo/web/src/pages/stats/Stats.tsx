import { useMemo, useState } from 'react'
import { LogIn, LogOut } from 'lucide-react'
import { api } from '../../api'
import { useMe } from '../../App'
import { AreaChart } from '@kit/chart'
import { useT } from '@kit/i18n'
import { n, useLoad } from '@kit/lib'
import { Notice, PageHead, Skeleton, StatTile } from '@kit/ui'
import { dayLabel } from '../../lib/format'
import { fillDays, total } from '../../lib/series'
import { Breakdown } from './Breakdown'

const RANGES = [7, 30, 90]
type Metric = 'joined' | 'left'

export function StatsPage() {
  const { t } = useT()
  const me = useMe()
  const [days, setDays] = useState(30)
  const [metric, setMetric] = useState<Metric>('joined')
  const [stats, reload] = useLoad(() => api.stats(days), [days])
  const [names] = useLoad(() => Promise.all([me.perms.ads ? api.ads() : [], me.perms.bots ? api.bots() : []]), [me.perms.ads, me.perms.bots])
  const series = useMemo(() => (stats.state === 'ok' ? fillDays(stats.data.per_day, days, Date.now()) : []), [stats, days])
  const adName = new Map((names.state === 'ok' ? names.data[0] : []).map((a) => [a.id, a.title]))
  const botName = new Map((names.state === 'ok' ? names.data[1] : []).map((b) => [b.address, b.label || '@' + b.username]))

  return (
    <div className="page-stack">
      <PageHead title={t('Statistics')} sub={t('Joins counted by the member bot, per day in UTC.')}>
        <div className="seg" role="group" aria-label={t('Days')}>
          {RANGES.map((r) => (
            <button key={r} type="button" aria-pressed={days === r} onClick={() => setDays(r)}>
              {t('{n} days', { n: n(r) })}
            </button>
          ))}
        </div>
      </PageHead>
      {stats.state === 'loading' && <Skeleton rows={5} />}
      {stats.state === 'error' && <Notice kind="error" retry={reload}>{t(stats.error)}</Notice>}
      {stats.state === 'ok' && (
        <>
          <div className="tiles two">
            <StatTile icon={LogIn} tone="teal" label={t('Joined')} value={n(total(series, 'joined'))} note={t('last {n} days', { n: n(days) })} />
            <StatTile icon={LogOut} tone="amber" label={t('Left')} value={n(total(series, 'left'))} note={t('last {n} days', { n: n(days) })} />
          </div>
          <section className="card">
            <div className="card-head">
              <h2>{t('Day by day')}</h2>
              <div className="seg" role="group" aria-label={t('Series')}>
                {(['joined', 'left'] as Metric[]).map((m) => (
                  <button key={m} type="button" aria-pressed={metric === m} onClick={() => setMetric(m)}>
                    {t(m === 'joined' ? 'Joined' : 'Left')}
                  </button>
                ))}
              </div>
            </div>
            <AreaChart
              points={series.map((g) => ({ label: dayLabel(g.key), value: g[metric] }))}
              format={(v) => n(Math.round(v))}
              color={metric === 'joined' ? 'var(--c1)' : 'var(--c-hot)'}
              ariaLabel={`${t(metric === 'joined' ? 'Joined' : 'Left')} · ${t('last {n} days', { n: n(days) })}`}
              emptyText={t('No data yet')}
            />
          </section>
          <div className="pr-grid wide">
            <Breakdown title={t('Per button')} first={t('Button')} rows={stats.data.per_ad.map((g) => ({ ...g, name: adName.get(g.key) ?? t('Button {n}', { n: n(g.key) }) }))} />
            <Breakdown title={t('Per bot')} first={t('Bot')} rows={stats.data.per_bot.map((g) => ({ ...g, name: botName.get(g.key) ?? t('A bot that was disconnected') }))} />
          </div>
        </>
      )}
    </div>
  )
}
