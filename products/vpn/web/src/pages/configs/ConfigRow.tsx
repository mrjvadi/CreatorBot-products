import { Waypoints } from 'lucide-react'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Switch } from '@kit/ui'
import type { Config, ConfigsData, Patch } from './api'
import { TagPicker } from './TagPicker'

export function ConfigRow({ c, data, busy, picked, onPick, onPatch, onHosts }: {
  c: Config
  data: ConfigsData
  busy: boolean
  picked: boolean
  onPick: (on: boolean) => void
  onPatch: (patch: Patch) => void
  onHosts: () => void
}) {
  const { t } = useT()
  const title = c.title || c.ref
  const hosts = c.inbounds.reduce((sum, i) => sum + i.hosts, 0)
  const facts = [c.protocol === 'group' ? t('Group') : c.protocol === 'service' ? t('Service') : c.protocol, c.network, c.security, c.port ? String(c.port) : '']
  return (
    <li className={'cfg-row' + (picked ? ' picked' : '') + (c.enabled ? '' : ' is-off')}>
      <label className="cfg-check">
        <input type="checkbox" checked={picked} onChange={(e) => onPick(e.target.checked)} aria-label={t('Select {name}', { name: title })} />
      </label>
      <div className="cfg-name">
        <div className="title"><bdi>{title}</bdi> {c.missing && <span className="pill off">{t('Gone from the panel')}</span>}</div>
        <div className="meta" dir="ltr">{facts.filter((x) => x && x !== 'none').join(' · ')}</div>
        {c.detail && <div className="meta"><bdi>{c.detail}</bdi></div>}
      </div>
      <div className="cfg-tags">
        <TagPicker label={t('Location')} empty={t('None')} warn options={data.locations.map((l) => ({ id: l.id, name: l.label }))} value={c.location_ids} disabled={busy}
          onToggle={(id, on) => onPatch(on ? { add_locations: [id] } : { remove_locations: [id] })} />
        <TagPicker label={t('Category')} empty={t('All')} options={data.categories.map((x) => ({ id: x.id, name: x.title }))} value={c.category_ids} disabled={busy}
          onToggle={(id, on) => onPatch({ set_categories: on ? [...c.category_ids, id] : c.category_ids.filter((x) => x !== id) })} />
      </div>
      <div className="cfg-end">
        <button type="button" className="secondary sm" onClick={onHosts}>
          <Waypoints aria-hidden /> {t('Hosts')}{hosts > 0 && <span className="count">{n(hosts)}</span>}
        </button>
        <Switch compact ariaLabel={t('Sell {name}', { name: title })} checked={c.enabled} disabled={busy} onChange={(v) => onPatch({ enabled: v })} />
      </div>
    </li>
  )
}
