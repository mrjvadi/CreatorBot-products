import { useState } from 'react'
import { Loader2 } from 'lucide-react'
import { bannerApi, type Chat } from '../../bannerApi'
import { useRun } from '../../hooks/useRun'
import { useT } from '@kit/i18n'
import { Notice, Switch } from '@kit/ui'
import { ButtonRowsEditor } from '../../components/ButtonRowsEditor'
import { PostPreview } from '../../components/PostPreview'
import { cleanRows, rowsProblem } from '../../lib/buttonRows'

type Props = { chat: Chat; onSaved: (c: Chat) => void }

/** The link buttons the bot adds under every post of the channel that has none. */
export function PostButtonsEditor({ chat, onSaved }: Props) {
  const { t } = useT()
  const [enabled, setEnabled] = useState(chat.post_buttons.enabled)
  const [rows, setRows] = useState(chat.post_buttons.rows)
  const save = useRun()
  const problem = rowsProblem(rows)
  const changed = enabled !== chat.post_buttons.enabled || JSON.stringify(cleanRows(rows)) !== JSON.stringify(chat.post_buttons.rows)
  const submit = () => void save.run('save', async () => onSaved(await bannerApi.setPostButtons(chat.chat_id, { enabled, rows: cleanRows(rows) })))

  return (
    <div className="post-buttons">
      <Switch checked={enabled} disabled={save.busy !== null} label={t('Put buttons under the posts')} hint={t('The bot adds them to every new post that has no buttons of its own.')} onChange={setEnabled} />
      {!chat.ok && <Notice kind="info">{t('Until the bot holds every right here, the buttons are not added.')}</Notice>}
      <div className="split">
        <div>
          <ButtonRowsEditor rows={rows} onChange={setRows} disabled={save.busy !== null} />
          {problem && <p className="field-error" role="alert">{t(problem)}</p>}
        </div>
        <PostPreview rows={rows} channel={chat.title} label={t('How the post looks with the buttons')} />
      </div>
      {save.error && <Notice kind="error">{t(save.error)}</Notice>}
      <div className="btn-row">
        <button type="button" disabled={save.busy !== null || !changed || problem !== undefined} onClick={submit}>
          {save.busy && <Loader2 className="spin" />} {t('Save')}
        </button>
        <span className="muted small">{t('It applies to posts made after you save.')}</span>
      </div>
    </div>
  )
}
