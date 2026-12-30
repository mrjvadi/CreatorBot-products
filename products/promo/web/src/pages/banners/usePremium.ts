import { useState } from 'react'
import { bannerApi, type Chat, type Premium } from '../../bannerApi'
import { useRun, type Run } from '../../hooks/useRun'
import { useLoad, type Loaded } from '@kit/lib'

/** A channel the test may run in: the bot holds every right there. */
const usable = (c: Chat) => c.ok && c.missing.length === 0

export type PremiumTest = {
  last: Loaded<Premium>
  channels: Chat[]
  chat: number
  pick: (chat: number) => void
  run: Run
  check: () => Promise<void>
}

/** The bot's last premium test, the channels it may run in, and running it. */
export function usePremium(): PremiumTest {
  const [last, reload] = useLoad(() => bannerApi.premium(), [])
  const [all] = useLoad(() => bannerApi.chats(), [])
  const w = useRun()
  const channels = all.state === 'ok' ? all.data.filter(usable) : []
  const [picked, pick] = useState(0)
  const chat = channels.some((c) => c.chat_id === picked) ? picked : (channels[0]?.chat_id ?? 0)
  const check = async () => {
    if (chat === 0) return
    if (await w.run('premium', () => bannerApi.checkPremium(chat))) reload()
  }
  return { last, channels, chat, pick, run: w, check }
}
