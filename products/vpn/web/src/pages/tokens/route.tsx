import { KeyRound } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { TokensPage } from './Tokens'

const route: PageRoute = {
  path: '/tokens',
  perm: 'admins',
  nav: { label: 'API tokens', icon: KeyRound, order: 91, phone: false, group: 'system', hint: 'Connect your own site or script' },
  element: () => <TokensPage />,
}
export default route
