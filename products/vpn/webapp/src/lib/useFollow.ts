// Asks again while `active`: after 3 s, then less often, not while the page is hidden.

import { useEffect, useRef } from 'react'

export function useFollow(active: boolean, ask: () => Promise<unknown>) {
  const latest = useRef(ask)
  latest.current = ask
  useEffect(() => {
    if (!active) return
    let timer = 0
    let wait = 3000
    let live = true
    const next = () => {
      timer = window.setTimeout(async () => {
        if (document.visibilityState === 'visible') await latest.current().catch(() => undefined)
        wait = Math.min(wait * 1.4, 20000)
        if (live) next()
      }, wait)
    }
    next()
    return () => {
      live = false
      window.clearTimeout(timer)
    }
  }, [active])
}
