import { Loader2 } from 'lucide-react'
import type { Banner, Campaign, Chat, ChatTag } from '../../bannerApi'
import { useT } from '@kit/i18n'
import { navigate } from '@kit/lib'
import { Field, Notice, useToast } from '@kit/ui'
import { TemplateBar } from '../../components/TemplateBar'
import { useTemplates } from '../../hooks/useTemplates'
import type { WindowDraft } from '../../lib/adForm'
import { MAX_NAME } from '../../lib/campaignForm'
import { FieldError } from '../ads/FieldError'
import { StaleDialog } from '../ads/StaleDialog'
import { BannersPick } from './BannersPick'
import { SlotPreview } from './SlotPreview'
import { useCampaignEditor } from './useCampaignEditor'
import { WhenSection } from './WhenSection'
import { WhereSection } from './WhereSection'

type Props = { campaign: Campaign | null; banners: Banner[]; chats: Chat[]; tags: ChatTag[]; firstWindow: WindowDraft; canChannels: boolean; reload: () => void }

/** One form for a new campaign and for editing one, with the day preview beside it. */
export function CampaignForm({ campaign, banners, chats, tags, firstWindow, canChannels, reload }: Props) {
  const { t } = useT()
  const toast = useToast()
  const ended = campaign?.state === 'ended'
  const ed = useCampaignEditor(campaign, firstWindow, () => {
    toast('ok', `${t('The campaign was saved')}. ${t('It reaches the sends within a minute.')}`)
    navigate('/campaigns')
  })
  const tpl = useTemplates()
  const off = ed.run.busy !== null || ended
  const common = { f: ed.f, set: ed.set, errors: ed.errors, disabled: off }
  const busy = (k: string) => ed.run.busy === k && <Loader2 className="spin" />

  return (
    <form className="ad-editor" onSubmit={(e) => e.preventDefault()}>
      <div className="ad-editor-main">
        {ended && <Notice kind="warn">{t('This campaign has ended. It can no longer be changed.')}</Notice>}
        <fieldset className="plain" disabled={off}>
          <section className="card">
            <Field label={t('Campaign name')} hint={t('Only you see it, to tell campaigns apart.')}>
              <input value={ed.f.name} maxLength={MAX_NAME} aria-invalid={ed.errors.name !== undefined} onChange={(e) => ed.set({ name: e.target.value })} />
            </Field>
            <FieldError text={ed.errors.name} />
            {tpl.data.state === 'ok' && <TemplateBar kind="campaign" items={tpl.data.data.campaign} current={ed.template()} disabled={off} onApply={ed.apply} onSaved={tpl.reload} />}
          </section>
          <BannersPick {...common} banners={banners} />
          <WhereSection {...common} chats={chats} tags={tags} canChannels={canChannels} />
          <WhenSection {...common} />
        </fieldset>
        {ed.run.error && ed.run.field === '' && <Notice kind="error">{t(ed.run.error)}</Notice>}
        {Object.keys(ed.errors).length > 0 && <Notice kind="error">{t('Some fields need a look; they are marked above.')}</Notice>}
        {!ended && (
          <div className="savebar-inline btn-row">
            {campaign === null ? (
              <>
                <button type="button" disabled={off} onClick={() => void ed.save('start')}>{busy('start')} {t('Save and start')}</button>
                <button type="button" className="secondary" disabled={off} onClick={() => void ed.save('save')}>{busy('save')} {t('Save as a draft')}</button>
              </>
            ) : (
              <button type="button" disabled={off} onClick={() => void ed.save('save')}>{busy('save')} {t('Save')}</button>
            )}
            <button type="button" className="ghost" disabled={off} onClick={() => navigate('/campaigns')}>{t('Cancel')}</button>
          </div>
        )}
      </div>
      <SlotPreview f={ed.f} banners={banners} />
      <StaleDialog open={ed.run.stale} onReload={reload} title={t('This campaign was just changed')} />
    </form>
  )
}
