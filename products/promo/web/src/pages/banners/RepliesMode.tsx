import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Switch } from '@kit/ui'
import { MinutesField } from '../../components/MinutesField'
import { minRepeatEvery, type BannerForm } from '../../lib/bannerForm'
import type { SectionProps } from '../ads/FieldError'

type Props = SectionProps<BannerForm>

/** One after another, or the whole set posted again every N minutes (each repeat replaces the last), with an optional earlier delete. */
export function RepliesMode({ f, set, errors, disabled }: Props) {
  const { t } = useT()
  const repeat = f.replyMode === 'repeat'
  const least = minRepeatEvery(f.replies.length)
  return (
    <div className="replies-mode">
      <div className="seg" role="group" aria-label={t('How the replies come')}>
        <button type="button" aria-pressed={!repeat} disabled={disabled} onClick={() => set({ replyMode: 'sequential' })}>{t('One after another')}</button>
        <button type="button" aria-pressed={repeat} disabled={disabled} onClick={() => set({ replyMode: 'repeat' })}>{t('Repeat every N minutes')}</button>
      </div>
      <p className="muted small">
        {repeat
          ? t('All the replies are posted under the banner, then posted again every period for as long as the banner is up. Each repeat replaces the one before it.')
          : t('Each reply sits under the post for its own minutes, then the next one comes.')}
      </p>
      {repeat && (
        <>
          <MinutesField
            label={t('Repeat every')}
            hint={f.replies.length > 1 ? t('With {n} replies, at least {m} minutes.', { n: n(f.replies.length), m: n(least) }) : t('1 to 1440 minutes.')}
            value={f.repeatEvery}
            onChange={(repeatEvery) => set({ repeatEvery })}
            error={errors.repeat_every_minutes}
          />
          <Switch
            checked={f.repeatDelete !== ''}
            label={t('Delete each repeat after a while')}
            hint={t('Without it, a repeat stays until the next one replaces it.')}
            onChange={(on) => set({ repeatDelete: on ? '1' : '' })}
          />
          {f.repeatDelete !== '' && (
            <MinutesField label={t('Delete the replies after')} value={f.repeatDelete} onChange={(repeatDelete) => set({ repeatDelete })} error={errors.repeat_delete_minutes} />
          )}
        </>
      )}
    </div>
  )
}
