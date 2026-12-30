import { useEffect, useState } from 'react'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Notice, Skeleton } from '@kit/ui'
import { useAction } from '../../components/bits'
import { Modal } from '../../components/Modal'
import { configsApi, type Config, type Hosts, type StoredHost } from './api'
import { HostForm } from './HostForm'
import { InboundHosts } from './InboundHosts'

/** The hosts of one config, one section per inbound. */
export function HostsDrawer({ config, configs, onClose }: { config: Config | null; configs: Config[]; onClose: () => void }) {
  const { t } = useT()
  return (
    <Modal open={config !== null} wide title={t('Hosts of {name}', { name: config?.title || config?.ref || '' })} onClose={onClose}>
      {config && <Body key={config.id} config={config} configs={configs} />}
    </Modal>
  )
}

function Body({ config, configs }: { config: Config; configs: Config[] }) {
  const { t } = useT()
  const [load, reload, set] = useLoad(() => configsApi.hosts(config.id), [config.id])
  const [edit, setEdit] = useState<StoredHost | null>(null)
  const [run, busy, error] = useAction()
  useEffect(() => setEdit(null), [config.id])
  if (load.state === 'loading') return <Skeleton rows={3} />
  if (load.state === 'error') return <Notice kind="error" retry={reload}>{t(load.error)}</Notice>
  const data = load.data
  const apply = (f: () => Promise<Hosts>) => run(async () => set(await f()))
  const inbound = edit ? config.inbounds.find((i) => i.key === edit.inbound) : undefined
  if (edit && inbound) {
    return <HostForm config={config} inbound={inbound} host={edit} options={data.options} onCancel={() => setEdit(null)} onSaved={(h) => { set(h); setEdit(null) }} />
  }
  return (
    <div className="hosts">
      <p className="muted small">{t('A host adds one line in the customer’s app for an inbound, with your own address. Empty fields keep the inbound’s values. Without a host the panel’s own line is sent. Hosts are kept here only; the panel is not changed.')}</p>
      {config.inbounds.length > 1 && config.inbounds.every((i) => !i.protocol) && (
        <Notice kind="warn">{t('The panel did not say what these inbounds are, so lines cannot be told apart and hosts may not be applied. Give the panel’s admin access to read its cores.')}</Notice>
      )}
      {error && <Notice kind="error">{t(error)}</Notice>}
      {config.inbounds.map((i) => (
        <InboundHosts key={i.key} config={config} configs={configs} inbound={i} hosts={data.hosts.filter((h) => h.inbound === i.key)} busy={busy} apply={apply} onEdit={setEdit} />
      ))}
    </div>
  )
}
