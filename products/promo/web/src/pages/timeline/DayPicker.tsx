import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useT } from '@kit/i18n'
import { dayLabel, shiftDay } from '../../lib/day'

type Props = { day: string; today: string; onChange: (d: string) => void }

/** Previous day, the day in Jalali, next day, and back to today. The arrows point the way the page reads. */
export function DayPicker({ day, today, onChange }: Props) {
  const { t } = useT()
  return (
    <div className="day-picker" role="group" aria-label={t('Day')}>
      <button type="button" className="secondary icon" title={t('Previous day')} aria-label={t('Previous day')} onClick={() => onChange(shiftDay(day, -1))}>
        <ChevronRight className="flip-ltr" />
      </button>
      <b className="day-name" aria-live="polite">{dayLabel(day, t)}</b>
      <button type="button" className="secondary icon" title={t('Next day')} aria-label={t('Next day')} onClick={() => onChange(shiftDay(day, 1))}>
        <ChevronLeft className="flip-ltr" />
      </button>
      <button type="button" className="ghost sm" disabled={day === today} onClick={() => onChange(today)}>{t('Today')}</button>
    </div>
  )
}
