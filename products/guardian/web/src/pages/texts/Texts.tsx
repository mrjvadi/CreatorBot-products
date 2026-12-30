import { BotTexts } from '@kit/bottext'
import { call } from '../../api'

// Every message and button a person reads from the bot, with a demo of them.
export function TextsPage() {
  return <BotTexts call={call} />
}
