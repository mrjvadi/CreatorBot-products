import { useCallback, useEffect, useState } from 'react'
import { loadPairedBots, type Pair, type PairedRow } from '@kit/pairing'
import { describe, type Loaded } from '@kit/lib'
import { api, pairing, type Bot, type Tag } from '../../api'

/** The products whose bots this one can serve. */
const CONSUMERS: ReadonlySet<string> = new Set(['uploader', 'guardian'])

export type BotItem = PairedRow & { info: Bot | null }
export type BotsData = {
  rows: BotItem[]
  mine: { address: string; product: string; username: string }
  tags: Tag[]
  /** The member bots this bot asks (this bot is their consumer). */
  members: Pair[]
}

async function load(instance: string, botUsername: string): Promise<BotsData> {
  const [paired, bots, tags, links] = await Promise.all([
    loadPairedBots(pairing, { instance, botUsername, products: CONSUMERS }),
    api.bots(),
    api.tags(),
    pairing.links.list(),
  ])
  const byAddress = new Map(bots.map((b) => [b.address, b]))
  return {
    rows: paired.rows.map((r) => ({ ...r, info: r.address ? (byAddress.get(r.address) ?? null) : null })),
    mine: paired.mine,
    tags,
    members: links.filter((l) => l.product === 'member' && l.role === 'consumer'),
  }
}

/** Like useLoad, but a reload keeps the rows on screen, so a row's own progress and error stay put. */
export function useBots(instance: string, botUsername: string): [Loaded<BotsData>, () => void] {
  const [v, setV] = useState<Loaded<BotsData>>({ state: 'loading' })
  const [tick, setTick] = useState(0)
  useEffect(() => {
    let live = true
    load(instance, botUsername).then(
      (data) => live && setV({ state: 'ok', data }),
      (e) => live && setV({ state: 'error', error: describe(e) }),
    )
    return () => {
      live = false
    }
  }, [instance, botUsername, tick])
  return [v, useCallback(() => setTick((x) => x + 1), [])]
}
