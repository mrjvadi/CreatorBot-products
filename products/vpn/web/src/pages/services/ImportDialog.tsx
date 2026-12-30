import { useRef, useState } from 'react'
import { FileUp } from 'lucide-react'
import { api, type ImportResult } from '../../api'
import { useT } from '@kit/i18n'
import { describe, n, when } from '@kit/lib'
import { Notice } from '@kit/ui'
import { Modal } from '../../components/Modal'

const SAMPLE = 'username,telegram_id,panel_id,volume_gb,expires_at,note\nold_user_1,123456789,1,20,2027-01-31,from my old shop\n'
const MAX_BYTES = 480 * 1024

// What each preview row will do, or why it is refused.
const ROW: Record<string, { label: string; tone: string }> = {
  create: { label: 'Will be created', tone: 'ok' },
  adopt: { label: 'Already on the panel: taken over', tone: 'info' },
  bad_username: { label: 'Bad account name', tone: 'off' },
  bad_user: { label: 'Bad Telegram number', tone: 'off' },
  bad_panel: { label: 'Unknown panel', tone: 'off' },
  bad_volume: { label: 'Bad volume', tone: 'off' },
  bad_date: { label: 'Bad date', tone: 'off' },
  bad_note: { label: 'Note too long', tone: 'off' },
  duplicate_in_file: { label: 'Twice in the file', tone: 'warn' },
  already_managed: { label: 'Already in the bot', tone: 'warn' },
  panel_unavailable: { label: 'Panel not answering', tone: 'warn' },
  rejected: { label: 'The panel refused it', tone: 'off' },
}

/** Import accounts from a CSV or JSON file: preview first, then apply. Nothing is written before «Apply». */
export function ImportDialog({ open, onClose, onDone }: { open: boolean; onClose: () => void; onDone: () => void }) {
  const { t } = useT()
  const [text, setText] = useState('')
  const [fileError, setFileError] = useState('')
  const [res, setRes] = useState<ImportResult | null>(null)
  const [checked, setChecked] = useState('') // the text the preview belongs to
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const file = useRef<HTMLInputElement>(null)
  const format = text.trimStart().startsWith('[') ? 'json' : 'csv'
  const applied = res?.applied !== undefined

  function reset() { setText(''); setRes(null); setChecked(''); setError(''); setFileError('') }
  function close() { if (applied) onDone(); reset(); onClose() }
  async function pick(f: File | undefined) {
    if (!f) return
    setFileError(''); setRes(null)
    if (f.size > MAX_BYTES) { setFileError(t('The file is too large (500 KB at most).')); return }
    setText(await f.text())
  }
  async function send(apply: boolean) {
    setBusy(true); setError('')
    try {
      const r = await api.importServices(format, text, apply)
      setRes(r); setChecked(text)
    } catch (e) { setError(describe(e)) } finally { setBusy(false) }
  }
  const fresh = res !== null && checked === text
  const canApply = fresh && !applied && (res.summary.create + res.summary.adopt) > 0

  return (
    <Modal open={open} wide title={t('Import accounts')} onClose={close}
      submitLabel={applied ? undefined : canApply ? t('Apply: {n} accounts', { n: n(res.summary.create + res.summary.adopt) }) : t('Preview')}
      busy={busy} disabled={text.trim() === ''} onSubmit={() => void send(canApply)}>
      {applied ? (
        <Notice kind={res.failed ? 'warn' : 'ok'}>{t('{a} accounts imported, {b} failed.', { a: n(res.applied ?? 0), b: n(res.failed ?? 0) })}</Notice>
      ) : (
        <>
          <p className="muted small">{t('Columns: username, telegram_id, panel_id (required); volume_gb, expires_at (2027-01-31), note. Accounts that exist on the panel are taken over; others are created.')}</p>
          <div className="import-pick">
            <input ref={file} type="file" accept=".csv,.json,text/csv,application/json,text/plain" hidden onChange={(e) => void pick(e.target.files?.[0])} />
            <button type="button" className="secondary" onClick={() => file.current?.click()}><FileUp /> {t('Choose a file')}</button>
            <button type="button" className="ghost" onClick={() => { setText(SAMPLE); setRes(null) }}>{t('Use an example')}</button>
            <span className="muted small">{text ? t('{n} characters, read as {f}', { n: n(text.length), f: format.toUpperCase() }) : t('CSV or JSON, 500 rows at most')}</span>
          </div>
          <label className="field">
            <span className="field-label">{t('Or paste the file here')}</span>
            <textarea className="ltr mono" rows={5} value={text} onChange={(e) => { setText(e.target.value); setFileError('') }} spellCheck={false} />
          </label>
          {fileError && <Notice kind="error">{fileError}</Notice>}
        </>
      )}
      {res && !applied && fresh && (
        <p className="import-sum">
          <span className="pill ok">{t('Create {n}', { n: n(res.summary.create) })}</span>
          <span className="pill info">{t('Take over {n}', { n: n(res.summary.adopt) })}</span>
          <span className={'pill ' + (res.summary.refused ? 'warn' : '')}>{t('Refused {n}', { n: n(res.summary.refused) })}</span>
        </p>
      )}
      {res && (fresh || applied) && (
        <div className="list flush import-rows" aria-label={t('Preview')}>
          {res.rows.map((r) => {
            const m = ROW[r.action] ?? { label: r.action, tone: 'off' }
            return (
              <div key={r.line} className="list-item">
                <div className="grow">
                  <div className="title"><bdi dir="ltr">{r.username}</bdi> <span className="muted small">#{n(r.line)}</span></div>
                  <div className="meta">
                    {r.telegram_id > 0 && <bdi dir="ltr">{r.telegram_id}</bdi>}
                    {r.volume_gb > 0 && <span>{n(r.volume_gb)} {t('GB')}</span>}
                    {r.expires_at && <span>{when(r.expires_at)}</span>}
                    {r.note && <span className="note">{r.note}</span>}
                  </div>
                </div>
                <span className={'pill ' + m.tone}>{t(r.applied ? 'Imported' : m.label)}</span>
              </div>
            )
          })}
        </div>
      )}
      {error && <Notice kind="error">{t(error)}</Notice>}
    </Modal>
  )
}
