import { useState } from 'react'
import { useT } from '@kit/i18n'
import { Field, Notice, Switch } from '@kit/ui'
import { useSubmit } from '../../components/bits'
import { Modal } from '../../components/Modal'
import { ToggleChips } from '../../components/ToggleChips'
import { subsApi, withUids, type Sub, type SubsData } from './api'
import { LinePicker } from './LinePicker'
import { LineOrder } from './LineOrder'

export function SubEditor({ data, sub, onClose, onSaved }: { data: SubsData; sub: Sub | null; onClose: () => void; onSaved: (d: SubsData) => void }) {
  const { t } = useT()
  const [name, setName] = useState(sub?.name ?? '')
  const [enabled, setEnabled] = useState(sub?.enabled ?? true)
  const [items, setItems] = useState(() => withUids(sub?.items ?? []))
  const [products, setProducts] = useState(sub?.product_ids ?? [])
  const f = useSubmit()
  const moved = data.products.filter((p) => products.includes(p.id) && p.sub_id !== 0 && p.sub_id !== sub?.id)
  const submit = () => f.run(async () => onSaved(await subsApi.save(sub?.id ?? null, { name: name.trim(), enabled, items, product_ids: products })))
  return (
    <Modal open wide title={sub ? t('Edit sub') : t('New sub')} submitLabel={t('Save')} busy={f.busy} onSubmit={() => void submit()} onClose={onClose}>
      <Field label={t('Name')} hint={t('Only admins see this name.')}>
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={64} required {...f.bad('name')} />
      </Field>
      <Switch label={t('On')} hint={t('Off: its products behave as if they had no sub.')} checked={enabled} onChange={setEnabled} />
      <LineOrder choices={data.choices} items={items} onChange={setItems} />
      {!data.info_on && <Notice kind="info">{t('Display lines are switched off in Features: customers do not get them.')}</Notice>}
      <LinePicker choices={data.choices} items={items} onChange={setItems} />
      <ToggleChips label={t('Products using this sub')} emptyText={t('No product yet')} value={products} onChange={setProducts}
        options={data.products.map((p) => ({ id: p.id, label: p.title }))} />
      {moved.length > 0 && <Notice kind="warn">{t('These products leave their current sub: {names}', { names: moved.map((p) => p.title).join('، ') })}</Notice>}
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
    </Modal>
  )
}
