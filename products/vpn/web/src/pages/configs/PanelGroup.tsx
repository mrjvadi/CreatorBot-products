import { RefreshCw } from 'lucide-react'
import { useT } from '@kit/i18n'
import { n, when } from '@kit/lib'
import { StatusPill } from '../../components/bits'
import { KIND } from '../../lib/kinds'
import type { Config, ConfigPanel, ConfigsData, Patch } from './api'
import { ConfigRow } from './ConfigRow'

export function PanelGroup({ panel, configs, data, busy, picked, onPick, onPatch, onSync, onHosts }: {
  panel: ConfigPanel
  configs: Config[]
  data: ConfigsData
  busy: boolean
  picked: Set<number>
  onPick: (ids: number[], on: boolean) => void
  onPatch: (ids: number[], patch: Patch) => void
  onSync: () => void
  onHosts: (c: Config) => void
}) {
  const { t } = useT()
  const all = configs.length > 0 && configs.every((c) => picked.has(c.id))
  const listed = panel.kind !== 'manual' && panel.kind !== 'hiddify'
  return (
    <section className="card pad-0 cfg-group">
      <header className="cfg-head">
        <label className="cfg-check">
          <input type="checkbox" checked={all} onChange={(e) => onPick(configs.map((c) => c.id), e.target.checked)} aria-label={t('Select all of {name}', { name: panel.name })} />
        </label>
        <div className="grow">
          <h2><bdi>{panel.name}</bdi></h2>
          <div className="meta">
            <span>{t(KIND[panel.kind] ?? panel.kind)}</span>
            <span>{t('{n} configs', { n: n(configs.length) })}</span>
            {listed && <span>{panel.synced_at ? t('Read {when}', { when: when(panel.synced_at) }) : t('Not read yet')}</span>}
          </div>
        </div>
        {panel.enabled ? <StatusPill status={panel.health} /> : <span className="pill">{t('Off')}</span>}
        {listed && (
          <button type="button" className="ghost sm" disabled={busy} onClick={onSync}>
            <RefreshCw aria-hidden /> {t('Refresh')}
          </button>
        )}
      </header>
      {panel.one_only && configs.length > 1 && <p className="cfg-note">{t('This 3x-ui version puts an account in one inbound only: a sale takes the first matching one. Update 3x-ui to join several.')}</p>}
      {configs.length === 0 ? (
        <p className="cfg-note">{t('Nothing has been read from this panel yet. Check its connection, then press Refresh.')}</p>
      ) : (
        <ul className="cfg-list">
          {configs.map((c) => (
            <ConfigRow key={c.id} c={c} data={data} busy={busy} picked={picked.has(c.id)} onPick={(on) => onPick([c.id], on)} onPatch={(p) => onPatch([c.id], p)} onHosts={() => onHosts(c)} />
          ))}
        </ul>
      )}
    </section>
  )
}
