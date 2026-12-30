import { useState } from 'react'
import { Download, Loader2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import { useLoad, when } from '@kit/lib'
import { Field, Notice, PageHead, Skeleton, useToast } from '@kit/ui'
import { useMe } from '../../App'
import { useSubmit } from '../../components/bits'
import { HelpTip } from '../../components/HelpTip'
import { ops, type Backup } from '../../opsApi'

const HOURS = [0, 1, 6, 12, 24, 72, 168]
const FAILED: Record<string, string> = {
  interrupted: 'The last automatic backup did not finish (the bot stopped while making it). It will be tried again later.',
  stopped: 'Automatic backups stopped the bot three times and are paused. Press «Save» to try again.',
  build: 'The last automatic backup could not be made. It will be tried again.',
  too_big: 'The backup is larger than 16 MB and was not made. Contact support.',
  send: 'The last automatic backup was not sent. Make sure you have started your bot; it will be tried again.',
}

function save(name: string, blob: Blob) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function BackupPage() {
  const { t } = useT()
  const me = useMe()
  const [b, reload, set] = useLoad(() => (me.owner ? ops.backup() : Promise.resolve(null)), [me.owner])
  const dl = useSubmit()
  if (!me.owner)
    return (
      <div className="page-stack">
        <PageHead title={t('Backup')} />
        <Notice kind="info">{t('Only the owner of the bot can take backups.')}</Notice>
      </div>
    )
  const data = b.state === 'ok' ? b.data : null
  return (
    <div className="page-stack">
      <PageHead title={t('Backup')}>
        <button type="button" disabled={dl.busy || !data?.has_passphrase} onClick={() => void dl.run(async () => { const f = await ops.downloadBackup(); save(f.name, f.blob) })}>
          {dl.busy ? <Loader2 className="spin" /> : <Download aria-hidden />} {t('Download now')}
        </button>
      </PageHead>
      {dl.error && <Notice kind="error">{t(dl.error)}</Notice>}
      {b.state === 'loading' && <Skeleton rows={4} />}
      {b.state === 'error' && <Notice kind="error" retry={reload}>{t(b.error)}</Notice>}
      {data && (
        <>
          {!data.has_passphrase && <Notice kind="info">{t('Set a passphrase first; every backup is encrypted with it.')}</Notice>}
          {data.last_error && <Notice kind="error">{t(FAILED[data.last_error] ?? 'Something went wrong')}</Notice>}
          <BackupForm data={data} onSaved={set} />
        </>
      )}
      <section className="card">
        <div className="card-head"><h2>{t('What is not in the file')}</h2></div>
        <p>{t('Panel addresses, passwords and tokens, customers’ subscription links, ready-made configs, API tokens and the passphrase itself are left out. The receipt photos stay in Telegram.')}</p>
        <p className="muted">{t('There is no automatic restore. The file is for your records and for support.')}</p>
      </section>
    </div>
  )
}

function BackupForm({ data, onSaved }: { data: Backup; onSaved: (b: Backup) => void }) {
  const { t } = useT()
  const toast = useToast()
  const f = useSubmit()
  const [hours, setHours] = useState(data.every_hours)
  const [pass, setPass] = useState('')
  const options = HOURS.includes(data.every_hours) ? HOURS : [...HOURS, data.every_hours]
  const submit = () => f.run(async () => {
    onSaved(await ops.saveBackup(hours, pass))
    setPass('')
    toast('ok', t('Saved'))
  })
  return (
    <form className="card" onSubmit={(e) => { e.preventDefault(); void submit() }}>
      <div className="card-head">
        <div>
          <h2>{t('Automatic backup')}</h2>
          <p className="lead">{t('Sent to your own chat with the bot.')} {data.last_sent_at ? t('Last sent {v}', { v: when(data.last_sent_at) }) : t('Not sent yet.')}</p>
        </div>
      </div>
      <div className="two-fields">
        <Field label={t('How often')}>
          <select value={hours} onChange={(e) => setHours(Number(e.target.value))} {...f.bad('every_hours')}>
            {options.map((h) => <option key={h} value={h}>{h === 0 ? t('Off') : t('Every {n} hours', { n: h.toLocaleString(t('en-US')) })}</option>)}
          </select>
        </Field>
        <Field label={data.has_passphrase ? t('New passphrase') : t('Passphrase')} hint={data.has_passphrase ? t('Leave empty to keep it.') : t('At least 10 characters.')}>
          <input type="password" className="ltr" autoComplete="new-password" minLength={10} maxLength={128} value={pass} onChange={(e) => setPass(e.target.value)} {...f.bad('passphrase')} />
        </Field>
      </div>
      <HelpTip id="passphrase" />
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
      <button type="submit" disabled={f.busy || (hours === data.every_hours && !pass && data.last_error !== 'stopped')}>{f.busy && <Loader2 className="spin" />} {t('Save')}</button>
    </form>
  )
}
