import { useState } from 'react'
import { Ban, Check, Flag, Trash2 } from 'lucide-react'
import { reportsApi, type ReportAction, type ReportItem } from '../../api/discovery'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { Link, describe, useLoad, when } from '@kit/lib'
import { Confirm, Empty, Notice, PageHead, Skeleton, useToast } from '@kit/ui'

// Reports from users. Handling one is final and logged; the first admin to act
// wins (the bot's report message offers the same actions).
export function ReportsPage() {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const [all, setAll] = useState(false)
  const [list, reload] = useLoad(() => reportsApi.list(all), [all])
  const [pending, setPending] = useState<{ r: ReportItem; action: ReportAction } | null>(null)
  const [busy, setBusy] = useState(false)

  async function run() {
    if (!pending) return
    const { r, action } = pending
    setPending(null)
    setBusy(true)
    try {
      await reportsApi.handle(r.id, action)
      toast('ok', t('Done'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
      reload()
    }
  }
  const label = (a?: string) => ({ dismissed: t('Dismissed'), code_deleted: t('Code deleted'), reporter_banned: t('Reporter banned') })[a ?? ''] ?? ''
  const body = (a: ReportAction) => (a === 'delete_code' ? t('The code and its files are deleted for good.') : a === 'ban_reporter' ? t('The person who reported can no longer use the bot.') : t('The report is closed with no other action.'))

  return (
    <div className="page-stack">
      <PageHead title={t('Reports')} sub={t('Files your users reported with the report button.')}>
        <div className="seg" role="group" aria-label={t('Reports')}>
          <button type="button" aria-pressed={!all} onClick={() => setAll(false)}>{t('Open')}</button>
          <button type="button" aria-pressed={all} onClick={() => setAll(true)}>{t('All')}</button>
        </div>
      </PageHead>
      {list.state === 'loading' && <Skeleton rows={4} />}
      {list.state === 'error' && (
        <Notice kind="error">
          {t(list.error)}{' '}
          <button type="button" className="ghost" onClick={reload}>{t('Try again')}</button>
        </Notice>
      )}
      {list.state === 'ok' && list.data.reports.length === 0 && (
        <Empty icon={Flag} title={all ? t('No reports yet') : t('No open reports')}>
          <p>{t('Turn on the report button under Texts and buttons to let users report files.')}</p>
          <Link to="/texts" className="btn secondary">{t('Open texts and buttons')}</Link>
        </Empty>
      )}
      {list.state === 'ok' && list.data.reports.length > 0 && (
        <div className="card pad-0">
          <div className="list">
            {list.data.reports.map((r) => (
              <div key={r.id} className="list-item rp-item">
                <span className={'row-ico ' + (r.open ? 'warn' : '')} aria-hidden><Flag /></span>
                <div className="grow">
                  <div className="title">
                    <Link to={`/codes/${encodeURIComponent(r.slug)}`}><code className="ltr">{r.slug}</code></Link>{' '}
                    {r.open ? <span className="pill warn">{t('Open')}</span> : label(r.action) ? <span className="pill">{label(r.action)}</span> : null}
                  </div>
                  <div className="meta">
                    <span>{t('Reported by')} <code className="ltr">{r.reporter}</code></span>
                    <span>{when(r.created_at)}</span>
                  </div>
                </div>
                {r.open && (
                  <div className="rp-actions">
                    <button type="button" className="secondary sm" disabled={busy} onClick={() => setPending({ r, action: 'dismiss' })}><Check /> {t('Dismiss')}</button>
                    <button type="button" className="danger sm" disabled={busy} onClick={() => setPending({ r, action: 'delete_code' })}><Trash2 /> {t('Delete code')}</button>
                    {me.perms.users && (
                      <button type="button" className="danger sm" disabled={busy} onClick={() => setPending({ r, action: 'ban_reporter' })}><Ban /> {t('Ban reporter')}</button>
                    )}
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>
      )}
      <Confirm open={!!pending} title={t('Handle this report?')} body={pending ? body(pending.action) : ''} confirmLabel={t('Confirm')} onConfirm={run} onClose={() => setPending(null)} />
    </div>
  )
}
