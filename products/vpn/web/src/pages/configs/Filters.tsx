import { useT } from '@kit/i18n'
import { Chip } from '@kit/ui'
import { SearchBox } from '../../components/bits'
import type { ConfigsData } from './api'
import type { Filter } from './model'

export function Filters({ data, value, onChange }: { data: ConfigsData; value: Filter; onChange: (f: Filter) => void }) {
  const { t } = useT()
  const set = (patch: Partial<Filter>) => onChange({ ...value, ...patch })
  const select = (label: string, key: 'panel' | 'location' | 'category', options: { id: number; name: string }[]) => (
    <select aria-label={label} value={value[key]} onChange={(e) => set({ [key]: Number(e.target.value) })}>
      <option value={0}>{label}</option>
      {options.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
    </select>
  )
  const count = (state: Filter['state']) =>
    data.configs.filter((c) => (state === 'unassigned' ? c.location_ids.length === 0 : state === 'off' ? !c.enabled : true)).length
  return (
    <div className="cfg-filters">
      <SearchBox value={value.q} onChange={(q) => set({ q })} placeholder={t('Search inbounds')} />
      <div className="cfg-selects">
        {select(t('All panels'), 'panel', data.panels)}
        {select(t('All locations'), 'location', data.locations.map((l) => ({ id: l.id, name: l.label })))}
        {select(t('All categories'), 'category', data.categories.map((c) => ({ id: c.id, name: c.title })))}
      </div>
      <div className="chips" role="group" aria-label={t('State')}>
        <Chip pressed={value.state === 'all'} onClick={() => set({ state: 'all' })} count={count('all')}>{t('All')}</Chip>
        <Chip pressed={value.state === 'unassigned'} onClick={() => set({ state: 'unassigned' })} count={count('unassigned')}>{t('Not in a location')}</Chip>
        <Chip pressed={value.state === 'off'} onClick={() => set({ state: 'off' })} count={count('off')}>{t('Off')}</Chip>
      </div>
    </div>
  )
}
