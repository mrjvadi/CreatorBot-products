import { useState } from 'react'
import { ScrollText, Search } from 'lucide-react'
import { auditApi, type AuditRow } from '../../api/discovery'
import { useT } from '@kit/i18n'
import { describe, n, useLoad, when } from '@kit/lib'
import { Chip, Empty, Notice, PageHead, Skeleton } from '@kit/ui'

// English dictionary key for each action code the server writes. A code that is
// not listed (a new one) is shown as it is.
const ACTION_KEY: Record<string, string> = {
  'admin.save': 'Admin saved', 'admin.remove': 'Admin removed',
  'backup.restore': 'Backup restored', 'backup.json': 'Backup downloaded',
  'broadcast.create': 'Broadcast created', 'broadcast.confirm': 'Broadcast confirmed', 'broadcast.cancel': 'Broadcast cancelled', 'broadcast.pause': 'Broadcast paused', 'broadcast.resume': 'Broadcast resumed',
  'bulk.autodelete': 'Bulk auto-delete', 'bulk.protect': 'Bulk protection', 'bulk.reset_downloads': 'Bulk download reset',
  'buttons.report': 'Button report',
  'code.save': 'Code saved', 'code.delete': 'Code deleted', 'code.rename': 'Code renamed', 'code.order': 'Code reordered',
  'code.item.caption': 'Code file caption', 'code.item.move': 'Code file moved', 'code.item.remove': 'Code file removed',
  'delivery.settings': 'Delivery settings', 'downloads.reset_user': 'Downloads reset for a user', 'folder.delete': 'Folder deleted',
  'guardian.connect': 'Guardian connected', 'guardian.disconnect': 'Guardian disconnected', 'guardian.update': 'Guardian updated',
  'lock.delete': 'Lock deleted', 'locks.chatmember': 'Lock check changed', 'locks.leave_notice': 'Leave notice changed', 'locks.optional': 'Optional locks changed',
  'payment.confirm': 'Payment confirmed', 'payment.refund': 'Payment refunded', 'payment.reject': 'Payment rejected',
  'pay.method': 'Payment method changed', 'pay.method_order': 'Payment methods reordered', 'pay.access': 'Payment list changed',
  'pay.card': 'Card saved', 'pay.card_removed': 'Card removed', 'pay.card_order': 'Cards reordered',
  'payments.gateway_key': 'Gateway key saved', 'payments.gateway_key_remove': 'Gateway key removed',
  'paywall.set': 'Paywall set', 'paywall.set_all': 'Paywall set for all',
  'plan.create': 'Plan created', 'plan.update': 'Plan updated', 'plan.delete': 'Plan deleted',
  'report.code_deleted': 'Reported code deleted',
  'settings.delete': 'Setting deleted', 'settings.set': 'Setting changed',
  'storage.forget_missing': 'Missing files forgotten', 'storage.set': 'Storage chat set',
  'subscription.revoke': 'Subscription revoked', 'text.locked': 'Text locked',
  'upload.approve': 'Upload approved', 'upload.reject': 'Upload rejected', 'upload.ban': 'Uploader banned', 'upload.unban': 'Uploader unbanned', 'uploads.settings': 'Upload settings',
  'user.ban': 'User banned', 'user.unban': 'User unbanned',
}

// The audit log: rows are only ever added, never changed or removed.
export function AuditPage() {
  const { t } = useT()
  const label = (code: string) => {
    const k = ACTION_KEY[code] ?? (code.startsWith('bulk.') ? 'Bulk change' : code.startsWith('report.') ? 'Report action' : '')
    return k ? t(k) : code
  }
  const [first, reloadFirst] = useLoad(() => auditApi.list(), [])
  const [more, setMore] = useState<AuditRow[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const rows = first.state === 'ok' ? [...first.data.rows, ...more] : []
  async function older() {
    setBusy(true)
    try {
      const r = await auditApi.list(rows[rows.length - 1]!.id)
      setMore((m) => [...m, ...r.rows])
      if (r.rows.length === 0) setError(t('That is everything.'))
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }
  const [q, setQ] = useState('')
  const [kind, setKind] = useState('')
  const kinds = [...new Set(rows.map((r) => r.action))]
  const needle = q.trim().toLowerCase()
  const shown = rows.filter((r) => (!kind || r.action === kind) && (!needle || [r.action, label(r.action), r.target, r.actor, r.detail].some((x) => String(x ?? '').toLowerCase().includes(needle))))
  return (
    <div className="page-stack">
      <PageHead title={t('Audit log')} sub={t('Bulk tools, download resets and report actions. Nothing here can be edited or deleted.')} />
      {first.state === 'loading' && <Skeleton rows={6} />}
      {first.state === 'error' && <Notice kind="error" retry={reloadFirst}>{t(first.error)}</Notice>}
      {first.state === 'ok' && rows.length === 0 && <Empty icon={ScrollText} title={t('Nothing logged yet')} />}
      {rows.length > 0 && (
        <>
          <div className="toolbar">
            <label className="search au-search">
              <Search aria-hidden />
              <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('Search the log')} aria-label={t('Search the log')} />
            </label>
            <span className="total">{t('{n} rows', { n: n(shown.length) })}</span>
          </div>
          {kinds.length > 1 && (
            <div className="chips au-chips">
              <Chip pressed={kind === ''} onClick={() => setKind('')} count={n(rows.length)}>{t('All')}</Chip>
              {kinds.map((k) => (
                <Chip key={k} pressed={kind === k} onClick={() => setKind(kind === k ? '' : k)} count={n(rows.filter((r) => r.action === k).length)}>
                  <span title={k}>{label(k)}</span>
                </Chip>
              ))}
            </div>
          )}
          {shown.length === 0 ? (
            <Empty icon={ScrollText} title={t('Nothing matches')} />
          ) : (
            <div className="card pad-0">
              <div className="table-wrap au-table">
                <table>
                  <thead>
                    <tr>
                      <th>{t('When')}</th>
                      <th>{t('Action')}</th>
                      <th>{t('Target')}</th>
                      <th>{t('By')}</th>
                      <th>{t('Detail')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {shown.map((a) => (
                      <tr key={a.id}>
                        <td data-l={t('When')}>{when(a.at)}</td>
                        <td data-l={t('Action')}><span className="pill" title={a.action}>{label(a.action)}</span></td>
                        <td data-l={t('Target')}>{a.target ? <code className="ltr">{a.target}</code> : <span className="muted">—</span>}</td>
                        <td data-l={t('By')}><code className="ltr">{a.actor}</code></td>
                        <td data-l={t('Detail')}>{a.detail ? <bdi>{a.detail}</bdi> : <span className="muted">—</span>}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </>
      )}
      {error && <p className="muted small">{error}</p>}
      {rows.length >= 50 && (
        <div><button type="button" className="secondary" disabled={busy} onClick={older}>{t('Older rows')}</button></div>
      )}
    </div>
  )
}
