import { AdminsPage as Admins, type AdminsSource, type PermDef } from '@kit/admins'
import { api, type Perms } from '../../api'
import { useMe } from '../../App'

const PERMS: PermDef<Perms>[] = [
  { key: 'targets', label: 'Bots and links', hint: 'Connect bots, make and change links' },
  { key: 'locks', label: 'Locks', hint: 'Channels people must join' },
  { key: 'texts', label: 'Texts and settings', hint: 'Messages, buttons and checks' },
  { key: 'users', label: 'Users', hint: 'Ban and unban' },
  { key: 'admins', label: 'Admins', hint: 'Add and remove admins' },
  { key: 'stats', label: 'Numbers', hint: 'Dashboard and status' },
]
const START: Perms = { targets: true, locks: false, texts: false, users: false, admins: false, stats: true }

const source: AdminsSource<Perms> = {
  list: () => api.admins(),
  add: (id, perms) => api.saveAdmin(id, perms).then((r) => r.admin),
  save: (id, perms) => api.saveAdmin(id, perms as Perms).then((r) => r.admin),
  remove: (id) => api.removeAdmin(id),
}

export function AdminsPage() {
  const me = useMe()
  return <Admins me={me} source={source} perms={PERMS} start={START} mode="draft" newHint="The Telegram number, not a username. A new admin starts with bots, links and numbers only." />
}
