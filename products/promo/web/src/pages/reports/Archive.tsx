// What was removed from the lists. Removing keeps the records and the report.

import { Archive as ArchiveIcon } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Link, useLoad, when } from '@kit/lib'
import { Notice } from '@kit/ui'
import { call } from '../../api'

type Entry = { kind: 'ad' | 'campaign' | 'banner'; id: number; name: string; at: number; report?: string }

const KINDS: Record<Entry['kind'], string> = { ad: 'Button', campaign: 'Campaign', banner: 'Banner' }

function Row({ e }: { e: Entry }) {
  const { t } = useT()
  const body = (
    <div className="grow">
      <div className="title">{e.name}</div>
      <div className="meta">
        <span className="pill">{t(KINDS[e.kind])}</span>
        <span>{t('Removed: {time}', { time: when(new Date(e.at).toISOString()) })}</span>
        {e.report ? <bdi dir="ltr">{e.report}</bdi> : <span>{t('It never ran, so it has no report')}</span>}
      </div>
    </div>
  )
  return e.report ? (
    <Link to={`/reports/${e.report}`} className="code-row run-row">
      {body}
    </Link>
  ) : (
    <div className="code-row run-row">{body}</div>
  )
}

export function Archive() {
  const { t } = useT()
  const [list, reload] = useLoad(() => call<{ items: Entry[] }>('GET', 'api/archive').then((r) => r.items ?? []), [])
  if (list.state === 'error') {
    return (
      <Notice kind="error" retry={reload}>
        {t(list.error)}
      </Notice>
    )
  }
  if (list.state !== 'ok' || list.data.length === 0) return null
  return (
    <details className="card report-settings">
      <summary>
        <ArchiveIcon aria-hidden /> {t('Archive')}
      </summary>
      {list.data.map((e) => (
        <Row key={e.kind + e.id} e={e} />
      ))}
    </details>
  )
}
