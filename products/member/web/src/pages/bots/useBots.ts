import { useCallback, useEffect, useState } from 'react'
import { loadPairedBots, type PairedBots, type PairedRow } from '@kit/pairing'
import { describe, type Loaded } from '@kit/lib'
import { pairing } from '../../api'

/** The products whose bots this one can serve. */
const CONSUMERS: ReadonlySet<string> = new Set(['uploader', 'guardian'])

export type BotRow = PairedRow
export type BotsData = PairedBots

/** Like useLoad, but a reload keeps the rows on screen, so a row's own progress and error stay put. */
export function useBots(instance: string, botUsername: string): [Loaded<BotsData>, () => void] {
  const [v, setV] = useState<Loaded<BotsData>>({ state: 'loading' })
  const [tick, setTick] = useState(0)
  useEffect(() => {
    let live = true
    loadPairedBots(pairing, { instance, botUsername, products: CONSUMERS }).then(
      (data) => live && setV({ state: 'ok', data }),
      (e) => live && setV({ state: 'error', error: describe(e) }),
    )
    return () => {
      live = false
    }
  }, [instance, botUsername, tick])
  return [v, useCallback(() => setTick((x) => x + 1), [])]
}
