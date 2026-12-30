import type { Style } from '../../api'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Field, Switch } from '@kit/ui'
import { MAX_LABEL, type Form } from '../../lib/adForm'
import { FieldError, type SectionProps } from './FieldError'

const STYLES: { key: Style; label: string }[] = [
  { key: 'default', label: 'Plain' },
  { key: 'primary', label: 'Blue' },
  { key: 'success', label: 'Green' },
]

/** The button's text and colour, and whether it is required. */
export function LookSection({ f, set, errors }: SectionProps<Form>) {
  const { t } = useT()
  const noChannel = f.chatId === 0
  return (
    <section className="card" aria-labelledby="ad-look">
      <div className="card-head">
        <h2 id="ad-look">{t('The button')}</h2>
      </div>
      <Field label={t('Button text')} hint={t('Leave it empty for “Join {name}”.', { name: f.title.trim() || t('the channel') })}>
        <input value={f.label} maxLength={MAX_LABEL} aria-invalid={!!errors.label} onChange={(e) => set({ label: e.target.value })} />
        <span className="muted small ltr-num">{n(f.label.length)} / {n(MAX_LABEL)}</span>
        <FieldError text={errors.label} />
      </Field>
      <div className="field">
        <span className="field-label" id="ad-style">{t('Colour')}</span>
        <div className="chips" role="group" aria-labelledby="ad-style">
          {STYLES.map((s) => (
            <button key={s.key} type="button" className={'chip swatch ' + s.key} aria-pressed={f.style === s.key} onClick={() => set({ style: s.key })}>
              <i aria-hidden /> {t(s.label)}
            </button>
          ))}
        </div>
        <FieldError text={errors.style} />
      </div>
      <Switch
        label={t('Mandatory')}
        hint={noChannel ? t('A mandatory button needs a channel from the member bot, to check who joined.') : t('People must join before the bot works for them, like a lock. Otherwise the button is only shown.')}
        checked={f.mandatory}
        disabled={noChannel}
        onChange={(v) => set({ mandatory: v })}
      />
      <FieldError text={errors.mandatory} />
    </section>
  )
}
