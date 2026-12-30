import { useEffect, useRef, useState } from 'react'
import { AlertTriangle } from 'lucide-react'
import { uploadsApi, type UploadSettings } from '../../api/uploads'
import { useT } from '@kit/i18n'
import { describe, n, useLoad } from '@kit/lib'
import { Notice, Skeleton, Switch, useToast } from '@kit/ui'

// A native <dialog> for the "turn it on" warning; Cancel is the default focus.
function EnableWarning({ open, busy, onConfirm, onClose }: { open: boolean; busy: boolean; onConfirm: () => void; onClose: () => void }) {
  const { t } = useT()
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = ref.current
    if (!d) return
    if (open && !d.open) d.showModal()
    if (!open && d.open) d.close()
  }, [open])
  return (
    <dialog ref={ref} className="up-dialog" onClose={onClose} aria-labelledby="up-enable-title">
      <h2 id="up-enable-title">
        <AlertTriangle className="up-warn-icon" aria-hidden /> {t('Turn on receiving files from users?')}
      </h2>
      <ul className="up-risks">
        <li>{t('Anyone will be able to send files through your bot.')}</li>
        <li>{t('If illegal content is sent, your bot is reported, not the sender.')}</li>
        <li>{t('So every file must be looked at before you approve it. There is no automatic approval.')}</li>
      </ul>
      <div className="actions">
        <button type="button" className="secondary" autoFocus onClick={onClose}>
          {t('Cancel')}
        </button>
        <button type="button" className="danger solid" disabled={busy} onClick={onConfirm}>
          {t('I understand, turn it on')}
        </button>
      </div>
    </dialog>
  )
}

export function UploadSettingsCard() {
  const { t } = useT()
  const toast = useToast()
  const [data, reload, set] = useLoad(() => uploadsApi.settings(), [])
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const [cap, setCap] = useState('')
  const [mb, setMb] = useState('')
  const [touched, setTouched] = useState({ cap: false, mb: false })
  const loaded = data.state === 'ok' ? data.data : null
  useEffect(() => {
    if (loaded) {
      setCap(String(loaded.daily_cap))
      setMb(String(loaded.max_mb))
    }
    // Only when a fresh copy arrives from the server.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loaded?.daily_cap, loaded?.max_mb])

  if (data.state === 'loading') return <Skeleton rows={5} />
  if (data.state === 'error')
    return (
      <Notice kind="error">
        {t(data.error)}{' '}
        <button type="button" className="ghost" onClick={reload}>
          {t('Try again')}
        </button>
      </Notice>
    )
  const s = data.data

  const parse = (v: string, lo: number, hi: number): number | null => {
    if (!/^\d+$/.test(v.trim())) return null
    const x = Number(v)
    return x >= lo && x <= hi ? x : null
  }
  const capV = parse(cap, s.min_daily_cap, s.max_daily_cap)
  const mbV = parse(mb, s.min_max_mb, s.max_max_mb)
  const dirty = cap !== String(s.daily_cap) || mb !== String(s.max_mb)

  async function save(patch: Parameters<typeof uploadsApi.saveSettings>[0], done: string) {
    setBusy(true)
    try {
      set(await uploadsApi.saveSettings(patch))
      toast('ok', t(done))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
      setAsking(false)
    }
  }

  return (
    <div className="page-stack">
      <section className="card">
        <div className="card-head">
          <div>
            <h2>{t('Status')}</h2>
            <p className="lead">{t('Off by default. While it is off the bot ignores users’ files.')}</p>
          </div>
          <span className={'pill ' + (s.on ? 'ok' : 'off')}>{s.on ? t('On') : t('Uploads are off')}</span>
        </div>
        <div className="rows">
          <Switch
            checked={s.on}
            disabled={busy}
            label={t('Receive files from users')}
            hint={t('Every file still waits for an admin to approve it.')}
            onChange={(v) => (v ? setAsking(true) : void save({ on: false }, 'Uploads are now off'))}
          />
        </div>
      </section>

      <section className="card">
        <div className="card-head">
          <div>
            <h2>{t('Limits')}</h2>
            <p className="lead">{t('The queue holds at most {n} requests; after that new files are refused until some are decided.', { n: n(s.queue_max) })}</p>
          </div>
        </div>
        <div className="rows">
          <div className="row-item up-num-row">
            <div className="text">
              <label htmlFor="up-cap">{t('Files per person per day')}</label>
              <div className="hint muted small">{t('From {min} to {max}. The day follows universal time.', { min: n(s.min_daily_cap), max: n(s.max_daily_cap) })}</div>
              {touched.cap && capV === null && <span className="up-err">{t('Enter a whole number from {min} to {max}.', { min: n(s.min_daily_cap), max: n(s.max_daily_cap) })}</span>}
            </div>
            <input id="up-cap" className="up-num" inputMode="numeric" value={cap} aria-invalid={touched.cap && capV === null} onChange={(e) => setCap(e.target.value)} onBlur={() => setTouched((x) => ({ ...x, cap: true }))} />
          </div>
          <div className="row-item up-num-row">
            <div className="text">
              <label htmlFor="up-mb">{t('Largest file (megabytes)')}</label>
              <div className="hint muted small">{t('From {min} to {max} megabytes.', { min: n(s.min_max_mb), max: n(s.max_max_mb) })}</div>
              {touched.mb && mbV === null && <span className="up-err">{t('Enter a whole number from {min} to {max}.', { min: n(s.min_max_mb), max: n(s.max_max_mb) })}</span>}
            </div>
            <input id="up-mb" className="up-num" inputMode="numeric" value={mb} aria-invalid={touched.mb && mbV === null} onChange={(e) => setMb(e.target.value)} onBlur={() => setTouched((x) => ({ ...x, mb: true }))} />
          </div>
        </div>
        <div className="btn-row up-save">
          <button type="button" disabled={busy || !dirty || capV === null || mbV === null} onClick={() => save({ daily_cap: capV!, max_mb: mbV! }, 'Settings saved')}>
            {t('Save')}
          </button>
        </div>
      </section>

      <EnableWarning open={asking} busy={busy} onConfirm={() => save({ on: true }, 'Uploads are now on')} onClose={() => setAsking(false)} />
    </div>
  )
}

export type { UploadSettings }
