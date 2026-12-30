import { useEffect, useState } from 'react'
import { api } from '../../api'
import { useT } from '@kit/i18n'
import { Field, Notice, Switch } from '@kit/ui'
import { useSubmit } from '../../components/bits'
import { Modal } from '../../components/Modal'
import { digits } from '../../lib/fmt'

/** A manual wallet change. The reason is required and goes into the audit log. */
export function AdjustForm({ open, id, currencies, onClose, onDone }: { open: boolean; id: number; currencies: string[]; onClose: () => void; onDone: () => void }) {
  const { t } = useT()
  const f = useSubmit()
  const [cur, setCur] = useState('IRT')
  const [amount, setAmount] = useState('')
  const [take, setTake] = useState(false)
  const [note, setNote] = useState('')
  useEffect(() => {
    if (!open) return
    f.clear()
    setCur(currencies[0] ?? 'IRT'); setAmount(''); setTake(false); setNote('')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])
  const value = Number(amount) || 0
  return (
    <Modal open={open} title={t('Change wallet')} submitLabel={take ? t('Take from the wallet') : t('Add to the wallet')} busy={f.busy} disabled={value === 0 || note.trim() === ''}
      onSubmit={() => f.run(async () => { await api.adjustWallet(id, cur.trim().toUpperCase(), take ? -value : value, note.trim()); onDone() })} onClose={onClose}>
      <Switch label={t('Take money away')} hint={t('Off adds to the balance; on lowers it, never below zero.')} checked={take} onChange={setTake} />
      <div className="two-fields">
        <Field label={t('Amount')}>
          <input inputMode="numeric" value={amount} onChange={(e) => setAmount(digits(e.target.value))} required {...f.bad('delta')} />
        </Field>
        <Field label={t('Currency')}>
          <input className="ltr" list="wallet-currencies" value={cur} onChange={(e) => setCur(e.target.value.toUpperCase())} maxLength={5} required {...f.bad('currency')} />
          <datalist id="wallet-currencies">{[...new Set([...currencies, 'IRT'])].map((c) => <option key={c} value={c} />)}</datalist>
        </Field>
      </div>
      <Field label={t('Reason')} hint={t('Required. Saved with your name in the audit log.')}>
        <textarea rows={3} maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} required {...f.bad('note')} />
      </Field>
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
    </Modal>
  )
}
