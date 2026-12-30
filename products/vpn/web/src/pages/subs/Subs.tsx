import { useState } from 'react'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import { n, useLoad } from '@kit/lib'
import { Confirm, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { useAction } from '../../components/bits'
import { panelCount, subsApi, type Sub, type SubsData } from './api'
import { SubEditor } from './SubEditor'
import './subs.css'

export function SubsPage() {
  const { t } = useT()
  const [data, reload, set] = useLoad(() => subsApi.list(), [])
  const [edit, setEdit] = useState<Sub | 'new' | null>(null)
  const [del, setDel] = useState<Sub | null>(null)
  const [run, , error] = useAction()
  const d = data.state === 'ok' ? data.data : null
  return (
    <div className="page-stack">
      <PageHead title={t('Sub groups')} sub={t('A sub is an ordered list of configs. Give it to a product and its customers see exactly these.')}>
        <button type="button" disabled={!d} onClick={() => setEdit('new')}><Plus /> {t('New sub')}</button>
      </PageHead>
      {data.state === 'loading' && <Skeleton rows={3} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {error && <Notice kind="error">{t(error)}</Notice>}
      {d && !d.on && <Notice kind="warn">{t('Sub groups are switched off in Features. New services are made without them; those already on several panels keep theirs.')}</Notice>}
      {d && d.subs.length === 0 && <Empty title={t('No sub yet')}><p>{t('For example “VIP” with ten configs and “Normal” with three.')}</p></Empty>}
      {d && d.subs.length > 0 && (
        <section className="card pad-0">
          <div className="list">
            {d.subs.map((s) => <SubRow key={s.id} sub={s} data={d} onEdit={() => setEdit(s)} onDelete={() => setDel(s)} />)}
          </div>
        </section>
      )}
      {d && edit !== null && (
        <SubEditor key={edit === 'new' ? 'new' : edit.id} data={d} sub={edit === 'new' ? null : edit} onClose={() => setEdit(null)}
          onSaved={(next) => { set(next); setEdit(null) }} />
      )}
      <Confirm open={del !== null} title={t('Delete sub {name}', { name: del?.name ?? '' })} body={t('A sub still used by a product or a service cannot be deleted.')}
        confirmLabel={t('Delete')} onClose={() => setDel(null)}
        onConfirm={() => { const s = del; setDel(null); if (s) void run(async () => set(await subsApi.remove(s.id))) }} />
    </div>
  )
}

function SubRow({ sub, data, onEdit, onDelete }: { sub: Sub; data: SubsData; onEdit: () => void; onDelete: () => void }) {
  const { t } = useT()
  const products = data.products.filter((p) => sub.product_ids.includes(p.id)).map((p) => p.title)
  return (
    <div className="list-item">
      <div className="grow">
        <div className="title">{sub.name}</div>
        <div className="meta sub-meta">
          <span>{t('{n} configs', { n: n(panelCount(sub.items)) })}</span>
          <span>{products.length ? products.join('، ') : t('No product uses it')}</span>
          {sub.services > 0 && <span>{t('{n} services chose it', { n: n(sub.services) })}</span>}
        </div>
      </div>
      <span className={'pill ' + (sub.enabled ? 'ok' : '')}>{sub.enabled ? t('On') : t('Off')}</span>
      <div className="row-actions">
        <button type="button" className="ghost icon" aria-label={t('Edit sub {name}', { name: sub.name })} title={t('Edit')} onClick={onEdit}><Pencil /></button>
        <button type="button" className="danger icon" aria-label={t('Delete sub {name}', { name: sub.name })} title={t('Delete')} onClick={onDelete}><Trash2 /></button>
      </div>
    </div>
  )
}
