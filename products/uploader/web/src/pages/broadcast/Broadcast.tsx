import { BroadcastPage as Page, type Source } from '@kit/broadcast'
import { broadcasts } from '../../api/broadcast'
import { useMe } from '../../App'
import { CodePicker } from './CodePicker'
import './broadcast.css'

const source: Source = {
  list: async () => ({ posts: await broadcasts.list() }),
  send: (d) => {
    const options = { auto_delete_minutes: d.autoDelete, pin: d.pin, button_title: d.buttonTitle, button_url: d.buttonURL }
    if (d.kind === 'code') return broadcasts.sendCode(d.code, options)
    if (d.kind === 'text') return broadcasts.sendText(d.text, d.parseHTML, options)
    return broadcasts.draft(d.kind, options)
  },
  cancel: broadcasts.cancel,
  pause: broadcasts.pause,
  resume: broadcasts.resume,
  confirm: broadcasts.confirm,
  deleteMessages: broadcasts.deleteMessages,
}

export function BroadcastPage() {
  const me = useMe()
  return (
    <Page
      source={source}
      canSend={me.perms.broadcast}
      botUsername={me.bot_username}
      sub="To everyone who has talked to the bot and not blocked or been banned. Sent in the background at Telegram’s allowed rate."
      kinds={['text', 'copy', 'forward', 'code']}
      sendOptions
      codePicker={(value, pick) => <CodePicker value={value} onPick={pick} />}
    />
  )
}
