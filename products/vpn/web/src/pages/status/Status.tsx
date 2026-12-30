import { useT } from '@kit/i18n'
import { Link, n, when } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { gb } from '../../lib/fmt'
import { KIND } from '../../lib/kinds'
import type { PanelNow } from '../../opsApi'
import { useLive } from './useLive'

const WHY: Record<string, string> = { auth: 'Login refused', unavailable: 'No answer', rejected: 'Request refused', config: 'Settings are unreadable', other: 'Unexpected answer', out_of_stock: 'No ready config left', outgoing: 'The outgoing server does not answer' }

export function StatusPage() {
  const { t } = useT()
  const { data, error, retry } = useLive()
  return (
    <div className="page-stack">
      <PageHead title={t('Live status')} sub={data ? t('Refreshes every 20 seconds · {v}', { v: when(data.at) }) : undefined} />
      {error && <Notice kind="error" retry={retry}>{t(error)}</Notice>}
      {!data && !error && <Skeleton rows={4} />}
      {data && data.panels.length === 0 && <Empty title={t('No panel yet')}><Link to="/panels">{t('Add the first panel')}</Link></Empty>}
      {data && data.panels.length > 0 && (
        <section className="card">
          <div className="list flush">{data.panels.map((p) => <PanelRow key={p.id} p={p} />)}</div>
        </section>
      )}
      {data && data.alerts.length > 0 && (
        <section className="card">
          <div className="card-head"><h2>{t('Link sharing, last 7 days')}</h2></div>
          <div className="list flush">
            {data.alerts.map((a) => (
              <a key={a.service_id} className="list-item" href={'#/services/' + a.service_id}>
                <div className="grow">
                  <div className="title"><code dir="ltr">{a.account}</code></div>
                  <div className="meta"><span>{when(a.at)}</span></div>
                </div>
                <span className="pill warn">{t('{n} addresses', { n: n(a.addresses) })}</span>
              </a>
            ))}
          </div>
        </section>
      )}
    </div>
  )
}

function PanelRow({ p }: { p: PanelNow }) {
  const { t } = useT()
  return (
    <div className="list-item">
      <div className="grow">
        <div className="title">{p.name}</div>
        <div className="meta">
          <span>{t(KIND[p.kind] ?? p.kind)}</span>
          {p.up && <span>{t('{n} accounts', { n: n(p.accounts) })}</span>}
          {p.up && p.online !== null && <span>{t('{n} online', { n: n(p.online) })}</span>}
          {p.up && <span>{t('{v} used', { v: gb(p.used_bytes, t) })}</span>}
          {p.up && p.kind !== 'manual' && <span>{t('{n} ms', { n: n(p.millis) })}</span>}
          {p.error && <span>{t(WHY[p.error] ?? p.error)}</span>}
        </div>
      </div>
      {!p.enabled ? <span className="pill">{t('Off')}</span> : <span className={'pill ' + (p.up ? 'ok' : 'off')}>{p.up ? t('Answering') : t('Not answering')}</span>}
    </div>
  )
}
