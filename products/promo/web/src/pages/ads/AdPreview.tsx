import { useT } from '@kit/i18n'
import { DayTimeline } from '../../components/DayTimeline'
import { KeyboardPreview } from '../../components/KeyboardPreview'
import { windowsOf, type Form } from '../../lib/adForm'
import { weekRows } from '../../lib/daysPlan'
import { whenText } from '../../lib/schedule'

/** Live: how the button looks in Telegram and the week it is shown in. */
export function AdPreview({ f }: { f: Form }) {
  const { t } = useT()
  const windows = windowsOf(f)
  const label = f.label.trim() || (f.title.trim() ? t('Join {name}', { name: f.title.trim() }) : '')
  return (
    <aside className="ad-preview" aria-label={t('Preview')}>
      <section className="card">
        <div className="card-head">
          <h2>{t('In Telegram')}</h2>
        </div>
        <KeyboardPreview label={label} style={f.style} />
      </section>
      <section className="card">
        <div className="card-head">
          <h2>{t('Shown in the week')}</h2>
        </div>
        <p className="muted small">{whenText(windows, t)}</p>
        <DayTimeline rows={weekRows(windows, label, t)} ariaLabel={t('Shown in the week')} />
      </section>
    </aside>
  )
}
