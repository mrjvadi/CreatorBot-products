// Rows of link buttons: up to five rows of up to three, each with a text and an https link.
import { Plus, Trash2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import type { ButtonRows } from '../bannerApi'
import { MAX_IN_ROW, MAX_ROWS, MAX_TEXT } from '../lib/buttonRows'

type Props = { rows: ButtonRows; onChange: (rows: ButtonRows) => void; disabled?: boolean }

export function ButtonRowsEditor({ rows, onChange, disabled }: Props) {
  const { t } = useT()
  const setCell = (r: number, c: number, patch: Partial<{ text: string; url: string }>) =>
    onChange(rows.map((row, i) => (i === r ? row.map((b, j) => (j === c ? { ...b, ...patch } : b)) : row)))
  const removeCell = (r: number, c: number) => onChange(rows.map((row, i) => (i === r ? row.filter((_, j) => j !== c) : row)).filter((row) => row.length > 0))
  const addCell = (r: number) => onChange(rows.map((row, i) => (i === r ? [...row, { text: '', url: 'https://' }] : row)))
  return (
    <div className="btn-rows">
      {rows.length === 0 && <p className="muted small">{t('No buttons. Add a row to put link buttons under it.')}</p>}
      {rows.map((row, r) => (
        <fieldset key={r} className="btn-edit-row" disabled={disabled}>
          <legend>{t('Row {n}', { n: n(r + 1) })}</legend>
          {row.map((b, c) => (
            <div key={c} className="btn-edit-cell">
              <input value={b.text} maxLength={MAX_TEXT} placeholder={t('Button text')} aria-label={t('Text of button {c} in row {r}', { c: n(c + 1), r: n(r + 1) })} onChange={(e) => setCell(r, c, { text: e.target.value })} />
              <input className="ltr" dir="ltr" value={b.url} placeholder="https://" inputMode="url" aria-label={t('Link of button {c} in row {r}', { c: n(c + 1), r: n(r + 1) })} onChange={(e) => setCell(r, c, { url: e.target.value })} />
              <button type="button" className="danger icon" title={t('Remove this button')} aria-label={t('Remove button {c} of row {r}', { c: n(c + 1), r: n(r + 1) })} onClick={() => removeCell(r, c)}>
                <Trash2 />
              </button>
            </div>
          ))}
          <button type="button" className="ghost sm" disabled={row.length >= MAX_IN_ROW} onClick={() => addCell(r)}>
            <Plus aria-hidden /> {t('Another button in this row')}
          </button>
        </fieldset>
      ))}
      <button type="button" className="secondary sm" disabled={disabled || rows.length >= MAX_ROWS} onClick={() => onChange([...rows, [{ text: '', url: 'https://' }]])}>
        <Plus aria-hidden /> {t('Add a row of buttons')}
      </button>
    </div>
  )
}
