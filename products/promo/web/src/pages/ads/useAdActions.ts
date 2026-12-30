import { useState } from 'react'
import { api, type Ad, type StateAction } from '../../api'
import { useT } from '@kit/i18n'
import { describe } from '@kit/lib'
import { useToast } from '@kit/ui'

const DONE: Record<StateAction, string> = { pause: 'The button is paused', resume: 'The button is running', end: 'The button has ended' }

/** Pause, resume, end and delete of one ad, with progress and the error to show next to its buttons. */
export function useAdActions(ad: Ad, onChanged: (a: Ad | null) => void) {
  const { t } = useT()
  const toast = useToast()
  const [busy, setBusy] = useState<StateAction | 'delete' | null>(null)
  const [error, setError] = useState('')

  async function run<T>(what: StateAction | 'delete', op: () => Promise<T>, done: (r: T) => void) {
    setBusy(what)
    setError('')
    try {
      done(await op())
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(null)
    }
  }

  return {
    busy,
    error,
    change: (action: StateAction) =>
      run(action, () => api.changeAd(ad.id, ad.version, action), (r) => {
        toast('ok', `${t(DONE[action])}. ${t('It reaches the bots within a minute.')}`)
        onChanged(r.ad)
      }),
    remove: () =>
      run('delete', () => api.deleteAd(ad.id), () => {
        toast('ok', t('The button was deleted'))
        onChanged(null)
      }),
  }
}
