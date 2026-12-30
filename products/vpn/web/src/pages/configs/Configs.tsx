import { useState } from 'react'
import { Server } from 'lucide-react'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { useAction } from '../../components/bits'
import { configsApi, type Config, type ConfigsData, type Patch } from './api'
import { BulkBar } from './BulkBar'
import { Filters } from './Filters'
import { HostsDrawer } from './HostsDrawer'
import { gaps, matches, NO_FILTER } from './model'
import { PanelGroup } from './PanelGroup'
import './configs.css'

const SHOWN_GAPS = 4

export function ConfigsPage() {
  const { t } = useT()
  const [load, reload, set] = useLoad(() => configsApi.load(), [])
  const [filter, setFilter] = useState(NO_FILTER)
  const [picked, setPicked] = useState<Set<number>>(new Set())
  const [open, setOpen] = useState<Config | null>(null)
  const [run, busy, error] = useAction()

  const apply = (f: () => Promise<ConfigsData>) => void run(async () => set(await f()))
  const update = (ids: number[], patch: Patch) => apply(() => configsApi.update(ids, patch))
  const pick = (ids: number[], on: boolean) => setPicked((now) => {
    const next = new Set(now)
    for (const id of ids) if (on) next.add(id); else next.delete(id)
    return next
  })

  const data = load.state === 'ok' ? load.data : null
  const shown = data ? data.configs.filter((c) => matches(c, filter)) : []
  const filtering = JSON.stringify(filter) !== JSON.stringify(NO_FILTER)
  const panels = data ? data.panels.filter((p) => (!filter.panel || p.id === filter.panel) && (!filtering || shown.some((c) => c.panel_id === p.id))) : []
  const missing = data ? gaps(data) : []

  return (
    <div className="page-stack">
      <PageHead title={t('Configs')} sub={t('Everything your panels can sell. Put each one in locations and categories; a new one stays off until you turn it on.')} />
      {load.state === 'loading' && <Skeleton rows={6} />}
      {load.state === 'error' && <Notice kind="error" retry={reload}>{t(load.error)}</Notice>}
      {error && <Notice kind="error">{t(error)}</Notice>}
      {data && data.panels.length === 0 && (
        <Empty title={t('No panel yet')} icon={Server}>
          <p>{t('Add a panel first; its inbounds appear here.')}</p>
          <a className="button" href="#/panels">{t('Add panel')}</a>
        </Empty>
      )}
      {data && data.panels.length > 0 && (
        <>
          {missing.length > 0 && (
            <Notice kind="warn">
              {t('Not offered to customers, because no switched-on config serves it:')}{' '}
              {missing.slice(0, SHOWN_GAPS).map((g) => t('{product} in {location}', g)).join(t(', '))}
              {missing.length > SHOWN_GAPS && ' …'}
            </Notice>
          )}
          <Filters data={data} value={filter} onChange={setFilter} />
          {filtering && shown.length === 0 && <Empty title={t('Nothing matches')}><button type="button" className="secondary" onClick={() => setFilter(NO_FILTER)}>{t('Show everything')}</button></Empty>}
          {panels.map((p) => (
            <PanelGroup key={p.id} panel={p} configs={shown.filter((c) => c.panel_id === p.id)} data={data} busy={busy} picked={picked}
              onPick={pick} onPatch={update} onSync={() => apply(() => configsApi.sync(p.id))} onHosts={setOpen} />
          ))}
          {picked.size > 0 && <BulkBar count={picked.size} data={data} busy={busy} onPatch={(patch) => update([...picked], patch)} onClear={() => setPicked(new Set())} />}
        </>
      )}
      <HostsDrawer config={open} configs={data?.configs ?? []} onClose={() => { setOpen(null); void configsApi.load().then(set) }} />
    </div>
  )
}
