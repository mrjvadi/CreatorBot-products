// Rows for the alert centre, from the dashboard call the first page already
// makes (needs the statistics permission; without it the centre stays empty).
import { AlertTriangle, Unplug, WifiOff } from 'lucide-react'
import { usePolledSnapshot } from '@kit/alerts'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import type { ShellAlert } from '@kit/shell'
import { api, type Me } from './api'

type Snapshot = { lost: number; linkErrors: number; busDown: boolean }
const EMPTY: Snapshot = { lost: 0, linkErrors: 0, busDown: false }

const collect = async (me: Me): Promise<Snapshot> => {
  if (!me.perms.stats) return EMPTY
  try {
    const d = await api.dashboard()
    return { lost: d.channels.lost, linkErrors: d.attention.filter((a) => a.kind === 'link_error').length, busDown: !d.bus }
  } catch {
    return EMPTY
  }
}

export function useAlerts(me: Me | undefined): { alerts: ShellAlert[]; badges: Record<string, number> } {
  const { t } = useT()
  const s = usePolledSnapshot(me, EMPTY, collect)
  const alerts: ShellAlert[] = []
  if (s.busDown) alerts.push({ id: 'bus', tone: 'danger', icon: WifiOff, text: t('The bot is not connected to the message bus right now, so connected bots get no answer until it is back.'), to: '/' })
  if (s.lost > 0) alerts.push({ id: 'lost', tone: 'warn', icon: AlertTriangle, text: t('{n} channels need attention', { n: n(s.lost) }), to: '/channels' })
  if (s.linkErrors > 0) alerts.push({ id: 'links', tone: 'warn', icon: Unplug, text: t('{n} connected bots have a problem', { n: n(s.linkErrors) }), to: '/bots' })
  return { alerts, badges: s.lost > 0 ? { '/channels': s.lost } : {} }
}
