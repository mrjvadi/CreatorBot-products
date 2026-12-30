// Pick several of a few things (the panels of a location, the locations of a product).
import { useT } from '@kit/i18n'
import { Chip } from '@kit/ui'

export function ToggleChips({ label, options, value, onChange, emptyText }: {
  label: string
  options: { id: number; label: string }[]
  value: number[]
  onChange: (v: number[]) => void
  emptyText: string
}) {
  const { t } = useT()
  return (
    <fieldset className="field chips-field">
      <legend className="field-label">{label}</legend>
      {options.length === 0 ? (
        <p className="muted small">{emptyText}</p>
      ) : (
        <div className="chips" role="group" aria-label={label}>
          {options.map((o) => (
            <Chip key={o.id} pressed={value.includes(o.id)} onClick={() => onChange(value.includes(o.id) ? value.filter((x) => x !== o.id) : [...value, o.id])}>
              {o.label}
            </Chip>
          ))}
        </div>
      )}
      {options.length > 0 && value.length === 0 && <span className="hint">{t('None chosen yet.')}</span>}
    </fieldset>
  )
}
