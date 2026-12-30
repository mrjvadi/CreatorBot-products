import type { PageRoute } from '../../routes'
import { WalletPage } from './Wallet'

// /wallet/<telegram id>: one user's account. Reached from the members list.
const route: PageRoute = {
  match: /^\/wallet\/(\d+)$/,
  perm: 'users',
  element: ([id]) => <WalletPage key={id} user={Number(id)} />,
}

export default route
