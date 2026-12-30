import { AdminsPage as Admins, type AdminsSource, type PermDef } from '@kit/admins'
import { api, type Perms } from '../../api'
import { useMe } from '../../App'

const PERMS: PermDef<Perms>[] = [
  { key: 'channels', label: 'Channels', hint: 'Change a channel’s rules and check it again' },
  { key: 'bots', label: 'Connected bots', hint: 'See and manage the bots that use this one' },
  { key: 'stats', label: 'Statistics', hint: 'The dashboard and the numbers' },
  { key: 'admins', label: 'Admins', hint: 'Add, change and remove other admins' },
  { key: 'settings', label: 'Settings', hint: 'The bot’s switches and pairing' },
]

// A new admin starts with the one thing that cannot do harm.
const START: Perms = { channels: false, bots: false, stats: true, admins: false, settings: false }

const source: AdminsSource<Perms> = {
  list: () => api.admins(),
  add: (id, perms) => api.addAdmin(id, perms).then((r) => r.admin),
  save: (id, perms) => api.patchAdmin(id, perms).then((r) => r.admin),
  remove: (id) => api.removeAdmin(id),
}

export function AdminsPage() {
  const me = useMe()
  return <Admins me={me} source={source} perms={PERMS} start={START} newHint="The Telegram number, not a username. A new admin starts with the numbers only; you give the rest below." />
}
