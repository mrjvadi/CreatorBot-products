import { useEffect } from 'react'
import { useLoad } from '@kit/lib'
import { intakeApi } from '../../api/intake'

const POLL_MS = 2500

/** The page's data. A running import is polled without going back to the skeleton. */
export function useIntake() {
  const [state, reload, set] = useLoad(() => intakeApi.get(), [])
  const running = state.state === 'ok' && state.data.job?.state === 'running'
  useEffect(() => {
    if (!running) return
    const timer = window.setInterval(() => {
      // A missed poll is not an error worth a banner; the next one retries.
      intakeApi.get().then(set, () => {})
    }, POLL_MS)
    return () => window.clearInterval(timer)
  }, [running, set])
  return { state, reload, set }
}
