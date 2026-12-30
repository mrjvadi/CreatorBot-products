import { Lock } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { JoinPage } from './Join'

const route: PageRoute = { path: '/join', nav: { label: 'Forced join', icon: Lock, order: 30, phone: true }, element: () => <JoinPage /> }
export default route
