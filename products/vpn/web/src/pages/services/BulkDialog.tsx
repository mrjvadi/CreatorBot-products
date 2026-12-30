import { useEffect, useState } from 'react'
import { XCircle } from 'lucide-react'
import { api, type Action, type BulkPreview, type BulkResult, type BulkSelect } from '../../api'
import { useT } from '@kit/i18n'
import { describe, n } from '@kit/lib'
import { Field, Notice, Switch } from '@kit/ui'
import { Modal } from '../../components/Modal'
import { digits } from '../../lib/fmt'
import { KEYED, useActionKey } from './parts'

/**
 * One action over the selected services. It first asks the server how many
 * the selection really holds (a dry run), then runs them one by one and shows
 * what each did: done, skipped (already so) or failed with the reason.
 */
export function BulkDialog({ bulk, selection, count, onClose, onDone }: {
  bulk: { action: Action; title: string } | null
  selection: BulkSelect
  count: number
  onClose: () => void
  onDone: () => void
}) {
  const { t } = useT()
  const open = bulk !== null
  const key = useActionKey(open)
  const type = bulk?.action.type
  const [amount, setAmount] = useState('')
  const [text, setText] = useState('')
  const [onPanel, setOnPanel] = useState(false)
  const [preview, setPreview] = useState<BulkPreview | null>(null)
  const [result, setResult] = useState<BulkResult | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!bulk) return
    setAmount(''); setText(''); setOnPanel(false); setResult(null); setError(''); setPreview(null)
    api.bulkPreview(selection, { type: bulk.action.type }).then(setPreview, (e) => setError(describe(e)))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const num = Number(amount) || 0
  const valid = type === 'add_gb' ? num > 0 : type === 'add_days' ? num >= 1 : type === 'message' ? text.trim().length > 0 : true
  const action = (): Action => {
    const a: Action = { type: type! }
    if (type && KEYED.includes(type)) a.key = key
    if (type === 'add_gb') a.gb = num
    if (type === 'add_days') a.days = Math.floor(num)
    if (type === 'message') a.text = text.trim()
    if (type === 'delete') a.on_panel = onPanel
    return a
  }
  async function run() {
    setBusy(true); setError('')
    try { setResult(await api.bulk(selection, action())) } catch (e) { setError(describe(e)) } finally { setBusy(false) }
  }
  const total = preview?.count ?? count

  return (
    <Modal open={open} title={bulk?.title ?? ''} wide submitLabel={result ? undefined : t('Run on {n} services', { n: n(total) })} busy={busy}
      disabled={!valid || !preview || preview.count === 0} onSubmit={() => void run()} onClose={result ? onDone : onClose}>
      {!result && (
        <>
          <Notice kind="info">
            {t('{n} services will change.', { n: n(total) })}
            {preview && preview.sample.length > 0 && <> <bdi dir="ltr" className="small">{preview.sample.join(', ')}{preview.count > preview.sample.length ? '…' : ''}</bdi></>}
            {preview?.more && <> {t('Only the first 500 are changed; run it again for the rest.')}</>}
          </Notice>
          {(type === 'add_gb' || type === 'add_days') && (
            <Field label={type === 'add_gb' ? t('Gigabytes to add') : t('Days to add')} hint={type === 'add_gb' ? t('Unlimited services are skipped.') : t('Services without an end date are skipped. Counting starts from the later of now and the current end.')}>
              <input inputMode="decimal" value={amount} onChange={(e) => setAmount(type === 'add_days' ? digits(e.target.value) : e.target.value.replace(/[^0-9.]/g, ''))} required />
            </Field>
          )}
          {type === 'message' && (
            <Field label={t('Message')} hint={t('Sent by the bot to each customer. Plain text, up to 1000 characters.')}>
              <textarea rows={4} maxLength={1000} value={text} onChange={(e) => setText(e.target.value)} required />
            </Field>
          )}
          {type === 'delete' && (
            <>
              <Switch label={t('Also delete the accounts on the panels')} hint={t('Off removes them from the bot only; the accounts stay on the panel.')} checked={onPanel} onChange={setOnPanel} />
              <Notice kind="warn">{t('Deleting cannot be undone.')}</Notice>
            </>
          )}
          {(type === 'enable' || type === 'disable') && <p className="muted small">{type === 'enable' ? t('Services that are already on are skipped.') : t('Services that are already off are skipped.')}</p>}
        </>
      )}
      {result && <BulkSummary r={result} />}
      {error && <Notice kind="error">{t(error)}</Notice>}
    </Modal>
  )
}

function BulkSummary({ r }: { r: BulkResult }) {
  const { t } = useT()
  const bad = r.items.filter((x) => !x.ok)
  return (
    <>
      <div className="kv-row">
        <div className="kv"><span className="muted small">{t('Done')}</span><b>{n(r.done)}</b></div>
        <div className="kv"><span className="muted small">{t('Skipped')}</span><b>{n(r.skipped)}</b></div>
        <div className="kv"><span className="muted small">{t('Failed')}</span><b className={r.failed ? 'warn-text' : ''}>{n(r.failed)}</b></div>
      </div>
      {r.failed === 0 ? <Notice kind="ok">{t('Finished. Every change is in the audit log.')}</Notice> : (
        <div className="list flush bulk-result" aria-label={t("Failed")}>
          {bad.map((x) => (
            <div key={x.id} className="list-item">
              <XCircle aria-hidden className="warn-text" />
              <div className="grow"><bdi dir="ltr">{x.name}</bdi><div className="meta">{x.message}</div></div>
            </div>
          ))}
        </div>
      )}
    </>
  )
}
