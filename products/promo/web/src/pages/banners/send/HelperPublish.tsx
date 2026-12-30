import { useState } from 'react'
import { Send } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Field, Notice } from '@kit/ui'
import { ApiError } from '../../../api'
import { helperApi, type HelperState, type Posted, type Standing } from '../../../helperApi'
import { AddHelper } from './AddHelper'
import { emojiNote, type Destination } from './emojiNote'
import { PressButton } from './PressButton'
import { usePress } from './usePress'

type Checked = { chat: number; standing?: Standing; error?: string }

/** What stops a post in this chat, or undefined. */
function blocker(s: Standing): string | undefined {
  if (!s.owner_admin) return 'You are not an admin of that chat'
  if (s.helpers.length === 0) return 'The helper is not in that chat. Add it, then check again.'
  if (!s.helpers.some((h) => h.can_post)) return 'The helper in that chat may not post. Give it the right to send messages, then check again.'
  return undefined
}

export function HelperPublish({ banner, state, hasEmoji, onAgain, onPosted }: { banner: number; state: HelperState; hasEmoji: boolean; onAgain: () => void; onPosted: () => void }) {
  const { t } = useT()
  const press = usePress()
  const [checked, setChecked] = useState<Checked>({ chat: 0 })
  const [posted, setPosted] = useState<Posted>()

  async function check(chat: number) {
    press.reset()
    setPosted(undefined)
    setChecked({ chat })
    if (!chat) return
    try {
      const standing = await helperApi.check(chat)
      setChecked((c) => (c.chat === chat ? { chat, standing } : c))
    } catch (e) {
      const error = e instanceof ApiError ? e.message : 'Something went wrong'
      setChecked((c) => (c.chat === chat ? { chat, error } : c))
    }
  }
  const again = () => {
    onAgain()
    void check(checked.chat)
  }
  const to: Destination = checked.standing?.type === 'channel' ? 'channel' : 'group'
  const poster = checked.standing?.helpers.find((h) => h.can_post)
  const stop = checked.standing && blocker(checked.standing)

  return (
    <div className="snd-body">
      <div className="snd-adds">
        <AddHelper to="channel" helper={state.helpers[0]} onAgain={again} />
        <AddHelper to="group" helper={state.group_helpers[0]} onAgain={again} />
      </div>
      {state.chats.length === 0 ? (
        <p className="hint">{t('No chat has a helper yet. Add one above, then check again.')}</p>
      ) : (
        <Field label={t('Post in')}>
          <select value={checked.chat} onChange={(e) => void check(Number(e.target.value))}>
            <option value={0}>{t('Choose a chat')}</option>
            {state.chats.map((c) => (
              <option key={c.chat_id} value={c.chat_id}>{c.title}</option>
            ))}
          </select>
        </Field>
      )}
      {checked.error && <Notice kind="error" retry={() => void check(checked.chat)}>{t(checked.error)}</Notice>}
      {stop && <Notice kind="warn" retry={again}>{t(stop)}</Notice>}
      {poster && !stop && hasEmoji && !posted && <p className="hint">{t(emojiNote(to, poster.capability))}</p>}
      {posted && (
        <Notice kind="ok">
          {t('Posted by @{name}', { name: posted.helper })}
          {posted.emoji === 'dropped' && ' · ' + t('Premium emoji show as plain emoji')}
          {posted.emoji === 'kept' && ' · ' + t('Premium emoji were kept')}
        </Notice>
      )}
      <PressButton
        press={press}
        icon={Send}
        label={t('Post it now')}
        disabled={!checked.standing || !!stop}
        onPress={() =>
          void press.run(async (request) => {
            setPosted(await helperApi.publish(banner, request, checked.chat))
            onPosted()
          })
        }
      />
    </div>
  )
}
