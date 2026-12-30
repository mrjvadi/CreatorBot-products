// One write at a time: which one is running, the sentence to show next to its
// control when it fails, and whether the server said the thing had changed.
import { useCallback, useState } from 'react'
import { ApiError } from '../api'
import { describe } from '@kit/lib'

export type Run = {
  /** The key of the write that is running, or null. */
  busy: string | null
  /** The failure as an English sentence (a dictionary key), or ''. */
  error: string
  /** The server's field name when it refused one value, or ''. */
  field: string
  /** The server said another admin saved first. */
  stale: boolean
  /** Runs `op`; resolves to its result, or undefined when it failed (the error is kept in this hook). */
  run: <T>(key: string, op: () => Promise<T>) => Promise<T | undefined>
  clear: () => void
}

export function useRun(): Run {
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [field, setField] = useState('')
  const [stale, setStale] = useState(false)
  const clear = useCallback(() => {
    setError('')
    setField('')
  }, [])
  const run: Run['run'] = useCallback(async (key, op) => {
    setBusy(key)
    setError('')
    setField('')
    try {
      return await op()
    } catch (e) {
      if (e instanceof ApiError && e.code === 'stale') setStale(true)
      else {
        setError(describe(e))
        setField(e instanceof ApiError && e.code === 'invalid' ? e.field : '')
      }
      return undefined
    } finally {
      setBusy(null)
    }
  }, [])
  return { busy, error, field, stale, run, clear }
}
