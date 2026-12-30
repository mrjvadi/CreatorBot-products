// Adding display lines: a ready one with one tap, all of them, or one's own.
import { Check, Plus } from 'lucide-react'
import { useT } from '@kit/i18n'
import { InfoEditor } from './InfoEditor'
import { useNames } from './useNames'
import { TEMPLATES } from './variables'

type Props = { used: string[]; room: number; onAdd: (texts: string[]) => void; onClose: () => void }

export function InfoAdd({ used, room, onAdd, onClose }: Props) {
  const { t } = useT()
  const ready = TEMPLATES.map((key) => t(key))
  const { name } = useNames(ready)
  const rest = ready.filter((x) => !used.includes(x)).slice(0, room)
  return (
    <div className="info-panel">
      <div className="info-ready" role="group" aria-label={t('Ready texts')}>
        {ready.map((text) => {
          const there = used.includes(text)
          return (
            <button type="button" key={text} className="info-chip" disabled={there || room < 1} onClick={() => onAdd([text])}>
              {there ? <Check aria-hidden /> : <Plus aria-hidden />}<bdi>{name(text)}</bdi>
            </button>
          )
        })}
      </div>
      <button type="button" className="info-all" disabled={rest.length === 0} onClick={() => onAdd(rest)}>{t('Add all four lines')}</button>
      <InfoEditor line={{ text: '', enabled: true }} onDone={(info) => onAdd([info.text])} />
      <button type="button" className="ghost" onClick={onClose}>{t('Close')}</button>
    </div>
  )
}
