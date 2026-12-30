import { useMemo } from 'react'
import { Link as LinkIcon } from 'lucide-react'
import { api } from '../../api'
import { useT } from '@kit/i18n'
import { Link, n, useLoad } from '@kit/lib'
import { Empty, Notice, Skeleton } from '@kit/ui'
import { DayTimeline } from '../../components/DayTimeline'
import { todayRows } from '../../lib/daysPlan'
import { tehranClock } from '../../lib/schedule'

/** Today's 24 hours of every ad that can still show. */
export function DayPlan() {
  const { t } = useT()
  const [list, reload] = useLoad(() => api.ads(), [])
  const now = useMemo(() => Date.now(), [list])
  const rows = list.state === 'ok' ? todayRows(list.data, now, t, n) : []
  return (
    <section className="card">
      <div className="card-head">
        <h2>{t('Today’s plan')}</h2>
        <span className="muted small">{t('24 hours, Tehran time')}</span>
      </div>
      {list.state === 'loading' && <Skeleton rows={3} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {list.state === 'ok' && rows.length === 0 && (
        <Empty title={t('No button is planned for today')} icon={LinkIcon}>
          <Link to="/ads/new" className="btn secondary">
            {t('New button')}
          </Link>
        </Empty>
      )}
      {rows.length > 0 && <DayTimeline rows={rows} nowMinute={tehranClock(now).minute} ariaLabel={t('Today’s plan')} />}
    </section>
  )
}
