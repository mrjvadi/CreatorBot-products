import { BookmarkCheck } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { useTemplates } from '../../hooks/useTemplates'
import { TemplateRow } from './TemplateRow'

export function TemplatesPage() {
  const { t } = useT()
  const { data, reload } = useTemplates()
  return (
    <div className="page-stack">
      <PageHead title={t('Templates')} sub={t('Options or timings you saved from an editor, to use again.')} />
      {data.state === 'loading' && <Skeleton rows={3} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {data.state === 'ok' && data.data.all.length === 0 && (
        <Empty title={t('No template yet')} icon={BookmarkCheck}><p className="muted small">{t('In a banner or campaign editor, choose “Save as a template” to keep its settings here.')}</p></Empty>
      )}
      {data.state === 'ok' && data.data.all.length > 0 && (
        <div className="pr-grid">
          {data.data.all.map((x) => <TemplateRow key={x.id} template={x} onDeleted={reload} />)}
        </div>
      )}
    </div>
  )
}
