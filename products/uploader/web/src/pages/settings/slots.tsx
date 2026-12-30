import type { Settings } from '../../api'
import { makeSlot, type SlotContribution } from '../../slots'

// Slots on the settings page (pages/settings/Settings.tsx). Names:
//   'cards'  inside the grid, after the two built-in cards
//   'after'  below the grid, above the backup card
// Add a file in pages/settings/slots/ to contribute; see src/slots.tsx.

export type SettingsSlotContext = {
  settings: Settings
  canEdit: boolean
}

export type SettingsSlotContribution = SlotContribution<SettingsSlotContext>

export const SettingsSlot = makeSlot<SettingsSlotContext>(
  import.meta.glob<SettingsSlotContribution | SettingsSlotContribution[]>('./slots/*.tsx', { eager: true, import: 'default' }),
)
