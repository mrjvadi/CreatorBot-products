import { Timer } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Switch } from '@kit/ui'
import { MinutesField } from '../../components/MinutesField'
import type { BannerForm } from '../../lib/bannerForm'
import type { SectionProps } from '../ads/FieldError'

/** How long the post stays in a channel: until its cycle ends, or for its own number of minutes. */
export function StaySection({ f, set, errors }: SectionProps<BannerForm>) {
  const { t } = useT()
  return (
    <section className="card" aria-labelledby="b-stay">
      <div className="card-head">
        <h2 id="b-stay"><Timer aria-hidden /> {t('How long the banner stays')}</h2>
      </div>
      <Switch
        checked={f.stayFull}
        label={t('Until the end of the cycle')}
        hint={t('The post stays as long as the campaign’s cycle lasts (its “delete after”, or the replies’ total time).')}
        onChange={(v) => set({ stayFull: v, lifetime: v || f.lifetime !== '' ? f.lifetime : '10' })}
      />
      {!f.stayFull && (
        <MinutesField
          label={t('Delete the banner after')}
          hint={t('It is deleted this long after it was posted, even if the cycle is longer. It can not be longer than the cycle of a campaign that shows it.')}
          value={f.lifetime}
          onChange={(lifetime) => set({ lifetime })}
          error={errors.lifetime_minutes}
        />
      )}
    </section>
  )
}
