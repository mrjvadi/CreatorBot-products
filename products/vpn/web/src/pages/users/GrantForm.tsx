import { useEffect, useState } from 'react'
import { api } from '../../api'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Field, Notice, Switch } from '@kit/ui'
import { useSubmit } from '../../components/bits'
import { Modal } from '../../components/Modal'
import { makeKey } from '../services/parts'

/** An admin gives a customer a service from a plan, free. «Start at the first connection» is for panels that can count that way. */
export function GrantForm({ open, id, onClose }: { open: boolean; id: number; onClose: () => void }) {
  const { t } = useT()
  const f = useSubmit()
  const [d] = useLoad(() => Promise.all([api.products(), api.locations()]), [open])
  const [product, setProduct] = useState(0)
  const [location, setLocation] = useState(0)
  const [hold, setHold] = useState(false)
  const [note, setNote] = useState('')
  const [key, setKey] = useState('')
  useEffect(() => {
    if (!open) return
    f.clear(); setProduct(0); setLocation(0); setHold(false); setNote(''); setKey(makeKey())
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])
  const [products, locations] = d.state === 'ok' ? d.data : [[], []]
  const prod = products.find((p) => p.id === product)
  const here = locations.filter((l) => !prod || prod.location_ids.includes(l.id))
  return (
    <Modal open={open} title={t('Give a service')} submitLabel={t('Create the service')} busy={f.busy} disabled={!product || !location}
      onSubmit={() => f.run(async () => { const r = await api.grantService(id, { product_id: product, location_id: location, on_hold: hold, note: note.trim(), key }); onClose(); location_(r.service.id) })} onClose={onClose}>
      <p className="muted small">{t('No money moves. The account is made on a healthy panel of the location.')}</p>
      <Field label={t('Plan')}>
        <select value={product} onChange={(e) => { setProduct(Number(e.target.value)); setLocation(0) }} required {...f.bad('product_id')}>
          <option value={0}>{t('Choose a plan')}</option>
          {products.map((p) => <option key={p.id} value={p.id}>{p.title}</option>)}
        </select>
      </Field>
      <Field label={t('Location')}>
        <select value={location} onChange={(e) => setLocation(Number(e.target.value))} required {...f.bad('location_id')}>
          <option value={0}>{t('Choose a location')}</option>
          {here.map((l) => <option key={l.id} value={l.id}>{l.label}</option>)}
        </select>
      </Field>
      <Switch label={t('Start counting days at the first connection')} hint={t('Only panels that support it can do this; otherwise it is refused.')} checked={hold} onChange={setHold} disabled={!prod || prod.days <= 0} />
      <Field label={t('Note')} hint={t('Only admins see this')}>
        <textarea rows={2} maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} />
      </Field>
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
    </Modal>
  )
}

const location_ = (serviceID: number) => { window.location.hash = '#/services/' + serviceID }
