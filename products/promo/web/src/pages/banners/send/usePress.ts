// One press against the helper service: its id survives a retry so that the
// post is made once, a rate limit counts down, and an unconfirmed post is not
// repeated until the person says they looked.
import { useEffect, useRef, useState } from 'react'
import { ApiError } from '../../../api'
import { requestId } from '../../../helperApi'

export function useCountdown(until: number): number {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (until <= Date.now()) return
    setNow(Date.now())
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [until])
  return Math.max(0, Math.ceil((until - now) / 1000))
}

export function usePress() {
  const id = useRef(requestId())
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [uncertain, setUncertain] = useState(false)
  const [until, setUntil] = useState(0)
  const wait = useCountdown(until)

  async function run(act: (request: string) => Promise<void>) {
    setBusy(true)
    setError('')
    try {
      await act(id.current)
      id.current = requestId()
    } catch (e) {
      const api = e instanceof ApiError ? e : null
      setError(api?.message ?? 'Something went wrong')
      if (api?.code === 'poster_uncertain') setUncertain(true)
      const after = Number((api?.body as { retry_after_s?: string } | null)?.retry_after_s)
      if (after > 0) setUntil(Date.now() + after * 1000)
    } finally {
      setBusy(false)
    }
  }
  /** The person looked in the chat: the next press is a new post. */
  const looked = () => {
    id.current = requestId()
    setUncertain(false)
    setError('')
  }
  /** Another destination is another post. */
  const reset = () => {
    looked()
    setUntil(0)
  }
  return { busy, error, uncertain, wait, run, looked, reset }
}
