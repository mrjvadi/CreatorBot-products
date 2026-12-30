import { useState } from 'react'
import { Loader2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import { fromLocalInput, n, toLocalInput, useLoad } from '@kit/lib'
import { DateTimeField, Field, Notice, PageHead, Skeleton, Switch, useToast } from '@kit/ui'
import { useSubmit } from '../../components/bits'
import { ops, type Announcement } from '../../opsApi'

const MAX = 200

export function AnnouncementPage() {
  const { t } = useT()
  const [a, reload] = useLoad(() => ops.announcement(), [])
  return (
    <div className="page-stack">
      <PageHead title={t('Announcement')} sub={t('Shown in the bot’s main menu and on the subscription page.')} />
      {a.state === 'loading' && <Skeleton rows={4} />}
      {a.state === 'error' && <Notice kind="error" retry={reload}>{t(a.error)}</Notice>}
      {a.state === 'ok' && <Form start={a.data} />}
    </div>
  )
}

function Form({ start }: { start: Announcement }) {
  const { t } = useT()
  const toast = useToast()
  const f = useSubmit()
  const [on, setOn] = useState(start.on)
  const [text, setText] = useState(start.text)
  const [until, setUntil] = useState(toLocalInput(start.until))
  const submit = () => f.run(async () => {
    await ops.saveAnnouncement({ on, text, until: fromLocalInput(until) })
    toast('ok', t('Saved'))
  })
  return (
    <form className="card" onSubmit={(e) => { e.preventDefault(); void submit() }}>
      <Switch label={t('Show the announcement')} checked={on} onChange={setOn} />
      <Field label={t('Text')} hint={t('{n} of {max} characters', { n: n([...text].length), max: n(MAX) })}>
        <textarea rows={3} maxLength={MAX} value={text} onChange={(e) => setText(e.target.value)} {...f.bad('text')} />
      </Field>
      <DateTimeField label={t('Show until')} value={until} onChange={setUntil} emptyText={t('Until switched off')} />
      {on && text.trim() && <Notice kind="info"><span className="ann-preview" dir="auto">{text.trim()}</span></Notice>}
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
      <button type="submit" disabled={f.busy}>{f.busy && <Loader2 className="spin" />} {t('Save')}</button>
    </form>
  )
}
