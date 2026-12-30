// The alert centre's rows, from endpoints the panel already uses: connected
// bots, bot status and the lock list. Refreshes every two minutes.
import { AlertTriangle, Lock, ServerCrash, Unplug } from 'lucide-react'
import { api, type Me } from './api'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { usePolledSnapshot } from '@kit/alerts'
import type { ShellAlert } from '@kit/shell'

const EMPTY = { unconnected: 0, down: false, limited: false, offLocks: 0, depsBad: [] as string[], noBots: false }

const collect = async (me: Me) => {
  const next = { unconnected: 0, down: false, limited: false, offLocks: 0, depsBad: [] as string[], noBots: false }
  await Promise.allSettled([
    me.perms.targets || me.owner
      ? api.targets().then((l) => {
          next.unconnected = l.filter((x) => x.kind === 'uploader' && !x.connected).length
          next.noBots = l.length === 0
        })
      : Promise.resolve(),
    me.perms.stats
      ? api.status().then((s) => {
          next.down = !!s.snapshot && !s.snapshot.signal
          next.limited = !!s.snapshot?.rate_limited
          next.depsBad = s.deps.filter((d) => !d.ok).map((d) => d.name)
        })
      : Promise.resolve(),
    me.perms.locks ? api.locks().then((l) => void (next.offLocks = l.items.filter((x) => !x.active).length)) : Promise.resolve(),
  ])
  return next
}

export function useAlerts(me: Me | undefined): { alerts: ShellAlert[]; badges: Record<string, number> } {
  const { t } = useT()
  const raw = usePolledSnapshot(me, EMPTY, collect)
  const out: ShellAlert[] = []
  if (raw.down) out.push({ id: 'down', tone: 'danger', icon: Unplug, text: t('The bot is not responding.'), to: '/settings' })
  if (raw.depsBad.length) out.push({ id: 'deps', tone: 'danger', icon: ServerCrash, text: t('A service the bot depends on is failing'), sub: raw.depsBad.join(' · '), to: '/settings' })
  if (raw.noBots) out.push({ id: 'nobots', tone: 'warn', icon: AlertTriangle, text: t('No bot is connected yet.'), to: '/bots' })
  if (raw.unconnected > 0) out.push({ id: 'unconn', tone: 'warn', icon: Unplug, text: t('{n} bot is not connected yet: people cannot pass through it.', { n: n(raw.unconnected) }), to: '/bots' })
  if (raw.limited) out.push({ id: 'rate', tone: 'warn', icon: AlertTriangle, text: t('Telegram is slowing the bot down right now.'), to: '/settings' })
  if (raw.offLocks > 0) out.push({ id: 'locks', tone: 'info', icon: Lock, text: t('{n} locks are switched off', { n: n(raw.offLocks) }), to: '/locks' })
  return { alerts: out, badges: {} }
}
