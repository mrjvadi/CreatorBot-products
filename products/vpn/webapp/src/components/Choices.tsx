// A list where one row is chosen, as radio buttons.

import type { ReactNode } from 'react'
import { haptic } from '@kit/miniapp/telegram'

export type Choice = { value: string; title: ReactNode; sub?: ReactNode; side?: ReactNode; disabled?: boolean }

export function Choices({ name, items, value, onChange }: { name: string; items: Choice[]; value: string; onChange: (v: string) => void }) {
  return (
    <div className="m-card m-list choices" role="radiogroup">
      {items.map((c) => (
        <label key={c.value} className={`m-row choice${c.disabled ? ' off' : ''}`}>
          <input type="radio" name={name} value={c.value} checked={value === c.value} disabled={c.disabled} onChange={() => { haptic('select'); onChange(c.value) }} />
          <span className="m-row-main">
            <strong>{c.title}</strong>
            {c.sub && <span className="m-hint">{c.sub}</span>}
          </span>
          {c.side && <span className="m-row-value">{c.side}</span>}
        </label>
      ))}
    </div>
  )
}
