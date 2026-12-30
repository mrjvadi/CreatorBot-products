import { BarChart3, CalendarDays, CalendarRange, Clock, Download, Lock, Users } from 'lucide-react'
import type { Code } from '../../api'
import { codesApi } from '../../api/codes'
import { useT } from '@kit/i18n'
import { n, useLoad, when } from '@kit/lib'
import { DayChart } from '@kit/dayChart'
import { Progress } from '@kit/chart'
import { LockNumbers } from '../platform/Platform'
import { Notice, Skeleton, StatTile } from '@kit/ui'
import './codes.css'

// CodeStats is the per-code numbers: real counts of how often this code was
// received, and how its channel locks performed. It needs view_stats; the page
// only mounts it for admins who have it.
export function CodeStats({ code }: { code: Code }) {
  const { t } = useT()
  const [s, reload] = useLoad(() => codesApi.stats(code.slug), [code.slug])
  return (
    <div className="stack">
      {s.state === 'loading' && <Skeleton rows={3} />}
      {s.state === 'error' && (
        <Notice kind="error">
          {t(s.error)}{' '}
          <button type="button" className="ghost" onClick={reload}>
            {t('Try again')}
          </button>
        </Notice>
      )}
      {s.state === 'ok' && (
        <>
          <div className="tiles code-tiles">
            <StatTile icon={Download} tone="blue" label={t('Received in total')} value={n(s.data.total)} />
            <StatTile icon={Users} tone="violet" label={t('Different people')} value={n(s.data.unique_users)} />
            <StatTile icon={Clock} tone="teal" label={t('Last 24 hours')} value={n(s.data.last_24h)} />
            <StatTile icon={CalendarDays} tone="amber" label={t('Last 7 days')} value={n(s.data.last_7d)} />
            <StatTile icon={CalendarRange} tone="blue" label={t('Last 30 days')} value={n(s.data.last_30d)} />
          </div>
          <section className="card">
            <div className="card-head">
              <div>
                <h2>
                  <BarChart3 /> {t('Received per day')}
                </h2>
                <p className="lead">{s.data.total === 0 ? t('Nobody has received this code yet.') : t('Last received {when}', { when: when(s.data.last_at) })}</p>
              </div>
            </div>
            {s.data.total > 0 && <DayChart days={s.data.daily} unitKey="{n} received" label={t('Received per day')} />}
          </section>
          {s.data.locks.length > 0 && (
            <section className="card">
              <div className="card-head">
                <div>
                  <h2>
                    <Lock /> {t('Channel locks')}
                  </h2>
                  <p className="lead">{t('Numbers per channel count everyone the channel was sent to across all codes that use it.')}</p>
                </div>
              </div>
              <div className="lock-perf">
                {s.data.locks.map((l) => (
                  <div key={l.chat_id} className="lock-perf-row">
                    <Progress
                      value={l.stats?.joined ?? 0}
                      max={Math.max(l.stats?.sent ?? 0, l.stats?.joined ?? 0)}
                      tone="ok"
                      ariaLabel={t('{joined} joined of {sent} sent', { joined: n(l.stats?.joined ?? 0), sent: n(l.stats?.sent ?? 0) })}
                      label={<bdi>{l.title || l.chat_id}</bdi>}
                      valueText={t('{joined} joined of {sent} sent', { joined: n(l.stats?.joined ?? 0), sent: n(l.stats?.sent ?? 0) })}
                    />
                    <LockNumbers stats={l.stats} />
                  </div>
                ))}
              </div>
            </section>
          )}
        </>
      )}
    </div>
  )
}
