// «From a template» and «Save as a template» for the banner and campaign editors.
// Using a template only fills the form; nothing is saved until the editor saves.
import { useEffect, useRef, useState } from 'react'
import { BookmarkPlus, Loader2 } from 'lucide-react'
import { bannerApi, type BannerTemplate, type CampaignTemplate } from '../bannerApi'
import { useRun } from '../hooks/useRun'
import type { Named } from '../hooks/useTemplates'
import { useT } from '@kit/i18n'
import { Notice, Prompt, useToast } from '@kit/ui'
import { takePendingTemplate } from '../lib/pendingTemplate'

type Props<D extends BannerTemplate | CampaignTemplate> = {
  kind: 'banner' | 'campaign'
  items: Named<D>[]
  /** What would be saved: the form's current settings. */
  current: D
  disabled: boolean
  onApply: (data: D) => void
  onSaved: () => void
}

export function TemplateBar<D extends BannerTemplate | CampaignTemplate>({ kind, items, current, disabled, onApply, onSaved }: Props<D>) {
  const { t } = useT()
  const toast = useToast()
  const save = useRun()
  const [picked, setPicked] = useState(0)
  const [naming, setNaming] = useState(false)
  const chosen = items.find((x) => x.id === picked)
  const taken = useRef(false)
  // A template chosen on the templates page is applied once, when the editor opens.
  useEffect(() => {
    if (taken.current || kind !== 'campaign') return
    taken.current = true
    const pending = items.find((x) => x.id === takePendingTemplate())
    if (pending) {
      setPicked(pending.id)
      onApply(pending.data)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  return (
    <div className="template-bar">
      <div className="template-pick">
        <select aria-label={t('Template')} value={picked} disabled={disabled || items.length === 0} onChange={(e) => setPicked(Number(e.target.value))}>
          <option value={0}>{items.length === 0 ? t('No template saved yet') : t('From a template…')}</option>
          {items.map((x) => (
            <option key={x.id} value={x.id}>
              {x.name}
            </option>
          ))}
        </select>
        <button type="button" className="secondary sm" disabled={disabled || !chosen} onClick={() => chosen && onApply(chosen.data)}>
          {t('Use')}
        </button>
      </div>
      <button type="button" className="ghost sm" disabled={disabled || save.busy !== null} onClick={() => setNaming(true)}>
        {save.busy ? <Loader2 className="spin" /> : <BookmarkPlus aria-hidden />} {t('Save as a template')}
      </button>
      {save.error && <Notice kind="error">{t(save.error)}</Notice>}
      <Prompt
        open={naming}
        title={t('Save as a template')}
        body={kind === 'banner' ? t('The template keeps the options, the buttons and the minutes of the replies.') : t('The template keeps the hours, interval, order and limits, not the banners or channels.')}
        label={t('Template name')}
        confirmLabel={t('Save')}
        onClose={() => setNaming(false)}
        onConfirm={(name) => {
          setNaming(false)
          if (name.trim()) void save.run('save', async () => { await bannerApi.createTemplate(kind, name.trim(), current); toast('ok', t('The template was saved')); onSaved() })
        }}
      />
    </div>
  )
}
