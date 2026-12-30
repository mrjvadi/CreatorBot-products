import { useCallback, useEffect, useState } from 'react'
import { describe } from '@kit/lib'
import { ops, type Monitor } from '../../opsApi'

const EVERY = 20_000

/** Polls while the tab is visible and keeps the last answer through a failure. */
export function useLive(): { data: Monitor | null; error: string; retry: () => void } {
  const [data, setData] = useState<Monitor | null>(null)
  const [error, setError] = useState('')
  const load = useCallback(() => {
    ops.monitor().then(
      (d) => { setData(d); setError('') },
      (e) => setError(describe(e)),
    )
  }, [])
  useEffect(() => {
    let timer = 0
    const stop = () => window.clearInterval(timer)
    const start = () => {
      stop()
      if (document.visibilityState !== 'visible') return
      load()
      timer = window.setInterval(load, EVERY)
    }
    start()
    document.addEventListener('visibilitychange', start)
    return () => {
      stop()
      document.removeEventListener('visibilitychange', start)
    }
  }, [load])
  return { data, error, retry: load }
}
