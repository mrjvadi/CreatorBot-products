import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { SLOT_LOOKS } from '../../lib/slotState'

/** Every state with its swatch, icon and word, and how many sends are in it today. */
export function StateLegend({ counts }: { counts: Map<string, number> }) {
  const { t } = useT()
  return (
    <ul className="legend" aria-label={t('States')}>
      {SLOT_LOOKS.map((l) => (
        <li key={l.key} title={t(l.about)}>
          <i className={'swatch st-' + l.key} aria-hidden><l.icon /></i>
          <span>{t(l.label)}</span>
          <small className="muted">{n(counts.get(l.key) ?? 0)}</small>
        </li>
      ))}
    </ul>
  )
}
