import { Lock } from 'lucide-react'
import { LocksPage } from '@kit/forcejoin'
import { call } from '../../api'
import type { PageRoute } from '../../routes'

const route: PageRoute = { path: '/locks', perm: 'settings', nav: { label: 'Locks', icon: Lock, order: 55, phone: false, group: 'system' }, element: () => <LocksPage call={call} /> }
export default route
