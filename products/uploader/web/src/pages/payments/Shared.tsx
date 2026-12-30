// The shared payment pages (@kit/payments), given what this bot's admin may do.
import { DepositsPage, MethodsPage, type PayPerms } from '@kit/payments'
import { useMe } from '../../App'
import { call } from '../../api/core'

export function usePayPerms(): PayPerms {
  const p = useMe().perms
  return { view: !!(p.users || p.settings), review: !!p.users, manage: !!p.settings }
}

export function MethodsRoute({ kind }: { kind?: string }) {
  return <MethodsPage call={call} perms={usePayPerms()} kind={kind} />
}

export function DepositsRoute() {
  return <DepositsPage call={call} perms={usePayPerms()} />
}
