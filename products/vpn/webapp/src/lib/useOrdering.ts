// Starting an order: one key per attempt, then the order's own screen.

import { useCallback } from 'react'
import { createAttempts } from '@kit/miniapp/attempts'
import { useAction } from '@kit/miniapp/resource'
import { useRouter } from '@kit/miniapp/router'
import { haptic } from '@kit/miniapp/telegram'
import type { NewOrder } from '../api'
import { useApp } from '../context'

const attempts = createAttempts('vpn-app')

export function useOrdering() {
  const { api, me } = useApp()
  const { push } = useRouter()
  return useAction(
    useCallback(
      async (order: NewOrder) => {
        const mark = `${me.me.id}:${JSON.stringify(order)}`
        const { order: made } = await attempts.run(mark, (key) => api.newOrder(key, order))
        haptic('tap')
        push('order', { id: String(made.id) })
      },
      [api, me, push],
    ),
  )
}
