// The alert centre's rows, built only from endpoints the panel already uses:
// stats (waiting uploads), status (bot signal, dependencies), the storage
// channel and the lock library. Refreshes every two minutes; a failed read just
// leaves that source out.
import { AlertTriangle, DatabaseBackup, FileUp, Lock, ServerCrash, Unplug } from 'lucide-react'
import { insights, type Me } from './api'
import { backupApi } from './api/backup'
import { locksApi } from './api/locks'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { usePolledSnapshot } from '@kit/alerts'
import type { ShellAlert } from '@kit/shell'

const EMPTY = { pending: 0, down: false, paused: false, badDeps: [] as string[], storageOff: false, noCopy: 0, offLocks: 0 }

const collect = async (me: Me) => {
  const next = { pending: 0, down: false, paused: false, badDeps: [] as string[], storageOff: false, noCopy: 0, offLocks: 0 }
  await Promise.allSettled([
    me.perms.codes ? insights.stats().then((s) => void (next.pending = s.pending_uploads)) : Promise.resolve(),
    me.perms.stats || me.owner
      ? insights.status().then((s) => {
          next.down = !s.bot.signal
          next.paused = s.paused
          next.badDeps = s.deps.filter((d) => !d.ok).map((d) => d.name)
        })
      : Promise.resolve(),
    me.owner
      ? backupApi.storage().then((s) => {
          next.storageOff = s.chat === 0
          next.noCopy = s.chat === 0 ? 0 : s.stats.without_copy + s.stats.missing_copy
        })
      : Promise.resolve(),
    me.perms.settings || me.owner ? locksApi.list().then((l) => void (next.offLocks = l.locks.filter((x) => !x.active && x.off_reason === 'cap').length)) : Promise.resolve(),
  ])
  return next
}

export function useAlerts(me: Me | undefined): { alerts: ShellAlert[]; badges: Record<string, number> } {
  const { t } = useT()
  const raw = usePolledSnapshot(me, EMPTY, collect)
  const alerts: ShellAlert[] = []
  if (raw.down) alerts.push({ id: 'down', tone: 'danger', icon: Unplug, text: t('The bot is not responding'), sub: t('No signal from the running bot.'), to: '/status' })
  if (raw.badDeps.length) alerts.push({ id: 'deps', tone: 'danger', icon: ServerCrash, text: t('A service the bot depends on is failing'), sub: raw.badDeps.join(' · '), to: '/status' })
  if (raw.paused) alerts.push({ id: 'paused', tone: 'warn', icon: AlertTriangle, text: t('The bot is paused'), to: '/status' })
  if (raw.storageOff) alerts.push({ id: 'storage', tone: 'warn', icon: DatabaseBackup, text: t('The storage channel is off'), sub: t('Files exist only under this bot token.'), to: '/backup' })
  if (raw.noCopy > 0) alerts.push({ id: 'copies', tone: 'warn', icon: DatabaseBackup, text: t('{n} files have no usable copy in the storage channel', { n: n(raw.noCopy) }), to: '/backup' })
  if (raw.offLocks > 0) alerts.push({ id: 'locks', tone: 'warn', icon: Lock, text: t('{n} locks stopped at their member cap', { n: n(raw.offLocks) }), to: '/locks' })
  if (raw.pending > 0) alerts.push({ id: 'uploads', tone: 'info', icon: FileUp, text: t('{n} user uploads wait for your approval', { n: n(raw.pending) }), to: '/uploads' })
  return { alerts, badges: { '/uploads': raw.pending } }
}
