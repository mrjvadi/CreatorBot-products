import { useEffect, useState } from 'react'
import { api, type Category, type Location, type Product } from '../../api'
import { useT } from '@kit/i18n'
import { Field, Notice, Switch } from '@kit/ui'
import { useSubmit } from '../../components/bits'
import { Modal } from '../../components/Modal'
import { ToggleChips } from '../../components/ToggleChips'
import { digits } from '../../lib/fmt'

/** Add or edit a product. Empty volume means unlimited traffic. */
export function ProductForm({ open, product, categories, locations, onClose, onSaved }: {
  open: boolean
  product: Product | null
  categories: Category[]
  locations: Location[]
  onClose: () => void
  onSaved: (p: Product) => void
}) {
  const { t } = useT()
  const f = useSubmit()
  const [title, setTitle] = useState('')
  const [unlimited, setUnlimited] = useState(false)
  const [volume, setVolume] = useState('30')
  const [days, setDays] = useState('30')
  const [price, setPrice] = useState('')
  const [currency, setCurrency] = useState('IRT')
  const [limit, setLimit] = useState('1')
  const [category, setCategory] = useState('')
  const [visible, setVisible] = useState(true)
  const [sort, setSort] = useState('0')
  const [ids, setIds] = useState<number[]>([])
  useEffect(() => {
    if (!open) return
    f.clear()
    const p = product
    setTitle(p?.title ?? ''); setUnlimited(p ? p.volume_gb === null : false); setVolume(String(p?.volume_gb ?? 30)); setDays(String(p?.days ?? 30))
    setPrice(p ? String(p.price_minor) : ''); setCurrency(p?.currency ?? 'IRT'); setLimit(String(p?.user_limit ?? 1)); setCategory(p?.category_id ? String(p.category_id) : '')
    setVisible(p?.visible ?? true); setSort(String(p?.sort ?? 0)); setIds(p?.location_ids ?? [])
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, product])

  async function submit() {
    await f.run(async () =>
      onSaved(await api.saveProduct(product?.id ?? null, {
        category_id: category ? Number(category) : null, title: title.trim(), volume_gb: unlimited ? null : Number(volume) || 0, days: Number(days) || 0,
        price_minor: Number(price) || 0, currency: currency.trim().toUpperCase(), user_limit: Number(limit) || 0, visible, sort: Number(sort) || 0, location_ids: ids,
      })),
    )
  }

  return (
    <Modal open={open} title={product ? t('Edit product') : t('Add product')} submitLabel={product ? t('Save') : t('Add')} busy={f.busy} onSubmit={submit} onClose={onClose}>
      <Field label={t('Title')}>
        <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={96} required {...f.bad('title')} />
      </Field>
      <Switch label={t('Unlimited volume')} hint={t('The customer is limited only by days.')} checked={unlimited} onChange={setUnlimited} />
      <div className="two-fields">
        {!unlimited && (
          <Field label={t('Volume (GB)')}>
            <input inputMode="numeric" value={volume} onChange={(e) => setVolume(digits(e.target.value))} required {...f.bad('volume_gb')} />
          </Field>
        )}
        <Field label={t('Days')}>
          <input inputMode="numeric" value={days} onChange={(e) => setDays(digits(e.target.value))} required {...f.bad('days')} />
        </Field>
      </div>
      <div className="two-fields">
        <Field label={t('Price')}>
          <input inputMode="numeric" value={price} onChange={(e) => setPrice(digits(e.target.value))} required {...f.bad('price_minor')} />
        </Field>
        <Field label={t('Currency')} hint={t('IRT is Toman.')}>
          <input className="ltr" value={currency} onChange={(e) => setCurrency(e.target.value.toUpperCase())} maxLength={5} required {...f.bad('currency')} />
        </Field>
      </div>
      <div className="two-fields">
        <Field label={t('Category')}>
          <select value={category} onChange={(e) => setCategory(e.target.value)}>
            <option value="">{t('No category')}</option>
            {categories.map((c) => <option key={c.id} value={c.id}>{c.title}</option>)}
          </select>
        </Field>
        <Field label={t('Simultaneous devices')} hint={t('0 means no limit.')}>
          <input inputMode="numeric" value={limit} onChange={(e) => setLimit(digits(e.target.value))} {...f.bad('user_limit')} />
        </Field>
      </div>
      <ToggleChips label={t('Sold in')} options={locations.map((l) => ({ id: l.id, label: l.label }))} value={ids} onChange={setIds} emptyText={t('Add a location first.')} />
      <Field label={t('Order')} hint={t('Smaller numbers come first.')}>
        <input type="number" inputMode="numeric" value={sort} onChange={(e) => setSort(e.target.value)} />
      </Field>
      <Switch label={t('Show in the shop')} checked={visible} onChange={setVisible} />
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
    </Modal>
  )
}
