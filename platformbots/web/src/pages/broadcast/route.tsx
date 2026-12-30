import { Megaphone } from 'lucide-react'
import { BroadcastPage } from '@kit/broadcast'
import { broadcasts } from '../../api'
import type { PageRoute } from '../../routes'

const route: PageRoute = {
  path: '/broadcast',
  nav: { label: 'Broadcast message', icon: Megaphone, order: 25, phone: true },
  element: () => <BroadcastPage source={broadcasts} canSend sub="The bot itself sends. Try each message on yourself first; a test waits while another message is being sent." />,
}
export default route
