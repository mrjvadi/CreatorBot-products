import { useState } from 'react'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { api, type Panel } from '../../api'
import { useT } from '@kit/i18n'
import { n, useLoad, when } from '@kit/lib'
import { Confirm, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { StatusPill, useAction } from '../../components/bits'
import { KIND } from '../../lib/kinds'
import { OutgoingCard } from './OutgoingCard'
import { PanelForm } from './PanelForm'
import { StockForm } from './StockForm'

export function PanelsPage() {
  const { t } = useT()
  const [list, reload, set] = useLoad(() => api.panels(), [])
  const [exit, , setExit] = useLoad(() => api.outgoing(), [])
  const exitOn = exit.state === 'ok' && exit.data.on
  const [edit, setEdit] = useState<Panel | 'new' | null>(null)
  const [stock, setStock] = useState<Panel | null>(null)
  const [del, setDel] = useState<Panel | null>(null)
  const [run, busy, error] = useAction()
  const items = list.state === 'ok' ? list.data : []
  const saved = (p: Panel) => {
    // a new panel's inbounds are chosen on the configs page
    if (!items.some((x) => x.id === p.id) && p.kind !== 'manual') window.location.hash = '#/configs'
    set(items.some((x) => x.id === p.id) ? items.map((x) => (x.id === p.id ? p : x)) : [...items, p])
    setEdit(null)
    setStock(null)
  }

  return (
    <div className="page-stack">
      <PageHead title={t('Panels')} sub={t('The servers configs are made on. A panel that does not answer is never sold from.')}>
        <button type="button" onClick={() => setEdit('new')}>
          <Plus /> {t('Add panel')}
        </button>
      </PageHead>
      {exit.state === 'ok' && <OutgoingCard exit={exit.data} onChange={setExit} />}
      {list.state === 'loading' && <Skeleton rows={4} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {error && <Notice kind="error">{t(error)}</Notice>}
      {list.state === 'ok' && items.length === 0 && (
        <Empty title={t('No panel yet')}>
          <p>{t('Add a Marzban, Marzneshin, 3x-ui, Hiddify or PasarGuard panel, or paste ready configs as manual stock.')}</p>
          <button type="button" onClick={() => setEdit('new')}><Plus /> {t('Add panel')}</button>
        </Empty>
      )}
      {items.length > 0 && (
        <section className="card pad-0">
          <div className="list">
            {items.map((p) => (
              <PanelRow key={p.id} p={p} onEdit={() => setEdit(p)} onStock={() => setStock(p)} onDelete={() => setDel(p)} />
            ))}
          </div>
        </section>
      )}
      <PanelForm exitOn={exitOn} open={edit !== null} panel={edit === 'new' ? null : edit} onClose={() => setEdit(null)} onSaved={saved} />
      <StockForm panel={stock} onClose={() => setStock(null)} onSaved={(p) => { set(items.map((x) => (x.id === p.id ? p : x))); setStock(p) }} />
      <Confirm
        open={del !== null}
        title={t('Delete panel {name}', { name: del?.name ?? '' })}
        body={t('A panel that still has services, or a config in a location, cannot be deleted; turn it off instead.')}
        confirmLabel={t('Delete')}
        onClose={() => setDel(null)}
        onConfirm={() => {
          const p = del
          setDel(null)
          if (p) void run(async () => { await api.deletePanel(p.id); set(items.filter((x) => x.id !== p.id)) })
        }}
      />
      {busy && <span className="sr">…</span>}
    </div>
  )
}

function PanelRow({ p, onEdit, onStock, onDelete }: { p: Panel; onEdit: () => void; onStock: () => void; onDelete: () => void }) {
  const { t } = useT()
  const manual = p.kind === 'manual'
  const state = !p.enabled ? null : manual ? (p.stock && p.stock.free > 0 ? 'healthy' : 'unhealthy') : p.health
  return (
    <div className="list-item panel-row">
      <div className="grow">
        <div className="title">{p.name}</div>
        <div className="meta">
          <span>{t(KIND[p.kind] ?? p.kind)}</span>
          {p.host && <bdi dir="ltr">{p.host}</bdi>}
          {manual && p.stock ? <span>{t('{free} free · {held} sold', { free: n(p.stock.free), held: n(p.stock.held) })}</span> : <span>{p.health_checked_at ? t('Checked {when}', { when: when(p.health_checked_at) }) : t('Not checked yet')}</span>}
        </div>
        {p.health === 'unhealthy' && p.health_error && !manual && <div className="meta warn-text">{t('Last error: {e}', { e: p.health_error })}</div>}
      </div>
      {p.no_links && <span className="pill warn">{t('No link and no configs')}</span>}
      {p.insecure_tls && <span className="pill warn">{p.cert_pinned ? t('Self-made certificate, pinned') : t('Certificate not checked')}</span>}
      {p.plain_http && <span className="pill warn">{t('Plain http, not encrypted')}</span>}
      {state ? <StatusPill status={state} /> : <span className="pill">{t('Off')}</span>}
      <div className="row-actions">
        {manual && (
          <button type="button" className="secondary sm" onClick={onStock}>
            {t('Paste configs')}
          </button>
        )}
        <button type="button" className="ghost icon" title={t('Edit')} aria-label={t('Edit')} onClick={onEdit}><Pencil /></button>
        <button type="button" className="danger icon" title={t('Delete')} aria-label={t('Delete')} onClick={onDelete}><Trash2 /></button>
      </div>
    </div>
  )
}
