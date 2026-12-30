import type { SlotContribution } from '../../../slots'
import { LinksCard } from '../LinksCard'
import type { CodeSlotContext } from '../slots'

const c: SlotContribution<CodeSlotContext> = {
  slot: 'cards',
  section: 'general',
  order: 10,
  render: (ctx) => <LinksCard code={ctx.code} canEdit={ctx.canEdit} onChanged={ctx.onChanged} />,
}
export default c
