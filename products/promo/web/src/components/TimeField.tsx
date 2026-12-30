// A time of day as two selects (hour, minute): unambiguous 24-hour time in any
// browser language, and native pickers on a phone. Value is "HH:mm".
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { parseTime, formatTime } from '../lib/schedule'

const two = { minimumIntegerDigits: 2, useGrouping: false }
const HOURS = Array.from({ length: 24 }, (_, h) => h)

type Props = { value: string; onChange: (v: string) => void; label: string }

export function TimeField({ value, onChange, label }: Props) {
  const { t } = useT()
  const total = parseTime(value) ?? 0
  const h = Math.floor(total / 60), m = total % 60
  const minutes = Array.from({ length: 12 }, (_, i) => i * 5)
  if (!minutes.includes(m)) minutes.push(m)
  minutes.sort((a, b) => a - b)
  const set = (hh: number, mm: number) => onChange(formatTime(hh * 60 + mm))
  return (
    <fieldset className="timefield">
      <legend className="field-label">{label}</legend>
      <div className="timefield-row" dir="ltr">
        <select aria-label={`${label}: ${t('Hour')}`} value={h} onChange={(e) => set(Number(e.target.value), m)}>
          {HOURS.map((x) => <option key={x} value={x}>{n(x, two)}</option>)}
        </select>
        <span aria-hidden>:</span>
        <select aria-label={`${label}: ${t('Minute')}`} value={m} onChange={(e) => set(h, Number(e.target.value))}>
          {minutes.map((x) => <option key={x} value={x}>{n(x, two)}</option>)}
        </select>
      </div>
    </fieldset>
  )
}
