import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Loader2, RotateCcw, Save } from 'lucide-react'
import { useT } from '@kit/i18n'
import { describe } from '@kit/lib'
import { useToast } from '@kit/ui'

// One save model for a page made of several forms. Every form that is saved
// with the bar registers itself with useSavable(); the bar shows only when at
// least one of them is dirty and saves all the dirty ones in one press.
// Actions that apply at once (files, folder, paywall) do not register.

export type Savable = {
  dirty: boolean
  save: () => Promise<void>
  reset: () => void
}

type Reg = {
  set: (id: string, s: Savable) => void
  drop: (id: string) => void
}

const Ctx = createContext<Reg | null>(null)

/** Registers a form with the surrounding SaveBar. A no-op outside one. */
export function useSavable(id: string, s: Savable) {
  const reg = useContext(Ctx)
  const latest = useRef(s)
  latest.current = s
  useEffect(() => {
    reg?.set(id, {
      dirty: s.dirty,
      save: () => latest.current.save(),
      reset: () => latest.current.reset(),
    })
  })
  useEffect(() => () => reg?.drop(id), [reg, id])
}

export function SaveBar({ children, disabled }: { children: ReactNode; disabled?: boolean }) {
  const { t } = useT()
  const toast = useToast()
  const entries = useRef(new Map<string, Savable>())
  const [dirtyIds, setDirtyIds] = useState<string>('')
  const [busy, setBusy] = useState(false)

  const refresh = useCallback(() => {
    const ids = [...entries.current].filter(([, s]) => s.dirty).map(([id]) => id).sort().join(',')
    setDirtyIds((prev) => (prev === ids ? prev : ids))
  }, [])
  const reg = useMemo<Reg>(
    () => ({
      set: (id, s) => {
        entries.current.set(id, s)
        refresh()
      },
      drop: (id) => {
        entries.current.delete(id)
        refresh()
      },
    }),
    [refresh],
  )

  async function saveAll() {
    setBusy(true)
    try {
      for (const [, s] of [...entries.current].filter(([, s]) => s.dirty)) await s.save()
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }
  function discard() {
    for (const [, s] of entries.current) if (s.dirty) s.reset()
  }

  const dirty = dirtyIds !== ''
  // Leaving with unsaved edits asks the browser to confirm.
  useEffect(() => {
    if (!dirty) return
    const on = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', on)
    return () => window.removeEventListener('beforeunload', on)
  }, [dirty])

  return (
    <Ctx.Provider value={reg}>
      {children}
      {dirty && !disabled && (
        <div className="savebar" role="region" aria-label={t('Unsaved changes')}>
          <span className="savebar-msg" aria-live="polite">
            <span className="dot" aria-hidden /> {t('You have unsaved changes')}
          </span>
          <span className="savebar-actions">
            <button type="button" className="secondary" onClick={discard} disabled={busy}>
              <RotateCcw /> {t('Discard')}
            </button>
            <button type="button" onClick={saveAll} disabled={busy}>
              {busy ? <Loader2 className="spin" /> : <Save />} {t('Save changes')}
            </button>
          </span>
        </div>
      )}
    </Ctx.Provider>
  )
}
