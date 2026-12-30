import type { CodeSlotContribution } from '../slots'
import { DeliveryCard } from '../DeliveryCard'

// Lane B: the "Delivery" card on a code (protect, total cap, per-file caption
// position and cover, preview). Mounted by the code page's 'cards' slot.
const c: CodeSlotContribution = {
  slot: 'cards',
  section: 'delivery',
  order: 20,
  render: ({ code, canEdit }) => <DeliveryCard key={code.slug} slug={code.slug} canEdit={canEdit} />,
}

export default c
