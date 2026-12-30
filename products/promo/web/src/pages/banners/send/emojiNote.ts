// What to say, per destination, about premium emoji. A channel drops them
// without an error, so it is never promised there.
import type { Capability } from '../../../helperApi'

export type Destination = 'channel' | 'group' | 'private'

export function emojiNote(to: Destination, capability: Capability | undefined): string {
  if (to === 'channel' || capability === 'no') return 'Premium emoji will show as plain emoji'
  if (capability === 'yes') return 'Premium emoji were kept at the last check'
  return 'Not known yet whether premium emoji are kept'
}
