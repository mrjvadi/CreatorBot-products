import { BotTexts } from '@kit/bottext'
import { call } from '../../api'

// Every message a person receives from the bot, with a demo of them.
export function TextsPage() {
  return <BotTexts call={call} />
}
