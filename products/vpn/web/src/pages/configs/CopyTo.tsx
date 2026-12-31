import { useState } from 'react'
import { useT } from '@kit/i18n'
import { Notice } from '@kit/ui'
import { useAction } from '../../components/bits'
import { configsApi, type Config, type StoredHost } from './api'

/** Puts a copy of one host on the ticked inbounds. */
export function CopyTo({ host, from, configs, onDone, onCancel }: { host: StoredHost; from: { config: number; inbound: string }; configs: Config[]; onDone: () => void; onCancel: () => void }) {
  const { t } = useT()
  const [to, setTo] = useState<string[]>([])
  const [run, busy, error] = useAction()
  const targets = configs
    .flatMap((c) => c.inbounds.map((i) => ({ id: `${c.id}/${i.key}`, config: c.id, inbound: i.key, label: [c.title || c.ref, i.key ? i.name : ''].filter(Boolean).join(' · ') })))
    .filter((x) => x.config !== from.config || x.inbound !== from.inbound)
  const copy = () => run(async () => {
    for (const x of targets.filter((y) => to.includes(y.id))) await configsApi.saveHost(x.config, x.inbound, { ...host, id: 0 })
    onDone()
  })
  return (
    <fieldset className="copy-to">
      <legend>{t('Copy «{name}» to', { name: host.remark })}</legend>
      <div className="copy-list">
        {targets.map((x) => (
          <label key={x.id} className="tag-option">
            <input type="checkbox" checked={to.includes(x.id)} onChange={(e) => setTo(e.target.checked ? [...to, x.id] : to.filter((y) => y !== x.id))} />
            <bdi>{x.label}</bdi>
          </label>
        ))}
        {targets.length === 0 && <span className="muted small">{t('There is no other inbound.')}</span>}
      </div>
      {host.display && <Notice kind="info">{t('Display only: it stands in the customer’s configs and subscription at 127.0.0.1:1 and connects nowhere. Anyone with the subscription link can read the values in its name.')}</Notice>}
      {error && <Notice kind="error">{t(error)}</Notice>}
      <div className="copy-actions">
        <button type="button" className="secondary sm" onClick={onCancel}>{t('Cancel')}</button>
        <button type="button" className="sm" disabled={busy || to.length === 0} onClick={() => void copy()}>{t('Copy')}</button>
      </div>
    </fieldset>
  )
}
