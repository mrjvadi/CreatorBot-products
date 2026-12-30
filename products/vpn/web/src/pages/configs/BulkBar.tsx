import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import type { ConfigsData, Patch } from './api'

/** Actions on everything ticked; stays at the bottom of the screen. */
export function BulkBar({ count, data, busy, onPatch, onClear }: { count: number; data: ConfigsData; busy: boolean; onPatch: (p: Patch) => void; onClear: () => void }) {
  const { t } = useT()
  const pick = (label: string, options: { id: number; name: string }[], apply: (id: number) => Patch, extra?: { label: string; patch: Patch }) => (
    <select aria-label={label} value="" disabled={busy} onChange={(e) => {
      if (e.target.value === 'x' && extra) onPatch(extra.patch)
      else if (e.target.value) onPatch(apply(Number(e.target.value)))
    }}>
      <option value="">{label}</option>
      {extra && <option value="x">{extra.label}</option>}
      {options.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
    </select>
  )
  const locations = data.locations.map((l) => ({ id: l.id, name: l.label }))
  return (
    <div className="cfg-bulk" role="toolbar" aria-label={t('Selected configs')}>
      <strong>{t('{n} selected', { n: n(count) })}</strong>
      <button type="button" className="sm" disabled={busy} onClick={() => onPatch({ enabled: true })}>{t('Turn on')}</button>
      <button type="button" className="secondary sm" disabled={busy} onClick={() => onPatch({ enabled: false })}>{t('Turn off')}</button>
      {pick(t('Add to location'), locations, (id) => ({ add_locations: [id] }))}
      {pick(t('Remove from location'), locations, (id) => ({ remove_locations: [id] }))}
      {pick(t('Set category'), data.categories.map((c) => ({ id: c.id, name: c.title })), (id) => ({ add_categories: [id] }), { label: t('All categories'), patch: { set_categories: [] } })}
      <button type="button" className="ghost sm" onClick={onClear}>{t('Clear selection')}</button>
    </div>
  )
}
