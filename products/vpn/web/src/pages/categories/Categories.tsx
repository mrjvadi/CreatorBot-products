import { useEffect, useState } from 'react'
import { Eye, EyeOff, Pencil, Plus, Trash2 } from 'lucide-react'
import { api, type Category } from '../../api'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Confirm, Empty, Field, Notice, PageHead, Skeleton, Switch } from '@kit/ui'
import { useAction, useSubmit } from '../../components/bits'
import { Modal } from '../../components/Modal'

export function CategoriesPage() {
  const { t } = useT()
  const [list, reload, set] = useLoad(() => api.categories(), [])
  const [edit, setEdit] = useState<Category | 'new' | null>(null)
  const [del, setDel] = useState<Category | null>(null)
  const [run, , error] = useAction()
  const items = list.state === 'ok' ? list.data : []
  const saved = (c: Category) => {
    set(items.some((x) => x.id === c.id) ? items.map((x) => (x.id === c.id ? c : x)) : [...items, c])
    setEdit(null)
  }
  return (
    <div className="page-stack">
      <PageHead title={t('Categories')} sub={t('Optional groups such as “Monthly” or “Unlimited” that organise the shop.')}>
        <button type="button" onClick={() => setEdit('new')}><Plus /> {t('Add category')}</button>
      </PageHead>
      {list.state === 'loading' && <Skeleton rows={3} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {error && <Notice kind="error">{t(error)}</Notice>}
      {list.state === 'ok' && items.length === 0 && <Empty title={t('No category yet')}><p>{t('Products work without categories; add them when the shop grows.')}</p></Empty>}
      {items.length > 0 && (
        <section className="card pad-0">
          <div className="list">
            {items.map((c) => (
              <div key={c.id} className="list-item">
                <div className="grow"><div className="title">{c.title}</div></div>
                <span className={'pill ' + (c.visible ? 'ok' : '')}>{c.visible ? <Eye /> : <EyeOff />} {c.visible ? t('Shown') : t('Hidden')}</span>
                <div className="row-actions">
                  <button type="button" className="ghost icon" aria-label={t('Edit')} title={t('Edit')} onClick={() => setEdit(c)}><Pencil /></button>
                  <button type="button" className="danger icon" aria-label={t('Delete')} title={t('Delete')} onClick={() => setDel(c)}><Trash2 /></button>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}
      <CategoryForm open={edit !== null} cat={edit === 'new' ? null : edit} onClose={() => setEdit(null)} onSaved={saved} />
      <Confirm open={del !== null} title={t('Delete category {name}', { name: del?.title ?? '' })} body={t('Its products stay, without a category.')} confirmLabel={t('Delete')} onClose={() => setDel(null)}
        onConfirm={() => { const c = del; setDel(null); if (c) void run(async () => { await api.deleteCategory(c.id); set(items.filter((x) => x.id !== c.id)) }) }} />
    </div>
  )
}

function CategoryForm({ open, cat, onClose, onSaved }: { open: boolean; cat: Category | null; onClose: () => void; onSaved: (c: Category) => void }) {
  const { t } = useT()
  const [title, setTitle] = useState('')
  const [sort, setSort] = useState('0')
  const [visible, setVisible] = useState(true)
  const f = useSubmit()
  useEffect(() => {
    if (!open) return
    f.clear()
    setTitle(cat?.title ?? ''); setSort(String(cat?.sort ?? 0)); setVisible(cat?.visible ?? true)
  }, [open, cat])
  async function submit() {
    await f.run(async () => onSaved(await api.saveCategory(cat?.id ?? null, { title: title.trim(), sort: Number(sort) || 0, visible })))
  }
  return (
    <Modal open={open} title={cat ? t('Edit category') : t('Add category')} submitLabel={cat ? t('Save') : t('Add')} busy={f.busy} onSubmit={submit} onClose={onClose}>
      <Field label={t('Title')}>
        <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={64} required {...f.bad('title')} />
      </Field>
      <Field label={t('Order')} hint={t('Smaller numbers come first.')}>
        <input type="number" inputMode="numeric" value={sort} onChange={(e) => setSort(e.target.value)} />
      </Field>
      <Switch label={t('Show to customers')} checked={visible} onChange={setVisible} />
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
    </Modal>
  )
}
