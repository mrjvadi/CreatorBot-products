import { BroadcastPage as Page } from '@kit/broadcast'
import { useMe } from '../../App'
import { sales } from '../../salesApi'
import { source } from './source'

const blocked = (statuses: string[]) => (statuses.includes('running') ? 'A message is being sent now. Pause or cancel it to start another.' : undefined)

export function BroadcastPage() {
  const me = useMe()
  return <Page source={source(sales)} canSend blocked={blocked} botUsername={me.bot_username} kinds={['text', 'copy', 'forward']} sendOptions />
}
