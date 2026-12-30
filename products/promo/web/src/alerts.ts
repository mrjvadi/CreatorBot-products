// Rows for the alert centre, from the calls the first pages already make. A
// call the admin may not make leaves its row out.
import { Unplug, WifiOff } from 'lucide-react'
import { usePolledSnapshot } from '@kit/alerts'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import type { ShellAlert } from '@kit/shell'
import { api, type Me } from './api'

type Snapshot = { busDown: boolean; botErrors: number }
const EMPTY: Snapshot = { busDown: false, botErrors: 0 }

const collect = async (me: Me): Promise<Snapshot> => {
  const [bots, busDown] = await Promise.all([
    me.perms.bots ? api.bots().catch(() => []) : Promise.resolve([]),
    me.perms.stats ? api.dashboard().then((d) => !d.bus, () => false) : Promise.resolve(false),
  ])
  return { busDown, botErrors: bots.filter((b) => b.last_error !== '').length }
}

export function useAlerts(me: Me | undefined): { alerts: ShellAlert[]; badges: Record<string, number> } {
  const { t } = useT()
  const s = usePolledSnapshot(me, EMPTY, collect)
  const alerts: ShellAlert[] = []
  if (s.busDown) alerts.push({ id: 'bus', tone: 'danger', icon: WifiOff, text: t('The bot is not connected to the message bus right now, so connected bots get no answer until it is back.'), to: '/' })
  if (s.botErrors > 0) alerts.push({ id: 'bots', tone: 'warn', icon: Unplug, text: t('{n} connected bots have a problem', { n: n(s.botErrors) }), to: '/bots' })
  return { alerts, badges: s.botErrors > 0 ? { '/bots': s.botErrors } : {} }
}
