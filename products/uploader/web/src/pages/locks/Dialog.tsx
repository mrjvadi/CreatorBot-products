import { useEffect, useRef, type ReactNode } from 'react'
import { useT } from '@kit/i18n'

// A native <dialog> with a form inside: focus-trapped, closed by Escape,
// submitted by Enter. (ui.tsx's Confirm and Prompt have one fixed shape.)
export function FormDialog({
  open,
  title,
  submitLabel,
  busy,
  canSubmit = true,
  onSubmit,
  onClose,
  children,
}: {
  open: boolean
  title: string
  submitLabel: string
  busy?: boolean
  canSubmit?: boolean
  onSubmit: () => void
  onClose: () => void
  children: ReactNode
}) {
  const { t } = useT()
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = ref.current
    if (!d) return
    if (open && !d.open) d.showModal()
    if (!open && d.open) d.close()
  }, [open])
  return (
    <dialog ref={ref} className="lk-dialog" onClose={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          if (canSubmit && !busy) onSubmit()
        }}
      >
        <h2>{title}</h2>
        {children}
        <div className="actions">
          <button type="button" className="secondary" onClick={onClose}>
            {t('Cancel')}
          </button>
          <button type="submit" disabled={!canSubmit || busy}>
            {submitLabel}
          </button>
        </div>
      </form>
    </dialog>
  )
}
