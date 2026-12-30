import { useState } from 'react'
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { ColourField } from '@kit/bottext/keyboard/ColourField'
import { IconField } from '@kit/bottext/keyboard/IconField'
import { KeyGrid } from '@kit/bottext/keyboard/KeyGrid'
import { canStep, move, step, take, type Step } from '@kit/bottext/keyboard/layout'
import { useDrag } from '@kit/bottext/keyboard/useDrag'
import { EmojiArt } from '@kit/emoji/EmojiArt'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Field } from '@kit/ui'
import type { ButtonColour, LinkButton } from '../../../bannerApi'
import { addKey, MAX_IN_ROW, MAX_ROWS, type Keys } from '../../../lib/composer'

const STEPS: { dir: Step; label: string; icon: typeof ArrowUp }[] = [
  { dir: 'up', label: 'Up', icon: ArrowUp },
  { dir: 'down', label: 'Down', icon: ArrowDown },
  { dir: 'before', label: 'Leftwards', icon: ArrowLeft },
  { dir: 'after', label: 'Rightwards', icon: ArrowRight },
]

/** Link buttons under the post: drag or keyboard to order, two in a row at most. */
export function ButtonsBuilder({ keys, onChange }: { keys: Keys; onChange: (k: Keys) => void }) {
  const { t } = useT()
  const [open, setOpen] = useState('')
  const setLayout = (layout: Keys['layout']) => onChange({ ...keys, layout })
  const drag = useDrag(false, (id, drop) => drop !== 'shelf' && setLayout(move(keys.layout, id, drop, MAX_IN_ROW)))
  const name = (id: string) => keys.buttons[id]?.text || t('New button')
  const button = keys.buttons[open]
  const patch = (p: Partial<LinkButton>) => onChange({ ...keys, buttons: { ...keys.buttons, [open]: { ...button!, ...p } } })
  const add = (beside: boolean) => {
    onChange(addKey(keys, beside))
    setOpen(`b${keys.next}`)
  }
  const last = keys.layout.rows[keys.layout.rows.length - 1]
  const full = keys.layout.rows.length >= MAX_ROWS
  return (
    <fieldset className="cmp-part">
      <legend>{t('Buttons under the post')}</legend>
      {keys.layout.rows.length > 0 && (
        <KeyGrid
          layout={keys.layout}
          max={MAX_IN_ROW}
          open={open}
          empty=""
          drag={drag}
          name={name}
          onOpen={setOpen}
          onLayout={setLayout}
          cell={(id) => {
            const b = keys.buttons[id]
            return {
              className: [b?.style],
              content: (
                <>
                  {b?.icon_custom_emoji_id && <EmojiArt inline emoji={{ id: b.icon_custom_emoji_id }} />}
                  <bdi>{name(id)}</bdi>
                </>
              ),
            }
          }}
        />
      )}
      {drag.dragging && <div className="kb-ghost" style={{ left: drag.dragging.x, top: drag.dragging.y }}>{name(drag.dragging.id)}</div>}
      <div className="btn-row">
        <button type="button" className="secondary sm" disabled={full} onClick={() => add(false)}>
          <Plus aria-hidden /> {t('Button on a new row')}
        </button>
        {last && last.length < MAX_IN_ROW && (
          <button type="button" className="ghost sm" onClick={() => add(true)}>
            <Plus aria-hidden /> {t('Button beside the last one')}
          </button>
        )}
      </div>
      {keys.layout.rows.length > 1 && <p className="hint">{t('Drag a button, or choose it and use the arrows. {n} rows at most.', { n: n(MAX_ROWS) })}</p>}
      {button && (
        <div className="kb-panel">
          <header>
            <h3><bdi>{name(open)}</bdi></h3>
            <button type="button" className="ghost sm danger-text" onClick={() => { onChange({ ...keys, layout: take(keys.layout, open) }); setOpen('') }}>
              <Trash2 aria-hidden /> {t('Remove')}
            </button>
          </header>
          <Field label={t('Text on the button')}>
            <input type="text" dir="auto" maxLength={64} value={button.text} onChange={(e) => patch({ text: e.target.value })} />
          </Field>
          <Field label={t('Link')} hint={t('Starts with https://')}>
            <input type="url" dir="ltr" value={button.url} onChange={(e) => patch({ url: e.target.value })} />
          </Field>
          <ColourField value={button.style ?? ''} danger onChange={(style) => patch({ style: style as ButtonColour })} />
          <IconField icon={button.icon_custom_emoji_id ?? ''} busy={false} onChange={(id) => patch({ icon_custom_emoji_id: id || undefined })} />
          <div className="kb-moves">
            {STEPS.map(({ dir, label, icon: Icon }) => (
              <button key={dir} type="button" className="ghost sm" disabled={!canStep(keys.layout, open, dir, MAX_IN_ROW)} onClick={() => setLayout(step(keys.layout, open, dir, MAX_IN_ROW))}>
                <Icon aria-hidden /> {t(label)}
              </button>
            ))}
          </div>
        </div>
      )}
    </fieldset>
  )
}
