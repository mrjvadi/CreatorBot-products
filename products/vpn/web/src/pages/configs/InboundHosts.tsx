import { useState } from 'react'
import { ArrowDown, ArrowUp, Copy, CopyPlus, Pencil, Plus, Trash2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Confirm, Switch } from '@kit/ui'
import { configsApi, type Config, type Hosts, type Inbound, type StoredHost } from './api'
import { blankHost, displayHost } from './draft'
import { CopyTo } from './CopyTo'

export function InboundHosts({ config, configs, inbound, hosts, busy, apply, onEdit }: {
  config: Config
  configs: Config[]
  inbound: Inbound
  hosts: StoredHost[]
  busy: boolean
  apply: (f: () => Promise<Hosts>) => Promise<void>
  onEdit: (h: StoredHost) => void
}) {
  const { t } = useT()
  const [del, setDel] = useState<StoredHost | null>(null)
  const [copy, setCopy] = useState<StoredHost | null>(null)
  const [demo, setDemo] = useState<StoredHost | null>(null)
  const move = (at: number, by: number) => {
    const ids = hosts.map((h) => h.id)
    const [id] = ids.splice(at, 1)
    if (id !== undefined) ids.splice(at + by, 0, id)
    void apply(() => configsApi.orderHosts(config.id, inbound.key, ids))
  }
  const icon = (label: string, child: React.ReactNode, onClick: () => void, disabled = false) => (
    <button type="button" className="ghost icon" aria-label={label} title={label} disabled={busy || disabled} onClick={onClick}>{child}</button>
  )
  return (
    <section className="inbound">
      <header>
        <h3><bdi>{inbound.name || t('This inbound')}</bdi></h3>
        <span className="meta" dir="ltr">{[inbound.protocol, inbound.network, inbound.security, inbound.port || ''].filter(Boolean).join(' · ')}</span>
        <button type="button" className="secondary sm" disabled={busy} onClick={() => setDemo({ ...displayHost(), inbound: inbound.key })}><Plus aria-hidden /> {t('Add display host')}</button>
        <button type="button" className="secondary sm" onClick={() => onEdit({ ...blankHost(), inbound: inbound.key })}><Plus aria-hidden /> {t('Add host')}</button>
      </header>
      {hosts.length === 0 && <p className="muted small">{t('No host: the panel’s own line is sent.')}</p>}
      <ul>
        {hosts.map((h, i) => (
          <li key={h.id} className={'host-row' + (h.enabled ? '' : ' is-off')}>
            <div className="grow">
              <div className="title"><bdi>{h.remark}</bdi></div>
              <div className="meta" dir="ltr">{h.display ? '127.0.0.1:1 · ' + t('Display only') : (h.address.join(', ') || t('server address')) + (h.port ? `:${h.port}` : '')}</div>
            </div>
            <Switch compact ariaLabel={t('Use {name}', { name: h.remark })} checked={h.enabled} disabled={busy}
              onChange={(v) => void apply(() => configsApi.saveHost(config.id, inbound.key, { ...h, enabled: v }))} />
            <div className="row-actions">
              {icon(t('Move up'), <ArrowUp />, () => move(i, -1), i === 0)}
              {icon(t('Move down'), <ArrowDown />, () => move(i, 1), i === hosts.length - 1)}
              {icon(t('Edit'), <Pencil />, () => onEdit(h))}
              {icon(t('Duplicate'), <Copy />, () => h.display ? setDemo({ ...h, id: 0 }) : void apply(() => configsApi.saveHost(config.id, inbound.key, { ...h, id: 0 })))}
              {icon(t('Copy to other inbounds'), <CopyPlus />, () => setCopy(h))}
              {icon(t('Delete'), <Trash2 />, () => setDel(h))}
            </div>
          </li>
        ))}
      </ul>
      {copy && <CopyTo host={copy} from={{ config: config.id, inbound: inbound.key }} configs={configs} onDone={() => { setCopy(null); void apply(() => configsApi.hosts(config.id)) }} onCancel={() => setCopy(null)} />}
      <Confirm open={demo !== null} title={t('Add display host')} body={t('Display only: it stands in the customer’s configs and subscription at 127.0.0.1:1 and connects nowhere. Anyone with the subscription link can read the values in its name.')} confirmLabel={t('Add display host')} onClose={() => setDemo(null)}
        onConfirm={() => { const d = demo; setDemo(null); if (d) void apply(() => configsApi.saveHost(config.id, inbound.key, d)) }} />
      <Confirm open={del !== null} title={t('Delete host {name}', { name: del?.remark ?? '' })} body={t('Customers stop getting this line the next time their app updates.')} confirmLabel={t('Delete')} onClose={() => setDel(null)}
        onConfirm={() => { const h = del; setDel(null); if (h) void apply(() => configsApi.deleteHost(config.id, h.id)) }} />
    </section>
  )
}
