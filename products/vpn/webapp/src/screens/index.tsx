import type { Screen as ScreenType } from '@kit/miniapp/router'
import { PageMotion } from '@kit/components/motion'
import { Buy } from './Buy'
import { ConnectScreen } from './Connect'
import { Custom } from './Custom'
import { Extend } from './Extend'
import { Home } from './Home'
import { OrderScreen } from './Order'
import { Orders } from './Orders'
import { ServiceScreen } from './Service'
import { Services } from './Services'
import { Topup } from './Topup'
import { WalletScreen } from './Wallet'

export function Screen({ name, params }: ScreenType) {
  const id = params.id ?? ''
  return <PageMotion route={name + ':' + id}>{screen(name, id, params)}</PageMotion>
}

function screen(name: string, id: string, params: ScreenType['params']) {
  switch (name) {
    case 'services': return <Services />
    case 'service': return <ServiceScreen id={id} />
    case 'connect': return <ConnectScreen id={id} />
    case 'extend': return <Extend id={id} kind={params.kind === 'days' || params.kind === 'move' ? params.kind : 'volume'} />
    case 'buy': return <Buy />
    case 'custom': return <Custom location={Number(params.location)} />
    case 'order': return <OrderScreen id={id} />
    case 'wallet': return <WalletScreen />
    case 'topup': return <Topup />
    case 'orders': return <Orders />
    default: return <Home />
  }
}
