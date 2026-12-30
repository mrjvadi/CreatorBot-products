import { useState, type FormEvent } from 'react'
import { Download } from 'lucide-react'
import { useT } from '@kit/i18n'
import { describe } from '@kit/lib'
import { Field, Notice } from '@kit/ui'
import { intakeApi, type ImportJob, type ImportMode } from '../../api/intake'

const MODES: { id: ImportMode; label: string }[] = [
  { id: 'each', label: 'One code per post' },
  { id: 'one', label: 'All in one code' },
]

export function ImportForm({ onStarted }: { onStarted: (job: ImportJob) => void }) {
  const { t } = useT()
  const [first, setFirst] = useState('')
  const [last, setLast] = useState('')
  const [mode, setMode] = useState<ImportMode>('each')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const ready = first.trim() !== '' && last.trim() !== ''

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      onStarted(await intakeApi.start(first.trim(), last.trim(), mode))
    } catch (err) {
      setError(describe(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="card" onSubmit={submit}>
      <h2>
        <Download /> {t('Import from a channel')}
      </h2>
      <p className="lead">{t('Paste the links of the first and the last post. The bot and you must both be admins of that channel. At most 200 messages at a time.')}</p>
      <Field label={t('First post link')}>
        <input className="ltr" type="url" placeholder="https://t.me/channel/12" value={first} onChange={(e) => setFirst(e.target.value)} />
      </Field>
      <Field label={t('Last post link')}>
        <input className="ltr" type="url" placeholder="https://t.me/channel/40" value={last} onChange={(e) => setLast(e.target.value)} />
      </Field>
      <div className="field">
        <span className="field-label" id="in-mode">{t('How to make the codes')}</span>
        <div className="seg in-seg" role="group" aria-labelledby="in-mode">
          {MODES.map((m) => (
            <button key={m.id} type="button" aria-pressed={mode === m.id} onClick={() => setMode(m.id)}>
              {t(m.label)}
            </button>
          ))}
        </div>
        <span className="hint">{t('An album is one post and stays together.')}</span>
      </div>
      {error && <Notice kind="error">{t(error)}</Notice>}
      <button type="submit" className="in-submit" disabled={busy || !ready}>
        <Download /> {busy ? t('Starting…') : t('Start import')}
      </button>
    </form>
  )
}
