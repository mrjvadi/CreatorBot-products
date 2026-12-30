import { useEffect, useState } from 'react'
import { useT } from '@kit/i18n'
import { n, useLoad } from '@kit/lib'
import { Chip, Field, Notice, Skeleton, useToast } from '@kit/ui'
import type { Category, Location } from '../../api'
import { useSubmit } from '../../components/bits'
import { Modal } from '../../components/Modal'
import { ToggleChips } from '../../components/ToggleChips'
import { digits, money } from '../../lib/fmt'
import { sales, type Template } from '../../salesApi'

/** Create several plans at once from the fixed volumes, priced by the gigabyte. */
export function TemplateDialog({ open, categories, locations, taken, onClose, onDone }: {
  open: boolean
  categories: Category[]
  locations: Location[]
  taken: string[]
  onClose: () => void
  onDone: () => void
}) {
  const { t } = useT()
  const toast = useToast()
  const f = useSubmit()
  const [rows] = useLoad(sales.templates, [])
  const [picked, setPicked] = useState<number[]>([])
  const [category, setCategory] = useState('')
  const [ids, setIds] = useState<number[]>([])
  const [price, setPrice] = useState('')
  const [currency, setCurrency] = useState('IRT')
  useEffect(() => {
    if (!open) return
    f.clear()
    setPicked([]); setCategory(''); setIds(locations.map((l) => l.id)); setPrice(''); setCurrency('IRT')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])
  const list: Template[] = rows.state === 'ok' ? rows.data : []
  const perGb = Number(price) || 0
  const submit = () => f.run(async () => {
    const r = await sales.importTemplates({ gb: picked, category_id: category ? Number(category) : null, location_ids: ids, price_per_gb_minor: perGb, currency: currency.trim() })
    toast('ok', r.skipped.length ? t('{n} plans added, {m} already existed', { n: n(r.created.length), m: n(r.skipped.length) }) : t('{n} plans added', { n: n(r.created.length) }))
    onDone()
  })
  return (
    <Modal open={open} title={t('Add plans from templates')} submitLabel={t('Add {n} plans', { n: n(picked.length) })} busy={f.busy} disabled={picked.length === 0 || perGb <= 0} onSubmit={() => void submit()} onClose={onClose}>
      {rows.state === 'loading' && <Skeleton rows={3} />}
      {rows.state === 'error' && <Notice kind="error">{t(rows.error)}</Notice>}
      <div className="chips" role="group" aria-label={t('Volumes, 30 days each')}>
        {list.map((x) => <Chip key={x.gb} pressed={picked.includes(x.gb)} onClick={() => setPicked((p) => (p.includes(x.gb) ? p.filter((g) => g !== x.gb) : [...p, x.gb].sort((a, b) => a - b)))}>{t('{n} GB', { n: n(x.gb) })}</Chip>)}
      </div>
      <div className="two-fields">
        <Field label={t('Price of each GB')} hint={perGb > 0 ? money(perGb, currency, t) : undefined}>
          <input className="ltr" inputMode="numeric" value={price} onChange={(e) => setPrice(digits(e.target.value))} {...f.bad('price_per_gb_minor')} />
        </Field>
        <Field label={t('Currency')} hint={t('IRT is Toman.')}>
          <input className="ltr" value={currency} maxLength={5} onChange={(e) => setCurrency(e.target.value.toUpperCase())} {...f.bad('currency')} />
        </Field>
      </div>
      <Field label={t('Category')}>
        <select value={category} onChange={(e) => setCategory(e.target.value)}>
          <option value="">{t('No category')}</option>
          {categories.map((c) => <option key={c.id} value={c.id}>{c.title}</option>)}
        </select>
      </Field>
      <ToggleChips label={t('Sold in')} options={locations.map((l) => ({ id: l.id, label: l.label }))} value={ids} onChange={setIds} emptyText={t('Add a location first.')} />
      {picked.length > 0 && perGb > 0 && (
        <ul className="price-preview" aria-label={t('Preview of the prices')}>
          {list.filter((x) => picked.includes(x.gb)).map((x) => (
            <li key={x.gb}>
              <span>{x.title}{taken.includes(x.title) && <span className="pill warn">{t('Already exists')}</span>}</span>
              <b>{money(x.gb * perGb, currency, t)}</b>
            </li>
          ))}
        </ul>
      )}
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
    </Modal>
  )
}
