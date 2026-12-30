// Connecting an uploader is done by the OWNER'S BROWSER, because the two bots
// never talk to each other:
//   1. ask the uploader who it is (its @username)         GET  /bots/<up>/api/me
//   2. the guardian makes a target and a key              POST /api/targets
//   3. the key is written to the uploader                 PUT  /bots/<up>/api/guardian
//   4. the guardian is told it arrived                    POST /api/targets/<id>/connected
// If 3 fails the target stays "not connected yet" and can be retried; the
// guardian never hands out tickets for a target whose key has not arrived.

import { ApiError, api, hub, type Pairing, type Target } from '../../api'

export class NotConnectedError extends Error {
  constructor(
    public target: Target,
    public cause: unknown,
  ) {
    super('not connected')
  }
}

/** The sentence (dictionary key) for why writing to the uploader failed. */
export function uploaderProblem(e: unknown): string {
  const err = e instanceof NotConnectedError ? e.cause : e
  if (err instanceof ApiError) {
    if (err.status === 404 || err.status === 405) return 'This uploader version cannot connect to a guardian yet. Update it first.'
    if (err.status === 403) return 'You do not have permission to change this uploader’s settings.'
    if (err.status === 400) return 'The uploader refused the key.'
    return err.message
  }
  return 'Could not reach the uploader'
}

export async function deliver(t: Target, p: Pairing): Promise<Target> {
  if (!t.uploader_instance) throw new Error('not an uploader')
  try {
    await hub.putGuardian(t.uploader_instance, { guardian_username: p.guardian_username, key_id: p.key_id, key: p.key, check_locks: p.check_locks })
  } catch (e) {
    throw new NotConnectedError(t, e)
  }
  return (await api.connected(t.id)).target
}

export async function connectUploader(instance: string, label: string, onStep?: (s: 'identify' | 'create' | 'send') => void): Promise<Target> {
  onStep?.('identify')
  const me = await hub.uploaderMe(instance)
  onStep?.('create')
  const { target, pairing } = await api.addUploader({ label, bot_username: me.bot_username, instance })
  onStep?.('send')
  return deliver(target, pairing)
}

export async function retryConnect(t: Target): Promise<Target> {
  const { target, pairing } = await api.pairing(t.id)
  return deliver(target, pairing)
}

export async function rotateKey(t: Target): Promise<Target> {
  const { target, pairing } = await api.rotate(t.id)
  return deliver(target, pairing)
}

/** Remove a target; the uploader is told too, best effort. Returns false when the uploader could not be told. */
export async function removeTarget(t: Target): Promise<boolean> {
  let told = true
  if (t.kind === 'uploader' && t.uploader_instance && t.connected) {
    try {
      await hub.deleteGuardian(t.uploader_instance, await guardianName())
    } catch {
      told = false
    }
  }
  await api.deleteTarget(t.id)
  return told
}

let cachedGuardian = ''
export async function guardianName(): Promise<string> {
  if (!cachedGuardian) cachedGuardian = (await api.me()).bot_username
  return cachedGuardian
}

// ── where membership is checked (SPEC section 7) ─────────────────────────
// One switch sets BOTH sides: the uploader first (check_locks), then this
// guardian. If the second write fails the first is put back; if that fails
// too the page shows the mismatch with a "fix" button, and every load of the
// page compares the two again.

export type Where = 'guardian' | 'uploader'

/** What the uploader must hold for a target: check_locks is true only when the uploader checks. */
export const wantCheckLocks = (w: Where) => w === 'uploader'

export type MembershipResult = { target: Target } | { mismatch: true; reason: unknown }

export async function setMembership(t: Target, to: Where, guardian: string): Promise<MembershipResult> {
  if (t.kind !== 'uploader' || !t.uploader_instance) throw new Error('not an uploader')
  const inst = t.uploader_instance
  const from = t.membership
  await hub.patchGuardian(inst, guardian, { check_locks: wantCheckLocks(to) }) // 1. the uploader; a failure changes nothing
  try {
    return { target: (await api.patchTarget(t.id, { membership: to })).target } // 2. this guardian
  } catch (e) {
    try {
      await hub.patchGuardian(inst, guardian, { check_locks: wantCheckLocks(from) }) // put the first back
    } catch {
      return { mismatch: true, reason: e }
    }
    throw e
  }
}

/** Compare a target with its uploader. 'unknown' when the uploader cannot be read. */
export async function checkAgreement(t: Target, guardian: string): Promise<'ok' | 'mismatch' | 'unknown'> {
  if (t.kind !== 'uploader' || !t.connected || !t.uploader_instance) return 'ok'
  try {
    const r = await hub.getGuardians(t.uploader_instance)
    const c = r.connections.find((x) => x.guardian_username === guardian)
    if (!c) return 'unknown'
    return c.check_locks === wantCheckLocks(t.membership) ? 'ok' : 'mismatch'
  } catch {
    return 'unknown'
  }
}

/** Make the uploader agree with this guardian (the guardian is the source of truth). */
export async function fixAgreement(t: Target, guardian: string): Promise<void> {
  if (!t.uploader_instance) throw new Error('not an uploader')
  await hub.patchGuardian(t.uploader_instance, guardian, { check_locks: wantCheckLocks(t.membership) })
}

