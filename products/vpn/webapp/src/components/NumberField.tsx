// A whole number typed in any digits, shown with Latin ones.

import { latinDigits } from '@kit/miniapp/format'

export function NumberField({ label, value, onChange, suffix, id }: { id: string; label: string; value: string; onChange: (v: string) => void; suffix?: string }) {
  return (
    <div className="numfield">
      <label className="field-label" htmlFor={id}>{label}</label>
      <div className="numfield-box">
        <input id={id} className="m-input" inputMode="numeric" autoComplete="off" dir="ltr" value={value} onChange={(e) => onChange(latinDigits(e.target.value).replace(/\D/g, '').slice(0, 10))} />
        {suffix && <span className="m-hint">{suffix}</span>}
      </div>
    </div>
  )
}
