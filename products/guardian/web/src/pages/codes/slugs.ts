import { useEffect, useState } from 'react'
import { hub, type Target } from '../../api'

/**
 * useUploaderSlugs finds out which codes each connected uploader still has, so
 * the list can warn about a link whose code was deleted there (K5). It is quiet
 * and cheap: one paged read per uploader (200 codes a page, at most 10 pages),
 * only when the list is open, never one request per row. An uploader that
 * cannot be read, or has more codes than that, gives null = "unknown", and no
 * warning is shown for it.
 */
export function useUploaderSlugs(targets: Target[]): Map<number, Set<string> | null> {
  const [m, setM] = useState<Map<number, Set<string> | null>>(new Map())
  const key = targets.filter((t) => t.kind === 'uploader' && t.connected).map((t) => t.id).join(',')
  useEffect(() => {
    let live = true
    const ups = targets.filter((t) => t.kind === 'uploader' && t.connected && t.uploader_instance)
    ups.forEach(async (t) => {
      let set: Set<string> | null = new Set()
      try {
        let after = ''
        for (let i = 0; i < 10; i++) {
          const r = await hub.uploaderCodes(t.uploader_instance!, '', after, 200)
          r.items.forEach((c) => set!.add(c.slug))
          after = r.next
          if (!after) break
        }
        if (after) set = null
      } catch {
        set = null
      }
      if (live) setM((old) => new Map(old).set(t.id, set))
    })
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])
  return m
}
