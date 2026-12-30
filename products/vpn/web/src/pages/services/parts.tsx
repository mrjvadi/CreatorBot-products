// Small pieces the services pages share.
import { useState } from 'react'
import { describe } from '@kit/lib'
import type { Action, ActionResult } from '../../api'

/** A green dot with its words: colour is never the only signal. */
export function Dot({ on, label }: { on: boolean; label: string }) {
  return <span className={'live-dot' + (on ? ' on' : '')}><i aria-hidden />{label}</span>
}

/** A request key made once per dialog opening: a retry of the same submit repeats it, a new opening does not. */
export function useActionKey(open: boolean): string {
  const [state, setState] = useState({ open: false, key: '' })
  if (open !== state.open) setState({ open, key: open ? makeKey() : '' })
  return state.key
}

export function makeKey(): string {
  return (globalThis.crypto?.randomUUID?.() ?? `k${Date.now()}${Math.random().toString(36).slice(2)}`).replaceAll('-', '').slice(0, 32)
}

export const KEYED: Action['type'][] = ['add_gb', 'reduce_gb', 'add_days', 'renew']

/** The Persian sentence of a failed action; the server already wrote it. */
export function resultLine(r: ActionResult, t: (k: string) => string): string {
  return r.message || t(r.ok ? 'Done' : 'Failed')
}

export { describe }
