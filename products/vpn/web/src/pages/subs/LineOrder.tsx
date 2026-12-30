// The chosen lines in the order the customer sees them. Moving is by buttons,
// so it works with a keyboard and a finger alike.
import { useEffect, useRef, useState } from 'react'
import { ArrowDown, ArrowUp, Pencil, Plus, X } from 'lucide-react'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { MAX_INFO, infoItem, lineKey, panelCount, type SubChoice, type SubItem } from './api'
import { InfoText, LineText } from './lineText'
import { InfoEditor } from './InfoEditor'
import { InfoAdd } from './InfoAdd'
import { useNames } from './useNames'

type Props = { choices: SubChoice[]; items: SubItem[]; onChange: (v: SubItem[]) => void }

export function LineOrder({ choices, items, onChange }: Props) {
  const { t } = useT()
  const list = useRef<HTMLOListElement>(null)
  const [moved, setMoved] = useState<{ key: string; up: boolean; at: number } | null>(null)
  const [editing, setEditing] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  const shown = items.length - panelCount(items)
  const byKey = new Map(choices.map((c) => [lineKey(c), c]))
  const texts = items.flatMap((i) => (i.info ? [i.info.text] : []))
  const { name: drawnName } = useNames(texts)

  // new lines go on top, after the display lines already there, in tap order
  const add = (added: string[]) => {
    const at = items.findIndex((i) => !i.info)
    const next = [...items]
    next.splice(at < 0 ? next.length : at, 0, ...added.map((text) => infoItem({ text, enabled: true })))
    onChange(next)
    setAdding(false)
  }

  // keep the focus on the button that moved the line
  useEffect(() => {
    if (!moved) return
    const row = list.current?.querySelector(`[data-line="${CSS.escape(moved.key)}"]`)
    const pick = (dir: string) => row?.querySelector<HTMLButtonElement>(`button[data-dir="${dir}"]:not(:disabled)`)
    ;(pick(moved.up ? 'up' : 'down') ?? pick(moved.up ? 'down' : 'up'))?.focus()
  }, [moved, items])

  const move = (from: number, step: -1 | 1) => {
    const next = [...items]
    const [line] = next.splice(from, 1)
    next.splice(from + step, 0, line!)
    onChange(next)
    setMoved({ key: lineKey(line!), up: step < 0, at: from + step })
  }
  return (
    <fieldset className="field chips-field">
      <legend className="field-label">{t('Order the customer sees ({n})', { n: n(items.length) })}</legend>
      <div className="info-add">
        <button type="button" className="ghost sm" disabled={adding || shown >= MAX_INFO} onClick={() => setAdding(true)}><Plus aria-hidden /> {t('Add a display line')}</button>
        <span className="hint">{t('Display lines only show text; they do not connect.')}</span>
      </div>
      {adding && <InfoAdd used={texts} room={MAX_INFO - shown} onAdd={add} onClose={() => setAdding(false)} />}
      {items.length === 0 ? <p className="muted small">{t('Choose configs below. With none, customers get their usual configs.')}</p> : (
        <ol className="sub-order" ref={list}>
          {items.map((item, i) => {
            const key = lineKey(item)
            const line = byKey.get(key)
            const name = (item.info && drawnName(item.info.text)) || line?.remark || line?.inbound_name || ''
            return (
              <li key={key} data-line={key} className={item.info ? 'info-row' : undefined}>
                <span className="sub-pos" aria-hidden>{n(i + 1)}</span>
                {item.info ? <InfoText line={item.info} name={name} /> : <LineText line={line} />}
                <span className="sub-moves">
                  {item.info && <button type="button" className="ghost icon" aria-expanded={editing === key} aria-label={t('Edit {name}', { name })} onClick={() => setEditing(editing === key ? null : key)}><Pencil aria-hidden /></button>}
                  <button type="button" className="ghost icon" data-dir="up" disabled={i === 0} aria-label={t('Move {name} up', { name })} onClick={() => move(i, -1)}><ArrowUp aria-hidden /></button>
                  <button type="button" className="ghost icon" data-dir="down" disabled={i === items.length - 1} aria-label={t('Move {name} down', { name })} onClick={() => move(i, 1)}><ArrowDown aria-hidden /></button>
                  <button type="button" className="ghost icon" aria-label={t('Remove {name}', { name })} onClick={() => onChange(items.filter((_, k) => k !== i))}><X aria-hidden /></button>
                </span>
                {item.info && editing === key && (
                  <InfoEditor line={item.info} onCancel={() => setEditing(null)}
                    onDone={(info) => { onChange(items.map((o) => (o === item ? { ...o, info } : o))); setEditing(null) }} />
                )}
              </li>
            )
          })}
        </ol>
      )}
      <p className="sr-only" role="status">{moved ? t('Moved to position {n}', { n: n(moved.at + 1) }) : ''}</p>
    </fieldset>
  )
}
