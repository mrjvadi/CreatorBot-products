import { useEffect, useState } from 'react'
import { api, type Action, type ActionType, type Service } from '../../api'
import { useT } from '@kit/i18n'
import { describe, useLoad } from '@kit/lib'
import { Field, Notice, Switch, useToast } from '@kit/ui'
import { Modal } from '../../components/Modal'
import { digits } from '../../lib/fmt'
import { KEYED, useActionKey } from './parts'

/** The dialogs of the detail page's actions. Titles and explanations by kind. */
const TEXT: Partial<Record<ActionType, { title: string; body?: string; submit: string }>> = {
  add_gb: { title: 'Add volume', submit: 'Add' },
  reduce_gb: { title: 'Reduce volume', body: 'The cap goes down by this much. It cannot go below one megabyte.', submit: 'Reduce' },
  add_days: { title: 'Add days', body: 'Counting starts from the later of now and the current end.', submit: 'Add' },
  reset_usage: { title: 'Reset usage', body: 'Used traffic goes back to zero; the cap and the end date stay.', submit: 'Reset' },
  revoke_sub: { title: 'New subscription link', body: 'The old link stops working at once. The customer must use the new one; it is not sent to them automatically.', submit: 'Make a new link' },
  clear_ips: { title: 'Clear connected addresses', body: 'The panel forgets the addresses recorded for this account.', submit: 'Clear' },
  device_limit: { title: 'Device limit', body: 'How many addresses may use the account at the same time. 0 means no limit.', submit: 'Save' },
  message: { title: 'Message the customer', submit: 'Send' },
  renew: { title: 'Renew with a plan', body: 'Gives the plan’s volume and days, zeroes the usage and switches the account on. No money is taken.', submit: 'Renew' },
  delete: { title: 'Delete this service', submit: 'Delete' },
}

export function ActionDialog({ type, service, limit, onClose, onDone }: { type: ActionType | null; service: Service; limit: number; onClose: () => void; onDone: () => void }) {
  const { t } = useT()
  const toast = useToast()
  const open = type !== null
  const key = useActionKey(open)
  const [amount, setAmount] = useState('')
  const [text, setText] = useState('')
  const [product, setProduct] = useState(0)
  const [onPanel, setOnPanel] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [products] = useLoad(() => (type === 'renew' ? api.products() : Promise.resolve([])), [type === 'renew'])

  useEffect(() => {
    if (!open) return
    setAmount(type === 'device_limit' ? String(limit) : ''); setText(''); setProduct(0); setOnPanel(true); setError('')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const num = Number(amount) || 0
  const ready =
    type === 'add_gb' || type === 'reduce_gb' ? num > 0 :
    type === 'add_days' ? num >= 1 :
    type === 'message' ? text.trim() !== '' :
    type === 'renew' ? product > 0 :
    type === 'device_limit' ? amount !== '' : true
  const info = type ? TEXT[type] : undefined

  async function submit() {
    if (!type) return
    const a: Action = { type }
    if (KEYED.includes(type)) a.key = key
    if (type === 'add_gb' || type === 'reduce_gb') a.gb = num
    if (type === 'add_days') a.days = Math.floor(num)
    if (type === 'device_limit') a.limit = Math.floor(num)
    if (type === 'message') a.text = text.trim()
    if (type === 'renew') a.product_id = product
    if (type === 'delete') a.on_panel = onPanel
    setBusy(true); setError('')
    try {
      const { result } = await api.serviceAction(service.id, a)
      if (!result.ok) { setError(result.message); return }
      toast('ok', result.message || t('Done'))
      onDone()
    } catch (e) { setError(describe(e)) } finally { setBusy(false) }
  }

  return (
    <Modal open={open} title={info ? t(info.title) : ''} submitLabel={info ? t(info.submit) : undefined} busy={busy} disabled={!ready} onSubmit={() => void submit()} onClose={onClose}>
      <p className="muted small"><bdi dir="ltr">{service.username}</bdi> · {service.product_title}</p>
      {info?.body && <p className="small">{t(info.body)}</p>}
      {(type === 'add_gb' || type === 'reduce_gb') && (
        <Field label={t('Gigabytes')} hint={service.volume_bytes === 0 ? t('This service is unlimited; there is nothing to add to.') : undefined}>
          <input inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value.replace(/[^0-9.]/g, ''))} required autoFocus />
        </Field>
      )}
      {type === 'add_days' && <Field label={t('Days')}><input inputMode="numeric" value={amount} onChange={(e) => setAmount(digits(e.target.value))} required autoFocus /></Field>}
      {type === 'device_limit' && <Field label={t('Devices at the same time')}><input inputMode="numeric" value={amount} onChange={(e) => setAmount(digits(e.target.value))} required autoFocus /></Field>}
      {type === 'message' && (
        <Field label={t('Message')} hint={t('Sent by the bot. Plain text, up to 1000 characters.')}>
          <textarea rows={4} maxLength={1000} value={text} onChange={(e) => setText(e.target.value)} required autoFocus />
        </Field>
      )}
      {type === 'renew' && (
        <Field label={t('Plan')}>
          <select value={product} onChange={(e) => setProduct(Number(e.target.value))} required>
            <option value={0}>{t('Choose a plan')}</option>
            {(products.state === 'ok' ? products.data : []).map((p) => <option key={p.id} value={p.id}>{p.title}</option>)}
          </select>
        </Field>
      )}
      {type === 'delete' && (
        <>
          <Switch label={t('Also delete the account on the panel')} hint={t('Off removes it from the bot only.')} checked={onPanel} onChange={setOnPanel} />
          <Notice kind="warn">{t('Deleting cannot be undone.')}</Notice>
        </>
      )}
      {error && <Notice kind="error">{t(error)}</Notice>}
    </Modal>
  )
}
