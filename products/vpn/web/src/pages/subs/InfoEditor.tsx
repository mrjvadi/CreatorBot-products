// Writing one display line: the text, what a sample customer's app will list
// for it, and the values by their meaning.
import { useEffect, useRef, useState } from 'react'
import { useT } from '@kit/i18n'
import { Field, Notice, Switch } from '@kit/ui'
import type { InfoLine } from './api'
import { FIRST_VARIABLES, VARIABLES } from './variables'
import { useNames } from './useNames'

type Props = { line: InfoLine; onDone: (v: InfoLine) => void; onCancel?: () => void }

export function InfoEditor({ line, onDone, onCancel }: Props) {
  const { t } = useT()
  const [draft, setDraft] = useState(line)
  const [more, setMore] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const text = draft.text.trim()
  const { drawn, failed } = useNames([text])
  const preview = drawn[text]
  const changing = !!onCancel

  // opened from a row: bring it into view beside that row
  useEffect(() => { if (changing) box.current?.scrollIntoView({ block: 'nearest' }) }, [changing])

  // the variable goes where the cursor is, and the cursor stays after it
  const insert = (name: string) => {
    const el = input.current
    const from = el?.selectionStart ?? draft.text.length
    const to = el?.selectionEnd ?? from
    setDraft({ ...draft, text: draft.text.slice(0, from) + `{${name}}` + draft.text.slice(to) })
    requestAnimationFrame(() => { el?.focus(); el?.setSelectionRange(from + name.length + 2, from + name.length + 2) })
  }
  const bad = !text || !!preview?.error
  const done = () => { if (!bad) onDone({ ...draft, text }) }

  return (
    <div className="info-edit" ref={box}>
      <Field label={onCancel ? t('Text of the line') : t('Or write your own')}>
        <input ref={input} value={draft.text} maxLength={128} onChange={(e) => setDraft({ ...draft, text: e.target.value })}
          onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); done() } }} />
      </Field>
      <p className="info-preview" aria-live="polite">
        <span className="muted small">{t('A sample customer’s app shows')}</span>
        <strong><bdi>{preview?.name || '—'}</bdi></strong>
      </p>
      {preview?.error && <Notice kind="error">{preview.error}</Notice>}
      {failed && <Notice kind="warn">{t('The preview could not be drawn; the text is checked again when saving.')}</Notice>}
      <div className="info-chips" role="group" aria-label={t('Insert a value')}>
        {VARIABLES.slice(0, more ? VARIABLES.length : FIRST_VARIABLES).map(([name, label]) => <button type="button" key={name} className="info-chip" onClick={() => insert(name)}>+ {t(label)}</button>)}
        <button type="button" className="ghost info-more" aria-expanded={more} onClick={() => setMore(!more)}>{more ? t('Fewer') : t('More')}</button>
      </div>
      {onCancel && <Switch label={t('On')} checked={draft.enabled} onChange={(enabled) => setDraft({ ...draft, enabled })} />}
      <div className="info-actions">
        <button type="button" disabled={bad} onClick={done}>{onCancel ? t('Keep changes') : t('Add this line')}</button>
        {onCancel && <button type="button" className="ghost" onClick={onCancel}>{t('Cancel')}</button>}
      </div>
    </div>
  )
}
