import { Loader2 } from 'lucide-react'
import { api, type Ad } from '../../api'
import { useT } from '@kit/i18n'
import { Notice, useToast } from '@kit/ui'
import { navigate, useLoad } from '@kit/lib'
import { AdPreview } from './AdPreview'
import { ChannelSection } from './ChannelSection'
import { LimitsSection } from './LimitsSection'
import { LookSection } from './LookSection'
import { StaleDialog } from './StaleDialog'
import { useAdEditor } from './useAdEditor'
import { WhenSection } from './WhenSection'
import { WhereSection } from './WhereSection'

type Props = { ad: Ad | null; canBots: boolean; reload: () => void }

/** One form for a new ad and for editing one, with the live preview beside it. */
export function AdForm({ ad, canBots, reload }: Props) {
  const { t } = useT()
  const toast = useToast()
  const [channels, reloadChannels] = useLoad(() => api.channels(), [])
  const ended = ad?.state === 'ended'
  const ed = useAdEditor(ad, () => {
    toast('ok', `${t('Saved')}. ${t('It reaches the bots within a minute.')}`)
    navigate('/ads')
  })
  const common = { f: ed.f, set: ed.set, errors: ed.errors, disabled: ed.busy !== null || ended }

  return (
    <form className="ad-editor" onSubmit={(e) => e.preventDefault()}>
      <div className="ad-editor-main">
        {ended && <Notice kind="warn">{t('This ad has ended. It can no longer be changed; its numbers stay in the statistics.')}</Notice>}
        <fieldset className="plain" disabled={common.disabled}>
          <ChannelSection {...common} channels={channels} onReload={reloadChannels} />
          <LookSection {...common} />
          <WhereSection {...common} canBots={canBots} />
          <WhenSection {...common} />
          <LimitsSection {...common} />
        </fieldset>
        {ed.error && <Notice kind="error">{t(ed.error)}</Notice>}
        {Object.keys(ed.errors).length > 0 && <Notice kind="error">{t('Some fields need a look; they are marked above.')}</Notice>}
        {!ended && (
          <div className="savebar-inline btn-row">
            {ad === null ? (
              <>
                <button type="button" disabled={ed.busy !== null} onClick={() => ed.save('start')}>
                  {ed.busy === 'start' && <Loader2 className="spin" />} {t('Save and start')}
                </button>
                <button type="button" className="secondary" disabled={ed.busy !== null} onClick={() => ed.save('save')}>
                  {ed.busy === 'save' && <Loader2 className="spin" />} {t('Save as a draft')}
                </button>
              </>
            ) : (
              <button type="button" disabled={ed.busy !== null} onClick={() => ed.save('save')}>
                {ed.busy === 'save' && <Loader2 className="spin" />} {t('Save')}
              </button>
            )}
            <button type="button" className="ghost" disabled={ed.busy !== null} onClick={() => navigate('/ads')}>
              {t('Cancel')}
            </button>
            <span className="muted small">{t('It reaches the bots within a minute.')}</span>
          </div>
        )}
      </div>
      <AdPreview f={ed.f} />
      <StaleDialog open={ed.stale} onReload={reload} />
    </form>
  )
}
