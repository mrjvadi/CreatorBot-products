// The one screen shown when the app cannot be used: opened in a browser,
// blocked, behind the join wall, an old launch, switched off or unreachable.

import { Ban, ExternalLink, Megaphone, RefreshCw, Send, WifiOff, type LucideIcon } from 'lucide-react'
import type { ApiError } from '@kit/miniapp/client'
import { openLink } from '@kit/miniapp/telegram'
import { Button, Message } from '@kit/miniapp/ui'
import { useT, type Key } from '../i18n'

type Channel = { title: string; url: string }

function channelsOf(e: ApiError | null): Channel[] {
  const list = e?.body.channels
  return Array.isArray(list) ? (list as Channel[]) : []
}

export function Gate({ refusal, retry }: { refusal: ApiError | null; retry: () => void }) {
  const { t } = useT()
  const code = refusal?.code ?? 'outside'
  if (code === 'outside' || code === 'bad_init_data') return <FromBot expired={code === 'bad_init_data'} />
  if (code === 'join') return <JoinWall text={refusal?.text ?? ''} channels={channelsOf(refusal)} retry={retry} />
  const known: Record<string, { icon: LucideIcon; title: Key; text: Key; again: boolean }> = {
    blocked: { icon: Ban, title: 'gate.blocked', text: 'gate.blocked_text', again: false },
    off: { icon: Ban, title: 'gate.off', text: 'gate.off_text', again: false },
  }
  const view = known[code] ?? { icon: WifiOff, title: 'gate.failed' as const, text: 'error.network' as const, again: true }
  return (
    <main className="m-page">
      <Message icon={view.icon} tone="danger" title={t(view.title)}>
        <p>{refusal?.text || t(view.text)}</p>
        {view.again && <Button icon={RefreshCw} onClick={retry}>{t('retry')}</Button>}
      </Message>
    </main>
  )
}

function FromBot({ expired }: { expired: boolean }) {
  const { t } = useT()
  const bot = document.querySelector('meta[name="bot-username"]')?.getAttribute('content') ?? ''
  return (
    <main className="m-page">
      <Message icon={Send} title={t(expired ? 'gate.expired' : 'gate.outside')}>
        <p>{t(expired ? 'gate.expired_text' : 'gate.outside_text')}</p>
        {/^\w{3,64}$/.test(bot) && (
          <Button icon={ExternalLink} onClick={() => openLink(`https://t.me/${bot}`)}>{t('gate.open_bot')}</Button>
        )}
      </Message>
    </main>
  )
}

function JoinWall({ text, channels, retry }: { text: string; channels: Channel[]; retry: () => void }) {
  const { t } = useT()
  return (
    <main className="m-page">
      <Message icon={Megaphone} tone="warn" title={t('gate.join')}>
        <p>{text || t('gate.join_text')}</p>
        <div className="m-stack join-list">
          {channels.map((c) => (
            <Button key={c.url} variant="secondary" icon={ExternalLink} onClick={() => openLink(c.url)}>{c.title}</Button>
          ))}
          <Button icon={RefreshCw} onClick={retry}>{t('gate.joined')}</Button>
        </div>
      </Message>
    </main>
  )
}
