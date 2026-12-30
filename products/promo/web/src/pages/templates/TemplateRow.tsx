import { useState } from 'react'
import { Loader2, Trash2 } from 'lucide-react'
import { bannerApi, type Template } from '../../bannerApi'
import { useRun } from '../../hooks/useRun'
import { useT } from '@kit/i18n'
import { n, navigate } from '@kit/lib'
import { Confirm, Notice } from '@kit/ui'
import { setPendingTemplate } from '../../lib/pendingTemplate'
import { whenText } from '../../lib/schedule'

/** The template in words: what it would put on a banner or a campaign. */
function useSummary(x: Template): string {
  const { t } = useT()
  if (x.kind === 'banner') {
    const d = x.data
    const flags = [d.keep_as_last && t('Stays last'), d.pin && t('Pinned'), d.delete_previous && t('Replaces the previous send')].filter((s): s is string => s !== false)
    const buttons = d.buttons.reduce((a, r) => a + r.length, 0)
    return [...flags, t('{n} buttons', { n: n(buttons) }), t('{n} replies', { n: n(d.reply_minutes.length) })].join(t(', '))
  }
  const d = x.data
  return [whenText(d.windows, t), t('every {n} minutes', { n: n(d.interval_minutes) }), t(d.order === 'random' ? 'at random' : 'in turn')].join(t(', '))
}

export function TemplateRow({ template: x, onDeleted }: { template: Template; onDeleted: () => void }) {
  const { t } = useT()
  const w = useRun()
  const [asking, setAsking] = useState(false)
  const summary = useSummary(x)
  const use = () => {
    if (x.kind === 'campaign') setPendingTemplate(x.id)
    navigate(x.kind === 'campaign' ? '/campaigns/new' : '/banners')
  }
  return (
    <section className="card ad-row">
      <header className="ad-top">
        <b className="title">{x.name}</b>
        <span className="pill info">{t(x.kind === 'banner' ? 'Banner template' : 'Campaign template')}</span>
      </header>
      <p className="muted small">{summary}</p>
      {x.kind === 'banner' && <p className="muted small">{t('Open a banner and choose it under “From a template…”.')}</p>}
      {w.error && <Notice kind="error">{t(w.error)}</Notice>}
      <div className="btn-row">
        <button type="button" className="secondary sm" onClick={use}>{t(x.kind === 'campaign' ? 'Use for a new campaign' : 'Go to the banners')}</button>
        <button type="button" className="danger icon" disabled={w.busy !== null} title={t('Delete')} aria-label={t('Delete {name}', { name: x.name })} onClick={() => setAsking(true)}>
          {w.busy ? <Loader2 className="spin" /> : <Trash2 />}
        </button>
      </div>
      <Confirm
        open={asking}
        title={t('Delete “{name}”?', { name: x.name })}
        body={t('Banners and campaigns that used it keep their settings.')}
        confirmLabel={t('Delete')}
        onClose={() => setAsking(false)}
        onConfirm={() => {
          setAsking(false)
          void w.run('delete', async () => { await bannerApi.deleteTemplate(x.id); onDeleted() })
        }}
      />
    </section>
  )
}
