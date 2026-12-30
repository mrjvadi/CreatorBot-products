import { Plus } from 'lucide-react'
import { useT } from '@kit/i18n'
import { DateTimeField, Field } from '@kit/ui'
import { MinutesField } from '../../components/MinutesField'
import { newWindow } from '../../lib/adForm'
import { MAX_WINDOWS, type CampaignForm } from '../../lib/campaignForm'
import { FieldError, type SectionProps } from '../ads/FieldError'
import { WindowRow } from '../ads/WindowRow'
import { digitsOnly, showDigits } from '../../lib/digits'

/** When the sends happen: hours, how often, in what order, and for how long each stays. */
export function WhenSection({ f, set, errors }: SectionProps<CampaignForm>) {
  const { t } = useT()
  const setWindow = (i: number, w: CampaignForm['windows'][number]) => set({ windows: f.windows.map((x, j) => (j === i ? w : x)) })
  return (
    <section className="card" aria-labelledby="c-when">
      <div className="card-head">
        <h2 id="c-when">{t('When')}</h2>
        <div className="seg" role="group" aria-label={t('When')}>
          <button type="button" aria-pressed={!f.timed} onClick={() => set({ timed: false })}>{t('All day')}</button>
          <button type="button" aria-pressed={f.timed} onClick={() => set({ timed: true, windows: f.windows.length ? f.windows : [newWindow()] })}>{t('At set hours')}</button>
        </div>
      </div>
      {f.timed && (
        <>
          {f.windows.map((w, i) => <WindowRow key={i} index={i} w={w} onChange={(x) => setWindow(i, x)} onRemove={() => set({ windows: f.windows.filter((_, j) => j !== i) })} />)}
          <FieldError text={errors.windows} />
          <button type="button" className="secondary sm" disabled={f.windows.length >= MAX_WINDOWS} onClick={() => set({ windows: [...f.windows, newWindow()] })}>
            <Plus aria-hidden /> {t('Add a window')}
          </button>
        </>
      )}
      <div className="field-row">
        <MinutesField label={t('A new send every')} hint={t('At least this long passes between the starts of two sends in a channel.')} value={f.interval} error={errors.interval_minutes} onChange={(v) => set({ interval: v })} />
        <MinutesField label={t('Delete after')} hint={t('0 keeps it until its replies are over, or the hours end.')} value={f.deleteAfter} error={errors.delete_after_minutes} onChange={(v) => set({ deleteAfter: v })} />
      </div>
      <div className="seg" role="group" aria-label={t('Order of the banners')}>
        <button type="button" aria-pressed={f.order === 'rotate'} onClick={() => set({ order: 'rotate' })}>{t('In turn')}</button>
        <button type="button" aria-pressed={f.order === 'random'} onClick={() => set({ order: 'random' })}>{t('At random')}</button>
      </div>
      <p className="muted small">{f.order === 'rotate' ? t('The banner changes every few minutes of the hours, in the order above.') : t('A random banner each time, none repeated before all were shown.')}</p>
      {f.order === 'rotate' && <MinutesField label={t('Change the banner every')} hint={t('0 keeps the first banner.')} value={f.rotation} error={errors.rotation_minutes} onChange={(v) => set({ rotation: v })} />}
      <DateTimeField label={t('Starts on')} value={f.starts} onChange={(v) => set({ starts: v })} emptyText={t('At once')} />
      <FieldError text={errors.start_at} />
      <Field label={t('Number of sends')} hint={t('The campaign ends after this many sends in all channels; 0 is no limit.')}>
        <input className="ltr" inputMode="numeric" value={showDigits(f.maxSends)} aria-invalid={errors.max_sends !== undefined} onChange={(e) => set({ maxSends: digitsOnly(e.target.value) })} />
      </Field>
      <FieldError text={errors.max_sends} />
      <DateTimeField label={t('Ends on')} value={f.ends} onChange={(v) => set({ ends: v })} emptyText={t('No end date')} />
    </section>
  )
}
