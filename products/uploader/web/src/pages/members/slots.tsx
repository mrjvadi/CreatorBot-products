import type { Member } from '../../api'
import { makeSlot, type SlotContribution } from '../../slots'

// Slots on the members page. 'actions' renders next to a member's own buttons.
// Add a file in pages/members/slots/ to contribute; see src/slots.tsx.
export type MembersSlotContext = { member: Member; canModerate: boolean }
export type MembersSlotContribution = SlotContribution<MembersSlotContext>

export const MembersSlot = makeSlot<MembersSlotContext>(
  import.meta.glob<MembersSlotContribution | MembersSlotContribution[]>('./slots/*.tsx', { eager: true, import: 'default' }),
)
