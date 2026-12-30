import { AdminsPage as Admins, type AdminsSource, type PermDef } from '@kit/admins'
import { api, type Perms } from '../../api'
import { useMe } from '../../App'
import { digitsOnly, showDigits } from '../../lib/digits'

const PERMS: PermDef<Perms>[] = [
  { key: 'ads', label: 'Buttons', hint: 'Make, change, pause and end buttons' },
  { key: 'banners', label: 'Banners in channels', hint: 'Banners, campaigns, templates and the day plan' },
  { key: 'channels', label: 'Channels', hint: 'Channels, their tags and the buttons under their posts' },
  { key: 'bots', label: 'Bots and tags', hint: 'Connect bots and put tags on them' },
  { key: 'stats', label: 'Statistics', hint: 'The dashboard and the numbers' },
  { key: 'admins', label: 'Admins', hint: 'Add, change and remove other admins' },
  { key: 'settings', label: 'Settings', hint: 'How many buttons a bot shows' },
]

// A new admin starts with the one thing that cannot do harm.
const START: Perms = { ads: false, banners: false, channels: false, bots: false, stats: true, admins: false, settings: false }

const source: AdminsSource<Perms> = {
  list: () => api.admins(),
  add: (id, perms) => api.addAdmin(id, perms).then((r) => r.admin),
  save: (id, perms) => api.patchAdmin(id, perms).then((r) => r.admin),
  remove: (id) => api.removeAdmin(id),
}

const ids = { show: showDigits, parse: digitsOnly }

export function AdminsPage() {
  const me = useMe()
  return <Admins me={me} source={source} perms={PERMS} start={START} ids={ids} newHint="The Telegram number, not a username. A new admin starts with the numbers only; you give the rest below." />
}
