import { useEffect, useState } from 'react'
import { Eye, EyeOff, Pencil, Plus, Trash2 } from 'lucide-react'
import { api, type Location } from '../../api'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Confirm, Empty, Field, Notice, PageHead, Skeleton, Switch } from '@kit/ui'
import { useAction, useSubmit } from '../../components/bits'
import { Modal } from '../../components/Modal'

export function LocationsPage() {
  const { t } = useT()
  const [list, reload, set] = useLoad(() => Promise.all([api.locations(), api.panels().catch(() => [])]), [])
  const [edit, setEdit] = useState<Location | 'new' | null>(null)
  const [del, setDel] = useState<Location | null>(null)
  const [run, , error] = useAction()
  const items = list.state === 'ok' ? list.data[0] : []
  const panels = list.state === 'ok' ? list.data[1] : []
  const saved = (l: Location) => {
    if (list.state !== 'ok') return
    set([items.some((x) => x.id === l.id) ? items.map((x) => (x.id === l.id ? l : x)) : [...items, l], panels])
    setEdit(null)
  }
  return (
    <div className="page-stack">
      <PageHead title={t('Locations')} sub={t('What a customer chooses first. It sells the configs you put in it.')}>
        <button type="button" onClick={() => setEdit('new')}><Plus /> {t('Add location')}</button>
      </PageHead>
      {list.state === 'loading' && <Skeleton rows={3} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {error && <Notice kind="error">{t(error)}</Notice>}
      {list.state === 'ok' && items.length === 0 && <Empty title={t('No location yet')}><p>{t('Add a location such as “Germany”, then put configs in it on the Configs page.')}</p></Empty>}
      {items.length > 0 && (
        <section className="card pad-0">
          <div className="list">
            {items.map((l) => (
              <div key={l.id} className="list-item">
                <div className="grow">
                  <div className="title">{l.label}</div>
                  <div className="meta">
                    {l.panel_ids.length === 0 ? <span className="warn-text">{t('No config in it')}</span> : l.panel_ids.map((id) => <span key={id}>{panels.find((p) => p.id === id)?.name ?? id}</span>)}
                    <a href="#/configs">{t('Choose configs')}</a>
                  </div>
                </div>
                <span className={'pill ' + (l.visible ? 'ok' : '')}>{l.visible ? <Eye /> : <EyeOff />} {l.visible ? t('Shown') : t('Hidden')}</span>
                <div className="row-actions">
                  <button type="button" className="ghost icon" aria-label={t('Edit')} title={t('Edit')} onClick={() => setEdit(l)}><Pencil /></button>
                  <button type="button" className="danger icon" aria-label={t('Delete')} title={t('Delete')} onClick={() => setDel(l)}><Trash2 /></button>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}
      <LocationForm open={edit !== null} loc={edit === 'new' ? null : edit} onClose={() => setEdit(null)} onSaved={saved} />
      <Confirm open={del !== null} title={t('Delete location {name}', { name: del?.label ?? '' })} body={t('A location with products attached cannot be deleted; hide it instead.')} confirmLabel={t('Delete')} onClose={() => setDel(null)}
        onConfirm={() => { const l = del; setDel(null); if (l && list.state === 'ok') void run(async () => { await api.deleteLocation(l.id); set([items.filter((x) => x.id !== l.id), panels]) }) }} />
    </div>
  )
}

function LocationForm({ open, loc, onClose, onSaved }: { open: boolean; loc: Location | null; onClose: () => void; onSaved: (l: Location) => void }) {
  const { t } = useT()
  const [label, setLabel] = useState('')
  const [sort, setSort] = useState('0')
  const [visible, setVisible] = useState(true)
  const f = useSubmit()
  useEffect(() => {
    if (!open) return
    f.clear()
    setLabel(loc?.label ?? ''); setSort(String(loc?.sort ?? 0)); setVisible(loc?.visible ?? true)
  }, [open, loc])
  async function submit() {
    await f.run(async () => onSaved(await api.saveLocation(loc?.id ?? null, { label: label.trim(), sort: Number(sort) || 0, visible })))
  }
  return (
    <Modal open={open} title={loc ? t('Edit location') : t('Add location')} submitLabel={loc ? t('Save') : t('Add')} busy={f.busy} onSubmit={submit} onClose={onClose}>
      <Field label={t('Name')} hint={t('Plain text, no emoji or flag.')}>
        <input value={label} onChange={(e) => setLabel(e.target.value)} maxLength={64} required {...f.bad('label')} />
      </Field>
      <Field label={t('Order')} hint={t('Smaller numbers come first.')}>
        <input type="number" inputMode="numeric" value={sort} onChange={(e) => setSort(e.target.value)} />
      </Field>
      <Switch label={t('Show to customers')} checked={visible} onChange={setVisible} />
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
    </Modal>
  )
}
