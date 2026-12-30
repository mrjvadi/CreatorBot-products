import { useEffect, useState } from 'react'
import { useT } from '@kit/i18n'
import { Chip, CopyButton, Field, Notice, Switch } from '@kit/ui'
import { useMe } from '../../App'
import { useSubmit } from '../../components/bits'
import { HelpTip } from '../../components/HelpTip'
import { Modal } from '../../components/Modal'
import type { Perms } from '../../api'
import { ops } from '../../opsApi'
import { scopeLabel } from './Tokens'

const DAYS = [30, 90, 365, 0]

/** Makes a token and shows its secret, the only time it can be seen. */
export function NewTokenDialog({ open, scopes, onClose }: { open: boolean; scopes: string[]; onClose: () => void }) {
  const { t } = useT()
  const me = useMe()
  const f = useSubmit()
  const [name, setName] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [readOnly, setReadOnly] = useState(true)
  const [days, setDays] = useState(90)
  const [secret, setSecret] = useState('')
  useEffect(() => {
    if (!open) return
    f.clear()
    setName(''); setPicked([]); setReadOnly(true); setDays(90); setSecret('')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])
  const mine = scopes.filter((s) => me.owner || me.perms[s as keyof Perms])
  const submit = () => f.run(async () => setSecret((await ops.createToken({ name: name.trim(), perms: picked, read_only: readOnly, days })).secret))
  if (secret)
    return (
      <Modal open={open} title={t('Copy the token now')} onClose={onClose}>
        <Notice kind="warn">{t('It is shown only this once. Keep it like a password.')}</Notice>
        <code className="code-line">{secret}</code>
        <CopyButton text={secret} label={t('Copy')} />
      </Modal>
    )
  return (
    <Modal open={open} title={t('New token')} submitLabel={t('Create')} busy={f.busy} disabled={!name.trim() || picked.length === 0} onSubmit={() => void submit()} onClose={onClose}>
      <Field label={t('Name')} hint={t('What uses it, e.g. «my website».')}>
        <input value={name} maxLength={64} required onChange={(e) => setName(e.target.value)} {...f.bad('name')} />
      </Field>
      <span className="field-label">{t('Access')}</span>
      <div className="chips" role="group" aria-label={t('Access')}>
        {mine.map((s) => <Chip key={s} pressed={picked.includes(s)} onClick={() => setPicked((p) => (p.includes(s) ? p.filter((x) => x !== s) : [...p, s]))}>{t(scopeLabel(s))}</Chip>)}
      </div>
      <Switch label={t('View only')} hint={t('It reads and never changes anything.')} checked={readOnly} onChange={setReadOnly} />
      <Field label={t('Valid for')}>
        <select value={days} onChange={(e) => setDays(Number(e.target.value))}>
          {DAYS.map((d) => <option key={d} value={d}>{d === 0 ? t('No expiry') : t('{n} days', { n: d.toLocaleString(t('en-US')) })}</option>)}
        </select>
      </Field>
      <HelpTip id="tokenScope" />
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
    </Modal>
  )
}
