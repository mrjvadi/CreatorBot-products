import type { Code } from '../../api'
import { makeSlot, type SlotContribution } from '../../slots'

// Slots on the code editor (pages/codes/Code.tsx). Names:
//   'cards'    a card in one section of the editor; say which with
//              `section`: 'general' | 'files' | 'delivery' | 'access'
//              (default 'general'). Render a <section className="card">;
//              it is disabled together with the form when the admin may not
//              edit. A card that applies at once shows the "Applies at once"
//              tag (<InstantTag />); a card with fields registers them with
//              useSavable() (./savebar) so the page's save bar saves them.
//   'actions'  in the page header
//   'after'    below the form and its buttons (read-only blocks, stats)
// Add a file in pages/codes/slots/ to contribute; see src/slots.tsx.

export type CodeSlotContext = {
  code: Code
  canEdit: boolean
  /** Replace the code the page shows, e.g. with the reply of your own PUT. */
  onChanged: (c: Code) => void
}

export type CodeSlotContribution = SlotContribution<CodeSlotContext>

export const CodeSlot = makeSlot<CodeSlotContext>(
  import.meta.glob<CodeSlotContribution | CodeSlotContribution[]>('./slots/*.tsx', { eager: true, import: 'default' }),
)
