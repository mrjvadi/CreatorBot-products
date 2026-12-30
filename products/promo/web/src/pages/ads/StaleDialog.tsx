import { useEffect, useRef } from 'react'
import { RefreshCw, TriangleAlert } from 'lucide-react'
import { useT } from '@kit/i18n'

/** «This just changed»: the only way on is to load the newer version. The words default to the ad's; other editors pass their own. */
export function StaleDialog({ open, onReload, title, body }: { open: boolean; onReload: () => void; title?: string; body?: string }) {
  const { t } = useT()
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = ref.current
    if (!d) return
    if (open && !d.open) d.showModal()
    if (!open && d.open) d.close()
  }, [open])
  return (
    <dialog ref={ref} onCancel={(e) => e.preventDefault()}>
      <div className="dlg-ico" aria-hidden>
        <TriangleAlert size={20} />
      </div>
      <h2>{title ?? t('This ad was just changed')}</h2>
      <p className="muted small">{body ?? t('Someone else saved it while you were editing. Load their version, then make your change again.')}</p>
      <div className="actions">
        <button type="button" onClick={onReload}>
          <RefreshCw aria-hidden /> {t('Load the new version')}
        </button>
      </div>
    </dialog>
  )
}
