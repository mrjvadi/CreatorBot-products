import { Loader2 } from 'lucide-react'
import type { Banner } from '../../bannerApi'
import { useT } from '@kit/i18n'
import { Field, Notice, Switch, useToast } from '@kit/ui'
import { ButtonRowsEditor } from '../../components/ButtonRowsEditor'
import { PostPreview } from '../../components/PostPreview'
import { TemplateBar } from '../../components/TemplateBar'
import { useTemplates } from '../../hooks/useTemplates'
import { MAX_NAME } from '../../lib/bannerForm'
import { navigate } from '@kit/lib'
import { StaleDialog } from '../ads/StaleDialog'
import { FieldError } from '../ads/FieldError'
import { PremiumSection } from './PremiumSection'
import { RepliesEditor } from './RepliesEditor'
import { RepliesMode } from './RepliesMode'
import { StaySection } from './StaySection'
import { useBannerEditor } from './useBannerEditor'

const OPTIONS = [
  { key: 'keepAsLast', label: 'Keep it as the last message', hint: 'When someone posts after it, the banner is posted again so it stays at the bottom.' },
  { key: 'pin', label: 'Pin it', hint: 'The banner is pinned while it is shown.' },
  { key: 'deletePrevious', label: 'Delete the previous send', hint: 'Before a new send, the one from the last time is removed.' },
] as const

export function BannerForm({ banner, reload }: { banner: Banner; reload: () => void }) {
  const { t } = useT()
  const toast = useToast()
  const ed = useBannerEditor(banner, () => {
    toast('ok', t('The banner was saved'))
    navigate('/banners')
  })
  const tpl = useTemplates()
  const off = ed.run.busy !== null

  return (
    <form className="ad-editor" onSubmit={(e) => e.preventDefault()}>
      <div className="ad-editor-main">
        <fieldset className="plain" disabled={off}>
          <section className="card">
            <Field label={t('Banner name')} hint={t('Only you see it, to tell banners apart.')}>
              <input value={ed.f.name} maxLength={MAX_NAME} aria-invalid={ed.errors.name !== undefined} onChange={(e) => ed.set({ name: e.target.value })} />
            </Field>
            <FieldError text={ed.errors.name} />
            {tpl.data.state === 'ok' && (
              <TemplateBar kind="banner" items={tpl.data.data.banner} current={ed.template()} disabled={off} onApply={ed.apply} onSaved={tpl.reload} />
            )}
          </section>
          <section className="card" aria-labelledby="b-opts">
            <div className="card-head"><h2 id="b-opts">{t('How it behaves')}</h2></div>
            {OPTIONS.map((o) => (
              <Switch key={o.key} checked={ed.f[o.key]} label={t(o.label)} hint={t(o.hint)} onChange={(v) => ed.set({ [o.key]: v })} />
            ))}
          </section>
          <section className="card" aria-labelledby="b-btn">
            <div className="card-head"><h2 id="b-btn">{t('Link buttons')}</h2></div>
            <ButtonRowsEditor rows={ed.f.rows} onChange={(rows) => ed.set({ rows })} disabled={off} />
            <FieldError text={ed.errors.buttons} />
          </section>
          <StaySection f={ed.f} set={ed.set} errors={ed.errors} disabled={off} />
          <RepliesEditor
            replies={ed.f.replies} onChange={(replies) => ed.set({ replies })} error={ed.errors.replies} repeat={ed.f.replyMode === 'repeat'}
            mode={<RepliesMode f={ed.f} set={ed.set} errors={ed.errors} disabled={off} />}
          />
          <PremiumSection premium={ed.f.premium} hasEmoji={banner.has_custom_emoji} disabled={off} onChange={(premium) => ed.set({ premium })} />
        </fieldset>
        {ed.run.error && ed.run.field === '' && <Notice kind="error">{t(ed.run.error)}</Notice>}
        {Object.keys(ed.errors).length > 0 && <Notice kind="error">{t('Some fields need a look; they are marked above.')}</Notice>}
        <div className="savebar-inline btn-row">
          <button type="button" disabled={off} onClick={() => void ed.save()}>
            {off && <Loader2 className="spin" />} {t('Save')}
          </button>
          <button type="button" className="ghost" disabled={off} onClick={() => navigate('/banners')}>{t('Cancel')}</button>
        </div>
      </div>
      <aside className="ad-preview" aria-label={t('Preview')}>
        <section className="card">
          <div className="card-head"><h2>{t('In the channel')}</h2></div>
          <PostPreview rows={ed.f.rows} channel={ed.f.name.trim() || t('Your channel')} label={t('How the banner looks in a channel')} banner />
        </section>
      </aside>
      <StaleDialog open={ed.run.stale} onReload={reload} title={t('This banner was just changed')} />
    </form>
  )
}
