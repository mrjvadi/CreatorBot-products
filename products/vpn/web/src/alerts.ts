// Rows for the alert centre, from calls the dashboard makes anyway: receipts
// waiting for a decision and panels the bot refuses to sell from.
import { CreditCard, ServerCrash } from 'lucide-react'
import { usePolledSnapshot } from '@kit/alerts'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import type { ShellAlert } from '@kit/shell'
import { api, type Me } from './api'

type Snapshot = { waiting: number; down: number }
const EMPTY: Snapshot = { waiting: 0, down: 0 }

const collect = async (me: Me): Promise<Snapshot> => {
  const [s, p] = await Promise.all([
    me.perms.stats ? api.summary().catch(() => null) : null,
    me.perms.panels ? api.panels().catch(() => null) : null,
  ])
  return { waiting: s?.waiting_receipts ?? 0, down: p ? p.filter((x) => x.enabled && x.kind !== 'manual' && x.health === 'unhealthy').length : 0 }
}

export function useAlerts(me: Me | undefined): { alerts: ShellAlert[]; badges: Record<string, number> } {
  const { t } = useT()
  const s = usePolledSnapshot(me, EMPTY, collect)
  const alerts: ShellAlert[] = []
  if (s.waiting > 0) alerts.push({ id: 'receipts', tone: 'warn', icon: CreditCard, text: t('{n} receipts are waiting for your decision', { n: n(s.waiting) }), to: '/payments' })
  if (s.down > 0) alerts.push({ id: 'panels', tone: 'danger', icon: ServerCrash, text: t('{n} panels are not answering, so nothing is sold from them', { n: n(s.down) }), to: '/panels' })
  const badges: Record<string, number> = {}
  if (s.waiting > 0) badges['/payments'] = s.waiting
  if (s.down > 0) badges['/panels'] = s.down
  return { alerts, badges }
}
