import { Lock } from 'lucide-react'
import { LocksPage } from '@kit/forcejoin'
import { call } from '../../api'
import type { PageRoute } from '../../routes'

const route: PageRoute = { path: '/locks', perm: 'locks', nav: { label: 'Locks', icon: Lock, order: 40, phone: true }, element: () => <LocksPage call={call} /> }
export default route
