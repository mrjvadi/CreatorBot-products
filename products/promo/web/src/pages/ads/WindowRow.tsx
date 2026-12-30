import { Trash2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Chip } from '@kit/ui'
import { TimeField } from '../../components/TimeField'
import type { WindowDraft } from '../../lib/adForm'
import { ALL_DAYS, crossesMidnight, DAY_NAME, DAY_SHORT, daysText, parseTime, rangeText, WEEK } from '../../lib/schedule'

type Props = { index: number; w: WindowDraft; onChange: (w: WindowDraft) => void; onRemove: () => void }

/** One window: the days it applies to, from and to, and what that means in words (midnight crossings spelled out). */
export function WindowRow({ index, w, onChange, onRemove }: Props) {
  const { t } = useT()
  const from = parseTime(w.from), to = parseTime(w.to)
  const valid = from !== null && to !== null && w.days !== 0
  const words = valid ? `${daysText(w.days, t)}${t(', ')}${rangeText({ from, to }, t)}` : t('Choose the days and both times.')
  return (
    <div className="window">
      <div className="window-days" role="group" aria-label={t('Days of window {n}', { n: index + 1 })}>
        {WEEK.map((d) => (
          <Chip key={d} pressed={(w.days & (1 << d)) !== 0} onClick={() => onChange({ ...w, days: w.days ^ (1 << d) })}>
            <span title={t(DAY_NAME[d] ?? '')}>{t(DAY_SHORT[d] ?? '')}</span>
          </Chip>
        ))}
        <button type="button" className="ghost sm" onClick={() => onChange({ ...w, days: w.days === ALL_DAYS ? 0 : ALL_DAYS })}>
          {t(w.days === ALL_DAYS ? 'Clear days' : 'Every day')}
        </button>
      </div>
      <div className="window-times">
        <TimeField label={t('From')} value={w.from} onChange={(v) => onChange({ ...w, from: v })} />
        <TimeField label={t('To')} value={w.to} onChange={(v) => onChange({ ...w, to: v })} />
        <button type="button" className="danger icon" title={t('Remove this window')} aria-label={t('Remove this window')} onClick={onRemove}>
          <Trash2 />
        </button>
      </div>
      <p className={'window-words' + (valid && crossesMidnight({ from, to }) ? ' cross' : '')}>
        {words}
        {valid && crossesMidnight({ from, to }) && <span className="pill info">{t('Crosses midnight')}</span>}
      </p>
    </div>
  )
}
