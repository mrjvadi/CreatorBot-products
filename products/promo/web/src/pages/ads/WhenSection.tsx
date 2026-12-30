import { Plus } from 'lucide-react'
import { useT } from '@kit/i18n'
import { DateTimeField } from '@kit/ui'
import { MAX_WINDOWS, newWindow, type Form } from '../../lib/adForm'
import { FieldError, type SectionProps } from './FieldError'
import { WindowRow } from './WindowRow'

/** When the button shows: always or in windows, between optional dates. */
export function WhenSection({ f, set, errors }: SectionProps<Form>) {
  const { t } = useT()
  const setWindow = (i: number, w: Form['windows'][number]) => set({ windows: f.windows.map((x, j) => (j === i ? w : x)) })
  return (
    <section className="card" aria-labelledby="ad-when">
      <div className="card-head">
        <h2 id="ad-when">{t('When')}</h2>
        <div className="seg" role="group" aria-label={t('When')}>
          <button type="button" aria-pressed={!f.timed} onClick={() => set({ timed: false })}>
            {t('Always')}
          </button>
          <button type="button" aria-pressed={f.timed} onClick={() => set({ timed: true, windows: f.windows.length ? f.windows : [newWindow()] })}>
            {t('At set hours')}
          </button>
        </div>
      </div>
      {f.timed && (
        <>
          {f.windows.map((w, i) => (
            <WindowRow key={i} index={i} w={w} onChange={(x) => setWindow(i, x)} onRemove={() => set({ windows: f.windows.filter((_, j) => j !== i) })} />
          ))}
          <FieldError text={errors.windows} />
          <button type="button" className="secondary sm" disabled={f.windows.length >= MAX_WINDOWS} onClick={() => set({ windows: [...f.windows, newWindow()] })}>
            <Plus aria-hidden /> {t('Add a window')}
          </button>
        </>
      )}
      <div className="dates">
        <DateTimeField label={t('Starts on')} value={f.starts} onChange={(v) => set({ starts: v })} emptyText={t('From the moment it is started')} />
        <DateTimeField label={t('Ends on')} value={f.ends} onChange={(v) => set({ ends: v })} emptyText={t('No end date')} />
      </div>
      <FieldError text={errors.dates} />
    </section>
  )
}
