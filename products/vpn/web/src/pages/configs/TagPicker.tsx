import { useEffect, useRef } from 'react'
import { Plus } from 'lucide-react'
import { useT } from '@kit/i18n'

/** The chosen tags in a row; opening it ticks and unticks them in place. */
export function TagPicker({ label, options, value, empty, warn, disabled, onToggle }: {
  label: string
  options: { id: number; name: string }[]
  value: number[]
  /** What an empty choice means. */
  empty: string
  warn?: boolean
  disabled?: boolean
  onToggle: (id: number, on: boolean) => void
}) {
  const { t } = useT()
  const ref = useRef<HTMLDetailsElement>(null)
  useEffect(() => {
    const close = (e: Event) => {
      const el = ref.current
      if (el?.open && e.target instanceof Node && !el.contains(e.target)) el.open = false
    }
    document.addEventListener('pointerdown', close)
    return () => document.removeEventListener('pointerdown', close)
  }, [])
  const chosen = options.filter((o) => value.includes(o.id))
  return (
    <details ref={ref} className="tag-picker" onKeyDown={(e) => { if (e.key === 'Escape' && ref.current) ref.current.open = false }}>
      <summary aria-label={label}>
        <span className="tag-label">{label}</span>
        {chosen.length === 0 && <span className={'pill ' + (warn ? 'warn' : '')}>{empty}</span>}
        {chosen.map((o) => <span key={o.id} className="pill accent">{o.name}</span>)}
        <Plus aria-hidden className="tag-add" />
      </summary>
      <div className="tag-menu">
        {options.length === 0 && <p className="muted small">{t('Nothing to choose yet.')}</p>}
        {options.map((o) => (
          <label key={o.id} className="tag-option">
            <input type="checkbox" checked={value.includes(o.id)} disabled={disabled} onChange={(e) => onToggle(o.id, e.target.checked)} />
            <span>{o.name}</span>
          </label>
        ))}
      </div>
    </details>
  )
}
