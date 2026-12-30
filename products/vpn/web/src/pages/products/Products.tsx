import { useMemo, useState } from 'react'
import { Eye, EyeOff, LayoutList, Pencil, Plus, Trash2 } from 'lucide-react'
import { api, type Category, type Location, type Product } from '../../api'
import { useT } from '@kit/i18n'
import { n, useLoad } from '@kit/lib'
import { Confirm, Empty, Notice, Skeleton } from '@kit/ui'
import { SearchBox, useAction } from '../../components/bits'
import { money } from '../../lib/fmt'
import { ProductForm } from './ProductForm'
import { TemplateDialog } from './TemplateDialog'

type Data = { products: Product[]; categories: Category[]; locations: Location[] }

export function ProductsPage() {
  const { t } = useT()
  const [list, reload, set] = useLoad<Data>(async () => {
    const [products, categories, locations] = await Promise.all([api.products(), api.categories(), api.locations()])
    return { products, categories, locations }
  }, [])
  const [edit, setEdit] = useState<Product | 'new' | null>(null)
  const [del, setDel] = useState<Product | null>(null)
  const [templates, setTemplates] = useState(false)
  const [query, setQuery] = useState('')
  const [run, , error] = useAction()
  const data = list.state === 'ok' ? list.data : null
  const shown = useMemo(() => (data?.products ?? []).filter((p) => !query.trim() || p.title.includes(query.trim())), [data, query])
  const saved = (p: Product) => {
    if (!data) return
    set({ ...data, products: data.products.some((x) => x.id === p.id) ? data.products.map((x) => (x.id === p.id ? p : x)) : [...data.products, p] })
    setEdit(null)
  }
  const catName = (id: number | null) => data?.categories.find((c) => c.id === id)?.title
  return (
    <div className="page-stack">
      <div className="toolbar">
        <button type="button" onClick={() => setEdit('new')}><Plus /> {t('Add product')}</button>
        <button type="button" className="secondary" disabled={!data} onClick={() => setTemplates(true)}><LayoutList /> {t('From templates')}</button>
      </div>
      {list.state === 'loading' && <Skeleton rows={5} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {error && <Notice kind="error">{t(error)}</Notice>}
      {data && data.products.length > 0 && (
        <div className="toolbar">
          <SearchBox value={query} onChange={setQuery} placeholder={t('Search products')} />
          <span className="total">{t('{n} products', { n: n(shown.length) })}</span>
        </div>
      )}
      {data && data.products.length === 0 && <Empty title={t('No product yet')}><p>{t('A product needs a location to be sold. Add locations first if you have none.')}</p></Empty>}
      {data && shown.length > 0 && (
        <section className="card pad-0">
          <div className="list">
            {shown.map((p) => (
              <div key={p.id} className="list-item">
                <div className="grow">
                  <div className="title">{p.title}</div>
                  <div className="meta">
                    <span>{p.volume_gb === null ? t('Unlimited volume') : t('{n} GB', { n: n(p.volume_gb) })}</span>
                    <span>{t('{n} days', { n: n(p.days) })}</span>
                    {catName(p.category_id) && <span>{catName(p.category_id)}</span>}
                    <span>{p.location_ids.map((id) => data.locations.find((l) => l.id === id)?.label).filter(Boolean).join('، ') || t('No location')}</span>
                  </div>
                </div>
                <div className="row-end price"><b>{money(p.price_minor, p.currency, t)}</b></div>
                {!p.visible && <span className="pill"><EyeOff /> {t('Hidden')}</span>}
                {p.visible && <span className="pill ok desktop-inline"><Eye /> {t('Shown')}</span>}
                <div className="row-actions">
                  <button type="button" className="ghost icon" aria-label={t('Edit')} title={t('Edit')} onClick={() => setEdit(p)}><Pencil /></button>
                  <button type="button" className="danger icon" aria-label={t('Delete')} title={t('Delete')} onClick={() => setDel(p)}><Trash2 /></button>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}
      {data && <TemplateDialog open={templates} categories={data.categories} locations={data.locations} taken={data.products.map((p) => p.title)} onClose={() => setTemplates(false)} onDone={() => { setTemplates(false); reload() }} />}
      {data && <ProductForm open={edit !== null} product={edit === 'new' ? null : edit} categories={data.categories} locations={data.locations} onClose={() => setEdit(null)} onSaved={saved} />}
      <Confirm open={del !== null} title={t('Delete product {name}', { name: del?.title ?? '' })} body={t('Services already sold keep working; the product is only removed from the shop.')} confirmLabel={t('Delete')} onClose={() => setDel(null)}
        onConfirm={() => { const p = del; setDel(null); if (p && data) void run(async () => { await api.deleteProduct(p.id); set({ ...data, products: data.products.filter((x) => x.id !== p.id) }) }) }} />
    </div>
  )
}
