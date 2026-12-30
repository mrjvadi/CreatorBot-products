import { BotTexts } from '@kit/bottext'
import { call } from '../../api'

// Every message and button a customer sees, edited in one place.
export function TextsPage() {
  return <BotTexts call={call} />
}
